import AppKit
import Carbon.HIToolbox

final class Manager: NSObject, NSApplicationDelegate {
    var button: NSStatusItem?
    var main: Process?
    var opened = Date.distantPast
    var stop = false
    var ref: EventHotKeyRef?
    var status = NSMenuItem(title: "双机快传", action: nil, keyEquivalent: "")
    var pauseItem = NSMenuItem(title: "暂停剪贴板同步", action: #selector(pauseSync), keyEquivalent: "")
    var loading = false
    let session = URLSession(configuration: .ephemeral)
    struct Address: Decodable { let Port: Int; let Token: String }
    struct Prefs: Decodable { let sync: Bool }
    struct State: Decodable { let state: String; let prefs: Prefs; let peerSync: Bool; let direct: Bool }

    func applicationDidFinishLaunching(_ event: Notification) {
        let b = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        b.button?.image = NSImage(systemSymbolName: "arrow.left.arrow.right", accessibilityDescription: "双机快传")
        b.button?.toolTip = "双机快传"
        let menu = NSMenu()
        menu.addItem(status)
        menu.addItem(.separator())
        var kind = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
        let registered = InstallEventHandler(GetApplicationEventTarget(), { _, _, data in
            guard let data else { return OSStatus(eventNotHandledErr) }
            let manager = Unmanaged<Manager>.fromOpaque(data).takeUnretainedValue()
            manager.showWindow()
            return noErr
        }, 1, &kind, Unmanaged.passUnretained(self).toOpaque(), nil)
        if registered == noErr {
            RegisterEventHotKey(UInt32(kVK_ANSI_K), UInt32(cmdKey | optionKey),
                EventHotKeyID(signature: 0x54534E44, id: 1), GetApplicationEventTarget(), 0, &ref)
        }
        let show = NSMenuItem(title: ref == nil ? "打开双机快传" : "打开双机快传      ⌥⌘K",
                              action: #selector(showWindow), keyEquivalent: "")
        show.target = self
        menu.addItem(show)
        pauseItem.target = self
        pauseItem.isHidden = true
        menu.addItem(pauseItem)
        menu.addItem(.separator())
        let exit = NSMenuItem(title: "退出双机快传", action: #selector(exitApp), keyEquivalent: "")
        exit.target = self
        menu.addItem(exit)
        b.menu = menu
        button = b
        showWindow()
        Timer.scheduledTimer(withTimeInterval: 1.5, repeats: true) { [weak self] _ in self?.refresh() }
    }

    func request(_ path: String) -> URLRequest? {
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        guard let data = try? Data(contentsOf: base.appendingPathComponent("TwinSend/local.json")),
              let address = try? JSONDecoder().decode(Address.self, from: data),
              (1024...65535).contains(address.Port), address.Token.count == 64,
              let url = URL(string: "http://127.0.0.1:\(address.Port)/api/\(path)") else { return nil }
        var req = URLRequest(url: url, timeoutInterval: 2)
        req.setValue(address.Token, forHTTPHeaderField: "X-Session")
        return req
    }

    func refresh() {
        guard !loading, let req = request("menu") else { return }
        loading = true
        session.dataTask(with: req) { data, _, _ in
            DispatchQueue.main.async {
                self.loading = false
                guard let data, let s = try? JSONDecoder().decode(State.self, from: data) else { return }
                let mode = s.state == "online" ? (s.direct ? "直连" : "中继") : "未连接"
                let on = s.prefs.sync && s.peerSync && s.state == "online"
                let clip = on ? "同步中" : (s.prefs.sync ? "等待对方" : "已关闭")
                self.status.title = "\(mode) · 剪贴板\(clip)"
                self.pauseItem.isHidden = !s.prefs.sync
                self.button?.button?.toolTip = self.status.title
                self.button?.button?.image = NSImage(systemSymbolName: on ? "doc.on.clipboard.fill" : "arrow.left.arrow.right",
                                                      accessibilityDescription: self.status.title)
            }
        }.resume()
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

    @objc func showWindow() {
        guard !stop, Date().timeIntervalSince(opened) > 1.0 else { return }
        opened = Date()
        let child = Process()
        child.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/TwinSendCore")
        var env = ProcessInfo.processInfo.environment
        env["TWINSEND_MENU"] = "1"
        env["TWINSEND_HOTKEY"] = ref == nil ? "0" : "1"
        child.environment = env
        if main == nil {
            main = child
            child.terminationHandler = { _ in DispatchQueue.main.async { NSApp.terminate(nil) } }
        }
        do { try child.run() } catch {
            let alert = NSAlert()
            alert.messageText = "无法打开双机快传"
            alert.informativeText = error.localizedDescription
            alert.runModal()
            NSApp.terminate(nil)
        }
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        showWindow()
        return true
    }
    @objc func exitApp() {
        let alert = NSAlert()
        alert.messageText = "退出双机快传？"
        alert.informativeText = "传输会停止，尚未保存的收件和草稿会清除。配对会保留。"
        alert.addButton(withTitle: "取消")
        alert.addButton(withTitle: "退出")
        NSApp.activate(ignoringOtherApps: true)
        if alert.runModal() == .alertSecondButtonReturn {
            stop = true
            if let p = main, p.isRunning { p.terminate() } else { NSApp.terminate(nil) }
        }
    }
    func applicationWillTerminate(_ event: Notification) {
        if let ref { UnregisterEventHotKey(ref) }
        if let p = main, p.isRunning { p.terminate() }
    }
}
let app = NSApplication.shared
let manager = Manager()
app.delegate = manager
app.setActivationPolicy(.accessory)
app.run()
