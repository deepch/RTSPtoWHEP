package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/av/relay"
	"github.com/deepch/vdk/codec"
	"github.com/deepch/vdk/codec/h264parser"
	"github.com/deepch/vdk/format/whep"
	"github.com/pion/webrtc/v4"
)

func TestConfig(t *testing.T) {
	cfg, err := loadConfig("config.json")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.HTTPPort != ":8083" || cfg.Streams["cam1"].URL == "" {
		t.Fatalf("%+v", cfg)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{
		"unknown key": `{"streams":{"a":{"url":"rtsp://x","bogus":1}}}`,
		"no streams":  `{"server":{}}`,
		"bad url":     `{"streams":{"a":{"url":"http://x"}}}`,
		"one port":    `{"server":{"webrtc_port_min":5000},"streams":{"a":{"url":"rtsp://x"}}}`,
	} {
		p := filepath.Join(dir, "c.json")
		os.WriteFile(p, []byte(body), 0o644)
		if _, err := loadConfig(p); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// camera is a relay source that sends H264 and PCMA until closed.
type camera struct {
	packets chan *av.Packet
	signals chan int
	done    chan struct{}
}

var (
	sps = []byte{0x67, 0x42, 0xc0, 0x1f, 0xda, 0x01, 0x40, 0x16, 0xe8}
	pps = []byte{0x68, 0xce, 0x3c, 0x80}
	idr = []byte{0x65, 0x88, 0x84, 0x21, 0xa0, 0x33, 0x10}
	pf  = []byte{0x41, 0x9a, 0x02, 0x04, 0x11}
)

func avcc(nalu []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(nalu))), nalu...)
}

func dialCamera(relay.Config) (relay.Source, error) {
	c := &camera{packets: make(chan *av.Packet, 16), signals: make(chan int, 1), done: make(chan struct{})}
	go func() {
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
				if i%50 == 0 {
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
	}()
	return c, nil
}

func (c *camera) Codecs() []av.CodecData {
	return []av.CodecData{
		h264parser.CodecData{RecordInfo: h264parser.AVCDecoderConfRecord{SPS: [][]byte{sps}, PPS: [][]byte{pps}}},
		codec.NewPCMAlawCodecData(),
	}
}
func (c *camera) Packets() <-chan *av.Packet { return c.packets }
func (c *camera) Signals() <-chan int        { return c.signals }
func (c *camera) Close()                     { close(c.done) }

func TestEndToEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hub := relay.NewHub(ctx, relay.Options{Dial: dialCamera})
	hub.Add("cam1", relay.Config{URL: "rtsp://camera/1", OnDemand: true})
	wh := &whep.Server{
		Options: whep.Options{NoDefaultSTUN: true, GatherTimeout: time.Second},
		Token:   "t",
		Open:    func(name string) (av.DemuxCloser, error) { return openStream(hub, name) },
	}
	defer wh.Close()
	ts := httptest.NewServer(newMux(hub, wh))
	defer ts.Close()

	res, err := http.Get(ts.URL + "/streams")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	json.NewDecoder(res.Body).Decode(&names)
	res.Body.Close()
	if len(names) != 1 || names[0] != "cam1" {
		t.Fatalf("/streams: %v", names)
	}
	res, _ = http.Get(ts.URL + "/")
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(page), "application/sdp") {
		t.Fatal("player page not served")
	}

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	tracks := make(chan *webrtc.TrackRemote, 2)
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) { tracks <- tr })
	pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	offer, _ := pc.CreateOffer(nil)
	gathered := webrtc.GatheringCompletePromise(pc)
	pc.SetLocalDescription(offer)
	<-gathered

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/whep/cam1", strings.NewReader(pc.LocalDescription().SDP))
	req.Header.Set("Content-Type", "application/sdp")
	req.Header.Set("Authorization", "Bearer t")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	answer, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("POST: %d %s", res.StatusCode, answer)
	}
	loc := res.Header.Get("Location")
	if !strings.HasPrefix(loc, "/whep/cam1/") {
		t.Fatalf("Location %q", loc)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: string(answer)}); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	timeout := time.After(10 * time.Second)
	for len(got) < 2 {
		select {
		case tr := <-tracks:
			if _, _, err := tr.ReadRTP(); err != nil {
				t.Fatal(err)
			}
			got[tr.Codec().MimeType] = true
		case <-timeout:
			t.Fatalf("tracks: %v", got)
		}
	}
	s, _ := hub.Get("cam1")
	if n := s.Viewers(); n != 1 {
		t.Fatalf("viewers %d", n)
	}

	req, _ = http.NewRequest(http.MethodDelete, ts.URL+loc, nil)
	req.Header.Set("Authorization", "Bearer t")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("DELETE: %d", res.StatusCode)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.Viewers() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := s.Viewers(); n != 0 {
		t.Fatalf("viewers after DELETE %d", n)
	}
}
