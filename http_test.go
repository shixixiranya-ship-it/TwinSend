package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func web(t *testing.T, a *app) *httptest.Server {
	server := httptest.NewUnstartedServer(http.HandlerFunc(a.serve))
	a.origin = server.Listener.Addr().String()
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func doReq(t *testing.T, server *httptest.Server, token, m, path string, data []byte, headers map[string]string, code int) []byte {
	t.Helper()
	req, e := http.NewRequest(m, server.URL+path, bytes.NewReader(data))
	if e != nil {
		t.Fatal(e)
	}
	req.Header.Set("X-Session", token)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	r, e := server.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Body.Close()
	raw, e := io.ReadAll(r.Body)
	if e != nil || r.StatusCode != code {
		t.Fatalf("%s %d %s", path, r.StatusCode, string(raw[:min(len(raw), 180)]))
	}
	if strings.HasPrefix(path, "/download/") && code == 200 && !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatal("download header")
	}
	return raw
}

func TestHTTP(t *testing.T) {
	a, b := fixture(t, false)
	connected(t, a)
	connected(t, b)
	as, bs := web(t, a), web(t, b)
	if !bytes.Contains(doReq(t, as, "", "GET", "/", nil, nil, 200), []byte("双机快传")) {
		t.Fatal("UI")
	}
	doReq(t, as, "", "GET", "/api/status", nil, nil, 403)
	doReq(t, as, a.token, "POST", "/api/quit", nil, map[string]string{"Origin": "http://external.invalid"}, 403)
	var p bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 6))
	img.Set(2, 1, color.RGBA{1, 2, 3, 255})
	png.Encode(&p, img)
	doReq(t, as, a.token, "POST", "/api/send", p.Bytes(), map[string]string{"X-Name": url.PathEscape("测试图.png"), "X-Kind": "image"}, 200)
	b.mu.Lock()
	id := b.items[0].ID
	b.mu.Unlock()
	for _, path := range []string{"/download/", "/api/data/"} {
		got := doReq(t, bs, b.token, "GET", path+id, nil, nil, 200)
		if !bytes.Equal(p.Bytes(), got) {
			t.Fatal("PNG")
		}
	}
	doReq(t, bs, "", "GET", "/download/"+id, nil, map[string]string{"Sec-Fetch-Site": "cross-site"}, 403)
	doReq(t, bs, b.token, "POST", "/api/clear", nil, nil, 200)
	doReq(t, bs, b.token, "GET", "/api/data/"+id, nil, nil, 404)
}

func TestPartial(t *testing.T) {
	a, b := fixture(t, false)
	l := connected(t, a)
	connected(t, b)
	if l.send("partial.bin", "file", 123456, bytes.NewReader(rnd(80000))) == nil {
		t.Fatal("short read accepted")
	}
	for i := 0; i < 100; i++ {
		b.mu.Lock()
		ok := len(b.items) == 1 && b.items[0].Status == "failed" && b.used == 0
		b.mu.Unlock()
		if ok {
			entries, _ := os.ReadDir(b.dir)
			if len(entries) > 0 {
				t.Fatal("partial retained")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("cleanup")
}

func TestPairLocal(t *testing.T) {
	a := newApp(t.TempDir(), t.TempDir())
	a.addr = "127.0.0.1:0"
	s := web(t, a)
	doReq(t, s, a.token, "POST", "/api/pair", []byte("invalid"), nil, 400)
	key := doReq(t, s, a.token, "POST", "/api/pair", nil, nil, 200)
	if len(key) != 26 {
		t.Fatal("length")
	}
	if !bytes.Equal(key, doReq(t, s, a.token, "POST", "/api/show", nil, nil, 200)) {
		t.Fatal("saved")
	}
	doReq(t, s, a.token, "POST", "/api/unpair", nil, nil, 200)
	doReq(t, s, a.token, "POST", "/api/pair", key, nil, 200)
	doReq(t, s, a.token, "POST", "/api/unpair", nil, nil, 200)
}

func TestEmbeddedUI(t *testing.T) {
	a := newApp(t.TempDir(), t.TempDir())
	s := web(t, a)
	html := string(doReq(t, s, "", "GET", "/", nil, nil, 200))
	for _, name := range []string{"/app.js", "/app.css"} {
		data := doReq(t, s, "", "GET", name, nil, nil, 200)
		if len(data) == 0 || !strings.Contains(html, name) {
			t.Fatal("missing static asset", name)
		}
	}
	doReq(t, s, "", "GET", "/pair.json", nil, nil, 403)
	doReq(t, s, a.token, "GET", "/pair.json", nil, nil, 404)
	doReq(t, s, a.token, "GET", "/api/status", nil, map[string]string{"Origin": "https://example.org"}, 403)
}

// Only the authenticated launcher is allowed to surface an existing window.
func TestRevealPanel(t *testing.T) {
	a := newApp(t.TempDir(), t.TempDir())
	server := web(t, a)
	doReq(t, server, a.token, "POST", "/api/reveal", nil, nil, 409)
	called := 0
	a.mu.Lock()
	a.reveal = func() { called++ }
	a.mu.Unlock()
	doReq(t, server, "", "POST", "/api/reveal", nil, nil, 403)
	doReq(t, server, a.token, "GET", "/api/reveal", nil, nil, 404)
	doReq(t, server, a.token, "POST", "/api/reveal", nil, map[string]string{"Origin": "http://external.invalid"}, 403)
	doReq(t, server, a.token, "POST", "/api/reveal", nil, nil, 200)
	a.mu.Lock()
	defer a.mu.Unlock()
	if called != 1 {
		t.Fatalf("received %d reveal calls, expected 1", called)
	}
}
