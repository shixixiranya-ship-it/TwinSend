package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestConversation(t *testing.T) {
	board := &fakeClipboard{}
	a, b := paired(t, false, func(a, b *app) { b.board = board })
	l := connected(t, a)
	connected(t, b)
	as, bs := web(t, a), web(t, b)
	send := func(name, kind string, data []byte) string {
		t.Helper()
		if e := l.send(name, kind, int64(len(data)), bytes.NewReader(data)); e != nil {
			t.Fatal(e)
		}
		b.mu.Lock()
		k := b.items[0].ID
		b.mu.Unlock()
		if kind == "text" || kind == "image" {
			got := doReq(t, as, a.token, "GET", "/api/data/"+k, nil, nil, 200)
			if !bytes.Equal(got, data) {
				t.Fatal("in-memory preview")
			}
		}
		doReq(t, as, a.token, "GET", "/download/"+k, nil, nil, 404)
		return k
	}
	x := send("one.txt", "text", []byte("第一行"))
	y := send("two.txt", "text", []byte("第二行"))
	img := syntheticPNG()
	m := send("截图.png", "image", img)
	n := send("截图.png", "image", img)
	z := send("blocked.exe", "file", []byte("test"))
	req := func(mode string, code int, ids ...string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"ids": ids, "mode": mode})
		doReq(t, bs, b.token, "POST", "/api/copy", raw, nil, code)
	}
	doReq(t, bs, "", "POST", "/api/copy", nil, nil, 403)
	req("text", 200, x, y)
	if board.current.kind != "text" || string(board.current.data) != "第一行\n第二行" {
		t.Fatal("combined text")
	}
	req("files", 200, m, n)
	var paths []string
	if board.current.kind != "files" || json.Unmarshal(board.current.data, &paths) != nil || len(paths) != 2 || filepath.Base(paths[1]) != "截图 (2).png" {
		t.Fatal("duplicate names")
	}
	for _, path := range paths {
		if data, e := os.ReadFile(path); e != nil || !bytes.Equal(data, img) {
			t.Fatal("original bytes")
		}
	}
	if e := os.WriteFile(paths[0], []byte("edited"), 0600); e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(doReq(t, bs, b.token, "GET", "/api/data/"+m, nil, nil, 200), img) {
		t.Fatal("changed source")
	}
	req("text", 409, m)
	req("files", 409, z)
	req("files", 409, x, x)
	req("files", 409, "../outside")
	req("files", 409, id())
	if board.reads != 0 || board.writes != 2 {
		t.Fatal("clipboard must only be written for explicit valid requests")
	}
	req("files", 200, x, n)
	if _, e := os.Stat(paths[0]); !os.IsNotExist(e) {
		t.Fatal("previous staging directory not removed")
	}
	doReq(t, as, a.token, "POST", "/api/clear", nil, nil, 200)
	doReq(t, as, a.token, "GET", "/api/data/"+x, nil, nil, 404)
	doReq(t, bs, b.token, "POST", "/api/clear", nil, nil, 200)
	req("files", 409, n)
}
