package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"sync"
	"time"

	"github.com/pion/datachannel"
	"github.com/pion/webrtc/v4"
)

// The authenticated relay remains open for signaling, preferences and fallback.
// Only a live data channel can be selected for new payloads.
type directSession struct {
	cancel      context.CancelFunc
	description chan string
}

func (a *app) stopDirectLocked() {
	if a.link != nil && a.link.ice != nil {
		a.link.ice.cancel()
		a.link.ice = nil
	}
	if a.direct != nil {
		go a.direct.Close()
		a.direct = nil
	}
}

func (l *link) negotiateLocked() {
	a := l.a
	if !l.remote.Direct || !l.localLocked().Direct {
		a.stopDirectLocked()
		return
	}
	if l.ice != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &directSession{cancel, make(chan string, 2)}
	l.ice = s
	go s.start(ctx, l, a.pair.Creator, a.stun)
}

func (s *directSession) start(ctx context.Context, relay *link, creator bool, stun string) {
	defer s.cancel()
	var settings webrtc.SettingEngine
	settings.DetachDataChannels()
	settings.EnableDataChannelBlockWrite(true)
	settings.SetSTUNGatherTimeout(2800 * time.Millisecond)
	settings.SetICETimeouts(5*time.Second, 10*time.Second, 2*time.Second)
	var config webrtc.Configuration
	if stun != "" {
		config.ICEServers = []webrtc.ICEServer{{URLs: []string{stun}}}
	}
	pc, e := webrtc.NewAPI(webrtc.WithSettingEngine(settings)).NewPeerConnection(config)
	if e != nil {
		return
	}
	defer pc.Close()
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateFailed || state == webrtc.PeerConnectionStateClosed || state == webrtc.PeerConnectionStateDisconnected {
			s.cancel()
		}
	})
	connected := make(chan datachannel.ReadWriteCloserDeadliner, 1)
	attach := func(dc *webrtc.DataChannel) {
		if dc.Label() != "twinsend-v2" {
			return
		}
		dc.OnOpen(func() {
			conn, err := dc.DetachWithDeadline()
			if err != nil {
				s.cancel()
				return
			}
			select {
			case connected <- conn:
			default:
				conn.Close()
			}
		})
	}
	timeout := time.NewTimer(20 * time.Second)
	defer timeout.Stop()
	local := func(d webrtc.SessionDescription, err error) bool {
		if err != nil {
			return false
		}
		gathered := webrtc.GatheringCompletePromise(pc)
		if pc.SetLocalDescription(d) != nil {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-timeout.C:
			return false
		case <-gathered:
		}
		b, err := json.Marshal(pc.LocalDescription())
		return err == nil && len(b) <= block && relay.packet('S', b) == nil
	}
	remote := func(kind webrtc.SDPType) bool {
		select {
		case <-ctx.Done():
			return false
		case <-timeout.C:
			return false
		case data := <-s.description:
			var d webrtc.SessionDescription
			return json.Unmarshal([]byte(data), &d) == nil && d.Type == kind && pc.SetRemoteDescription(d) == nil
		}
	}
	if creator {
		dc, err := pc.CreateDataChannel("twinsend-v2", nil)
		if err != nil {
			return
		}
		attach(dc)
		if !local(pc.CreateOffer(nil)) || !remote(webrtc.SDPTypeAnswer) {
			return
		}
	} else {
		pc.OnDataChannel(attach)
		if !remote(webrtc.SDPTypeOffer) || !local(pc.CreateAnswer(nil)) {
			return
		}
	}
	var stream datachannel.ReadWriteCloserDeadliner
	select {
	case <-ctx.Done():
		return
	case <-timeout.C:
		return
	case stream = <-connected:
	}
	raw := &rtcStream{ReadWriteCloserDeadliner: stream, shut: s.cancel}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { pc.Close() })
	defer stop()
	a := relay.a
	a.mu.Lock()
	if a.link != relay || relay.ice != s || ctx.Err() != nil {
		a.mu.Unlock()
		return
	}
	pair := a.pair
	a.mu.Unlock()
	// Bind the direct connection to the same paired identities before any payload.
	c, err := secure(ctx, raw, pair)
	if err != nil {
		return
	}
	defer c.Close()
	d := &link{Conn: c, a: a, parent: relay, modern: true, ack: make(chan string, 2), dead: make(chan struct{})}
	a.mu.Lock()
	if a.link != relay || relay.ice != s || ctx.Err() != nil {
		a.mu.Unlock()
		return
	}
	a.direct = d
	a.mu.Unlock()
	go d.heartbeat()
	d.readLoop()
	close(d.dead)
	a.mu.Lock()
	if a.direct == d {
		a.direct = nil
	}
	a.mu.Unlock()
}

// Adapt reliable, ordered SCTP messages to net.Conn for the existing TLS layer.
type rtcStream struct {
	datachannel.ReadWriteCloserDeadliner
	shut context.CancelFunc
	once sync.Once
	buf  [16384]byte
	left []byte
}

func (c *rtcStream) Read(p []byte) (int, error) {
	if len(c.left) == 0 {
		n, e := c.ReadWriteCloserDeadliner.Read(c.buf[:])
		if e != nil {
			return 0, e
		}
		if n == 0 {
			return 0, io.EOF
		}
		c.left = c.buf[:n]
	}
	n := copy(p, c.left)
	c.left = c.left[n:]
	return n, nil
}
func (c *rtcStream) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		n, e := c.ReadWriteCloserDeadliner.Write(p[:min(len(p), len(c.buf))])
		total += n
		if e != nil {
			return total, e
		}
		if n == 0 {
			return total, io.ErrShortWrite
		}
		p = p[n:]
	}
	return total, nil
}
func (c *rtcStream) Close() error {
	c.once.Do(func() { c.shut(); c.ReadWriteCloserDeadliner.Close() })
	return nil
}
func (c *rtcStream) LocalAddr() net.Addr  { return &net.UDPAddr{} }
func (c *rtcStream) RemoteAddr() net.Addr { return &net.UDPAddr{} }
func (c *rtcStream) SetDeadline(t time.Time) error {
	if e := c.SetReadDeadline(t); e != nil {
		return e
	}
	return c.SetWriteDeadline(t)
}
