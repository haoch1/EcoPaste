#if os(macOS)
import AppKit
import SwiftUI

struct ClipboardPanelView: View {
    @Bindable var store: EcoPasteStore
    let onDismiss: () -> Void

    @State private var noteDraft: String = ""
    @State private var actionPreviewOverride: String?
    @FocusState private var searchFocused: Bool

    var body: some View {
        VStack(spacing: 0) {
            headerBar
            Divider()
            filterBar
            Divider()

            HSplitView {
                itemsList
                    .frame(minWidth: 300, idealWidth: 340, maxWidth: 420)
                detailPane
                    .frame(minWidth: 360, maxWidth: .infinity, maxHeight: .infinity)
            }

            Divider()
            footerBar
        }
        .frame(minWidth: 740, minHeight: 480)
        .onAppear {
            searchFocused = true
            syncNoteDraft()
        }
        .onChange(of: store.selectedItemId) { _, _ in
            actionPreviewOverride = nil
            syncNoteDraft()
        }
        .onKeyPress(.downArrow) {
            store.selectNext()
            return .handled
        }
        .onKeyPress(.upArrow) {
            store.selectPrevious()
            return .handled
        }
        .onKeyPress(.escape) {
            onDismiss()
            return .handled
        }
        .sheet(isPresented: $store.showingSettings) {
            SettingsSheetView(store: store)
        }
    }

    private var headerBar: some View {
        HStack(spacing: 10) {
            Image(systemName: "magnifyingglass")
                .foregroundStyle(.secondary)

            TextField("搜索剪贴板历史（支持单字 / 拼音 / 首字母）...", text: $store.keyword)
                .textFieldStyle(.plain)
                .font(.system(size: 14))
                .focused($searchFocused)
                .onSubmit {
                    store.pasteSelected(plainTextOnly: NSEvent.modifierFlags.contains(.shift))
                    onDismiss()
                }

            if !store.keyword.isEmpty {
                Button {
                    store.keyword = ""
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .foregroundStyle(.secondary)
                }
                .buttonStyle(.plain)
            }

            Toggle(isOn: $store.onlyFavorited) {
                Label("收藏", systemImage: store.onlyFavorited ? "star.fill" : "star")
            }
            .toggleStyle(.button)
            .controlSize(.small)

            Button {
                store.showingSettings = true
            } label: {
                Image(systemName: "gearshape")
            }
            .buttonStyle(.bordered)
            .controlSize(.small)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
    }

    private var filterBar: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                filterPill(title: "全部", kind: nil)
                filterPill(title: "文本", kind: .text)
                filterPill(title: "链接", kind: .link)
                filterPill(title: "图片", kind: .image)
                filterPill(title: "文件", kind: .file)
                filterPill(title: "HTML", kind: .html)
                filterPill(title: "颜色", kind: .color)
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 6)
        }
    }

    private func filterPill(title: String, kind: FfiContentKind?) -> some View {
        let active = store.selectedKind == kind
        return Button(title) {
            store.selectedKind = kind
        }
        .buttonStyle(.plain)
        .font(.system(size: 12, weight: active ? .semibold : .regular))
        .padding(.horizontal, 10)
        .padding(.vertical, 4)
        .background(active ? Color.accentColor.opacity(0.22) : Color.primary.opacity(0.06))
        .foregroundStyle(active ? Color.accentColor : .primary)
        .clipShape(Capsule())
    }

    private var itemsList: some View {
        ScrollViewReader { proxy in
            List(selection: $store.selectedItemId) {
                ForEach(store.items, id: \.id) { item in
                    ClipboardRowView(item: item, thumbnail: store.thumbnailImage(for: item.thumbnailHash))
                        .tag(item.id)
                        .id(item.id)
                        .onTapGesture(count: 2) {
                            store.selectedItemId = item.id
                            store.pasteSelected(plainTextOnly: false)
                            onDismiss()
                        }
                        .contextMenu {
                            Button("粘贴") {
                                store.selectedItemId = item.id
                                store.pasteSelected(plainTextOnly: false)
                                onDismiss()
                            }
                            Button("纯文本粘贴") {
                                store.selectedItemId = item.id
                                store.pasteSelected(plainTextOnly: true)
                                onDismiss()
                            }
                            Divider()
                            Button(item.pinned ? "取消置顶" : "置顶") {
                                store.togglePin(id: item.id)
                            }
                            Button(item.favorited ? "取消收藏" : "收藏") {
                                store.toggleFavorite(id: item.id)
                            }
                            Divider()
                            Button("删除", role: .destructive) {
                                store.deleteItem(id: item.id)
                            }
                        }
                }
            }
            .listStyle(.inset)
            .scrollContentBackground(.hidden)
            .onChange(of: store.selectedItemId) { _, newId in
                if let newId {
                    withAnimation(.easeOut(duration: 0.12)) {
                        proxy.scrollTo(newId, anchor: .center)
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var detailPane: some View {
        if let detail = store.selectedDetail {
            VStack(alignment: .leading, spacing: 10) {
                HStack(spacing: 8) {
                    Button("粘贴") {
                        store.pasteSelected(plainTextOnly: false)
                        onDismiss()
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)

                    Button("纯文本") {
                        store.pasteSelected(plainTextOnly: true)
                        onDismiss()
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)

                    Button {
                        store.togglePin(id: detail.id)
                    } label: {
                        Image(systemName: detail.pinned ? "pin.fill" : "pin")
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)

                    Button {
                        store.toggleFavorite(id: detail.id)
                    } label: {
                        Image(systemName: detail.favorited ? "star.fill" : "star")
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)

                    Spacer()

                    Button(role: .destructive) {
                        store.deleteItem(id: detail.id)
                    } label: {
                        Image(systemName: "trash")
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                }

                ScrollView {
                    VStack(alignment: .leading, spacing: 10) {
                        if let img = store.selectedImage {
                            Image(nsImage: img)
                                .resizable()
                                .scaledToFit()
                                .frame(maxHeight: 240)
                                .clipShape(RoundedRectangle(cornerRadius: 8))
                        }

                        let bodyText = actionPreviewOverride
                            ?? detail.plainText
                            ?? (!detail.filePaths.isEmpty ? detail.filePaths.joined(separator: "\n") : nil)
                            ?? detail.ocrText
                            ?? detail.previewText

                        Text(bodyText)
                            .font(.system(.body, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .padding(10)
                }
                .background(Color.primary.opacity(0.04))
                .clipShape(RoundedRectangle(cornerRadius: 8))

                if !store.availableActions.isEmpty {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("智能转换动作")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 6) {
                                ForEach(store.availableActions, id: \.id) { action in
                                    Button(action.title) {
                                        if let out = store.executeAction(actionId: action.id, copyResult: true) {
                                            actionPreviewOverride = out
                                        }
                                    }
                                    .buttonStyle(.bordered)
                                    .controlSize(.small)
                                    .help(action.description)
                                }
                            }
                        }
                    }
                }

                HStack(spacing: 8) {
                    TextField("添加备注（支持拼音/全文检索）...", text: $noteDraft)
                        .textFieldStyle(.roundedBorder)
                        .controlSize(.small)
                    Button("保存备注") {
                        store.updateNote(id: detail.id, note: noteDraft)
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                }

                HStack {
                    if let appName = detail.sourceAppName {
                        Label(appName, systemImage: "app")
                    }
                    Spacer()
                    Text("\(detail.charCount) chars · \(ByteCountFormatter.string(fromByteCount: Int64(detail.byteSize), countStyle: .file))")
                }
                .font(.caption)
                .foregroundStyle(.secondary)
            }
            .padding(14)
        } else {
            ContentUnavailableView(
                "暂无剪贴板记录",
                systemImage: "doc.on.clipboard",
                description: Text("复制任意文本、链接、图片或文件后将实时出现在这里")
            )
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private var footerBar: some View {
        HStack {
            Text(store.statusMessage)
                .font(.caption)
                .foregroundStyle(.secondary)
            Spacer()
            Text("⌥V 唤起 · ↑↓ 切换 · ⏎ 粘贴 · ⇧⏎ 纯文本 · Esc 关闭")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 7)
    }

    private func syncNoteDraft() {
        noteDraft = store.selectedDetail?.note ?? ""
    }
}

private struct ClipboardRowView: View {
    let item: FfiClipboardSummary
    let thumbnail: NSImage?

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            if let thumbnail {
                Image(nsImage: thumbnail)
                    .resizable()
                    .scaledToFill()
                    .frame(width: 40, height: 40)
                    .clipShape(RoundedRectangle(cornerRadius: 6))
            }

            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 5) {
                    Text(kindLabel(item.kind))
                        .font(.system(size: 10, weight: .semibold))
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(Color.accentColor.opacity(0.18))
                        .clipShape(RoundedRectangle(cornerRadius: 4))

                    if let app = item.sourceAppName {
                        Text(app)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }

                    Spacer()

                    if item.pinned {
                        Image(systemName: "pin.fill")
                            .font(.caption2)
                            .foregroundStyle(.orange)
                    }
                    if item.favorited {
                        Image(systemName: "star.fill")
                            .font(.caption2)
                            .foregroundStyle(.yellow)
                    }
                }

                Text(item.previewText)
                    .font(.system(size: 13))
                    .lineLimit(2)

                if let note = item.note, !note.isEmpty {
                    Text("备注: \(note)")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
        }
        .padding(.vertical, 4)
    }

    private func kindLabel(_ kind: FfiContentKind) -> String {
        switch kind {
        case .text: return "TEXT"
        case .html: return "HTML"
        case .rtf: return "RTF"
        case .image: return "IMG"
        case .file: return "FILE"
        case .link: return "LINK"
        case .color: return "COLOR"
        }
    }
}
#endif
