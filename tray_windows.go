//go:build windows

package main

import (
	"path/filepath"
	"runtime"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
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
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.reveal = nil
		select {
		case <-a.quit:
		default:
			close(a.quit)
		}
	}()
	warn := func(message string) {
		user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wide(message))), uintptr(unsafe.Pointer(wide("双机快传"))), 0x10)
	}
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
		warn("无法初始化窗口，请退出后重新打开。")
		return
	}
	defer windows.CoUninitialize()
	if ver, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil || ver == "" {
		warn("请先安装 Microsoft Edge WebView2 运行时，然后重新打开双机快传。")
		return
	}
	user.NewProc("SetProcessDPIAware").Call()
	board := a.board.(*winBoard)
	notify := shell.NewProc("Shell_NotifyIconW")
	def := user.NewProc("DefWindowProcW")
	var icon trayIcon
	var hwnd uintptr
	view := edge.NewChromium()
	view.DataPath = filepath.Join(a.base, "WebView2")
	view.SetErrorCallback(func(error) { warn("无法打开双机快传窗口，请检查 WebView2 运行时。") })
	ready := false
	focus := func() {
		if ready {
			_ = view.GetController().MoveFocus(edge.COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
		}
	}
	hide := func() {
		if !ready {
			return
		}
		if enabled, _, _ := user.NewProc("IsWindowEnabled").Call(hwnd); enabled == 0 {
			return
		}
		user.NewProc("ShowWindow").Call(hwnd, 0)
		_ = view.Hide()
	}
	reveal := func() {
		if !ready {
			return
		}
		_ = view.Show()
		action := uintptr(5)
		if minimized, _, _ := user.NewProc("IsIconic").Call(hwnd); minimized != 0 {
			action = 9
		}
		user.NewProc("ShowWindow").Call(hwnd, action)
		user.NewProc("SetForegroundWindow").Call(hwnd)
		view.Resize()
		focus()
	}
	toggle := func(fromTray bool) {
		visible, _, _ := user.NewProc("IsWindowVisible").Call(hwnd)
		minimized, _, _ := user.NewProc("IsIconic").Call(hwnd)
		active, _, _ := user.NewProc("GetForegroundWindow").Call()
		if visible != 0 && minimized == 0 && (fromTray || active == hwnd) {
			hide()
		} else {
			reveal()
		}
	}
	menu := func() {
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
			label += "    F8"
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
			reveal()
		case 2:
			if !a.pause() {
				reveal()
			}
		case 3:
			ok, _, _ := user.NewProc("MessageBoxW").Call(hwnd, uintptr(unsafe.Pointer(wide("退出后会清除临时收件和草稿，并结束同步。确定退出？"))), uintptr(unsafe.Pointer(wide("双机快传"))), 0x124)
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
				menu()
			} else if l == 0x202 {
				toggle(true)
			}
			return 0
		case 0x312:
			toggle(false)
			return 0
		case 5:
			if ready && w != 1 {
				view.Resize()
			}
		case 3:
			if ready {
				_ = view.NotifyParentWindowPositionChanged()
			}
		case 7:
			focus()
		case 0x8002:
			reveal()
			return 0
		case 0x113:
			update()
			return 0
		case 0x10:
			hide()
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
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	class := winClass{proc: proc, instance: instance, name: name, cursor: cursor, background: 6}
	class.size = uint32(unsafe.Sizeof(class))
	if r, _, _ := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return
	}
	dpi := uintptr(96)
	if getDPI := user.NewProc("GetDpiForSystem"); getDPI.Find() == nil {
		dpi, _, _ = getDPI.Call()
	}
	screenW, _, _ := user.NewProc("GetSystemMetrics").Call(0)
	screenH, _, _ := user.NewProc("GetSystemMetrics").Call(1)
	width, height := min(424*dpi/96, screenW), min(612*dpi/96, screenH*9/10)
	hwnd, _, _ = user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(wide("双机快传"))), 0x00CF0000, (screenW-width)/2, (screenH-height)/2, width, height, 0, 0, instance, 0)
	if hwnd == 0 {
		return
	}
	board.window.Store(hwnd)
	defer board.window.Store(0)
	defer user.NewProc("DestroyWindow").Call(hwnd)
	baseURL := "http://" + a.origin + "/"
	view.MessageCallback = func(op string, _ *edge.ICoreWebView2, args *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		src, err := args.GetSource()
		if err != nil || src != baseURL || !ready {
			return
		}
		switch op {
		case "pin", "unpin":
			order := ^uintptr(0)
			if op == "unpin" {
				order = ^uintptr(1)
			}
			user.NewProc("SetWindowPos").Call(hwnd, order, 0, 0, 0, 0, 0x13)
		case "hide":
			hide()
		}
	}
	if !view.Embed(hwnd) {
		return
	}
	defer view.ShuttingDown()
	if settings, err := view.GetSettings(); err == nil {
		_ = settings.PutIsStatusBarEnabled(false)
		_ = settings.PutAreDevToolsEnabled(false)
		_ = settings.PutAreBrowserAcceleratorKeysEnabled(false)
		_ = settings.PutAreHostObjectsAllowed(false)
		_ = settings.PutAreDefaultScriptDialogsEnabled(true)
	}
	ready = true
	defer func() { ready = false }()
	icon.size = uint32(unsafe.Sizeof(icon))
	icon.window = hwnd
	icon.id = 1
	icon.flags = 7
	icon.callback = callback
	icon.icon, _, _ = user.NewProc("LoadIconW").Call(0, 32512)
	notify.Call(0, uintptr(unsafe.Pointer(&icon)))
	defer notify.Call(2, uintptr(unsafe.Pointer(&icon)))
	hk, _, _ := user.NewProc("RegisterHotKey").Call(hwnd, 1, 0x4000, 0x77)
	if hk != 0 {
		defer user.NewProc("UnregisterHotKey").Call(hwnd, 1)
	}
	a.mu.Lock()
	a.hotkey = hk != 0
	a.reveal = func() { user.NewProc("PostMessageW").Call(hwnd, 0x8002, 0, 0) }
	a.mu.Unlock()
	update()
	user.NewProc("SetTimer").Call(hwnd, 1, 1500, 0)
	// Keep the secret out of URLs, shortcuts and process arguments.
	view.Init("if(window===top && location.href==='" + baseURL + "'){sessionStorage.setItem('id','" + s.Token + "')}")
	view.Navigate(baseURL)
	reveal()
	var msg message
	translate := user.NewProc("TranslateMessage")
	get := user.NewProc("GetMessageW")
	dispatch := user.NewProc("DispatchMessageW")
	for {
		ok, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) <= 0 {
			break
		}
		translate.Call(uintptr(unsafe.Pointer(&msg)))
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
