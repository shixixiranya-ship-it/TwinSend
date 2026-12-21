//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

// Only the dedicated disposable Windows CI runner may touch its real clipboard.
// Local tests use the in-memory fake exclusively.
func TestWindowsClipboardOnRunner(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("TWINSEND_DISPOSABLE_RUNNER") != "1" {
		t.Skip("isolated runner only")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	b := &winBoard{}
	h, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal("clipboard owner")
	}
	defer user.NewProc("DestroyWindow").Call(h)
	b.window.Store(h)
	path := filepath.Join(t.TempDir(), "clipboard-sample.txt")
	if e := os.WriteFile(path, []byte("synthetic"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, v := range []clip{{kind: "text", data: []byte("示例 ↔ 📎")}, {kind: "image", data: syntheticPNG()}, {kind: "file", name: path, data: []byte("synthetic")}} {
		var err error
		for attempt := 0; attempt < 5; attempt++ {
			_, err = b.write(v, b.sequence())
			if err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(v.kind, "write", err)
		}
		if read, e := b.read(true); e != nil || read.kind != "" {
			t.Fatal("remote marker")
		}
		got, e := b.get(true, true)
		if e != nil || got.kind != v.kind || !bytes.HasPrefix(got.data, v.data) {
			t.Fatal(v.kind, "read", e)
		}
	}

	other := filepath.Join(t.TempDir(), "second.png")
	if err := os.WriteFile(other, syntheticPNG(), 0600); err != nil {
		t.Fatal(err)
	}
	paths := []string{path, other}
	raw, _ := json.Marshal(paths)
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		_, err = b.write(clip{kind: "files", data: raw}, b.sequence())
		if err == nil {
			break
		}
		time.Sleep(time.Millisecond * 50)
	}
	if err != nil || !b.open() {
		t.Fatal("multiple files", err)
	}
	defer closeClip.Call()
	hdrop, _, _ := getData.Call(cfDrop)
	count, _, _ := dragQuery.Call(hdrop, 0xffffffff, 0, 0)
	if count != 2 {
		t.Fatal("file drop count", count)
	}
	for i, p := range paths {
		var buf [1024]uint16
		size, _, _ := dragQuery.Call(hdrop, uintptr(i), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if size == 0 || windows.UTF16ToString(buf[:]) != p {
			t.Fatal("file drop order", i)
		}
	}
}
