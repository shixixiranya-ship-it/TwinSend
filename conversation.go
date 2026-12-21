package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Keep bounded previews of outgoing messages only in memory for this session.
// The authenticated UI may read them. A download URL cannot access sent data.
func (a *app) remember(it *item, b []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	it.preview = b
	left := 48 << 20
	for _, v := range a.items {
		if len(v.preview) > left {
			v.preview = nil
		}
		left -= len(v.preview)
		v.Preview = len(v.preview) > 0
	}
}

func (a *app) copyMessages(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs  []string `json:"ids"`
		Mode string   `json:"mode"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req) != nil || len(req.IDs) < 1 || len(req.IDs) > 250 || (req.Mode != "files" && req.Mode != "text") {
		http.Error(w, "请选择要复制的消息", 400)
		return
	}
	if a.board == nil {
		http.Error(w, "当前平台不支持文件复制，请点保存", 409)
		return
	}
	a.clipMu.Lock()
	defer a.clipMu.Unlock()
	seq := a.board.sequence()
	a.mu.Lock()
	gen := a.generation
	lookup := make(map[string]*item)
	for _, v := range a.items {
		if v.Status == "ready" && !v.Sent && v.path != "" {
			lookup[v.ID] = v
		}
	}
	var batch []*item
	var total int64
	for _, key := range req.IDs {
		v := lookup[key]
		if v == nil || req.Mode == "text" && v.Kind != "text" {
			a.mu.Unlock()
			http.Error(w, "请重新选择已收到的内容", 409)
			return
		}
		total += v.Size
		batch = append(batch, v)
		delete(lookup, key)
	}
	a.mu.Unlock()
	if total > 512<<20 || req.Mode == "text" && total+int64(len(batch)-1) > 4<<20 {
		http.Error(w, "请分批复制。文字最多 4 MiB，文件最多 512 MiB", 413)
		return
	}
	dir := ""
	c := clip{kind: req.Mode}
	if req.Mode == "text" {
		var b bytes.Buffer
		for i, v := range batch {
			data, e := os.ReadFile(v.path)
			if e != nil || int64(len(data)) != v.Size || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
				http.Error(w, "文字不可用，请重新选择", 409)
				return
			}
			if i > 0 {
				b.WriteByte('\n')
			}
			b.Write(data)
		}
		c.data = b.Bytes()
		if len(c.data) == 0 {
			http.Error(w, "没有可复制的文字", 409)
			return
		}
	} else {
		var e error
		dir, e = os.MkdirTemp(a.dir, "selection-")
		if e != nil {
			http.Error(w, "无法创建临时目录，请检查磁盘空间", 409)
			return
		}
		defer func() {
			if dir != "" {
				os.RemoveAll(dir)
			}
		}()
		var names []string
		for _, v := range batch {
			if r.Context().Err() != nil {
				return
			}
			name, e := stageFile(dir, v)
			if e != nil {
				http.Error(w, e.Error(), 409)
				return
			}
			names = append(names, name)
		}
		c.data, _ = json.Marshal(names)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	current := make(map[*item]bool)
	for _, v := range a.items {
		current[v] = true
	}
	for _, v := range batch {
		if gen != a.generation || !current[v] {
			http.Error(w, "消息已清除", 409)
			return
		}
	}
	if r.Context().Err() != nil {
		return
	}
	n, e := a.board.write(c, seq)
	if e != nil {
		http.Error(w, "剪贴板已变更或正忙，请重新复制", 409)
		return
	}
	a.skipSeq = n
	a.skipValid = true
	if dir != "" {
		if a.manualDir != "" {
			os.RemoveAll(a.manualDir)
		}
		a.manualDir = dir
		dir = ""
	}
	w.WriteHeader(200)
}

// Accept IDs, never paths from the client. Preserve originals when a user
// edits or moves a clipboard file. Duplicate names are numbered, not replaced.
func stageFile(dir string, v *item) (string, error) {
	name := v.Name
	if v.Kind == "text" && !strings.HasSuffix(strings.ToLower(name), ".txt") {
		name += ".txt"
	}
	if !allowedFile(name) || !filepath.IsLocal(name) {
		return "", errors.New("此文件类型请单独保存，确认来源后再使用")
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	errStage := errors.New("无法准备文件，请检查磁盘空间或点保存")
	f, e := os.Open(v.path)
	if e != nil {
		return "", errStage
	}
	defer f.Close()
	for i := 1; i <= 250; i++ {
		if i > 1 {
			name = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		path := filepath.Join(dir, name)
		out, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(e, os.ErrExist) {
			continue
		}
		if e != nil {
			return "", errStage
		}
		n, e := io.Copy(out, io.LimitReader(f, v.Size+1))
		if out.Close() != nil || e != nil || n != v.Size {
			return "", errStage
		}
		return path, nil
	}
	return "", errStage
}
