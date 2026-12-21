package main

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Each direction has its own header and data frames. No round trip per chunk.
// A new header supersedes a partially sent message cancelled by revocation.
type boxMessage struct {
	ID, Box, Op, Name string
	Offset, Limit     int
	Size              int
	Hash              string
	Files             []boxEntry `json:",omitempty"`
	Total             int
	Error             string `json:",omitempty"`
	data              []byte
}
type agentRPC struct {
	incoming [2]*boxMessage // owned by the link reader
	replies  sync.Mutex
	serving  atomic.Int32
	waiting  string // guarded by app.mu
	result   chan boxMessage
}

func (l *link) currentLocked() bool {
	return l.root() == l.a.link && (l.parent == nil || l == l.a.direct)
}
func (l *link) grantedLocked(box string) bool {
	return len(box) == 32 && l.currentLocked() && l.a.pair.Settings.Share && l.root().box == box
}

func (l *link) writeAgent(ctx context.Context, reply bool, m boxMessage, valid func() bool) error {
	head, chunk := byte('Q'), byte('U')
	if reply {
		head, chunk = 'R', 'Y'
	}
	m.Size = len(m.data)
	m.Hash = digest(m.data)
	b, e := json.Marshal(m)
	if e != nil || len(b) > block {
		return errEntry
	}
	send := func(kind byte, d []byte) error {
		l.a.mu.Lock()
		ok := valid()
		l.a.mu.Unlock()
		if !ok || ctx.Err() != nil {
			return errDisabled
		}
		if e := l.packet(kind, d); e != nil {
			l.Close()
			return errUnconfirmed
		}
		return nil
	}
	if e = send(head, b); e != nil {
		return e
	}
	for len(m.data) > 0 {
		n := min(len(m.data), block)
		if e = send(chunk, m.data[:n]); e != nil {
			return e
		}
		m.data = m.data[n:]
	}
	return nil
}

func (l *link) agentFrame(kind byte, d []byte) bool {
	i := 0
	if kind == 'R' || kind == 'Y' {
		i = 1
	}
	if kind == 'Q' || kind == 'R' {
		var m boxMessage
		if json.Unmarshal(d, &m) != nil || len(m.ID) != 32 || len(m.Box) != 32 || len(m.Hash) != 64 || m.Size < 0 || m.Size > fileLimit || len(m.Files) > pageSize || len(m.Error) > 512 {
			return false
		}
		if i == 0 && (m.Op != "put" && m.Size != 0 || len(m.Name) > 210 || len(m.Files) != 0) {
			return false
		}
		l.rpc.incoming[i] = &m
	} else if len(d) == 0 {
		return false
	}
	m := l.rpc.incoming[i]
	if m == nil {
		return true
	} // data still in flight after cancellation
	a := l.a
	a.mu.Lock()
	ok := l.grantedLocked(m.Box)
	if i == 1 {
		ok = l.currentLocked() && a.pair.Settings.Agent && l.root().remote.Box == m.Box && l.rpc.waiting == m.ID
	}
	a.mu.Unlock()
	if !ok {
		l.rpc.incoming[i] = nil
		return true
	}
	if kind == 'U' || kind == 'Y' {
		if len(m.data)+len(d) > m.Size {
			return false
		}
		if m.data == nil {
			m.data = make([]byte, 0, m.Size)
		}
		m.data = append(m.data, d...)
	}
	if len(m.data) < m.Size {
		return true
	}
	l.rpc.incoming[i] = nil
	if digest(m.data) != m.Hash {
		return false
	}
	if i == 1 {
		a.mu.Lock()
		if l.rpc.waiting == m.ID {
			select {
			case l.rpc.result <- *m:
			default:
			}
		}
		a.mu.Unlock()
	} else {
		if l.rpc.serving.Add(1) > 2 {
			return false
		}
		go l.answerBox(*m)
	}
	return true
}
func (l *link) answerBox(m boxMessage) {
	defer l.rpc.serving.Add(-1)
	l.rpc.replies.Lock()
	defer l.rpc.replies.Unlock()
	a := l.a
	valid := func() bool { return l.grantedLocked(m.Box) }
	a.mu.Lock()
	if !valid() {
		a.mu.Unlock()
		return
	}
	r, e := a.openBoxLocked()
	a.mu.Unlock()
	res := boxMessage{ID: m.ID, Box: m.Box, Op: m.Op, Name: m.Name}
	event := ""
	if e == nil {
		defer r.Close()
		switch m.Op {
		case "list":
			res.Files, res.Total, e = listBox(r, m.Offset, m.Limit)
			event = "对端查看了收发箱列表"
		case "get":
			res.data, e = readBox(r, m.Name)
			event = "对端读取了 " + m.Name
		case "put":
			e = a.saveBox(r, m.Name, m.data, valid)
			event = "收到对端文件 " + m.Name
		default:
			e = errEntry
		}
	}
	if e != nil {
		res.Error = e.Error()
	} else {
		a.mu.Lock()
		if valid() {
			a.recordAgentLocked(event)
		}
		a.mu.Unlock()
	}
	l.writeAgent(context.Background(), true, res, valid)
}
func (a *app) recordAgentLocked(s string) {
	a.agentEvent = time.Now().Format("15:04:05") + " · " + s
}

// Caller serializes requests via agentMu. Replies and incoming requests can
// proceed independently. Never replay a write after a timeout or route change.
func (l *link) requestBox(ctx context.Context, m boxMessage, valid func() bool) (boxMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	m.ID = id()
	ch := make(chan boxMessage, 1)
	l.a.mu.Lock()
	if !valid() {
		l.a.mu.Unlock()
		return boxMessage{}, errDisabled
	}
	l.rpc.waiting = m.ID
	l.rpc.result = ch
	l.a.mu.Unlock()
	defer func() { l.a.mu.Lock(); l.rpc.waiting = ""; l.rpc.result = nil; l.a.mu.Unlock() }()
	if e := l.writeAgent(ctx, false, m, valid); e != nil {
		return boxMessage{}, e
	}
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return boxMessage{}, errUnconfirmed
		case <-l.dead:
			return boxMessage{}, errUnconfirmed
		case <-tick.C:
			l.a.mu.Lock()
			ok := valid()
			l.a.mu.Unlock()
			if !ok {
				return boxMessage{}, errDisabled
			}
		case res := <-ch:
			if res.Box != m.Box || res.Op != m.Op || res.Name != m.Name {
				return boxMessage{}, errUnconfirmed
			}
			if res.Error != "" {
				return boxMessage{}, errors.New("对端返回（仅作数据） " + res.Error)
			}
			if m.Op != "get" && len(res.data) > 0 {
				return boxMessage{}, errUnconfirmed
			}
			return res, nil
		}
	}
}
