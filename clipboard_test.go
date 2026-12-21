package main

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClipboard struct {
	mu      sync.Mutex
	seq     uint64
	current clip
	writes  int
	reads   int
}

func (b *fakeClipboard) sequence() uint64 { b.mu.Lock(); defer b.mu.Unlock(); return b.seq }
func (b *fakeClipboard) read(files bool) (clip, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reads++
	return b.current, nil
}
func (b *fakeClipboard) copy(v clip) { b.mu.Lock(); defer b.mu.Unlock(); b.current = v; b.seq++ }
func (b *fakeClipboard) write(v clip, n uint64) (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.seq != n {
		return 0, errClip
	}
	b.seq++
	b.current = v
	b.writes++
	return b.seq, nil
}
func (b *fakeClipboard) counts() (int, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reads, b.writes
}
func syntheticPNG() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 12)))
	return b.Bytes()
}
func waitUntil(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		if check() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("condition timed out")
}
func setPrefs(t *testing.T, a *app, p preferences) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.applyLocked(p) {
		t.Fatal("settings")
	}
}
func onlineSync(a *app) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.link != nil && a.link.enabledLocked()
}
func TestCopyBothWays(t *testing.T) {
	x, y := &fakeClipboard{}, &fakeClipboard{}
	x.copy(clip{kind: "text", data: []byte("old")})
	a, b := paired(t, false, func(a, b *app) { a.board = x; b.board = y })
	connected(t, a)
	connected(t, b)
	setPrefs(t, a, preferences{Sync: true})
	time.Sleep(360 * time.Millisecond)
	if count, _ := x.counts(); count != 0 {
		t.Fatal("read without peer consent")
	}
	setPrefs(t, b, preferences{Sync: true})
	waitUntil(t, 2*time.Second, func() bool { return onlineSync(a) && onlineSync(b) })
	time.Sleep(400 * time.Millisecond)
	if count, _ := x.counts(); count != 0 {
		t.Fatal("read old clipboard")
	}
	x.copy(clip{kind: "text", data: []byte("第一条 ✓")})
	waitUntil(t, 3*time.Second, func() bool { _, n := y.counts(); return n == 1 })
	a.mu.Lock()
	count := len(a.items)
	a.mu.Unlock()
	if count != 0 {
		t.Fatal("history exposed")
	}
	msg, _ := y.read(false)
	if string(msg.data) != "第一条 ✓" {
		t.Fatal("wrong message")
	}
	y.copy(clip{kind: "image", data: syntheticPNG()})
	waitUntil(t, 3*time.Second, func() bool { _, n := x.counts(); return n == 1 })
	time.Sleep(480 * time.Millisecond)
	if _, n := y.counts(); n != 1 {
		t.Fatal("echo")
	}
	x.copy(clip{"file", "note.md", []byte("example")})
	time.Sleep(350 * time.Millisecond)
	if _, n := y.counts(); n != 1 {
		t.Fatal("file sent without consent")
	}
	setPrefs(t, a, preferences{Sync: true, Files: true})
	setPrefs(t, b, preferences{Sync: true, Files: true})
	time.Sleep(450 * time.Millisecond)
	x.copy(clip{"file", "note.md", []byte("example")})
	waitUntil(t, 3*time.Second, func() bool { _, n := y.counts(); return n == 2 })
	f, _ := y.read(true)
	content, e := os.ReadFile(f.name)
	if e != nil || string(content) != "example" || filepath.Base(f.name) != "note.md" {
		t.Fatal("wrong file")
	}
	if !b.pause() {
		t.Fatal("pause")
	}
	waitUntil(t, 2*time.Second, func() bool { return !onlineSync(a) })
	x.copy(clip{kind: "text", data: []byte("after pause")})
	time.Sleep(350 * time.Millisecond)
	if _, n := y.counts(); n != 2 {
		t.Fatal("received after pause")
	}
}

func TestExplicitFilters(t *testing.T) {
	for _, s := range []string{"otpauth://example", "ghp_test", "-----BEGIN PRIVATE KEY-----", b32.EncodeToString(rnd(16))} {
		if validClip(clip{kind: "text", data: []byte(s)}) {
			t.Fatal("sensitive content accepted")
		}
	}
	for _, s := range []string{"../escape", "a/b", "test.cmd", "file.lnk", "cert.pem", ".env", "pair.json"} {
		if allowedFile(s) {
			t.Fatal(s)
		}
	}
	if validClip(clip{kind: "text", data: []byte(strings.Repeat("a", textLimit+1))}) {
		t.Fatal("oversize")
	}
	if validClip(clip{kind: "image", data: []byte("invalid")}) {
		t.Fatal("bad image")
	}
}

func TestDirectAndFallback(t *testing.T) {
	x, y := &fakeClipboard{}, &fakeClipboard{}
	a, b := paired(t, false, func(a, b *app) { a.p2p = true; b.p2p = true; a.board = x; b.board = y })
	connected(t, a)
	connected(t, b)
	route := func(a *app) *link { a.mu.Lock(); defer a.mu.Unlock(); return a.direct }
	waitUntil(t, 18*time.Second, func() bool { return route(a) != nil && route(b) != nil })
	buf := rnd(300000)
	if e := route(a).send("direct.bin", "file", int64(len(buf)), bytes.NewReader(buf)); e != nil {
		t.Fatal(e)
	}
	b.mu.Lock()
	f := b.items[0].path
	b.mu.Unlock()
	if data, e := os.ReadFile(f); e != nil || !bytes.Equal(data, buf) {
		t.Fatal("bad direct payload")
	}
	setPrefs(t, a, preferences{Sync: true})
	setPrefs(t, b, preferences{Sync: true})
	waitUntil(t, 3*time.Second, func() bool { return onlineSync(a) && onlineSync(b) })
	time.Sleep(400 * time.Millisecond)
	x.copy(clip{kind: "text", data: []byte("direct")})
	waitUntil(t, 3*time.Second, func() bool { _, n := y.counts(); return n == 1 })
	setPrefs(t, b, preferences{RelayOnly: true, Sync: true})
	waitUntil(t, 3*time.Second, func() bool { return route(a) == nil && route(b) == nil })
	if e := connected(t, b).send("relay.txt", "text", 5, strings.NewReader("relay")); e != nil {
		t.Fatal(e)
	}
	y.copy(clip{kind: "text", data: []byte("fallback")})
	waitUntil(t, 3*time.Second, func() bool { _, n := x.counts(); return n == 1 })
}

func TestDIB(t *testing.T) {
	raw := syntheticPNG()
	dib, e := asDIB(raw)
	if e != nil {
		t.Fatal(e)
	}
	pngData, e := fromDIB(dib)
	if e != nil {
		t.Fatal(e)
	}
	if !validClip(clip{kind: "image", data: pngData}) {
		t.Fatal("invalid PNG")
	}
	for _, v := range [][]byte{nil, make([]byte, 42), dib[:25]} {
		if _, e := fromDIB(v); e == nil {
			t.Fatal("bad DIB accepted")
		}
	}
}

func TestOptionsAndPause(t *testing.T) {
	a, b := paired(t, false, func(a, b *app) { a.board = &fakeClipboard{}; b.board = &fakeClipboard{} })
	connected(t, a)
	connected(t, b)
	s := web(t, a)
	doReq(t, s, a.token, "POST", "/api/options", []byte(`{"key":"files","value":true}`), nil, 409)
	for _, k := range []string{"sync", "files", "reviewDrop", "relayOnly"} {
		doReq(t, s, a.token, "POST", "/api/options", []byte(`{"key":"`+k+`","value":true}`), nil, 200)
	}
	doReq(t, s, "", "POST", "/api/pause", nil, nil, 403)
	doReq(t, s, a.token, "POST", "/api/pause", nil, nil, 200)
	a.mu.Lock()
	opts := a.pair.Settings
	a.mu.Unlock()
	if opts.Sync || opts.Files || !opts.ReviewDrop || !opts.RelayOnly {
		t.Fatal("pause affected wrong settings")
	}
	raw, e := os.ReadFile(filepath.Join(a.base, "pair.json"))
	if e != nil || !bytes.Contains(raw, []byte(`"sync":false`)) {
		t.Fatal("pause not persistent")
	}
}

// Hold a manual transfer open. Clipboard frames must bypass its send queue.
func TestClipboardDuringTransfer(t *testing.T) {
	x, y := &fakeClipboard{}, &fakeClipboard{}
	a, b := paired(t, false, func(a, b *app) { a.board = x; b.board = y })
	l := connected(t, a)
	connected(t, b)
	setPrefs(t, a, preferences{Sync: true})
	setPrefs(t, b, preferences{Sync: true})
	waitUntil(t, 3*time.Second, func() bool { return onlineSync(a) && onlineSync(b) })
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	done := make(chan error, 1)
	go func() { done <- l.send("pending.bin", "file", 2, r) }()
	waitUntil(t, 3*time.Second, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return len(b.items) > 0 && b.items[0].Status == "moving"
	})
	x.copy(clip{kind: "text", data: []byte("while sending")})
	waitUntil(t, 3*time.Second, func() bool { _, n := y.counts(); return n == 1 })
	if _, e := w.Write([]byte{4, 5}); e != nil {
		t.Fatal(e)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
}
