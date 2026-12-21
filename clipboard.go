package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	textLimit  = 1 << 20
	imageLimit = 16 << 20
	fileLimit  = 32 << 20
	maxPixels  = 24_000_000
)

type clip struct {
	kind, name string
	data       []byte
}

// A native file is represented by a local path only at the OS boundary.
// Only its basename and content go on the wire.
type clipboard interface {
	sequence() uint64
	read(files bool) (clip, error)
	write(clip, uint64) (uint64, error)
}

type clipMeta struct {
	ID, Kind, Name   string
	Size             int
	From, To, Serial uint64
}

type pendingClip struct {
	meta               clipMeta
	revision, sequence uint64
	data               []byte
	keep               bool
}

var errClip = errors.New("clipboard unavailable")

func allowedFile(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || name != saneName(name) || filepath.Base(name) != name {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pem", ".key", ".p12", ".pfx", ".kdbx", ".ovpn", ".lnk", ".url", ".desktop", ".webloc", ".command", ".exe", ".bat", ".cmd", ".ps1", ".msi", ".scr", ".vbs", ".reg", ".app", ".sh", ".js", ".scf", ".hta", ".dll", ".dylib":
		return false
	}
	switch strings.ToLower(name) {
	case "pair.json", "local.json", "id_rsa", "id_ed25519", "id_ecdsa", "credentials", "credentials.json":
		return false
	}
	return true
}

func localFile(path string) (clip, error) {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") || !allowedFile(filepath.Base(path)) {
		return clip{}, errClip
	}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() > fileLimit {
		return clip{}, errClip
	}
	f, e := os.Open(path)
	if e != nil {
		return clip{}, errClip
	}
	defer f.Close()
	stat, e := f.Stat()
	if e != nil || !os.SameFile(info, stat) {
		return clip{}, errClip
	}
	data, e := io.ReadAll(io.LimitReader(f, fileLimit+1))
	if e != nil || int64(len(data)) != info.Size() {
		return clip{}, errClip
	}
	return clip{"file", filepath.Base(path), data}, nil
}

func allowedSize(kind, name string, n int) bool {
	if n < 0 {
		return false
	}
	switch kind {
	case "text":
		return n > 0 && n <= textLimit && name == ""
	case "image":
		return n > 0 && n <= imageLimit && name == ""
	case "file":
		return n <= fileLimit && allowedFile(name)
	}
	return false
}

func validClip(v clip) bool {
	if !allowedSize(v.kind, v.name, len(v.data)) {
		return false
	}
	switch v.kind {
	case "text":
		if !utf8.Valid(v.data) || bytes.IndexByte(v.data, 0) >= 0 {
			return false
		}
		t := strings.TrimSpace(string(v.data))
		if t == "" {
			return false
		}
		if len(t) >= 26 && len(t) < 48 {
			if _, err := parseCode(t); err == nil {
				return false
			}
		}
		if strings.Contains(t, "-----BEGIN ") && strings.Contains(t, "PRIVATE KEY-----") {
			return false
		}
		for _, prefix := range []string{"otpauth://", "ghp_", "github_pat_", "sk-proj-", "xoxb-", "http://127.0.0.1:"} {
			if strings.HasPrefix(t, prefix) {
				return false
			}
		}
	case "image":
		conf, e := png.DecodeConfig(bytes.NewReader(v.data))
		if e != nil || conf.Width <= 0 || conf.Height <= 0 || conf.Width > maxPixels/conf.Height {
			return false
		}
	}
	return true
}

func (l *link) root() *link {
	if l.parent != nil {
		return l.parent
	}
	return l
}
func (l *link) enabledLocked() bool {
	a := l.a
	return a.link == l && l.modern && a.board != nil && a.pair.Settings.Sync && l.remote.Sync
}

// Skip all pre-existing copies on launch, reconnect and any permission change.
func (l *link) watchClipboard() {
	a := l.a
	ticks := time.NewTicker(160 * time.Millisecond)
	defer ticks.Stop()
	var rev, last, serial uint64
	var attempts int
	for {
		select {
		case <-l.dead:
			return
		case <-ticks.C:
		}
		a.mu.Lock()
		enabled := l.enabledLocked()
		revision := a.syncRev
		if rev != revision {
			last = l.baseline
			rev = revision
			attempts = 0
		}
		files := a.pair.Settings.Files && l.remote.Files
		a.mu.Unlock()
		if !enabled {
			continue
		}
		a.clipMu.Lock()
		n := a.board.sequence()
		if n == last || a.skipValid && n == a.skipSeq {
			last = n
			attempts = 0
			a.clipMu.Unlock()
			continue
		}
		a.skipValid = false
		v, err := a.board.read(files)
		unchanged := a.board.sequence() == n
		a.clipMu.Unlock()
		if !unchanged {
			continue
		}
		if err != nil && attempts < 2 {
			attempts++
			continue
		}
		attempts = 0
		last = n
		if err != nil || v.kind == "" || !validClip(v) || v.kind == "file" && !files {
			continue
		}
		serial++
		a.mu.Lock()
		if !l.enabledLocked() || a.syncRev != revision {
			a.mu.Unlock()
			continue
		}
		route := a.routeLocked()
		m := clipMeta{id(), v.kind, v.name, len(v.data), l.seq, l.remote.Epoch, serial}
		a.sendID = m.ID
		a.notice = "正在同步"
		a.mu.Unlock()
		route.sendClip(m, v.data, revision, n)
	}
}

// Clipboard traffic has its own interleavable frames and never enters history.
func (l *link) sendClip(m clipMeta, data []byte, rev, n uint64) {
	a := l.a
	raw, _ := json.Marshal(m)
	if l.packet('C', raw) != nil {
		l.Close()
		return
	}
	hash := sha256.Sum256(data)
	for {
		a.mu.Lock()
		active := a.syncRev == rev && l.root().enabledLocked()
		a.mu.Unlock()
		if !active || a.board.sequence() != n {
			l.packet('Z', nil)
			return
		}
		if len(data) == 0 {
			break
		}
		chunk := min(len(data), 32<<10)
		if l.packet('B', data[:chunk]) != nil {
			l.Close()
			return
		}
		data = data[chunk:]
	}
	if l.packet('Z', hash[:]) != nil {
		l.Close()
	}
}

func (l *link) allowedLocked(m clipMeta) bool {
	root, a := l.root(), l.a
	return root.enabledLocked() && (l == a.link || l == a.direct) &&
		m.To == root.seq && m.From == root.remote.Epoch && m.Serial > root.latest &&
		(m.Kind != "file" || a.pair.Settings.Files && root.remote.Files)
}

func (l *link) clipFrame(kind byte, data []byte) bool {
	a := l.a
	switch kind {
	case 'K':
		if len(data) != 33 {
			return false
		}
		a.mu.Lock()
		if string(data[1:]) == a.sendID && l.root().enabledLocked() {
			a.notice = "对方未写入，请重新复制"
			if data[0] == 1 {
				a.notice = "已同步到对方"
			}
		}
		a.mu.Unlock()
	case 'C':
		if l.incoming != nil || len(data) > 2048 {
			return false
		}
		var m clipMeta
		if json.Unmarshal(data, &m) != nil || len(m.ID) != 32 || !allowedSize(m.Kind, m.Name, m.Size) {
			return false
		}
		a.mu.Lock()
		t := &pendingClip{meta: m, revision: a.syncRev, keep: l.allowedLocked(m)}
		a.mu.Unlock()
		if t.keep {
			t.sequence = a.board.sequence()
			t.data = make([]byte, 0, m.Size)
		}
		l.incoming = t
	case 'B':
		t := l.incoming
		if t == nil || len(data) == 0 {
			return false
		}
		if t.keep {
			if len(t.data)+len(data) > t.meta.Size {
				return false
			}
			t.data = append(t.data, data...)
		}
	case 'Z':
		t := l.incoming
		l.incoming = nil
		if t == nil {
			return false
		}
		if len(data) == 0 {
			return true
		}
		ok := false
		if t.keep && len(t.data) == t.meta.Size {
			sum := sha256.Sum256(t.data)
			if bytes.Equal(sum[:], data) {
				ok = l.applyClip(t)
			}
		}
		ack := append([]byte{0}, t.meta.ID...)
		if ok {
			ack[0] = 1
		}
		if l.packet('K', ack) != nil {
			return false
		}
	}
	return true
}

func (l *link) applyClip(t *pendingClip) bool {
	a := l.a
	v := clip{t.meta.Kind, t.meta.Name, t.data}
	if !validClip(v) {
		return false
	}
	a.clipMu.Lock()
	defer a.clipMu.Unlock()
	a.mu.Lock()
	if a.syncRev != t.revision || !l.allowedLocked(t.meta) {
		a.mu.Unlock()
		return false
	}
	a.mu.Unlock()
	dir := ""
	if v.kind == "file" {
		var err error
		dir, err = os.MkdirTemp(a.dir, "paste-")
		if err != nil {
			return false
		}
		v.name = filepath.Join(dir, v.name)
		if os.WriteFile(v.name, v.data, 0600) != nil {
			os.RemoveAll(dir)
			return false
		}
		v.data = nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.syncRev != t.revision || !l.allowedLocked(t.meta) || a.board.sequence() != t.sequence {
		if dir != "" {
			os.RemoveAll(dir)
		}
		return false
	}
	seq, e := a.board.write(v, t.sequence)
	if e != nil {
		if dir != "" {
			os.RemoveAll(dir)
		}
		a.notice = "剪贴板忙或权限不足"
		return false
	}
	if dir != "" {
		if a.clipDir != "" {
			os.RemoveAll(a.clipDir)
		}
		a.clipDir = dir
	}
	a.skipSeq = seq
	a.skipValid = true
	l.root().latest = t.meta.Serial
	a.notice = "已写入本机剪贴板"
	return true
}
