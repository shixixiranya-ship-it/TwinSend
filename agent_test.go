package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"image"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupAgent(t *testing.T, direct bool) (*app, *app) {
	t.Helper()
	a, b := paired(t, false, func(a, b *app) { a.p2p = direct; b.p2p = direct })
	connected(t, a)
	connected(t, b)
	setPrefs(t, a, preferences{Agent: true})
	setPrefs(t, b, preferences{Share: true})
	waitUntil(t, 20*time.Second, func() bool {
		st, _ := a.doAgent(t.Context(), agentInput{Op: "status"})
		return *st.PeerSharing && (!direct || st.Route == "direct")
	})
	return a, b
}
func testBox(t *testing.T, a *app) *os.Root {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	r, e := a.openBoxLocked()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { r.Close() })
	return r
}
func requestOK(t *testing.T, a *app, in agentInput) agentResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	v, e := a.doAgent(ctx, in)
	if e != nil {
		t.Fatalf("%s %s %v", in.Op, in.Side, e)
	}
	return v
}
func TestOneAssistantBothDirections(t *testing.T) {
	for _, direct := range []bool{false, true} {
		t.Run(map[bool]string{false: "relay", true: "direct"}[direct], func(t *testing.T) {
			a, b := setupAgent(t, direct)
			ar, br := testBox(t, a), testBox(t, b)
			if _, e := b.doAgent(t.Context(), agentInput{Op: "list", Side: "peer"}); e == nil {
				t.Fatal("reverse access")
			}
			payload := rnd(1100000)
			if e := br.WriteFile("报价.xlsx", payload, 0600); e != nil {
				t.Fatal(e)
			}
			msg := strings.Repeat("双向", 7000)
			requestOK(t, a, agentInput{Op: "note", Side: "peer", Name: "notes.md", Text: msg})
			list := requestOK(t, a, agentInput{Op: "list", Side: "peer", Limit: 1})
			if *list.Count != 2 || list.Next != 1 || len(list.Files) != 1 {
				t.Fatal("pagination", list)
			}
			read := agentInput{Op: "read", Side: "peer", Name: "notes.md"}
			x := requestOK(t, a, read)
			read.Offset = x.Next
			y := requestOK(t, a, read)
			if x.Text+y.Text != msg || y.Next != 0 || x.SHA256 != digest([]byte(msg)) {
				t.Fatal("unicode")
			}
			q := agentInput{Op: "transfer", Side: "peer", Name: "报价.xlsx"}
			receipt := requestOK(t, a, q)
			if receipt.SHA256 != digest(payload) || receipt.Text != "" || len(receipt.Image) > 0 || receipt.Side != "local" {
				t.Fatal("receipt")
			}
			if got, e := ar.ReadFile(q.Name); e != nil || !bytes.Equal(got, payload) {
				t.Fatal("pull")
			}
			if _, e := a.doAgent(t.Context(), q); e == nil {
				t.Fatal("overwrite")
			}
			q.Side = "local"
			q.As = "copy.xlsx"
			requestOK(t, a, q)
			if got, e := br.ReadFile(q.As); e != nil || !bytes.Equal(got, payload) {
				t.Fatal("push")
			}
			setPrefs(t, b, preferences{})
			waitUntil(t, 3*time.Second, func() bool { st, _ := a.doAgent(t.Context(), agentInput{Op: "status"}); return !*st.PeerSharing })
			if _, e := a.doAgent(t.Context(), read); e == nil {
				t.Fatal("revoke")
			}
			requestOK(t, a, agentInput{Op: "list", Side: "local"})
		})
	}
}
func TestBoxScopeAndRevocation(t *testing.T) {
	a := newApp(t.TempDir(), t.TempDir())
	b := newApp(t.TempDir(), t.TempDir())
	a.pair.Code = b32.EncodeToString(rnd(16))
	b.pair.Code = a.pair.Code
	d := &link{a: b, modern: true}
	b.link = d
	setPrefs(t, b, preferences{Share: true})
	ar, br := testBox(t, a), testBox(t, b)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(outside, []byte("private"), 0600)
	if e := os.Link(outside, filepath.Join(ar.Name(), "hard.txt")); e != nil {
		t.Fatal(e)
	}
	os.Symlink(outside, filepath.Join(ar.Name(), "alias.txt"))
	for _, name := range []string{"hard.txt", "alias.txt", "../outside.txt", ".hidden.txt", "a\\b.txt", "pair.json", "a.exe", "C:folder.txt", "note.txt:stream.txt", "ab\u202emd.txt", outside} {
		if _, e := readBox(ar, name); e == nil {
			t.Fatalf("unexpected read %q", name)
		}
	}
	if e := a.saveBox(ar, "cancel.txt", []byte("draft"), func() bool { return false }); e == nil {
		t.Fatal("stale write")
	}
	box := d.box
	data := rnd(100)
	head, _ := json.Marshal(boxMessage{ID: id(), Box: box, Op: "put", Name: "later.txt", Size: len(data), Hash: digest(data)})
	if !d.agentFrame('Q', head) || !d.agentFrame('U', data[:20]) {
		t.Fatal("begin")
	}
	setPrefs(t, b, preferences{})
	setPrefs(t, b, preferences{Share: true})
	if !d.agentFrame('U', data[20:]) || d.rpc.incoming[0] != nil {
		t.Fatal("old grant")
	}

	ent, e := entries(br)
	if e != nil || len(ent) > 0 {
		t.Fatal("partial data was saved")
	}
}
func TestAssistantMCP(t *testing.T) {
	a, b := setupAgent(t, false)
	server := web(t, a)
	doReq(t, server, "", "POST", "/api/agent", []byte("{}"), nil, 403)
	port := server.Listener.Addr().(*net.TCPAddr).Port
	data, _ := json.Marshal(launch{port, a.token})
	if e := os.WriteFile(filepath.Join(a.base, "local.json"), data, 0600); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	ct, st := mcp.NewInMemoryTransports()
	ss, e := agentServer(a.base).Connect(ctx, st, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "TwinSend-tests", Version: version}, nil)
	cs, e := client.Connect(ctx, ct, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	names, e := cs.ListTools(ctx, nil)
	if e != nil || len(names.Tools) != 5 {
		t.Fatal("discovery", e)
	}
	call := func(tool string, in map[string]any, ok bool) *mcp.CallToolResult {
		t.Helper()
		res, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: "twinsend_" + tool, Arguments: in})
		if e != nil || res.IsError == ok {
			t.Fatalf("%s %v %v", tool, res, e)
		}
		return res
	}
	call("status", map[string]any{}, true)
	call("note", map[string]any{"side": "peer", "name": "test.md", "text": "test note"}, true)
	call("list", map[string]any{"side": "peer"}, true)
	call("read", map[string]any{"side": "peer", "name": "test.md"}, true)
	call("transfer", map[string]any{"from": "peer", "name": "test.md"}, true)
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 20, 40)))
	if e := testBox(t, b).WriteFile("demo.png", buf.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	response := call("read", map[string]any{"side": "peer", "name": "demo.png"}, true)
	if len(response.Content) != 2 || !bytes.Equal(response.Content[1].(*mcp.ImageContent).Data, buf.Bytes()) {
		t.Fatal("image")
	}
	setPrefs(t, a, preferences{})
	call("list", map[string]any{"side": "local"}, false)
}

func TestAgentDocumentPreviews(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, text := range map[string]string{
		"word/document.xml":        `<document><p><t>测试正文</t></p></document>`,
		"xl/sharedStrings.xml":     `<sst><si><t>样品</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet><row><c r="A1" t="s"><v>0</v></c><c r="B1"><f>1+2</f><v>3</v></c></row></worksheet>`,
	} {
		f, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		f.Write([]byte(text))
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	for name, want := range map[string]string{"sample.docx": "测试正文", "sample.xlsx": "A1=样品\tB1=3"} {
		r, e := preview(name, buf.Bytes(), 0)
		if e != nil || !strings.Contains(r.Text, want) || r.Preview == "" || r.SHA256 != digest(buf.Bytes()) {
			t.Fatal(r, e)
		}
	}
	if _, e := preview("invalid.docx", []byte("no document"), 0); e == nil {
		t.Fatal("invalid docx")
	}
}
