//go:build windows

package main

import (
	"bytes"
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
}
