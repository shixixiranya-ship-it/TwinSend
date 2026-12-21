package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, live bool) (*app, *app) {
	return paired(t, live, func(a, b *app) {})
}

func paired(t *testing.T, live bool, init func(*app, *app)) (*app, *app) {
	a := newApp(t.TempDir(), t.TempDir())
	b := newApp(t.TempDir(), t.TempDir())
	init(a, b)
	if !live {
		ln, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { ln.Close() })
		a.addr = ln.Addr().String()
		b.addr = a.addr
		go func() {
			for {
				c, e := ln.Accept()
				if e != nil {
					return
				}
				d, e := ln.Accept()
				if e != nil {
					c.Close()
					return
				}
				go func() {
					defer c.Close()
					defer d.Close()
					read := func(n net.Conn) string {
						s := make([]byte, 1)
						l := ""
						for len(l) < 128 {
							if _, e := io.ReadFull(n, s); e != nil || s[0] == 10 {
								break
							}
							l += string(s)
						}
						return l
					}
					left, right := read(c), read(d)
					if len(left) != len(right) || len(left) < 90 || left[:77] != right[:77] {
						return
					}
					c.Write([]byte("ok\n"))
					d.Write([]byte("ok\n"))
					go io.Copy(d, c)
					io.Copy(c, d)
				}()
			}
		}()
	}
	p := pairInfo{Code: b32.EncodeToString(rnd(16)), Creator: true}
	a.mu.Lock()
	a.runPair(p)
	a.mu.Unlock()
	p.Creator = false
	b.mu.Lock()
	b.runPair(p)
	b.mu.Unlock()
	t.Cleanup(func() {
		for _, x := range []*app{a, b} {
			x.mu.Lock()
			x.reset()
			x.mu.Unlock()
		}
	})
	return a, b
}

func connected(t *testing.T, a *app) *link {
	t.Helper()
	for i := 0; i < 500; i++ {
		a.mu.Lock()
		l := a.link
		a.mu.Unlock()
		if l != nil {
			return l
		}
		time.Sleep(time.Millisecond * 80)
	}
	t.Fatal("not connected")
	return nil
}

func exchange(t *testing.T, live bool) {
	a, b := fixture(t, live)
	l, r := connected(t, a), connected(t, b)
	if l.Conn.(*tls.Conn).ConnectionState().Version != tls.VersionTLS13 {
		t.Fatal("TLS")
	}
	x, y := rnd(256*1024+19), []byte("双机快传 测试 — Mac → Windows ✓\n第 2 行")
	done := make(chan error, 2)
	go func() { done <- l.send("文件.bin", "file", int64(len(x)), bytes.NewReader(x)) }()
	go func() { done <- r.send("文本", "text", int64(len(y)), bytes.NewReader(y)) }()
	for i := 0; i < 2; i++ {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	for a, expected := range map[*app][]byte{a: y, b: x} {
		a.mu.Lock()
		received := false
		for _, it := range a.items {
			if !it.Sent {
				d, e := os.ReadFile(it.path)
				received = e == nil && bytes.Equal(d, expected) && it.Status == "ready"
			}
		}
		a.mu.Unlock()
		if !received {
			t.Fatal("content or ack")
		}
	}
	if e := l.send("空文件", "file", 0, strings.NewReader("")); e != nil {
		t.Fatal(e)
	}
}

func TestOnline(t *testing.T) {
	if os.Getenv("RELAY_SMOKE") != "1" {
		t.Skip()
	}
	exchange(t, true)
}

func TestDuplex(t *testing.T) { exchange(t, false) }
func TestReject(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	p := pairInfo{Code: b32.EncodeToString(rnd(16)), Creator: true}
	q := pairInfo{Code: b32.EncodeToString(rnd(16)), Creator: false}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*3)
	defer cancel()
	go func() { defer a.Close(); secure(ctx, a, p) }()
	if _, e := secure(ctx, b, q); e == nil {
		t.Fatal("mismatch accepted")
	}
	if _, e := parseCode("000"); e == nil {
		t.Fatal("invalid code")
	}
	if strings.Contains(saneName("../ugly"+string(rune(92))+"bad"), "/") {
		t.Fatal("path")
	}
}

func TestInputLimits(t *testing.T) {
	a := newApp(t.TempDir(), t.TempDir())
	l := &link{a: a}
	a.link = l
	for _, h := range []header{
		{id(), "text", "oversize.txt", (4 << 20) + 1},
		{id(), "file", "too-large.bin", maxSize + 1},
		{id(), "file", "negative.bin", -1},
		{"invalid", "file", "invalid.bin", 32},
		{id(), "other", "invalid.bin", 12},
	} {
		if a.start(h, false, l) != nil {
			t.Fatalf("accepted invalid metadata %+v", h)
		}
	}
	for _, name := range []string{"../file.txt", "a:b", "photo\u202egnp.exe", "CON", "COM1.foo"} {
		if n := saneName(name); n == name || strings.ContainsAny(n, "/:\u202e") {
			t.Fatalf("unsafe name %q", n)
		}
	}
	if saneName("company.pdf") != "company.pdf" {
		t.Fatal("unnecessary filename change")
	}
	if a.used != 0 || len(a.items) > 0 {
		t.Fatal("invalid metadata consumed quota")
	}
}
