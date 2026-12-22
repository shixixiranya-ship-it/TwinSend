//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wailsapp/go-webview2/webviewloader"
)

// Exercise the actual WebView2 process in a disposable Windows session.
// An authenticated status poll proves the bundled script loaded and got the
// session token, which a check of the top-level HWND alone cannot prove.
func TestPanelOnWindowsRunner(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("TWINSEND_DISPOSABLE_RUNNER") != "1" {
		t.Skip("isolated runner only")
	}
	if ver, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil || ver == "" {
		t.Skip("no WebView2 runtime on this runner")
	}
	base, err := os.MkdirTemp("", "twinsend-panel-")
	if err != nil {
		t.Fatal(err)
	}
	// The WebView2 subprocess can briefly retain profile locks after exit.
	defer os.RemoveAll(base)
	a := newApp(base, filepath.Join(base, "inbox"))
	board := &winBoard{}
	a.board = board
	a.desktop = true
	a.last = time.Time{}
	server := web(t, a)
	go runTray(a, launch{Token: a.token})
	wait := func(what string, check func() bool) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if check() {
				return
			}
			select {
			case <-a.quit:
				t.Fatal("panel quit during " + what)
			default:
			}
		}
		t.Fatal("timed out waiting for " + what)
	}
	wait("local page", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.reveal != nil && !a.last.IsZero()
	})
	h := board.window.Load()
	if h == 0 {
		t.Fatal("no panel")
	}
	visible := func() bool { v, _, _ := user.NewProc("IsWindowVisible").Call(h); return v != 0 }
	wait("visible panel", visible)
	user.NewProc("PostMessageW").Call(h, 0x10, 0, 0)
	wait("hidden panel", func() bool { return !visible() })
	doReq(t, server, a.token, "POST", "/api/reveal", nil, nil, 200)
	wait("reopened panel", visible)
	user.NewProc("PostMessageW").Call(h, 0x12, 0, 0)
	select {
	case <-a.quit:
	case <-time.After(5 * time.Second):
		t.Fatal("panel did not terminate")
	}
}
