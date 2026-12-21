//go:build windows

package main

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type point struct{ X, Y int32 }
type message struct {
	window  uintptr
	id      uint32
	w, l    uintptr
	time    uint32
	pt      point
	private uint32
}
type winClass struct {
	size, style                        uint32
	proc                               uintptr
	classExtra, winExtra               int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	small                              uintptr
}
type trayIcon struct {
	size                uint32
	window              uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, mask         uint32
	info                [256]uint16
	version             uint32
	title               [64]uint16
	infoFlags           uint32
	guid                windows.GUID
	balloon             uintptr
}

func runTray(a *app, s launch) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	board := a.board.(*winBoard)
	notify := shell.NewProc("Shell_NotifyIconW")
	def := user.NewProc("DefWindowProcW")
	var icon trayIcon
	var hwnd uintptr
	show := func() {
		m, _, _ := user.NewProc("CreatePopupMenu").Call()
		if m == 0 {
			return
		}
		defer user.NewProc("DestroyMenu").Call(m)
		appendItem := func(id uintptr, label string, flags uintptr) {
			user.NewProc("AppendMenuW").Call(m, flags, id, uintptr(unsafe.Pointer(wide(label))))
		}
		a.mu.Lock()
		on, hot := a.pair.Settings.Sync, a.hotkey
		a.mu.Unlock()
		label := "打开双机快传"
		if hot {
			label += "    Ctrl+Alt+K"
		}
		appendItem(1, label, 0)
		if on {
			appendItem(2, "暂停剪贴板同步", 0)
		}
		appendItem(0, "", 0x800)
		appendItem(3, "退出双机快传", 0)
		var p point
		user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
		user.NewProc("SetForegroundWindow").Call(hwnd)
		choice, _, _ := user.NewProc("TrackPopupMenu").Call(m, 0x102, uintptr(p.X), uintptr(p.Y), 0, hwnd, 0)
		switch choice {
		case 1:
			go s.open()
		case 2:
			if !a.pause() {
				go s.open()
			}
		case 3:
			ok, _, _ := user.NewProc("MessageBoxW").Call(hwnd, uintptr(unsafe.Pointer(wide("退出后会清除临时收件并结束同步。确定退出？"))), uintptr(unsafe.Pointer(wide("双机快传"))), 0x124)
			if ok == 6 {
				user.NewProc("PostQuitMessage").Call(0)
			}
		}
	}
	created, _, _ := user.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	const callback = 0x8001
	previous := ""
	update := func() {
		a.mu.Lock()
		path := "未连接"
		if a.link != nil {
			path = "中继"
			if a.direct != nil {
				path = "直连"
			}
		}
		state := "已关闭"
		if a.pair.Settings.Sync {
			state = "等待对方"
			if a.link != nil && a.link.remote.Sync {
				state = "同步中"
			}
		}
		a.mu.Unlock()
		tip := "双机快传 · " + path + " · 剪贴板" + state
		if previous == tip {
			return
		}
		previous = tip
		v, _ := windows.UTF16FromString(tip)
		copy(icon.tip[:], v)
		notify.Call(1, uintptr(unsafe.Pointer(&icon)))
	}
	proc := syscall.NewCallback(func(h uintptr, msg uint32, w, l uintptr) uintptr {
		switch msg {
		case callback:
			if l == 0x205 {
				show()
			} else if l == 0x202 {
				go s.open()
			}
			return 0
		case 0x312:
			go s.open()
			return 0
		case 0x113:
			update()
			return 0
		case 0x10:
			return 0
		case uint32(created):
			if created != 0 && hwnd != 0 {
				notify.Call(0, uintptr(unsafe.Pointer(&icon)))
				return 0
			}
		}
		r, _, _ := def.Call(h, uintptr(msg), w, l)
		return r
	})
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	name := wide("TwinSendMenuWindow")
	class := winClass{proc: proc, instance: instance, name: name}
	class.size = uint32(unsafe.Sizeof(class))
	if r, _, _ := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return
	}
	hwnd, _, _ = user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		return
	}
	board.window.Store(hwnd)
	defer board.window.Store(0)
	defer user.NewProc("DestroyWindow").Call(hwnd)
	icon.size = uint32(unsafe.Sizeof(icon))
	icon.window = hwnd
	icon.id = 1
	icon.flags = 7
	icon.callback = callback
	icon.icon, _, _ = user.NewProc("LoadIconW").Call(0, 32512)
	notify.Call(0, uintptr(unsafe.Pointer(&icon)))
	defer notify.Call(2, uintptr(unsafe.Pointer(&icon)))
	hk, _, _ := user.NewProc("RegisterHotKey").Call(hwnd, 1, 0x4003, 'K')
	if hk != 0 {
		defer user.NewProc("UnregisterHotKey").Call(hwnd, 1)
	}
	a.mu.Lock()
	a.hotkey = hk != 0
	a.mu.Unlock()
	update()
	user.NewProc("SetTimer").Call(hwnd, 1, 1500, 0)
	var msg message
	get := user.NewProc("GetMessageW")
	dispatch := user.NewProc("DispatchMessageW")
	for {
		ok, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) <= 0 {
			break
		}
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
	a.mu.Lock()
	select {
	case <-a.quit:
	default:
		close(a.quit)
	}
	a.mu.Unlock()
}
