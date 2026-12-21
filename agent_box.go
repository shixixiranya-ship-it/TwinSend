package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	errBox      = errors.New("无法打开本次配对的 AI 收发箱。请检查本机用户目录权限")
	errEntry    = errors.New("仅支持收发箱顶层的普通文档、图片和媒体文件，单个最多 32 MiB。请先列出目录核对文件名")
	errDisabled = errors.New("未授权或连接已更改。请检查本机助手开关、配对连接与对方共享开关")
	errBusy     = errors.New("另一个 AI 请求正在处理，请稍后再试")
)

const pageSize = 40

type boxEntry struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified string `json:"modified_utc"`
}

func boxType(s string) string {
	if !utf8.ValidString(s) || len(s) > 210 || !allowedFile(s) || !filepath.IsLocal(s) || strings.HasPrefix(s, "~") {
		return ""
	}
	switch strings.ToLower(filepath.Ext(s)) {
	case ".txt", ".md", ".csv", ".tsv", ".srt", ".json":
		return "text"
	case ".png", ".jpg", ".jpeg":
		return "image"
	case ".docx", ".xlsx":
		return "office"
	case ".pdf", ".pptx", ".rtf", ".odt", ".ods", ".odp", ".zip", ".webp", ".gif", ".heic", ".mp4", ".mov", ".m4a", ".mp3", ".wav", ".flac":
		return "file"
	}
	return ""
}

// Keep separate boxes for separate pairings. Do not reuse a previous peer's files.
// Caller holds a.mu. The returned root pins the directory across renames.
func (a *app) openBoxLocked() (*os.Root, error) {
	if a.pair.Code == "" {
		return nil, errDisabled
	}
	name := "Exchange-" + hex.EncodeToString(a.pair.derive("exchange-folder")[:12])
	base, e := os.OpenRoot(a.base)
	if e != nil {
		return nil, errBox
	}
	defer base.Close()
	if e = base.Mkdir(name, 0700); e != nil && !errors.Is(e, os.ErrExist) {
		return nil, errBox
	}
	st, e := base.Lstat(name)
	if e != nil || !st.IsDir() {
		return nil, errBox
	}
	r, e := base.OpenRoot(name)
	if e != nil {
		return nil, errBox
	}
	chk, e := r.Stat(".")
	if e != nil || !os.SameFile(st, chk) {
		r.Close()
		return nil, errBox
	}
	return r, nil
}
func (a *app) openBoxUI(w http.ResponseWriter) {
	a.mu.Lock()
	r, e := a.openBoxLocked()
	a.mu.Unlock()
	if e != nil {
		http.Error(w, e.Error(), 409)
		return
	}
	path := r.Name()
	r.Close()
	e = errBox
	if runtime.GOOS == "darwin" {
		e = spawn(exec.Command("/usr/bin/open", path))
	}
	if home := os.Getenv("SystemRoot"); runtime.GOOS == "windows" && filepath.IsAbs(home) {
		e = spawn(exec.Command(filepath.Join(home, "explorer.exe"), path))
	}
	if e != nil {
		http.Error(w, errBox.Error(), 409)
	}
}

func entries(r *os.Root) ([]os.DirEntry, error) {
	f, e := r.Open(".")
	if e != nil {
		return nil, errBox
	}
	defer f.Close()
	names, e := f.ReadDir(2049)
	if e != nil && e != io.EOF || len(names) > 2048 {
		return nil, errors.New("请先整理 AI 收发箱，保留不超过 2048 项")
	}
	return names, nil
}

func listBox(r *os.Root, offset, limit int) ([]boxEntry, int, error) {
	if offset < 0 || offset > 2048 || limit < 0 || limit > pageSize {
		return nil, 0, errors.New("offset 范围 0–2048，limit 范围 1–40")
	}
	if limit == 0 {
		limit = 20
	}
	names, e := entries(r)
	if e != nil {
		return nil, 0, e
	}
	files := []boxEntry{}
	for _, d := range names {
		if boxType(d.Name()) == "" {
			continue
		}
		if info, e := r.Lstat(d.Name()); e == nil && info.Mode().IsRegular() && info.Size() <= fileLimit {
			files = append(files, boxEntry{d.Name(), info.Size(), info.ModTime().UTC().Format(time.RFC3339Nano)})
		}
	}
	slices.SortFunc(files, func(a, b boxEntry) int { return strings.Compare(a.Name, b.Name) })
	return files[min(offset, len(files)):min(offset+limit, len(files))], len(files), nil
}
func readBox(r *os.Root, name string) ([]byte, error) {
	if boxType(name) == "" {
		return nil, errEntry
	}
	st, e := r.Lstat(name)
	if e != nil || !st.Mode().IsRegular() || st.Size() > fileLimit {
		return nil, errEntry
	}
	f, e := r.Open(name)
	if e != nil {
		return nil, errEntry
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(st, opened) || !singleLink(f, opened) {
		return nil, errEntry
	}
	data, e := io.ReadAll(io.LimitReader(f, fileLimit+1))
	if e != nil || int64(len(data)) != st.Size() {
		return nil, errEntry
	}
	return data, nil
}

// Stage under a hidden random name. Link commits atomically without replacing an
// existing entry. Serialize quota/commit against simultaneous local and peer writes.
func (a *app) saveBox(r *os.Root, name string, data []byte, validLocked func() bool) error {
	if boxType(name) == "" || len(data) > fileLimit {
		return errEntry
	}
	a.boxMu.Lock()
	defer a.boxMu.Unlock()
	names, e := entries(r)
	if e != nil {
		return e
	}
	n := int64(len(data))
	for _, entry := range names {
		if st, err := r.Lstat(entry.Name()); err == nil && st.Mode().IsRegular() {
			n += st.Size()
		}
	}
	if len(names) >= 2048 || n > maxSession {
		return errors.New("AI 收发箱已满，请整理至 3 GiB、2048 项以内")
	}
	tmp := ".part-" + id()
	f, e := r.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return errBox
	}
	defer r.Remove(tmp)
	_, e = f.Write(data)
	if f.Close() != nil || e != nil {
		return errBox
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !validLocked() {
		return errDisabled
	}
	if e = r.Link(tmp, name); errors.Is(e, os.ErrExist) {
		return errors.New("目标已存在。请指定新的文件名，原文件不会被覆盖")
	} else if e != nil {
		return errBox
	}
	return nil
}
func digest(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }

func preview(name string, data []byte, offset int) (agentResult, error) {
	out := agentResult{Name: name, Size: len(data), SHA256: digest(data)}
	switch boxType(name) {
	case "office":
		var e error
		data, out.Preview, e = officeText(name, data)
		if e != nil {
			return agentResult{}, e
		}
		fallthrough
	case "text":
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return agentResult{}, errors.New("文字须为 UTF-8。可改用文件传输")
		}
		if offset < 0 || offset > len(data) || offset < len(data) && !utf8.RuneStart(data[offset]) {
			return agentResult{}, errors.New("请按上次返回的 next_offset 读取")
		}
		end := min(len(data), offset+32768)
		for end < len(data) && !utf8.RuneStart(data[end]) {
			end--
		}
		out.Text = string(data[offset:end])
		if end < len(data) {
			out.Next = end
		}
	case "image":
		if len(data) > 4<<20 || offset != 0 {
			return agentResult{}, errors.New("图片预览最多 4 MiB，请用文件传输")
		}
		cfg, kind, e := image.DecodeConfig(bytes.NewReader(data))
		if e != nil || (kind != "png" && kind != "jpeg") || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 24000000 {
			return agentResult{}, errors.New("仅预览有效的 PNG/JPEG，最多 2400 万像素")
		}
		out.MIME = "image/" + kind
		out.Image = data
	default:
		return agentResult{}, errors.New("可读取 UTF-8 文本或 PNG/JPEG。其他格式请用 transfer 取回")
	}
	return out, nil
}
