import AppKit
final class Manager: NSObject, NSApplicationDelegate {
    var button: NSStatusItem?
    var main: Process?
    var opened = Date.distantPast
    var stop = false
    func applicationDidFinishLaunching(_ event: Notification) {
        let b = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        b.button?.image = NSImage(systemSymbolName:"arrow.left.arrow.right",accessibilityDescription:"双机快传")
        b.button?.toolTip = "双机快传"
        let menu = NSMenu()
        for (name, selector) in [("打开双机快传",#selector(showWindow)),("退出双机快传",#selector(exitApp))] {
            let item = NSMenuItem(title:name,action:selector,keyEquivalent:"")
            item.target = self
            menu.addItem(item)
        }
        b.menu = menu
        button = b
        showWindow()
    }
    @objc func showWindow() {
        guard !stop, Date().timeIntervalSince(opened)>1.4 else {return}
        opened = Date()
        let child = Process()
        child.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/TwinSendCore")
        if main == nil {
            main = child
            child.terminationHandler = { _ in
                DispatchQueue.main.async { NSApp.terminate(nil) }
            }
        }
        do { try child.run() } catch {
            let alert=NSAlert()
            alert.messageText="无法打开双机快传"
            alert.informativeText=error.localizedDescription
            alert.runModal()
            NSApp.terminate(nil)
        }
    }
    func applicationShouldHandleReopen(_ sender:NSApplication,hasVisibleWindows:Bool)->Bool {
        showWindow()
        return true
    }
    @objc func exitApp() {
        let alert=NSAlert()
        alert.messageText="退出双机快传？"
        alert.informativeText="传输会停止，尚未保存的收件和草稿会清除。配对会保留。"
        alert.addButton(withTitle:"取消")
        alert.addButton(withTitle:"退出")
        NSApp.activate(ignoringOtherApps:true)
        if alert.runModal() == .alertSecondButtonReturn {
            stop=true
            if let p=main,p.isRunning {p.terminate()} else {NSApp.terminate(nil)}
        }
    }
    func applicationWillTerminate(_ event:Notification) {
        if let p=main,p.isRunning{p.terminate()}
    }
}
let app = NSApplication.shared
let manager=Manager()
app.delegate=manager
app.setActivationPolicy(.accessory)
app.run()
