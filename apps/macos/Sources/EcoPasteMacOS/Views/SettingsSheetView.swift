#if os(macOS)
import SwiftUI

struct SettingsSheetView: View {
    @Bindable var store: EcoPasteStore
    @Environment(\.dismiss) private var dismiss

    @State private var backupPath: String = NSHomeDirectory() + "/Desktop/ecopaste-backup.ecopastebak"
    @State private var backupPassword: String = ""
    @State private var syncDirPath: String = NSHomeDirectory() + "/Desktop/EcoPasteSync"
    @State private var syncPassphrase: String = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            HStack {
                Text("EcoPaste Next 设置与数据管理")
                    .font(.headline)
                Spacer()
                Button("完成") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }

            if let stats = store.stats {
                GroupBox("本地存储 (SQLite WAL + BLAKE3 CAS)") {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("活跃条目：\(stats.activeItemCount)（置顶 \(stats.pinnedItemCount) · 收藏 \(stats.favoritedItemCount)）")
                        Text("SQLite 数据库：\(ByteCountFormatter.string(fromByteCount: Int64(stats.dbSizeBytes), countStyle: .file))")
                        Text("CAS 去重对象：\(stats.casBlobCount) 个（\(ByteCountFormatter.string(fromByteCount: Int64(stats.casSizeBytes), countStyle: .file))）")
                        HStack {
                            Button("回收孤立 CAS 对象") { store.runCasGc() }
                            Button("清空未置顶历史", role: .destructive) { store.clearHistory() }
                        }
                        .padding(.top, 4)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(6)
                }
            }

            GroupBox("加密备份 (.ecopastebak · Argon2id + XChaCha20-Poly1305)") {
                VStack(alignment: .leading, spacing: 8) {
                    TextField("备份文件路径", text: $backupPath)
                    SecureField("加密密码", text: $backupPassword)
                    HStack {
                        Button("加密导出") {
                            store.exportBackup(to: backupPath, password: backupPassword)
                        }
                        .disabled(backupPassword.isEmpty)

                        Button("解密导入") {
                            store.importBackup(from: backupPath, password: backupPassword)
                        }
                        .disabled(backupPassword.isEmpty)
                    }
                }
                .padding(6)
            }

            GroupBox("端到端加密目录同步 (iCloud Drive / Syncthing / Dropbox)") {
                VStack(alignment: .leading, spacing: 8) {
                    TextField("同步目录路径", text: $syncDirPath)
                    SecureField("端到端同步口令", text: $syncPassphrase)
                    Button("立即双向同步 (HLC LWW)") {
                        store.syncDirectory(path: syncDirPath, passphrase: syncPassphrase)
                    }
                    .disabled(syncPassphrase.isEmpty)
                }
                .padding(6)
            }

            Text(store.statusMessage)
                .font(.caption)
                .foregroundStyle(.secondary)
        }
        .padding(18)
        .frame(width: 520)
    }
}
#endif
