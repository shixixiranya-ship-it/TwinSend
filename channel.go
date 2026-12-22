package main

import (
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const relayAddr = "transit.magic-wormhole.io:4001"
const maxSize = int64(1024 * 1024 * 1024)
const maxSession = int64(3) * maxSize
const block = 64 * 1024

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func rnd(n int) []byte {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return b
}

func id() string { return hex.EncodeToString(rnd(16)) }

type pairInfo struct {
	Code     string
	Creator  bool
	Settings preferences
}

func parseCode(s string) (string, error) {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return unicode.ToUpper(r)
	}, s)
	b, e := b32.DecodeString(s)
	if e != nil || len(b) != 16 || b32.EncodeToString(b) != s {
		return "", errors.New("配对码应为 26 位，请核对后重试")
	}
	return s, nil
}

func (p pairInfo) derive(label string) []byte {
	raw, e := b32.DecodeString(p.Code)
	if e != nil {
		panic(e)
	}
	b, e := hkdf.Key(sha256.New, raw, nil, "TwinSend/v1/"+label, 32)
	if e != nil {
		panic(e)
	}
	return b
}

// A high-entropy pairing secret derives separate identities for the two peers.
// Only the distinct rendezvous label is ever sent to the transit relay.
func (p pairInfo) cert(role string) (tls.Certificate, *x509.Certificate, error) {
	key := ed25519.NewKeyFromSeed(p.derive("identity/" + role))
	dn := role + ".twinsend.invalid"
	tpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: dn},
		DNSNames:              []string{dn},
		NotBefore:             time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, e := x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	if e != nil {
		return tls.Certificate{}, nil, e
	}
	leaf, e := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, leaf, e
}

func secure(ctx context.Context, raw net.Conn, p pairInfo) (net.Conn, error) {
	me, other := "join", "host"
	if p.Creator {
		me, other = other, me
	}
	mine, _, e := p.cert(me)
	if e != nil {
		return nil, e
	}
	_, theirs, e := p.cert(other)
	if e != nil {
		return nil, e
	}
	pool := x509.NewCertPool()
	pool.AddCert(theirs)
	cfg := &tls.Config{
		MinVersion:             tls.VersionTLS13,
		NextProtos:             []string{"twinsend/2"},
		Certificates:           []tls.Certificate{mine},
		SessionTicketsDisabled: true,
	}
	var t *tls.Conn
	if p.Creator {
		cfg.ClientCAs = pool
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
		t = tls.Server(raw, cfg)
	} else {
		cfg.RootCAs = pool
		cfg.ServerName = "host.twinsend.invalid"
		t = tls.Client(raw, cfg)
	}
	raw.SetDeadline(time.Now().Add(18 * time.Second))
	if e = t.HandshakeContext(ctx); e != nil {
		return nil, e
	}
	if len(t.ConnectionState().PeerCertificates) != 1 || !t.ConnectionState().PeerCertificates[0].Equal(theirs) {
		return nil, errors.New("identity mismatch")
	}
	if _, e = t.Write([]byte("TS01")); e != nil {
		return nil, e
	}
	var hello [4]byte
	if _, e = io.ReadFull(t, hello[:]); e != nil || string(hello[:]) != "TS01" {
		return nil, errors.New("invalid handshake")
	}
	raw.SetDeadline(time.Time{})
	return t, nil
}

func connect(ctx context.Context, p pairInfo, addr string, wait func()) (net.Conn, error) {
	d := net.Dialer{Timeout: 18 * time.Second, KeepAlive: 20 * time.Second}
	raw, e := d.DialContext(ctx, "tcp", addr)
	if e != nil {
		return nil, e
	}
	done := context.AfterFunc(ctx, func() { raw.Close() })
	defer done()
	raw.SetDeadline(time.Now().Add(4 * time.Minute))
	_, e = fmt.Fprintf(raw, "please relay %x for side %x\n", p.derive("relay"), rnd(8))
	if e != nil {
		raw.Close()
		return nil, e
	}
	wait()
	buf := make([]byte, 3)
	if _, e = io.ReadFull(raw, buf); e != nil || string(buf) != "ok\n" {
		raw.Close()
		return nil, errors.New("relay unavailable")
	}
	c, e := secure(ctx, raw, p)
	if e != nil {
		raw.Close()
	}
	return c, e
}

type item struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Size    int64  `json:"size"`
	Done    int64  `json:"done"`
	Sent    bool   `json:"sent"`
	Status  string `json:"status"`
	Stamp   int64  `json:"stamp"`
	path    string
	Preview bool `json:"preview,omitempty"`
	preview []byte
}

type header struct {
	ID, Kind, Name string
	Size           int64
}

type app struct {
	reveal          func()
	mu              sync.Mutex
	base, dir, addr string
	pair            pairInfo
	status          string
	link            *link
	generation      int
	stop            context.CancelFunc
	items           []*item
	used            int64
	last            time.Time
	quit            chan struct{}
	token, origin   string
	board           clipboard
	direct          *link
	desktop         bool
	p2p             bool
	stun            string
	syncRev         uint64
	notice          string
	hotkey          bool
	clipDir         string
	manualDir       string
	skipSeq         uint64
	skipValid       bool
	sendID          string
	clipMu          sync.Mutex
	agentMu         sync.Mutex
	boxMu           sync.Mutex
	agentRev        uint64
	agentEvent      string
}

func newApp(base, dir string) *app {
	return &app{base: base, dir: dir, addr: relayAddr, status: "unpaired", last: time.Now(), quit: make(chan struct{}), token: id() + id()}
}

type link struct {
	net.Conn
	a        *app
	w        sync.Mutex
	sending  sync.Mutex
	ack      chan string
	dead     chan struct{}
	modern   bool
	parent   *link
	remote   capabilities
	ice      *directSession
	seq      uint64
	latest   uint64
	baseline uint64
	hints    chan struct{}
	incoming *pendingClip
	box      string
	rpc      agentRPC
}

// reset is called with a.mu held. A generation invalidates stale connection attempts.
func (a *app) reset() {
	a.generation++
	a.agentRev++
	a.agentEvent = ""
	a.syncRev++
	a.notice = ""
	a.sendID = ""
	if a.manualDir != "" {
		os.RemoveAll(a.manualDir)
		a.manualDir = ""
	}
	if a.clipDir != "" {
		os.RemoveAll(a.clipDir)
		a.clipDir = ""
	}
	a.stopDirectLocked()
	if a.stop != nil {
		a.stop()
	}
	if a.link != nil {
		go a.link.Conn.Close()
		a.link = nil
	}
	for _, v := range a.items {
		if v.path != "" {
			os.Remove(v.path)
		}
	}
	a.items = nil
	a.used = 0
	a.pair = pairInfo{}
	a.status = "unpaired"
}

func (a *app) runPair(p pairInfo) {
	a.reset()
	ctx, cancel := context.WithCancel(context.Background())
	a.stop = cancel
	a.pair = p
	a.status = "dialing"
	go a.reconnect(ctx, p, a.generation)
}

func (a *app) reconnect(ctx context.Context, p pairInfo, gen int) {
	backoff := 2 * time.Second
	mark := func(s string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if gen == a.generation {
			a.status = s
		}
	}
	for ctx.Err() == nil {
		mark("dialing")
		c, e := connect(ctx, p, a.addr, func() { mark("waiting") })
		if e == nil {
			l := &link{Conn: c, a: a, ack: make(chan string, 2), dead: make(chan struct{})}
			a.mu.Lock()
			if gen != a.generation {
				a.mu.Unlock()
				c.Close()
				return
			}
			l.modern = c.(*tls.Conn).ConnectionState().NegotiatedProtocol == "twinsend/2"
			l.hints = make(chan struct{}, 1)
			a.link = l
			if a.pair.Settings.Share {
				l.box = id()
			}
			a.syncRev++
			a.notice = ""
			a.status = "online"
			a.mu.Unlock()
			backoff = 2 * time.Second
			go l.heartbeat()
			if l.modern {
				go l.featureLoop()
				if a.board != nil {
					go l.watchClipboard()
				}
			}
			l.readLoop()
			close(l.dead)
			c.Close()
			a.mu.Lock()
			if a.link == l {
				a.stopDirectLocked()
				a.syncRev++
				a.link = nil
			}
			a.mu.Unlock()
		}
		mark("retry")
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

// Each frame starts with a type byte and a big-endian uint32 payload length.
// Serialize individual frames so acknowledgements can interleave with file data.
func (l *link) packet(k byte, data []byte) error {
	l.w.Lock()
	defer l.w.Unlock()
	l.SetWriteDeadline(time.Now().Add(75 * time.Second))
	var h [5]byte
	h[0] = k
	binary.BigEndian.PutUint32(h[1:], uint32(len(data)))
	if len(data) <= 1024 {
		var frame [1029]byte
		copy(frame[:], h[:])
		copy(frame[5:], data)
		_, err := l.Write(frame[:len(data)+5])
		return err
	}
	if _, err := l.Write(h[:]); err != nil {
		return err
	}
	_, err := l.Write(data)
	return err
}

func (l *link) heartbeat() {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-l.dead:
			return
		case <-t.C:
			if l.packet('P', nil) != nil {
				l.Conn.Close()
				return
			}
		}
	}
}

func saneName(s string) string {
	s = strings.Map(func(c rune) rune {
		if c < 32 || strings.ContainsRune("/\\:*?\"<>|", c) || unicode.Is(unicode.Cf, c) {
			return '_'
		}
		return c
	}, s)
	s = strings.Trim(s, " .")
	if s == "" {
		s = "未命名文件"
	}
	if len(s) > 210 {
		ext := filepath.Ext(s)
		if len(ext) > 20 {
			ext = ""
		}
		s = string([]rune(s)[:min(45, len([]rune(s)))]) + ext
	}
	base := strings.ToUpper(strings.Split(s, ".")[0])
	if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" || len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9' {
		s = "_" + s
	}
	return s
}

func (a *app) start(h header, sent bool, l *link) *item {
	a.mu.Lock()
	defer a.mu.Unlock()
	if (a.link != l && a.direct != l) || len(a.items) >= 250 || h.Size < 0 || h.Size > maxSize || len(h.Name) > 2048 || !utf8.ValidString(h.Name) {
		return nil
	}
	if len(h.ID) != 32 {
		return nil
	}
	if _, e := hex.DecodeString(h.ID); e != nil {
		return nil
	}
	if h.Kind != "file" && h.Kind != "image" && h.Kind != "text" || h.Kind == "text" && h.Size > 4<<20 {
		return nil
	}
	if !sent && a.used+h.Size > maxSession {
		return nil
	}
	for _, x := range a.items {
		if x.ID == h.ID {
			return nil
		}
	}
	if !sent {
		a.used += h.Size
	}
	v := &item{ID: h.ID, Name: saneName(h.Name), Size: h.Size, Kind: h.Kind, Sent: sent, Status: "moving", Stamp: time.Now().UnixMilli()}
	a.items = append([]*item{v}, a.items...)
	return v
}

func (a *app) update(it *item, n int64, state, path string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	it.Done = n
	if state == "ready" && !it.Sent {
		current := false
		for _, x := range a.items {
			if x == it {
				current = true
				break
			}
		}
		if !current {
			os.Remove(path)
			return
		}
	}
	if state != "" {
		if !it.Sent && state == "failed" {
			for _, x := range a.items {
				if x == it {
					a.used -= it.Size
					break
				}
			}
		}
		it.Status = state
		it.path = path
	}
}

// Only a complete file with the expected digest becomes visible to the UI.
func (l *link) readLoop() {
	var it *item
	var f *os.File
	var sum hash.Hash
	var n int64
	defer func() {
		if it != nil {
			if f != nil {
				f.Close()
				os.Remove(f.Name())
			}
			l.a.update(it, n, "failed", "")
		}
	}()
	buf := make([]byte, block)
	var h [5]byte
	for {
		l.SetReadDeadline(time.Now().Add(95 * time.Second))
		if _, e := io.ReadFull(l, h[:]); e != nil {
			return
		}
		size := binary.BigEndian.Uint32(h[1:])
		if size > block {
			return
		}
		d := buf[:size]
		if _, e := io.ReadFull(l, d); e != nil {
			return
		}
		switch h[0] {
		case 'Q', 'R', 'U', 'Y':
			if !l.modern || !l.agentFrame(h[0], d) {
				return
			}
		case 'V', 'S':
			if !l.modern || l.parent != nil || !l.control(h[0], d) {
				return
			}
		case 'C', 'B', 'Z', 'K':
			if !l.modern || !l.clipFrame(h[0], d) {
				return
			}
		case 'P':
			if size != 0 {
				return
			}
		case 'A':
			if size != 32 {
				return
			}
			select {
			case l.ack <- string(d):
			default:
				return
			}
		case 'H':
			if it != nil {
				return
			}
			var meta header
			if json.Unmarshal(d, &meta) != nil {
				return
			}
			it = l.a.start(meta, false, l)
			if it == nil {
				return
			}
			n = 0
			sum = sha256.New()
			var e error
			f, e = os.CreateTemp(l.a.dir, "receive-")
			if e != nil {
				return
			}
		case 'D':
			if it == nil || len(d) == 0 || n+int64(size) > it.Size {
				return
			}
			if _, e := f.Write(d); e != nil {
				return
			}
			sum.Write(d)
			n += int64(size)
			l.a.update(it, n, "", "")
		case 'E':
			if it == nil || n != it.Size || string(d) != string(sum.Sum(nil)) || f.Close() != nil {
				return
			}
			got := it.ID
			l.a.update(it, n, "ready", f.Name())
			it = nil
			f = nil
			if l.packet('A', []byte(got)) != nil {
				return
			}
		default:
			return
		}
	}
}

// One in-flight transfer in each direction. Success requires a matching peer ACK.
var errUnconfirmed = errors.New("接收结果未确认")

func (l *link) send(name, kind string, size int64, r io.Reader) error {
	l.sending.Lock()
	defer l.sending.Unlock()
	h := header{id(), kind, name, size}
	it := l.a.start(h, true, l)
	if it == nil {
		return errors.New("未连接、空间不足或传输数量已达上限")
	}
	var n int64
	ok := false
	defer func() {
		if !ok {
			l.a.update(it, n, "failed", "")
			l.Conn.Close()
		}
	}()
	b, _ := json.Marshal(h)
	if e := l.packet('H', b); e != nil {
		return e
	}
	sum := sha256.New()
	buf := make([]byte, block)
	var preview []byte
	if (kind == "text" || kind == "image") && size > 0 && size <= 16<<20 {
		preview = make([]byte, 0, int(size))
	}
	for n < size {
		k, e := io.ReadFull(r, buf[:min(block, size-n)])
		if e != nil {
			return e
		}
		if e = l.packet('D', buf[:k]); e != nil {
			return e
		}
		if preview != nil {
			preview = append(preview, buf[:k]...)
		}
		sum.Write(buf[:k])
		n += int64(k)
		l.a.update(it, n, "", "")
	}
	if e := l.packet('E', sum.Sum(nil)); e != nil {
		return errUnconfirmed
	}
	select {
	case ack := <-l.ack:
		if ack != h.ID {
			return errUnconfirmed
		}
	case <-l.dead:
		return errUnconfirmed
	case <-time.After(100 * time.Second):
		return errUnconfirmed
	}
	if preview != nil {
		l.a.remember(it, preview)
	}
	l.a.update(it, n, "ready", "")
	ok = true
	return nil
}
