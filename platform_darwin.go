//go:build darwin && cgo

package main

/*
#cgo LDFLAGS: -framework AppKit -framework Foundation
#include <stdlib.h>
#include <stdint.h>
uint64_t tsCount(const char*);
int tsRead(const char*,int,void**,int*);
int tsWrite(const char*,int,const void*,int,uint64_t,uint64_t*);
void tsRelease(const char*);
*/
import "C"

import (
	"os"
	"unsafe"
)

// An empty name selects the general clipboard. Tests use private named pasteboards.
type macBoard string

func systemBoard() clipboard { return macBoard("") }
func hasTray() bool          { return os.Getenv("TWINSEND_MENU") == "1" }
func runTray(a *app, _ launch) {
	a.mu.Lock()
	a.hotkey = os.Getenv("TWINSEND_HOTKEY") == "1"
	a.mu.Unlock()
}
func (b macBoard) sequence() uint64 {
	name := C.CString(string(b))
	defer C.free(unsafe.Pointer(name))
	return uint64(C.tsCount(name))
}
func (b macBoard) release() {
	if b == "" {
		return
	}
	name := C.CString(string(b))
	defer C.free(unsafe.Pointer(name))
	C.tsRelease(name)
}
func (b macBoard) read(files bool) (clip, error) {
	name := C.CString(string(b))
	defer C.free(unsafe.Pointer(name))
	var data unsafe.Pointer
	var n, f C.int
	if files {
		f = 1
	}
	kind := C.tsRead(name, f, &data, &n)
	if data == nil {
		if kind < 0 {
			return clip{}, errClip
		}
		return clip{}, nil
	}
	defer C.free(data)
	raw := C.GoBytes(data, n)
	switch kind {
	case 1:
		return clip{kind: "text", data: raw}, nil
	case 2:
		return clip{kind: "image", data: raw}, nil
	case 3:
		if files {
			return localFile(string(raw))
		}
	}
	return clip{}, nil
}
func (b macBoard) write(v clip, expected uint64) (uint64, error) {
	name := C.CString(string(b))
	defer C.free(unsafe.Pointer(name))
	data := v.data
	if v.kind == "file" {
		data = []byte(v.name)
	}
	k := map[string]int{"text": 1, "image": 2, "file": 3, "files": 4}[v.kind]
	if k == 0 || len(data) == 0 {
		return 0, errClip
	}
	var result C.uint64_t
	if C.tsWrite(name, C.int(k), unsafe.Pointer(&data[0]), C.int(len(data)), C.uint64_t(expected), &result) != 1 {
		return 0, errClip
	}
	return uint64(result), nil
}
