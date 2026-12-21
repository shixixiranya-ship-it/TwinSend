package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
)

const version = "1.3.0"

type preferences struct {
	Agent      bool `json:"agent"`
	Share      bool `json:"share"`
	Sync       bool `json:"sync"`
	Files      bool `json:"files"`
	RelayOnly  bool `json:"relayOnly"`
	ReviewDrop bool `json:"reviewDrop"`
}

type capabilities struct {
	Box    string `json:",omitempty"`
	Sync   bool
	Files  bool
	Direct bool
	Epoch  uint64
}

func (a *app) routeLocked() *link {
	if a.direct != nil {
		return a.direct
	}
	return a.link
}

func (a *app) viewLocked() map[string]any {
	l := a.link
	var peer capabilities
	if l != nil {
		peer = l.remote
	}
	return map[string]any{
		"version": version, "state": a.status, "os": runtime.GOOS, "creator": a.pair.Creator,
		"prefs": a.pair.Settings, "direct": a.direct != nil, "desktop": a.desktop, "hotkey": a.hotkey,
		"clipSupported": a.board != nil, "modern": l != nil && l.modern,
		"peerShare": len(peer.Box) == 32, "agentEvent": a.agentEvent,
		"peerSync": peer.Sync, "peerFiles": peer.Files, "notice": a.notice,
	}
}

func (a *app) options(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key   string `json:"key"`
		Value *bool  `json:"value"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&req) != nil || req.Value == nil {
		http.Error(w, "设置格式错误", 400)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pair.Code == "" {
		http.Error(w, "请先配对", 409)
		return
	}
	v := *req.Value
	p := a.pair.Settings
	switch req.Key {
	case "agent", "share":
		if v {
			root, err := a.openBoxLocked()
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			root.Close()
		}
		if req.Key == "agent" {
			p.Agent = v
		} else {
			p.Share = v
		}
	case "sync":
		if v && a.board == nil {
			http.Error(w, "当前平台没有剪贴板支持", 409)
			return
		}
		p.Sync = v
		if !v {
			p.Files = false
		}
	case "files":
		if v && !p.Sync {
			http.Error(w, "请先开启剪贴板同步", 409)
			return
		}
		p.Files = v
	case "relayOnly":
		p.RelayOnly = v
	case "reviewDrop":
		p.ReviewDrop = v
	default:
		http.Error(w, "未知设置", 400)
		return
	}
	if !a.applyLocked(p) {
		http.Error(w, "设置写入失败。请检查用户目录权限。", 500)
	}
}

func (a *app) pause() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.pair.Settings.Sync {
		return true
	}
	p := a.pair.Settings
	p.Sync = false
	p.Files = false
	return a.applyLocked(p)
}

func (a *app) applyLocked(p preferences) bool {
	next := a.pair
	next.Settings = p
	b, _ := json.Marshal(next)
	path := filepath.Join(a.base, "pair.json")
	ok := os.WriteFile(path+".next", b, 0600) == nil && os.Rename(path+".next", path) == nil
	if !ok {
		os.Remove(path + ".next")
		// Fail closed for this session even if saving a pause fails.
		old := a.pair.Settings
		if !(old.Sync && !p.Sync || old.Share && !p.Share || old.Agent && !p.Agent) {
			return false
		}
	}
	old := a.pair.Settings
	a.pair = next
	if old.Agent != p.Agent {
		a.agentRev++
	}
	if old.Share != p.Share || old.Agent != p.Agent {
		a.agentEvent = ""
	}
	if old.Sync != p.Sync || old.Files != p.Files {
		a.syncRev++
		a.notice = ""
	}
	if l := a.link; l != nil && l.modern {
		if old.Sync != p.Sync || old.Files != p.Files {
			l.seq++
			if l.enabledLocked() {
				l.baseline = a.board.sequence()
			}
		}
		if old.Share != p.Share {
			l.box = ""
			if p.Share {
				l.box = id()
			}
		}
		if old.Share != p.Share || old.RelayOnly != p.RelayOnly || old.Sync != p.Sync || old.Files != p.Files {
			select {
			case l.hints <- struct{}{}:
			default:
			}
		}
		if p.RelayOnly {
			a.stopDirectLocked()
		}
	}
	return ok
}

func (l *link) localLocked() capabilities {
	a := l.a
	p := a.pair.Settings
	return capabilities{Box: l.box, Sync: p.Sync && a.board != nil, Files: p.Files && p.Sync && a.board != nil, Direct: a.p2p && !p.RelayOnly, Epoch: l.seq}
}

func (l *link) featureLoop() {
	for {
		a := l.a
		a.mu.Lock()
		if l != a.link {
			a.mu.Unlock()
			return
		}
		msg, _ := json.Marshal(l.localLocked())
		a.mu.Unlock()
		if l.packet('V', msg) != nil {
			l.Close()
			return
		}
		a.mu.Lock()
		if a.link == l {
			l.negotiateLocked()
		}
		a.mu.Unlock()
		select {
		case <-l.dead:
			return
		case <-l.hints:
		}
	}
}

func (l *link) control(kind byte, data []byte) bool {
	a := l.a
	a.mu.Lock()
	defer a.mu.Unlock()
	if l != a.link {
		return false
	}
	if kind == 'V' {
		var caps capabilities
		if json.Unmarshal(data, &caps) != nil {
			return false
		}
		if caps.Sync != l.remote.Sync || caps.Files != l.remote.Files || caps.Epoch != l.remote.Epoch {
			a.syncRev++
			if caps.Sync && a.pair.Settings.Sync && a.board != nil {
				l.baseline = a.board.sequence()
			}
			a.notice = ""
		}
		l.remote = caps
		l.negotiateLocked()
		return true
	}
	if l.ice != nil {
		select {
		case l.ice.description <- string(data):
		default:
		}
	}
	return true
}
