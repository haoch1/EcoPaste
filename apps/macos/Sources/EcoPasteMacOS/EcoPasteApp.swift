#if os(macOS)
import AppKit
import SwiftUI

@main
struct EcoPasteMacOSMain {
    @MainActor
    static func main() {
        let app = NSApplication.shared
        let delegate = AppDelegate()
        app.delegate = delegate
        app.setActivationPolicy(.accessory)
        app.run()
    }
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private var statusItem: NSStatusItem?
    private var panel: FloatingPanel<ClipboardPanelView>?
    private var store: EcoPasteStore?
    private var hotKeyManager: GlobalHotKeyManager?

    func applicationDidFinishLaunching(_ notification: Notification) {
        do {
            let store = try EcoPasteStore()
            self.store = store
            setupStatusItem()
            setupFloatingPanel(store: store)
            hotKeyManager = GlobalHotKeyManager { [weak self] in
                Task { @MainActor in
                    self?.togglePanel()
                }
            }
        } catch {
            let alert = NSAlert()
            alert.messageText = "EcoPaste 启动失败"
            alert.informativeText = error.localizedDescription
            alert.runModal()
            NSApp.terminate(nil)
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        hotKeyManager?.unregister()
        store?.shutdown()
    }

    private func setupStatusItem() {
        let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        if let button = item.button {
            button.image = NSImage(
                systemSymbolName: "doc.on.clipboard",
                accessibilityDescription: "EcoPaste"
            )
        }

        let menu = NSMenu()
        let toggleItem = NSMenuItem(
            title: "打开 / 隐藏剪贴板 (⌥V)",
            action: #selector(handleTogglePanel),
            keyEquivalent: ""
        )
        toggleItem.target = self
        menu.addItem(toggleItem)

        let settingsItem = NSMenuItem(
            title: "设置与加密同步...",
            action: #selector(handleOpenSettings),
            keyEquivalent: ","
        )
        settingsItem.target = self
        menu.addItem(settingsItem)

        menu.addItem(.separator())

        let quitItem = NSMenuItem(
            title: "退出 EcoPaste",
            action: #selector(handleQuit),
            keyEquivalent: "q"
        )
        quitItem.target = self
        menu.addItem(quitItem)

        item.menu = menu
        statusItem = item
    }

    private func setupFloatingPanel(store: EcoPasteStore) {
        let rootView = ClipboardPanelView(store: store) { [weak self] in
            self?.hidePanel()
        }
        let panel = FloatingPanel(
            contentRect: NSRect(x: 0, y: 0, width: 780, height: 520),
            rootView: rootView
        )
        panel.onEscape = { [weak self] in
            self?.hidePanel()
        }
        self.panel = panel
    }

    private func togglePanel() {
        guard let panel else { return }
        if panel.isVisible {
            hidePanel()
        } else {
            store?.refresh()
            panel.showNearMouseOrCenter()
        }
    }

    private func hidePanel() {
        panel?.orderOut(nil)
    }

    @objc private func handleTogglePanel() {
        togglePanel()
    }

    @objc private func handleOpenSettings() {
        store?.showingSettings = true
        panel?.showNearMouseOrCenter()
    }

    @objc private func handleQuit() {
        NSApp.terminate(nil)
    }
}
#endif
