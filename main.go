package main

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed web/index.html
var page []byte

//go:embed web/app.css
var stylesheet []byte

//go:embed web/app.js
var script []byte

func (a *app) openIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src blob: data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.Write(page)
}

func safeEqual(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func (a *app) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Host != a.origin || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+a.origin) {
		http.Error(w, "local only", 403)
		return
	}
	path := r.URL.Path
	if r.Method == http.MethodGet {
		switch path {
		case "/":
			a.openIndex(w, r)
			return
		case "/app.css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			w.Write(stylesheet)
			return
		case "/app.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Write(script)
			return
		}
	}
	if strings.HasPrefix(path, "/download/") && r.Method == "GET" {
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
			http.Error(w, "local only", 403)
			return
		}
		a.file(w, r, strings.TrimPrefix(path, "/download/"), true)
		return
	}
	if a.token == "" || !safeEqual(r.Header.Get("X-Session"), a.token) {
		http.Error(w, "请从程序图标重新打开", 403)
		return
	}
	if path == "/api/copy" && r.Method == "POST" {
		a.copyMessages(w, r)
		return
	}
	if path == "/api/agent" && r.Method == "POST" {
		a.agentHTTP(w, r)
		return
	}
	if path == "/api/box" && r.Method == "POST" {
		a.openBoxUI(w)
		return
	}
	if path == "/api/config" && r.Method == "GET" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(agentConfig())
		return
	}
	if path == "/api/options" && r.Method == "POST" {
		a.options(w, r)
		return
	}
	if path == "/api/pause" && r.Method == "POST" {
		if !a.pause() {
			http.Error(w, "未能保存设置", 500)
		}
		return
	}
	if r.Method == "GET" && (path == "/api/status" || path == "/api/menu") {
		a.mu.Lock()
		defer a.mu.Unlock()
		v := a.viewLocked()
		if path == "/api/status" {
			a.last = time.Now()
			v["items"] = a.items
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
		return
	}
	if r.Method == "GET" && strings.HasPrefix(path, "/api/data/") {
		a.file(w, r, strings.TrimPrefix(path, "/api/data/"), false)
		return
	}
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	if path == "/api/send" {
		a.mu.Lock()
		l := a.routeLocked()
		if r.Header.Get("X-Relay-Retry") == "1" {
			l = a.link
		}
		a.last = time.Now()
		a.mu.Unlock()
		if l == nil {
			http.Error(w, "对方未连接，内容仍在本机", 409)
			return
		}
		name, e := url.PathUnescape(r.Header.Get("X-Name"))
		kind := r.Header.Get("X-Kind")
		if e != nil || r.ContentLength > maxSize || r.ContentLength < 0 {
			http.Error(w, "文件应小于等于 1 GiB", 400)
			return
		}
		if e = l.send(name, kind, r.ContentLength, r.Body); e != nil {
			if l.parent != nil && !errors.Is(e, errUnconfirmed) {
				http.Error(w, "直连中断，正在切换中继", 502)
			} else {
				http.Error(w, "对端未确认收齐，请检查连接和可用空间后重试", 409)
			}
			return
		}
		w.WriteHeader(200)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last = time.Now()
	switch path {
	case "/api/pair":
		if a.pair.Code != "" {
			http.Error(w, "已有配对，请先解除", 409)
			return
		}
		data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 150))
		if e != nil {
			http.Error(w, "配对码过长", 400)
			return
		}
		p := pairInfo{Creator: len(data) == 0}
		if p.Creator {
			p.Code = b32.EncodeToString(rnd(16))
		} else {
			p.Code, e = parseCode(string(data))
			if e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
		}
		buf, _ := json.Marshal(p)
		dest := filepath.Join(a.base, "pair.json")
		if os.WriteFile(dest+".next", buf, 0600) != nil || os.Rename(dest+".next", dest) != nil {
			os.Remove(dest + ".next")
			http.Error(w, "无法保存配对", 500)
			return
		}
		a.runPair(p)
		if p.Creator {
			io.WriteString(w, p.Code)
		}
	case "/api/show":
		if a.pair.Creator && a.status != "online" {
			io.WriteString(w, a.pair.Code)
		}
	case "/api/unpair":
		if err := os.Remove(filepath.Join(a.base, "pair.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			http.Error(w, "未能移除配对", 500)
			return
		}
		a.reset()
	case "/api/clear":
		if a.manualDir != "" {
			os.RemoveAll(a.manualDir)
			a.manualDir = ""
		}
		var rest []*item
		for _, it := range a.items {
			if it.Status == "moving" {
				rest = append(rest, it)
				continue
			}
			if it.path != "" {
				if err := os.Remove(it.path); err != nil && !errors.Is(err, os.ErrNotExist) {
					rest = append(rest, it)
					continue
				}
				a.used -= it.Size
			}
		}
		a.items = rest
	case "/api/quit":
		w.WriteHeader(200)
		select {
		case <-a.quit:
		default:
			close(a.quit)
		}
	default:
		http.NotFound(w, r)
	}
}

func (a *app) file(w http.ResponseWriter, r *http.Request, key string, download bool) {
	a.mu.Lock()
	var v item
	for _, x := range a.items {
		if (!x.Sent || !download && x.Preview) && x.Status == "ready" && x.ID == key {
			v = *x
			break
		}
	}
	a.mu.Unlock()
	if v.Sent && len(v.preview) > 0 {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(v.preview)
		return
	}
	if v.path == "" {
		http.NotFound(w, r)
		return
	}
	f, e := os.Open(v.path)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	if download {
		name := v.Name
		if v.Kind == "text" && !strings.HasSuffix(strings.ToLower(name), ".txt") {
			name += ".txt"
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	w.Header().Set("Content-Length", strconv.FormatInt(v.Size, 10))
	io.Copy(w, f)
}

type launch struct {
	Port  int
	Token string
}

func spawn(command *exec.Cmd) error {
	if e := command.Start(); e != nil {
		return e
	}
	go command.Wait()
	return nil
}

func (s launch) open() {
	u := "http://127.0.0.1:" + strconv.Itoa(s.Port) + "/#" + s.Token
	if runtime.GOOS == "windows" {
		for _, home := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
			if !filepath.IsAbs(home) {
				continue
			}
			file := filepath.Join(home, "Microsoft", "Edge", "Application", "msedge.exe")
			if _, e := os.Stat(file); e == nil && spawn(exec.Command(file, "--app="+u)) == nil {
				return
			}
		}
		if root := os.Getenv("SystemRoot"); filepath.IsAbs(root) {
			spawn(exec.Command(filepath.Join(root, "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", u))
		}
	} else {
		if _, e := os.Stat("/Applications/Google Chrome.app"); e == nil && spawn(exec.Command("/usr/bin/open", "-na", "Google Chrome", "--args", "--app="+u)) == nil {
			return
		}
		spawn(exec.Command("/usr/bin/open", u))
	}
}

func (s launch) alive() bool {
	if s.Port < 1024 || s.Port > 65535 || len(s.Token) != 64 || strings.Trim(s.Token, "0123456789abcdef") != "" {
		return false
	}
	req, _ := http.NewRequest("GET", "http://127.0.0.1:"+strconv.Itoa(s.Port)+"/api/status", nil)
	req.Header.Set("X-Session", s.Token)
	c := http.Client{Timeout: time.Second * 2, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := c.Do(req)
	if e != nil {
		return false
	}
	defer r.Body.Close()
	return r.StatusCode == 200 && r.Header.Get("Content-Type") == "application/json"
}

func main() {
	home, e := os.UserConfigDir()
	if e != nil {
		return
	}
	if runtime.GOOS == "windows" && filepath.IsAbs(os.Getenv("LOCALAPPDATA")) {
		home = os.Getenv("LOCALAPPDATA")
	}
	dir := filepath.Join(home, "TwinSend")
	if len(os.Args) > 1 && (os.Args[1] == "--mcp" || os.Args[1] == "--agent") {
		os.Exit(runAgent(dir, os.Args[1:]))
	}
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	state := filepath.Join(dir, "local.json")
	var s launch
	if b, e := os.ReadFile(state); e == nil && json.Unmarshal(b, &s) == nil && s.alive() {
		s.open()
		return
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return
	}
	defer ln.Close()
	tmp, e := os.MkdirTemp(dir, "inbox-")
	if e != nil {
		return
	}
	defer os.RemoveAll(tmp)
	a := newApp(dir, tmp)
	// Both peers must use the same relay. Never fall back to the public one
	// when an explicit self-hosted address is unreachable.
	if relay := strings.TrimSpace(os.Getenv("TWINSEND_RELAY")); relay != "" {
		a.addr = relay
	}
	a.board = systemBoard()
	a.desktop = hasTray()
	a.p2p = true
	a.stun = "stun:stun.cloudflare.com:3478"
	if v, ok := os.LookupEnv("TWINSEND_STUN"); ok {
		a.stun = strings.TrimSpace(v)
	}
	a.origin = ln.Addr().String()
	s = launch{ln.Addr().(*net.TCPAddr).Port, a.token}
	b, _ := json.Marshal(s)
	if os.WriteFile(state, b, 0600) != nil {
		return
	}
	defer func() {
		if c, _ := os.ReadFile(state); string(c) == string(b) {
			os.Remove(state)
		}
	}()
	srv := http.Server{Handler: http.HandlerFunc(a.serve), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 180 * time.Second, MaxHeaderBytes: 16384}
	go srv.Serve(ln)
	a.mu.Lock()
	var p pairInfo
	if b, e := os.ReadFile(filepath.Join(dir, "pair.json")); e == nil && json.Unmarshal(b, &p) == nil {
		if c, e := parseCode(p.Code); e == nil && c == p.Code {
			a.runPair(p)
		}
	}
	a.mu.Unlock()
	if a.desktop {
		go runTray(a, s)
	}
	s.open()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
loop:
	for {
		select {
		case <-sig:
			break loop
		case <-a.quit:
			break loop
		case <-tick.C:
			a.mu.Lock()
			expired := !a.pair.Settings.Share && !a.pair.Settings.Agent && time.Since(a.last) > 6*time.Minute
			for _, it := range a.items {
				if it.Status == "moving" {
					expired = false
				}
			}
			a.mu.Unlock()
			if expired && !a.desktop {
				break loop
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	a.mu.Lock()
	a.reset()
	a.mu.Unlock()
	srv.Shutdown(ctx)
}
