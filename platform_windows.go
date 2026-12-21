//go:build windows

package main

import (
	"encoding/binary"
	"encoding/json"
	"runtime"
	"sync/atomic"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user        = windows.NewLazySystemDLL("user32.dll")
	kernel      = windows.NewLazySystemDLL("kernel32.dll")
	shell       = windows.NewLazySystemDLL("shell32.dll")
	getSequence = user.NewProc("GetClipboardSequenceNumber")
	openClip    = user.NewProc("OpenClipboard")
	closeClip   = user.NewProc("CloseClipboard")
	isFormat    = user.NewProc("IsClipboardFormatAvailable")
	getData     = user.NewProc("GetClipboardData")
	setData     = user.NewProc("SetClipboardData")
	emptyClip   = user.NewProc("EmptyClipboard")
	register    = user.NewProc("RegisterClipboardFormatW")
	memSize     = kernel.NewProc("GlobalSize")
	memLock     = kernel.NewProc("GlobalLock")
	memUnlock   = kernel.NewProc("GlobalUnlock")
	memAlloc    = kernel.NewProc("GlobalAlloc")
	memFree     = kernel.NewProc("GlobalFree")
	moveBytes   = kernel.NewProc("RtlMoveMemory")
	dragQuery   = shell.NewProc("DragQueryFileW")
)

func wide(s string) *uint16    { v, _ := windows.UTF16PtrFromString(s); return v }
func format(s string) uintptr  { f, _, _ := register.Call(uintptr(unsafe.Pointer(wide(s)))); return f }
func available(f uintptr) bool { ok, _, _ := isFormat.Call(f); return f != 0 && ok != 0 }

type winBoard struct{ window atomic.Uintptr }

func systemBoard() clipboard       { return &winBoard{} }
func hasTray() bool                { return true }
func (*winBoard) sequence() uint64 { n, _, _ := getSequence.Call(); return uint64(n) }
func (w *winBoard) open() bool {
	hwnd := w.window.Load()
	if hwnd == 0 {
		return false
	}
	ok, _, _ := openClip.Call(hwnd)
	return ok != 0
}

func winData(f uintptr, limit int) []byte {
	h, _, _ := getData.Call(f)
	if h == 0 {
		return nil
	}
	n, _, _ := memSize.Call(h)
	if n == 0 || n > uintptr(limit) {
		return nil
	}
	p, _, _ := memLock.Call(h)
	if p == 0 {
		return nil
	}
	defer memUnlock.Call(h)
	b := make([]byte, n)
	moveBytes.Call(uintptr(unsafe.Pointer(&b[0])), p, n)
	return b
}
func winSet(f uintptr, data []byte) bool {
	if f == 0 || len(data) == 0 {
		return false
	}
	h, _, _ := memAlloc.Call(0x42, uintptr(len(data)))
	if h == 0 {
		return false
	}
	p, _, _ := memLock.Call(h)
	if p == 0 {
		memFree.Call(h)
		return false
	}
	moveBytes.Call(p, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	memUnlock.Call(h)
	ret, _, _ := setData.Call(f, h)
	if ret == 0 {
		memFree.Call(h)
	}
	return ret != 0
}

const (
	cfUnicode = 13
	cfDrop    = 15
	cfDIB     = 8
	cfDIBV5   = 17
)

func winString(s string) []byte {
	codes := utf16.Encode([]rune(s))
	data := make([]byte, 2*len(codes)+2)
	for i, v := range codes {
		binary.LittleEndian.PutUint16(data[2*i:], v)
	}
	return data
}

func (w *winBoard) read(files bool) (clip, error) { return w.get(files, false) }
func (w *winBoard) get(files, verify bool) (clip, error) {
	v, err := w.snapshot(files, verify)
	if err != nil {
		return clip{}, err
	}
	if v.kind == "file" {
		return localFile(v.name)
	}
	if v.kind == "dib" {
		data, e := fromDIB(v.data)
		return clip{kind: "image", data: data}, e
	}
	return v, nil
}
func (w *winBoard) snapshot(files, verify bool) (clip, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !w.open() {
		return clip{}, errClip
	}
	defer closeClip.Call()
	if !verify {
		for _, f := range []string{"TwinSend.Remote", "ExcludeClipboardContentFromMonitorProcessing", "Clipboard Viewer Ignore", "DisableClipboardHistory", "CanIncludeInClipboardHistory", "CanUploadToCloudClipboard"} {
			k := format(f)
			if available(k) {
				if f == "CanIncludeInClipboardHistory" || f == "CanUploadToCloudClipboard" {
					b := winData(k, 64)
					if len(b) >= 4 && binary.LittleEndian.Uint32(b) != 0 {
						continue
					}
				}
				return clip{}, nil
			}
		}
	}
	if available(cfDrop) {
		if !files {
			return clip{}, nil
		}
		h, _, _ := getData.Call(cfDrop)
		if h == 0 {
			return clip{}, errClip
		}
		n, _, _ := dragQuery.Call(h, 0xffffffff, 0, 0)
		if n != 1 {
			return clip{}, nil
		}
		var path [32768]uint16
		sz, _, _ := dragQuery.Call(h, 0, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
		if sz == 0 || sz >= uintptr(len(path)-1) {
			return clip{}, errClip
		}
		return clip{kind: "file", name: windows.UTF16ToString(path[:])}, nil
	}
	if available(cfUnicode) {
		raw := winData(cfUnicode, 2*textLimit+16)
		codes := make([]uint16, 0, len(raw)/2)
		for len(raw) >= 2 {
			code := binary.LittleEndian.Uint16(raw)
			if code == 0 {
				break
			}
			codes = append(codes, code)
			raw = raw[2:]
		}
		return clip{kind: "text", data: []byte(string(utf16.Decode(codes)))}, nil
	}
	k := format("PNG")
	if available(k) {
		if b := winData(k, imageLimit); len(b) > 0 {
			return clip{kind: "image", data: b}, nil
		}
	}
	for _, f := range []uintptr{cfDIB, cfDIBV5} {
		if available(f) {
			if b := winData(f, 100<<20); len(b) > 0 {
				return clip{kind: "dib", data: b}, nil
			}
		}
	}
	return clip{}, nil
}

func (w *winBoard) write(v clip, n uint64) (uint64, error) {
	var data, dib []byte
	var f uintptr
	switch v.kind {
	case "text":
		f = cfUnicode
		data = winString(string(v.data))
	case "image":
		f = format("PNG")
		data = v.data
		var err error
		dib, err = asDIB(data)
		if err != nil {
			return 0, err
		}
	case "file", "files":
		f = cfDrop
		// DROPFILES followed by a double-NUL-terminated UTF-16 list.
		data = make([]byte, 20)
		data[0] = 20
		data[16] = 1
		paths := []string{v.name}
		if v.kind == "files" && (json.Unmarshal(v.data, &paths) != nil || len(paths) == 0) {
			return 0, errClip
		}
		for _, path := range paths {
			data = append(data, winString(path)...)
		}
		data = append(data, 0, 0)
	default:
		return 0, errClip
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !w.open() {
		return 0, errClip
	}
	defer closeClip.Call()
	if w.sequence() != n {
		return 0, errClip
	}
	ok, _, _ := emptyClip.Call()
	if ok == 0 || !winSet(f, data) {
		return 0, errClip
	}
	if len(dib) != 0 {
		winSet(cfDIB, dib)
	}
	winSet(format("TwinSend.Remote"), []byte{1, 0, 0, 0})
	winSet(format("ExcludeClipboardContentFromMonitorProcessing"), []byte{1, 0, 0, 0})
	return w.sequence(), nil
}
