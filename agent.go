package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type agentInput struct {
	Op     string `json:"op"`
	Side   string `json:"side"`
	Name   string `json:"name"`
	As     string `json:"as"`
	Text   string `json:"text"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}
type agentResult struct {
	Preview      string     `json:"preview,omitempty"`
	State        string     `json:"state,omitempty"`
	LocalEnabled *bool      `json:"local_enabled,omitempty"`
	PeerSharing  *bool      `json:"peer_sharing,omitempty"`
	Route        string     `json:"route,omitempty"`
	Side         string     `json:"side,omitempty"`
	Name         string     `json:"name,omitempty"`
	Files        []boxEntry `json:"files,omitempty"`
	Count        *int       `json:"total,omitempty"`
	Next         int        `json:"next_offset,omitempty"`
	Size         int        `json:"bytes"`
	SHA256       string     `json:"sha256,omitempty"`
	Text         string     `json:"text,omitempty"`
	MIME         string     `json:"mime,omitempty"`
	Image        []byte     `json:"image,omitempty"`
}

func (a *app) agentHTTP(w http.ResponseWriter, r *http.Request) {
	var req agentInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil {
		http.Error(w, "请求格式错误或过长", 400)
		return
	}
	v, e := a.doAgent(r.Context(), req)
	if e != nil {
		http.Error(w, e.Error(), 409)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (a *app) doAgent(ctx context.Context, in agentInput) (agentResult, error) {
	var out agentResult
	if in.Op != "status" {
		if !a.agentMu.TryLock() {
			return out, errBusy
		}
		defer a.agentMu.Unlock()
	}
	a.mu.Lock()
	l := a.routeLocked()
	box := ""
	if l != nil {
		box = l.root().remote.Box
	}
	local, remote := a.pair.Settings.Agent, len(box) == 32
	if in.Op == "status" {
		out.State = a.status
		out.LocalEnabled = &local
		out.PeerSharing = &remote
		if l != nil {
			out.Route = "relay"
			if l.parent != nil {
				out.Route = "direct"
			}
		}
		a.mu.Unlock()
		return out, nil
	}
	rev := a.agentRev
	usePeer := in.Side == "peer" || in.Op == "transfer"
	valid := func() bool {
		return ctx.Err() == nil && a.pair.Settings.Agent && rev == a.agentRev && (!usePeer || l != nil && l.currentLocked() && remote && l.root().remote.Box == box)
	}
	if !local || !valid() {
		a.mu.Unlock()
		return out, errDisabled
	}
	r, e := a.openBoxLocked()
	a.mu.Unlock()
	if e != nil {
		return out, e
	}
	defer r.Close()
	if in.Side != "local" && in.Side != "peer" {
		return out, errors.New("side 必须是 local 或 peer")
	}
	if in.Op != "list" && boxType(in.Name) == "" {
		return out, errEntry
	}
	peer := func(q boxMessage) (boxMessage, error) { q.Box = box; return l.requestBox(ctx, q, valid) }
	get := func() ([]byte, error) {
		if in.Side == "local" {
			return readBox(r, in.Name)
		}
		res, err := peer(boxMessage{Op: "get", Name: in.Name})
		return res.data, err
	}
	save := func(side, name string, data []byte) error {
		if side == "local" {
			return a.saveBox(r, name, data, valid)
		}
		_, e := peer(boxMessage{Op: "put", Name: name, data: data})
		return e
	}
	event := ""
	out.Side = in.Side
	switch in.Op {
	case "list":
		var total int
		if in.Side == "local" {
			out.Files, total, e = listBox(r, in.Offset, in.Limit)
		} else {
			var res boxMessage
			res, e = peer(boxMessage{Op: "list", Offset: in.Offset, Limit: in.Limit})
			out.Files, total = res.Files, res.Total
		}
		out.Count = &total
		if in.Offset+len(out.Files) < total {
			out.Next = in.Offset + len(out.Files)
		}
		event = "本机助手查看了文件列表"
	case "read":
		if boxType(in.Name) == "file" {
			return out, errors.New("此格式请使用 twinsend_transfer 传输")
		}
		var data []byte
		data, e = get()
		if e == nil {
			out, e = preview(in.Name, data, in.Offset)
			out.Side = in.Side
		}
		event = "本机助手读取了 " + in.Name
	case "transfer", "note":
		var data []byte
		out.Name = in.Name
		if in.Op == "transfer" {
			if in.Side == "peer" {
				out.Side = "local"
			} else {
				out.Side = "peer"
			}
			if in.As != "" {
				if boxType(in.As) == "" || !strings.EqualFold(filepath.Ext(in.Name), filepath.Ext(in.As)) {
					return out, errors.New("目标文件名需保留原扩展名")
				}
				out.Name = in.As
			}
			data, e = get()
			if e != nil {
				return agentResult{}, e
			}
		} else {
			if boxType(in.Name) != "text" || len(in.Text) > 256<<10 || !utf8.ValidString(in.Text) || strings.ContainsRune(in.Text, 0) {
				return out, errors.New("请使用 UTF-8 文本文件名，正文上限 256 KiB")
			}
			data = []byte(in.Text)
		}
		e = save(out.Side, out.Name, data)
		out.Size = len(data)
		out.SHA256 = digest(data)
		event = "本机助手已保存 " + out.Name
		if out.Side == "peer" {
			event = "本机助手已发送 " + out.Name
		}
	default:
		return out, errors.New("支持 status、list、read、transfer 和 note")
	}
	if e != nil {
		return agentResult{}, e
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !valid() {
		return agentResult{}, errDisabled
	}
	a.recordAgentLocked(event)
	return out, nil
}
