package server

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/av/relay"
	"github.com/deepch/vdk/codec"
	"github.com/deepch/vdk/codec/aacparser"
	"github.com/deepch/vdk/codec/h264parser"
	"github.com/pion/webrtc/v4"

	"github.com/deepch/RTSPtoWHEP/internal/whep"
)

var (
	sps = []byte{0x67, 0x42, 0xc0, 0x1f, 0xda, 0x01, 0x40, 0x16, 0xe8}
	pps = []byte{0x68, 0xce, 0x3c, 0x80}
	idr = []byte{0x65, 0x88, 0x84, 0x21, 0xa0, 0x33, 0x10}
	pf  = []byte{0x41, 0x9a, 0x02, 0x04, 0x11}
)

func avcc(nalu []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(nalu))), nalu...)
}

func h264() av.CodecData {
	return h264parser.CodecData{RecordInfo: h264parser.AVCDecoderConfRecord{SPS: [][]byte{sps}, PPS: [][]byte{pps}}}
}

func aac() av.CodecData {
	c, _ := aacparser.NewCodecDataFromMPEG4AudioConfig(aacparser.MPEG4AudioConfig{ObjectType: aacparser.AOT_AAC_LC, SampleRateIndex: 4, ChannelConfig: 2})
	return c
}

// camera is a relay source: H.264 at 25 fps, a key frame every 2 s, and
// one audio track.
type camera struct {
	codecs  []av.CodecData
	packets chan *av.Packet
	signals chan int
	done    chan struct{}
}

func dialer(audio av.CodecData) relay.Dialer {
	return func(relay.Config) (relay.Source, error) {
		c := &camera{codecs: []av.CodecData{h264(), audio}, packets: make(chan *av.Packet, 16), signals: make(chan int, 1), done: make(chan struct{})}
		go c.run()
		return c, nil
	}
}

func (c *camera) run() {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for i := 0; ; i++ {
		select {
		case <-c.done:
			return
		case <-tick.C:
		}
		ts := time.Duration(i) * 20 * time.Millisecond
		pkts := []*av.Packet{{Idx: 1, Time: ts, Data: make([]byte, 160)}}
		if i%2 == 0 {
			v := &av.Packet{Idx: 0, Time: ts, Data: avcc(pf)}
			if i%100 == 0 {
				v.IsKeyFrame, v.Data = true, avcc(idr)
			}
			pkts = append(pkts, v)
		}
		for _, p := range pkts {
			select {
			case c.packets <- p:
			case <-c.done:
				return
			}
		}
	}
}

func (c *camera) Codecs() []av.CodecData     { return c.codecs }
func (c *camera) Packets() <-chan *av.Packet { return c.packets }
func (c *camera) Signals() <-chan int        { return c.signals }
func (c *camera) Close()                     { close(c.done) }

func newTestServer(t *testing.T, audio av.CodecData, streams map[string]relay.Config, token string) (*Server, *httptest.Server, *relay.Hub) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	hub := relay.NewHub(ctx, relay.Options{Dial: dialer(audio)})
	for name, cfg := range streams {
		if err := hub.Add(name, cfg); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := New(hub, Options{
		WHEP:  whep.Options{NoDefaultSTUN: true, GatherTimeout: time.Second},
		Token: token,
		Web:   os.DirFS("../../web"),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
		cancel()
		hub.Wait()
	})
	return srv, ts, hub
}

// player is a WHEP client: recvonly video and audio, non-trickle.
type player struct {
	pc     *webrtc.PeerConnection
	tracks chan *webrtc.TrackRemote
	offer  string
}

func newPlayer(t *testing.T) *player {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	p := &player{pc: pc, tracks: make(chan *webrtc.TrackRemote, 4)}
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) { p.tracks <- tr })
	for _, k := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeVideo, webrtc.RTPCodecTypeAudio} {
		pc.AddTransceiverFromKind(k, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	}
	offer, _ := pc.CreateOffer(nil)
	gathered := webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(offer)
	<-gathered
	p.offer = pc.LocalDescription().SDP
	return p
}

func do(t *testing.T, method, url, token, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/sdp")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, string(b)
}

func TestEndToEnd(t *testing.T) {
	srv, ts, hub := newTestServer(t, codec.NewPCMAlawCodecData(), map[string]relay.Config{"cam1": {URL: "rtsp://camera/1"}}, "secret")
	p := newPlayer(t)

	if res, _ := do(t, "POST", ts.URL+"/whep/cam1", "", p.offer); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: %d", res.StatusCode)
	}
	if res, _ := do(t, "POST", ts.URL+"/whep/nope", "secret", p.offer); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown stream: %d", res.StatusCode)
	}
	res, answer := do(t, "POST", ts.URL+"/whep/cam1", "secret", p.offer)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("POST: %d %s", res.StatusCode, answer)
	}
	loc := res.Header.Get("Location")
	if !strings.HasPrefix(loc, "/whep/cam1/") || res.Header.Get("Content-Type") != "application/sdp" {
		t.Fatalf("headers %v", res.Header)
	}
	if err := p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	timeout := time.After(10 * time.Second)
	for len(got) < 2 {
		select {
		case tr := <-p.tracks:
			if _, _, err := tr.ReadRTP(); err != nil {
				t.Fatal(err)
			}
			got[tr.Codec().MimeType] = true
		case <-timeout:
			t.Fatalf("tracks: %v", got)
		}
	}
	if !got[webrtc.MimeTypeH264] || !got[webrtc.MimeTypePCMA] {
		t.Fatalf("tracks: %v", got)
	}
	st, _ := hub.Get("cam1")
	if st.Viewers() != 1 || srv.Sessions() != 1 {
		t.Fatalf("viewers %d sessions %d", st.Viewers(), srv.Sessions())
	}

	if res, _ := do(t, "DELETE", ts.URL+loc, "secret", ""); res.StatusCode != http.StatusOK {
		t.Fatalf("DELETE: %d", res.StatusCode)
	}
	deadline := time.Now().Add(2 * time.Second)
	for st.Viewers() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if st.Viewers() != 0 || srv.Sessions() != 0 {
		t.Fatalf("after DELETE: viewers %d sessions %d", st.Viewers(), srv.Sessions())
	}
}

func TestMaxViewers(t *testing.T) {
	_, ts, _ := newTestServer(t, codec.NewPCMAlawCodecData(), map[string]relay.Config{"cam": {URL: "rtsp://camera/1", MaxViewers: 1}}, "")
	if res, body := do(t, "POST", ts.URL+"/whep/cam", "", newPlayer(t).offer); res.StatusCode != http.StatusCreated {
		t.Fatalf("first: %d %s", res.StatusCode, body)
	}
	res, body := do(t, "POST", ts.URL+"/whep/cam", "", newPlayer(t).offer)
	if res.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, "maximum number of viewers") {
		t.Fatalf("second: %d %s", res.StatusCode, body)
	}
}

// H.264 + AAC plays as video only.
func TestAACSkipped(t *testing.T) {
	_, ts, _ := newTestServer(t, aac(), map[string]relay.Config{"cam": {URL: "rtsp://camera/1"}}, "")
	p := newPlayer(t)
	res, answer := do(t, "POST", ts.URL+"/whep/cam", "", p.offer)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("POST: %d %s", res.StatusCode, answer)
	}
	if strings.Contains(answer, "mpeg4-generic") {
		t.Fatal("AAC in the answer")
	}
	p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer})
	select {
	case tr := <-p.tracks:
		if tr.Codec().MimeType != webrtc.MimeTypeH264 {
			t.Fatalf("track %s", tr.Codec().MimeType)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no video track")
	}
}

func TestPages(t *testing.T) {
	_, ts, _ := newTestServer(t, codec.NewPCMAlawCodecData(), map[string]relay.Config{"a": {URL: "rtsp://x/a", OnDemand: true}, "b": {URL: "rtsp://x/b", OnDemand: true}}, "")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get(ts.URL + "/?token=t")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/stream/player/a?token=t" {
		t.Fatalf("index: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	for path, want := range map[string]string{
		"/stream/player/a":         `window.STREAM = "a"`,
		"/stream/player/a?embed=1": "/static/js/app.js",
		"/grid":                    "/stream/player/b?embed=1",
		"/static/js/app.js":        "application/sdp",
	} {
		res, body := do(t, "GET", ts.URL+path, "", "")
		if res.StatusCode != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%s: %d, want %q", path, res.StatusCode, want)
		}
	}
	if res, _ := do(t, "GET", ts.URL+"/stream/player/zzz", "", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown player: %d", res.StatusCode)
	}
}

// A camera with nothing WHEP can send gets 406 from internal/whep.
func TestNoPlayableTrack(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dial := func(relay.Config) (relay.Source, error) {
		c := &camera{codecs: []av.CodecData{aac()}, packets: make(chan *av.Packet), signals: make(chan int), done: make(chan struct{})}
		return c, nil
	}
	hub := relay.NewHub(ctx, relay.Options{Dial: dial})
	hub.Add("cam", relay.Config{URL: "rtsp://x"})
	srv, _ := New(hub, Options{WHEP: whep.Options{NoDefaultSTUN: true}})
	defer srv.Close()
	ts := httptest.NewServer(srv)
	defer ts.Close()
	if res, body := do(t, "POST", ts.URL+"/whep/cam", "", newPlayer(t).offer); res.StatusCode != http.StatusNotAcceptable {
		t.Fatalf("AAC only: %d %s", res.StatusCode, body)
	}
}
