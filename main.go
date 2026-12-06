// RTSPtoWHEP serves RTSP cameras to WHEP players (browsers, OBS, GStreamer
// whepsrc, ...) over WebRTC, without ffmpeg.
//
// Each stream in config.json is a WHEP endpoint: POST /whep/{name} with an
// SDP offer, get 201 with the answer and a Location, DELETE the Location
// to hang up.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/av/relay"
	"github.com/deepch/vdk/format/whep"
)

//go:embed web
var webFS embed.FS

// Config is config.json.
type Config struct {
	Server  ServerConfig            `json:"server"`
	Streams map[string]StreamConfig `json:"streams"`
}

// ServerConfig is the "server" section.
type ServerConfig struct {
	HTTPPort      string   `json:"http_port"`
	Token         string   `json:"token"`
	ICEServers    []string `json:"ice_servers"`
	ICEUsername   string   `json:"ice_username"`
	ICECredential string   `json:"ice_credential"`
	NoDefaultSTUN bool     `json:"no_default_stun"`
	ICECandidates []string `json:"ice_candidates"`
	WebRTCPortMin uint16   `json:"webrtc_port_min"`
	WebRTCPortMax uint16   `json:"webrtc_port_max"`
}

// StreamConfig is one camera.
type StreamConfig struct {
	URL          string `json:"url"`
	OnDemand     bool   `json:"on_demand"`
	DisableAudio bool   `json:"disable_audio"`
	UDP          bool   `json:"udp"`
	InsecureTLS  bool   `json:"insecure_tls"`
	MaxViewers   int    `json:"max_viewers"`
	Debug        bool   `json:"debug"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	path := flag.String("config", "config.json", "path to the config file")
	flag.Parse()
	cfg, err := loadConfig(*path)
	if err != nil {
		log.Fatal(err)
	}
	if err := run(ctx, cfg); err != nil {
		log.Fatal(err)
	}
}

func loadConfig(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var cfg Config
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &cfg, cfg.check()
}

func (c *Config) check() error {
	if c.Server.HTTPPort == "" {
		c.Server.HTTPPort = ":8083"
	}
	if lo, hi := c.Server.WebRTCPortMin, c.Server.WebRTCPortMax; (lo == 0) != (hi == 0) || lo > hi {
		return errors.New("webrtc_port_min and webrtc_port_max: set both, min < max")
	}
	if len(c.Streams) == 0 {
		return errors.New("no streams in the config")
	}
	for name, s := range c.Streams {
		if name == "" || strings.Contains(name, "/") {
			return fmt.Errorf("stream %q: the name must not be empty or contain /", name)
		}
		if !strings.HasPrefix(s.URL, "rtsp://") && !strings.HasPrefix(s.URL, "rtsps://") {
			return fmt.Errorf("stream %q: url must start with rtsp:// or rtsps://", name)
		}
	}
	return nil
}

func run(ctx context.Context, cfg *Config) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	hub := relay.NewHub(ctx, relay.Options{})
	for name, s := range cfg.Streams {
		err := hub.Add(name, relay.Config{URL: s.URL, OnDemand: s.OnDemand, DisableAudio: s.DisableAudio,
			UDP: s.UDP, InsecureTLS: s.InsecureTLS, MaxViewers: s.MaxViewers, Debug: s.Debug})
		if err != nil {
			return err
		}
	}

	wh := &whep.Server{
		Options: whep.Options{
			ICEServers:    cfg.Server.ICEServers,
			ICEUsername:   cfg.Server.ICEUsername,
			ICECredential: cfg.Server.ICECredential,
			NoDefaultSTUN: cfg.Server.NoDefaultSTUN,
			ICECandidates: cfg.Server.ICECandidates,
			PortMin:       cfg.Server.WebRTCPortMin,
			PortMax:       cfg.Server.WebRTCPortMax,
		},
		Token: cfg.Server.Token,
		Open:  func(name string) (av.DemuxCloser, error) { return openStream(hub, name) },
	}
	defer wh.Close()

	httpSrv := &http.Server{Addr: cfg.Server.HTTPPort, Handler: newMux(hub, wh), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- httpSrv.ListenAndServe() }()
	log.Printf("listening on %s, %d stream(s); WHEP at /whep/{name}", cfg.Server.HTTPPort, len(cfg.Streams))

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Print("shutting down")
	wh.Close()
	cancel()
	shutdownCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	err := httpSrv.Shutdown(shutdownCtx)
	hub.Wait()
	return err
}

func newMux(hub *relay.Hub, wh *whep.Server) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/whep/", http.StripPrefix("/whep/", wh))
	// The stream names, for the player page.
	mux.HandleFunc("GET /streams", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(hub.Names())
	})
	web, _ := fs.Sub(webFS, "web")
	mux.Handle("/", http.FileServerFS(web))
	return mux
}

// openStream gives the WHEP server one viewer of a camera. The viewer
// subscribes on the first ReadPacket, i.e. once the WebRTC peer is
// connected, so it starts at the cached key frame.
func openStream(hub *relay.Hub, name string) (av.DemuxCloser, error) {
	s, ok := hub.Get(name)
	if !ok {
		return nil, whep.ErrNotFound
	}
	if max := s.MaxViewers(); max > 0 && s.Viewers() >= max {
		return nil, fmt.Errorf("%s: %d viewers already", name, max)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	codecs, err := s.Codecs(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &viewer{stream: s, codecs: codecs, done: make(chan struct{})}, nil
}

// viewer adapts a relay viewer to av.DemuxCloser.
type viewer struct {
	stream *relay.Stream
	codecs []av.CodecData

	mu   sync.Mutex
	v    *relay.Viewer
	done chan struct{}
	once sync.Once
}

func (v *viewer) Streams() ([]av.CodecData, error) { return v.codecs, nil }

func (v *viewer) ReadPacket() (av.Packet, error) {
	v.mu.Lock()
	select {
	case <-v.done:
		v.mu.Unlock()
		return av.Packet{}, io.EOF
	default:
	}
	if v.v == nil {
		v.v = v.stream.Subscribe()
	}
	sub := v.v
	v.mu.Unlock()
	select {
	case pkt := <-sub.Packets():
		return pkt, nil
	case <-v.done:
		return av.Packet{}, io.EOF
	}
}

func (v *viewer) Close() error {
	v.once.Do(func() {
		v.mu.Lock()
		close(v.done)
		if v.v != nil {
			v.v.Close()
		}
		v.mu.Unlock()
	})
	return nil
}
