package server

import (
	"errors"
	"io"
	"log"
	"sync"
	"time"

	"github.com/deepch/vdk/av"
	"github.com/deepch/vdk/av/relay"
)

// ErrNoPackets means a viewer received nothing for too long.
var ErrNoPackets = errors.New("no packets for the viewer")

// viewer is one WHEP player of a relay stream, as the av.DemuxCloser that
// vdk format/whep reads. It subscribes on the first ReadPacket, which
// whep.Server calls once the WebRTC peer is connected: packets sent
// earlier would be dropped, and an always-on stream's cached GOP then
// starts the picture at once.
type viewer struct {
	stream    *relay.Stream
	codecs    []av.CodecData
	noPackets time.Duration
	release   func()

	mu    sync.Mutex
	sub   *relay.Viewer
	done  chan struct{}
	once  sync.Once
	timer *time.Timer
}

func newViewer(st *relay.Stream, codecs []av.CodecData, noPackets time.Duration, release func()) *viewer {
	return &viewer{stream: st, codecs: codecs, noPackets: noPackets, release: release, done: make(chan struct{})}
}

func (v *viewer) Streams() ([]av.CodecData, error) { return v.codecs, nil }

// ReadPacket returns the next packet of the stream. It fails with
// ErrNoPackets when the camera sent nothing for noPackets, e.g. while it
// cannot be reached, so the player sees the session end.
func (v *viewer) ReadPacket() (av.Packet, error) {
	v.mu.Lock()
	select {
	case <-v.done:
		v.mu.Unlock()
		return av.Packet{}, io.EOF
	default:
	}
	if v.sub == nil {
		v.sub = v.stream.Subscribe()
		v.timer = time.NewTimer(v.noPackets)
		log.Printf("stream %q: viewer joined", v.stream.Name())
	}
	sub, timer := v.sub, v.timer
	v.mu.Unlock()
	select {
	case pkt := <-sub.Packets():
		timer.Reset(v.noPackets)
		return pkt, nil
	case <-timer.C:
		return av.Packet{}, ErrNoPackets
	case <-v.done:
		return av.Packet{}, io.EOF
	}
}

// Close releases the viewer. It is safe to call more than once and from
// any goroutine.
func (v *viewer) Close() error {
	v.once.Do(func() {
		v.mu.Lock()
		close(v.done)
		if v.sub != nil {
			v.sub.Close()
			v.timer.Stop()
			log.Printf("stream %q: viewer left", v.stream.Name())
		}
		v.mu.Unlock()
		if v.release != nil {
			v.release()
		}
	})
	return nil
}
