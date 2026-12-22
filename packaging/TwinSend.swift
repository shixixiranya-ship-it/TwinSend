import AppKit
import Carbon.HIToolbox
import WebKit

// An accessory application has no standard Edit menu. Send editing actions to
// the focused control, including WebKit's text editor, without a global tap.
final class PanelWindow: NSWindow {
    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection([.command, .shift, .option, .control])
        if flags == [.command], let key = event.charactersIgnoringModifiers?.lowercased() {
            if key == "w" { performClose(nil); return true }
            if key == "q" { (NSApp.delegate as? Manager)?.exitApp(); return true }
            if let name = ["a":"selectAll:", "x":"cut:", "c":"copy:", "v":"paste:", "z":"undo:"][key],
                NSApp.sendAction(Selector(name), to: nil, from: self) { return true }
        }
        if flags == [.command, .shift], event.charactersIgnoringModifiers?.lowercased() == "z",
            NSApp.sendAction(Selector(("redo:")), to: nil, from: self) { return true }
        return super.performKeyEquivalent(with: event)
    }
}

final class Manager: NSObject, NSApplicationDelegate, NSWindowDelegate, WKUIDelegate,
                     WKNavigationDelegate, WKScriptMessageHandler, WKDownloadDelegate {
    struct Address: Decodable { let Port: Int; let Token: String }
    struct Prefs: Decodable { let sync: Bool }
    struct State: Decodable {
        let state: String
        let prefs: Prefs
        let peerSync: Bool
        let direct: Bool
    }
    let window = PanelWindow(contentRect: NSRect(x: 0, y: 0, width: 408, height: 564),
                             styleMask: [.titled, .closable, .resizable, .miniaturizable],
                             backing: .buffered, defer: false)
    let status = NSMenuItem(title: "双机快传", action: nil, keyEquivalent: "")
    let pauseItem = NSMenuItem(title: "暂停剪贴板同步", action: #selector(pauseSync), keyEquivalent: "")
    let trayMenu = NSMenu()
    let session = URLSession(configuration: .ephemeral)
    var button: NSStatusItem?
    var web: WKWebView?
    var child: Process?
    var ref: EventHotKeyRef?
    var keyDown = false
    var stopping = false
    var refreshing = false
    var address: Address?
    var baseURL: URL?
    var started = Date()
    var timer: Timer?

    func applicationDidFinishLaunching(_ event: Notification) {
        window.title = "双机快传"
        window.isReleasedWhenClosed = false
        window.contentMinSize = NSSize(width: 350, height: 450)
        window.collectionBehavior = [.moveToActiveSpace, .fullScreenAuxiliary]
        window.delegate = self
        window.center()
        window.setFrameAutosaveName("TwinSendPanel")
        let label = NSTextField(labelWithString: "正在打开双机快传…")
        label.alignment = .center
        label.frame = NSRect(x: 0, y: window.contentLayoutRect.height / 2, width: window.contentLayoutRect.width, height: 24)
        window.contentView?.addSubview(label)
        installMenu()
        showWindow()
        startCore()
    }

    func installMenu() {
        let b = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        b.button?.image = NSImage(systemSymbolName: "arrow.left.arrow.right", accessibilityDescription: "双机快传")
        b.button?.toolTip = "双机快传"
        b.button?.target = self
        b.button?.action = #selector(clicked)
        b.button?.sendAction(on: [.leftMouseUp, .rightMouseUp])
        button = b

        var events = [kEventHotKeyPressed, kEventHotKeyReleased].map {
            EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32($0))
        }
        let registered = InstallEventHandler(GetApplicationEventTarget(), { _, event, data in
            guard let event, let data else { return OSStatus(eventNotHandledErr) }
            let manager = Unmanaged<Manager>.fromOpaque(data).takeUnretainedValue()
            if GetEventKind(event) == UInt32(kEventHotKeyReleased) {
                manager.keyDown = false
            } else if !manager.keyDown {
                manager.keyDown = true
                manager.toggle()
            }
            return noErr
        }, 2, &events, Unmanaged.passUnretained(self).toOpaque(), nil)
        // Shared Carbon registrations broadcast a single press to every copy.
        // If another app owns F8, leave it alone and keep the menu item usable.
        if registered == noErr {
            var candidate: EventHotKeyRef?
            let result = RegisterEventHotKey(UInt32(kVK_F8), 0, EventHotKeyID(signature: 0x54534E44, id: 1),
                                             GetApplicationEventTarget(), UInt32(kEventHotKeyExclusive), &candidate)
            if result == noErr { ref = candidate }
        }
        trayMenu.addItem(status)
        trayMenu.addItem(.separator())
        let show = NSMenuItem(title: ref == nil ? "打开双机快传" : "打开双机快传      F8",
                              action: #selector(showWindow), keyEquivalent: "")
        show.target = self
        trayMenu.addItem(show)
        pauseItem.target = self
        pauseItem.isHidden = true
        trayMenu.addItem(pauseItem)
        trayMenu.addItem(.separator())
        let exit = NSMenuItem(title: "退出双机快传", action: #selector(exitApp), keyEquivalent: "")
        exit.target = self
        trayMenu.addItem(exit)
    }

    @objc func clicked() {
        if let e = NSApp.currentEvent, e.type == .rightMouseUp || e.modifierFlags.contains(.control) {
            guard let b = button?.button else { return }
            trayMenu.popUp(positioning: nil, at: NSPoint(x: 0, y: b.bounds.height + 4), in: b)
        } else { toggle() }
    }
    func toggle() {
        if window.isVisible && !window.isMiniaturized && window.isKeyWindow { hideWindow() }
        else { showWindow() }
    }
    func hideWindow() {
        guard window.attachedSheet == nil, NSApp.modalWindow == nil else { return }
        window.orderOut(nil)
    }
    func windowShouldClose(_ sender: NSWindow) -> Bool { hideWindow(); return false }
    @objc func showWindow() {
        guard !stopping else { return }
        if window.isMiniaturized { window.deminiaturize(nil) }
        NSApp.activate(ignoringOtherApps: true)
        window.makeKeyAndOrderFront(nil)
        if let web, window.attachedSheet == nil { window.makeFirstResponder(web) }
    }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        showWindow()
        return true
    }

    func startCore() {
        let p = Process()
        p.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/TwinSendCore")
        var env = ProcessInfo.processInfo.environment
        env["TWINSEND_MENU"] = "1"
        env["TWINSEND_HOTKEY"] = ref == nil ? "0" : "1"
        p.environment = env
        p.terminationHandler = { [weak self] _ in
            DispatchQueue.main.async {
                guard let self else { return }
                if !self.stopping && self.address == nil {
                    self.alert("已有程序正在运行，或传输服务无法启动。请保存收件并完全退出旧程序后再试。")
                }
                NSApp.terminate(nil)
            }
        }
        child = p
        do { try p.run() } catch {
            alert("无法启动传输服务，请重新安装完整的应用包。")
            NSApp.terminate(nil)
            return
        }
        started = Date()
        timer = Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { [weak self] _ in self?.connect() }
    }

    func connect() {
        if stopping || web != nil { return }
        if Date().timeIntervalSince(started) > 16 {
            timer?.invalidate()
            alert("无法连接本机传输服务，请退出后重试。")
            NSApp.terminate(nil)
            return
        }
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        guard let data = try? Data(contentsOf: base.appendingPathComponent("TwinSend/local.json")),
              let s = try? JSONDecoder().decode(Address.self, from: data),
              (1024...65535).contains(s.Port), s.Token.utf8.count == 64,
              s.Token.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
              let url = URL(string: "http://127.0.0.1:\(s.Port)/") else { return }
        address = s
        baseURL = url
        refresh()
    }

    func request(_ path: String) -> URLRequest? {
        guard let baseURL, let address else { return nil }
        var req = URLRequest(url: baseURL.appendingPathComponent("api/" + path), timeoutInterval: 2)
        req.setValue(address.Token, forHTTPHeaderField: "X-Session")
        return req
    }
    func refresh() {
        guard !refreshing, let req = request("menu") else { return }
        refreshing = true
        session.dataTask(with: req) { data, response, _ in
            DispatchQueue.main.async {
                self.refreshing = false
                guard !self.stopping, (response as? HTTPURLResponse)?.statusCode == 200,
                      response?.url == self.baseURL?.appendingPathComponent("api/menu"),
                      let data, let s = try? JSONDecoder().decode(State.self, from: data) else { return }
                if self.web == nil {
                    self.timer?.invalidate()
                    self.loadPanel()
                    self.timer = Timer.scheduledTimer(withTimeInterval: 1.5, repeats: true) { [weak self] _ in self?.refresh() }
                }
                let mode = s.state == "online" ? (s.direct ? "直连" : "中继") : "未连接"
                let on = s.prefs.sync && s.peerSync && s.state == "online"
                let clip = on ? "同步中" : (s.prefs.sync ? "等待对方" : "已关闭")
                self.status.title = "\(mode) · 剪贴板\(clip)"
                self.pauseItem.isHidden = !s.prefs.sync
                self.button?.button?.toolTip = "双机快传 · " + self.status.title + (self.ref == nil ? "" : " · F8")
                self.button?.button?.image = NSImage(systemSymbolName: on ? "doc.on.clipboard.fill" : "arrow.left.arrow.right",
                                                      accessibilityDescription: "双机快传")
            }
        }.resume()
    }

    func loadPanel() {
        guard let address, let baseURL else { return }
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        let controller = config.userContentController
        controller.add(self, name: "twinPanel")
        // Supply the session only to the bundled page. It never enters browser
        // history, an external process's command line, or the system clipboard.
        let script = "if(location.origin==='http://127.0.0.1:\(address.Port)'){sessionStorage.setItem('id','\(address.Token)')}"
        controller.addUserScript(WKUserScript(source: script, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        let view = WKWebView(frame: window.contentView!.bounds, configuration: config)
        view.autoresizingMask = [.width, .height]
        view.navigationDelegate = self
        view.uiDelegate = self
        web = view
        window.contentView = view
        view.load(URLRequest(url: baseURL))
        window.makeFirstResponder(view)
    }
    func local(_ url: URL?) -> Bool {
        guard let url, let address else { return false }
        return url.scheme == "http" && url.host == "127.0.0.1" && url.port == address.Port && url.user == nil
    }
    func userContentController(_ controller: WKUserContentController, didReceive m: WKScriptMessage) {
        guard m.frameInfo.isMainFrame, local(m.frameInfo.request.url), m.webView === web, let op = m.body as? String else { return }
        switch op {
        case "pin": window.level = .floating
        case "unpin": window.level = .normal
        case "hide": hideWindow()
        case "paste":
            if window.isKeyWindow { NSApp.sendAction(#selector(NSText.paste(_:)), to: nil, from: window) }
        default: break
        }
    }
    func webView(_ view: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url, local(url), action.targetFrame?.isMainFrame == true else {
            decisionHandler(.cancel); return
        }
        if url.path.hasPrefix("/download/") && action.navigationType == .linkActivated {
            decisionHandler(.download)
        } else { decisionHandler(url.path == "/" ? .allow : .cancel) }
    }
    func webView(_ view: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) {
        download.delegate = self
    }
    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse,
                  suggestedFilename: String, completionHandler: @escaping (URL?) -> Void) {
        guard local(response.url) else { completionHandler(nil); return }
        let panel = NSSavePanel()
        panel.nameFieldStringValue = (suggestedFilename as NSString).lastPathComponent
        panel.beginSheetModal(for: window) { result in
            completionHandler(result == .OK ? panel.url : nil)
        }
    }
    func download(_ download: WKDownload, didFailWithError error: Error, resumeData: Data?) {
        if (error as NSError).code != NSURLErrorCancelled { alert("未能保存文件，请换一个位置或文件名。") }
    }
    func webView(_ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping ([URL]?) -> Void) {
        guard frame.isMainFrame, local(frame.request.url) else { completionHandler(nil); return }
        let panel = NSOpenPanel()
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = parameters.allowsMultipleSelection
        panel.beginSheetModal(for: window) { result in completionHandler(result == .OK ? panel.urls : nil) }
    }
    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping (Bool) -> Void) {
        guard frame.isMainFrame, local(frame.request.url) else { completionHandler(false); return }
        let alert = NSAlert()
        alert.messageText = "双机快传"
        alert.informativeText = message
        alert.addButton(withTitle: "确认")
        alert.addButton(withTitle: "取消")
        alert.beginSheetModal(for: window) { completionHandler($0 == .alertFirstButtonReturn) }
    }
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { webView.reload() }
    func alert(_ text: String) {
        let alert = NSAlert()
        alert.messageText = "双机快传"
        alert.informativeText = text
        alert.runModal()
    }
    @objc func pauseSync() {
        guard var req = request("pause") else { showWindow(); return }
        req.httpMethod = "POST"
        session.dataTask(with: req) { _, response, _ in
            DispatchQueue.main.async {
                if (response as? HTTPURLResponse)?.statusCode != 200 { self.showWindow() }
                self.refresh()
            }
        }.resume()
    }
    @objc func exitApp() {
        guard !stopping, window.attachedSheet == nil else { return }
        let alert = NSAlert()
        alert.messageText = "退出双机快传？"
        alert.informativeText = "传输会停止，尚未保存的收件和草稿会清除。配对会保留。"
        alert.addButton(withTitle: "取消")
        alert.addButton(withTitle: "退出")
        NSApp.activate(ignoringOtherApps: true)
        if alert.runModal() == .alertSecondButtonReturn { NSApp.terminate(nil) }
    }
    func applicationWillTerminate(_ event: Notification) {
        stopping = true
        timer?.invalidate()
        if let ref { UnregisterEventHotKey(ref) }
        if let p = child, p.isRunning { p.terminate() }
    }
}
let app = NSApplication.shared
let manager = Manager()
app.delegate = manager
app.setActivationPolicy(.accessory)
app.run()
