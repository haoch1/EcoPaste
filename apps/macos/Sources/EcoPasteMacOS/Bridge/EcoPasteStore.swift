#if os(macOS)
import AppKit
import Foundation
import Observation

/// Thin reactive @MainActor store bridging SwiftUI views to the Rust `EcoPasteCore` engine via UniFFI.
@MainActor
@Observable
final class EcoPasteStore {
    var keyword: String = "" {
        didSet { refresh() }
    }
    var selectedKind: FfiContentKind? = nil {
        didSet { refresh() }
    }
    var onlyFavorited: Bool = false {
        didSet { refresh() }
    }

    private(set) var items: [FfiClipboardSummary] = []
    private(set) var totalCount: UInt64 = 0
    var selectedItemId: String? {
        didSet { loadSelectedDetail() }
    }
    private(set) var selectedDetail: FfiClipboardDetail?
    private(set) var selectedImage: NSImage?
    private(set) var availableActions: [FfiActionDescriptor] = []
    private(set) var stats: FfiStorageStats?
    private(set) var settings: EcoPasteSettings?
    var statusMessage: String = "Ready"
    var showingSettings: Bool = false

    private let core: EcoPasteCore
    private var eventBridge: CoreEventBridge?
    private var imageCache: [String: NSImage] = [:]

    init() throws {
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent("Library/Application Support")
        let dataDir = appSupport.appendingPathComponent("EcoPasteNext", isDirectory: true)
        try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)

        self.core = try EcoPasteCore(dataDir: dataDir.path)

        let bridge = CoreEventBridge { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.refresh()
            }
        }
        self.eventBridge = bridge
        core.subscribeEvents(listener: bridge)
        try core.startWatching()

        loadSettings()
        refresh()
    }

    func shutdown() {
        core.stopWatching()
    }

    func refresh() {
        do {
            let trimmed = keyword.trimmingCharacters(in: .whitespacesAndNewlines)
            let query = FfiSearchQuery(
                keyword: trimmed.isEmpty ? nil : trimmed,
                kind: selectedKind,
                groupId: nil,
                sourceAppId: nil,
                onlyFavorited: onlyFavorited,
                onlyPinned: false,
                limit: 100,
                offset: 0
            )
            let page = try core.search(query: query)
            items = page.items
            totalCount = page.total
            stats = try? core.storageStats()

            if let currentId = selectedItemId, items.contains(where: { $0.id == currentId }) {
                loadSelectedDetail()
            } else {
                selectedItemId = items.first?.id
            }
            statusMessage = "\(totalCount) 条记录"
        } catch {
            statusMessage = "查询失败: \(error.localizedDescription)"
        }
    }

    func selectNext() {
        guard !items.isEmpty else { return }
        guard let currentId = selectedItemId,
              let idx = items.firstIndex(where: { $0.id == currentId })
        else {
            selectedItemId = items.first?.id
            return
        }
        let nextIdx = min(idx + 1, items.count - 1)
        selectedItemId = items[nextIdx].id
    }

    func selectPrevious() {
        guard !items.isEmpty else { return }
        guard let currentId = selectedItemId,
              let idx = items.firstIndex(where: { $0.id == currentId })
        else {
            selectedItemId = items.first?.id
            return
        }
        let prevIdx = max(idx - 1, 0)
        selectedItemId = items[prevIdx].id
    }

    func pasteSelected(plainTextOnly: Bool = false) {
        guard let id = selectedItemId else { return }
        do {
            try core.pasteItem(id: id, plainTextOnly: plainTextOnly)
            statusMessage = plainTextOnly ? "已纯文本粘贴" : "已粘贴"
        } catch {
            statusMessage = "粘贴失败: \(error.localizedDescription)"
        }
    }

    func copySelected(plainTextOnly: Bool = false) {
        guard let id = selectedItemId else { return }
        do {
            try core.copyItem(id: id, plainTextOnly: plainTextOnly)
            statusMessage = "已复制到剪贴板"
        } catch {
            statusMessage = "复制失败: \(error.localizedDescription)"
        }
    }

    func togglePin(id: String) {
        do {
            _ = try core.togglePin(id: id)
            refresh()
        } catch {
            statusMessage = "置顶失败: \(error.localizedDescription)"
        }
    }

    func toggleFavorite(id: String) {
        do {
            _ = try core.toggleFavorite(id: id)
            refresh()
        } catch {
            statusMessage = "收藏失败: \(error.localizedDescription)"
        }
    }

    func updateNote(id: String, note: String) {
        do {
            let trimmed = note.trimmingCharacters(in: .whitespacesAndNewlines)
            _ = try core.updateNote(id: id, note: trimmed.isEmpty ? nil : trimmed)
            refresh()
            statusMessage = "备注已保存"
        } catch {
            statusMessage = "备注保存失败: \(error.localizedDescription)"
        }
    }

    func deleteItem(id: String) {
        do {
            _ = try core.deleteItem(id: id)
            refresh()
        } catch {
            statusMessage = "删除失败: \(error.localizedDescription)"
        }
    }

    func executeAction(actionId: String, copyResult: Bool = true) -> String? {
        guard let id = selectedItemId else { return nil }
        do {
            let result = try core.runAction(itemId: id, actionId: actionId, copyResult: copyResult)
            statusMessage = "已执行动作: \(actionId)"
            return result
        } catch {
            statusMessage = "动作执行失败: \(error.localizedDescription)"
            return nil
        }
    }

    func clearHistory() {
        do {
            let removed = try core.clearHistory()
            statusMessage = "已清理 \(removed) 条未置顶记录"
            refresh()
        } catch {
            statusMessage = "清理失败: \(error.localizedDescription)"
        }
    }

    func runCasGc() {
        do {
            let freed = try core.runCasGc()
            statusMessage = "CAS 回收释放 \(ByteCountFormatter.string(fromByteCount: Int64(freed), countStyle: .file))"
            stats = try? core.storageStats()
        } catch {
            statusMessage = "CAS GC 失败: \(error.localizedDescription)"
        }
    }

    func exportBackup(to path: String, password: String) {
        do {
            let info = try core.exportBackup(outputPath: path, password: password)
            statusMessage = "已加密导出 \(info.itemCount) 条记录（\(info.blobCount) 个对象）"
        } catch {
            statusMessage = "导出失败: \(error.localizedDescription)"
        }
    }

    func importBackup(from path: String, password: String) {
        do {
            let info = try core.importBackup(inputPath: path, password: password)
            statusMessage = "已导入 \(info.itemCount) 条记录"
            refresh()
        } catch {
            statusMessage = "导入失败: \(error.localizedDescription)"
        }
    }

    func syncDirectory(path: String, passphrase: String) {
        do {
            let report = try core.syncWithDirectory(syncDir: path, passphrase: passphrase)
            statusMessage = "同步完成: ↑\(report.pushedItems) ↓\(report.pulledItems)"
            refresh()
        } catch {
            statusMessage = "同步失败: \(error.localizedDescription)"
        }
    }

    func thumbnailImage(for hash: String?) -> NSImage? {
        guard let hash else { return nil }
        if let cached = imageCache[hash] {
            return cached
        }
        guard let data = try? core.readBlob(hash: hash),
              let image = NSImage(data: data)
        else {
            return nil
        }
        if imageCache.count > 120 {
            imageCache.removeAll()
        }
        imageCache[hash] = image
        return image
    }

    func saveSettings(_ updated: EcoPasteSettings) {
        do {
            let data = try JSONEncoder().encode(updated)
            guard let json = String(data: data, encoding: .utf8) else { return }
            _ = try core.updateSettingsJson(settingsJson: json)
            settings = updated
            statusMessage = "设置已保存"
        } catch {
            statusMessage = "保存设置失败: \(error.localizedDescription)"
        }
    }

    private func loadSettings() {
        guard let json = try? core.getSettingsJson(),
              let data = json.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(EcoPasteSettings.self, from: data)
        else {
            return
        }
        settings = decoded
    }

    private func loadSelectedDetail() {
        guard let id = selectedItemId else {
            selectedDetail = nil
            selectedImage = nil
            availableActions = []
            return
        }
        selectedDetail = try? core.getItem(id: id)
        availableActions = (try? core.listActions(itemId: id)) ?? []

        if let hash = selectedDetail?.imageBlobHash ?? selectedDetail?.thumbnailBlobHash {
            selectedImage = thumbnailImage(for: hash)
        } else {
            selectedImage = nil
        }
    }
}

private final class CoreEventBridge: FfiEventListener, @unchecked Sendable {
    private let handler: @Sendable (String) -> Void

    init(handler: @escaping @Sendable (String) -> Void) {
        self.handler = handler
    }

    func onEvent(eventJson: String) {
        handler(eventJson)
    }
}
#endif
