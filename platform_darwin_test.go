//go:build darwin && cgo

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateMacPasteboard(t *testing.T) {
	board := macBoard("io.twinsend.test." + id())
	defer board.release()
	path := filepath.Join(t.TempDir(), "fixture.txt")
	if err := os.WriteFile(path, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, v := range []clip{{kind: "text", data: []byte("中文 ↔ 🧰")}, {kind: "image", data: syntheticPNG()}, {kind: "file", name: path, data: []byte("synthetic")}} {
		n, e := board.write(v, board.sequence())
		if e != nil || n != board.sequence() {
			t.Fatal("private pasteboard write", v.kind, e)
		}
		got, e := board.read(true)
		if e != nil || got.kind != v.kind || !bytes.Equal(got.data, v.data) {
			t.Fatal("private pasteboard read", v.kind, e)
		}
	}

	other := filepath.Join(t.TempDir(), "second.png")
	if err := os.WriteFile(other, syntheticPNG(), 0600); err != nil {
		t.Fatal(err)
	}
	paths := []string{path, other}
	raw, _ := json.Marshal(paths)
	if _, e := board.write(clip{kind: "files", data: raw}, board.sequence()); e != nil {
		t.Fatal("named multi-file pasteboard", e)
	}
}
