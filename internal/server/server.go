// Package server is the HTTP side: the player pages and the WHEP endpoint
// that feeds stream packets into WebRTC peers.
package server

import (
	"context"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/av/relay"

	"github.com/deepch/RTSPtoWHEP/internal/whep"
)

// Options configure the server.
type Options struct {
	// WHEP configures each player's peer connection: ICE servers, port
	// range, 1:1 NAT IPs.
	WHEP whep.Options
	// Token, when set, is the Bearer token a WHEP player must send.
	Token string
	// Web holds templates/ and static/. Nil serves the WHEP endpoint only.
	Web fs.FS
	// NoPacketTimeout closes a viewer that got nothing for this long, e.g.
	// while the camera cannot be reached. Default 30s.
	NoPacketTimeout time.Duration
	// CodecTimeout bounds the wait for an on-demand camera's codecs when
	// a player connects. Default 10s.
	CodecTimeout time.Duration
}

// Server serves HTTP. Create it with New.
type Server struct {
	hub  *relay.Hub
	opts Options
	tmpl *template.Template
	mux  *http.ServeMux
	whep *whep.Server

	mu    sync.Mutex
	peers map[*relay.Stream]int // players per stream, for max_viewers
}

// ErrTooManyViewers is returned when a stream has max_viewers players.
var ErrTooManyViewers = errors.New("stream has the maximum number of viewers")

// New builds the handler.
func New(hub *relay.Hub, opts Options) (*Server, error) {
	if opts.NoPacketTimeout <= 0 {
		opts.NoPacketTimeout = 30 * time.Second
	}
	if opts.CodecTimeout <= 0 {
		opts.CodecTimeout = 10 * time.Second
	}
	s := &Server{hub: hub, opts: opts, mux: http.NewServeMux(), peers: map[*relay.Stream]int{}}
	s.whep = &whep.Server{Options: opts.WHEP, Token: opts.Token, Open: s.open}

	// POST /whep/{name}: offer; DELETE /whep/{name}/{session}: hang up.
	s.mux.Handle("/whep/", http.StripPrefix("/whep/", s.whep))
	if opts.Web != nil {
		tmpl, err := template.ParseFS(opts.Web, "templates/*.tmpl")
		if err != nil {
			return nil, err
		}
		static, err := fs.Sub(opts.Web, "static")
		if err != nil {
			return nil, err
		}
		s.tmpl = tmpl
		s.mux.HandleFunc("GET /{$}", s.index)
		s.mux.HandleFunc("GET /stream/player/{name}", s.player)
		s.mux.HandleFunc("GET /grid", s.grid)
		s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	}
	return s, nil
}

// ServeHTTP routes the request. The WHEP endpoint sends its own CORS
// headers.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// Close hangs up every player.
func (s *Server) Close() error { return s.whep.Close() }

// Sessions returns the number of connected players.
func (s *Server) Sessions() int { return s.whep.Sessions() }

// open gives internal/whep one viewer of a configured stream.
func (s *Server) open(name string) (av.DemuxCloser, error) {
	st, ok := s.hub.Get(name)
	if !ok {
		return nil, whep.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.opts.CodecTimeout)
	defer cancel()
	// A stream without H.264, G.711 or Opus is refused by whep with 406.
	codecs, err := st.Codecs(ctx)
	if err != nil {
		log.Printf("stream %q: %v", name, err)
		return nil, err
	}
	if !s.acquire(st) {
		return nil, ErrTooManyViewers
	}
	return newViewer(st, codecs, s.opts.NoPacketTimeout, func() { s.release(st) }), nil
}

// acquire counts a player against the stream's max_viewers. Players count
// from the offer on, so a burst of offers cannot overshoot the limit.
func (s *Server) acquire(st *relay.Stream) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit := st.MaxViewers(); limit > 0 && s.peers[st] >= limit {
		return false
	}
	s.peers[st]++
	return true
}

func (s *Server) release(st *relay.Stream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.peers[st]--; s.peers[st] <= 0 {
		delete(s.peers, st)
	}
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	names := s.hub.Names()
	w.Header().Set("Cache-Control", "no-store")
	if len(names) > 0 {
		// 302, not 301: browsers cache 301 forever and the list may change.
		target := "/stream/player/" + url.PathEscape(names[0])
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery // keep ?token=
		}
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	s.render(w, "index.tmpl", s.page("", names))
}

func (s *Server) player(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	st, ok := s.hub.Get(name)
	if !ok {
		http.Error(w, relay.ErrNotFound.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	data := s.page(name, s.hub.Names())
	data["OnDemand"] = st.OnDemand()
	// ?embed=1 is the bare player for an iframe: the grid page and other
	// sites.
	data["Embed"] = r.URL.Query().Has("embed")
	s.render(w, "player.tmpl", data)
}

// grid shows every stream, or those in ?streams=a,b, on one page.
func (s *Server) grid(w http.ResponseWriter, r *http.Request) {
	names := s.hub.Names()
	if want := r.URL.Query().Get("streams"); want != "" {
		var picked []string
		for _, n := range strings.Split(want, ",") {
			if _, ok := s.hub.Get(n); ok {
				picked = append(picked, n)
			}
		}
		names = picked
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, "grid.tmpl", map[string]any{"Streams": names})
}

type iceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// page is the data of the player page.
func (s *Server) page(name string, names []string) map[string]any {
	// The browser uses the same ICE servers as the server, so TURN works
	// from config.json alone.
	o := s.opts.WHEP
	var urls []string
	if !o.NoDefaultSTUN {
		urls = append(urls, whep.DefaultSTUN)
	}
	urls = append(urls, o.ICEServers...)
	ice := []iceServer{}
	if len(urls) > 0 {
		ice = append(ice, iceServer{URLs: urls, Username: o.ICEUsername, Credential: o.ICECredential})
	}
	return map[string]any{
		"Stream":     name,
		"Streams":    names,
		"ICEServers": ice,
		"Token":      s.opts.Token != "",
	}
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("http: render %s: %v", name, err)
	}
}
