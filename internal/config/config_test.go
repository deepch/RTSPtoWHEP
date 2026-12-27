package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cfg, warnings, err := Parse([]byte(`{
	  "server": {
	    "http_port": "8083",
	    "token": "secret",
	    "ice_servers": ["turn:turn.example:3478"],
	    "ice_username": "u",
	    "ice_credential": "p",
	    "no_default_stun": true,
	    "ice_candidates": ["203.0.113.7"],
	    "webrtc_port_min": 50000,
	    "webrtc_port_max": 50100
	  },
	  "streams": {
	    "cam": {"url": "rtsp://user:pass@10.0.0.2/stream1", "on_demand": true, "disable_audio": true, "debug": true, "max_viewers": 2}
	  }
	}`))
	if err != nil || len(warnings) != 0 {
		t.Fatalf("Parse: %v %v", err, warnings)
	}
	if cfg.Server.HTTPPort != ":8083" {
		t.Errorf("bare port not normalized: %q", cfg.Server.HTTPPort)
	}
	s := cfg.Server
	if s.Token != "secret" || s.ICEUsername != "u" || s.ICECredential != "p" || !s.NoDefaultSTUN ||
		s.ICECandidates[0] != "203.0.113.7" || s.WebRTCPortMin != 50000 || s.WebRTCPortMax != 50100 {
		t.Errorf("server = %+v", s)
	}
	if c := cfg.Streams["cam"]; !c.OnDemand || !c.DisableAudio || !c.Debug || c.URL == "" || c.MaxViewers != 2 {
		t.Errorf("stream = %+v", c)
	}
}

func TestParseWarnsOnUnknownKeys(t *testing.T) {
	_, warnings, err := Parse([]byte(`{"streams": {"cam": {"url": "rtsp://x", "audio": true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], `"audio"`) {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestParseErrors(t *testing.T) {
	for name, data := range map[string]string{
		"syntax":         `{"streams": }`,
		"no url":         `{"streams": {"cam": {}}}`,
		"slash in name":  `{"streams": {"a/b": {"url": "rtsp://x"}}}`,
		"one port":       `{"server": {"webrtc_port_min": 50000}}`,
		"reversed ports": `{"server": {"webrtc_port_min": 50010, "webrtc_port_max": 50000}}`,
		"equal ports":    `{"server": {"webrtc_port_min": 50000, "webrtc_port_max": 50000}}`,
		"negative max":   `{"streams": {"cam": {"url": "rtsp://x", "max_viewers": -1}}}`,
	} {
		if _, _, err := Parse([]byte(data)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestLoadShippedConfig(t *testing.T) {
	cfg, warnings, err := Load(filepath.Join("..", "..", "config.json"))
	if err != nil || len(warnings) != 0 {
		t.Fatalf("config.json: %v %v", err, warnings)
	}
	if len(cfg.Streams) == 0 {
		t.Fatal("config.json has no streams")
	}
}

func TestLoadMissing(t *testing.T) {
	if _, _, err := Load(filepath.Join(t.TempDir(), "nope.json")); !os.IsNotExist(err) {
		t.Fatalf("err = %v", err)
	}
}
