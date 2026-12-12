package app

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/haoch1/EcoPaste/internal/backup"
	"github.com/haoch1/EcoPaste/internal/i18n"
	"github.com/nsgo-dev/nsgo/core"
)

// The native picker and the background operation both belong to this window.
// A prompt is cancellable, so it must not leave busy set while waiting.
func (w *preferencesWindow) beginBackup() bool {
	if w.busy.GetUntracked() || w.sheet.GetUntracked() != nil || w.app.ctx.Err() != nil {
		return false
	}
	w.busy.Set(true)
	w.message.Set("")
	return true
}

func (w *preferencesWindow) exportBackup() {
	if !w.beginBackup() {
		return
	}
	w.scope.PickDirectories(core.PickDirectoriesOptions{
		Title: i18n.T(i18n.BackupExportPanelTitle), Button: tr("选择文件夹", "Choose Folder"),
	}, func(dirs []core.Directory, err error) {
		w.busy.Set(false)
		if err != nil || (len(dirs) > 0 && !filepath.IsAbs(dirs[0].Path)) {
			w.message.Set(tr("无法访问所选文件夹", "Cannot access the selected folder"))
			return
		}
		if len(dirs) == 0 {
			return
		}
		dir := dirs[0].Path
		w.sheet.Set(&prompt{
			title: i18n.T(i18n.BackupExportTitle),
			detail: tr("备份包含历史记录、分组和图片。普通文件只保存路径。输入密码加密备份，留空则不加密。",
				"Includes history, groups, images and file paths. Enter a password to encrypt the backup, or leave it blank."),
			field: tr("备份密码（可选）", "Password (optional)"), masked: true,
			button: tr("继续", "Continue"),
			accept: func(password string) { w.confirmBackup(dir, password, false) },
		})
	})
}

func (w *preferencesWindow) confirmBackup(dir, password string, mismatch bool) {
	req := &prompt{title: i18n.T(i18n.BackupUnencryptedTitle), button: i18n.T(i18n.BackupUnencryptedConfirm),
		detail: tr("任何拿到此文件的人都能读取你的剪贴板历史。", "Anyone with this file can read your clipboard history.")}
	if password != "" {
		req.title = tr("确认备份密码", "Confirm Password")
		req.detail = tr("请妥善保存密码。忘记密码后无法恢复备份。", "Keep this password safe. A lost password cannot be recovered.")
		if mismatch {
			req.detail = tr("两次密码不一致，请重新确认。", "Passwords do not match. Try again.")
		}
		req.field = tr("再次输入密码", "Repeat password")
		req.masked, req.required = true, true
		req.button = tr("加密导出", "Encrypt and Export")
	}
	req.accept = func(confirm string) {
		if password != confirm {
			w.confirmBackup(dir, password, true)
			return
		}
		name := "EcoPaste-" + time.Now().Format("20060102-150405.000") + "." + backup.Extension
		w.runBackup(filepath.Join(dir, name), password, false)
	}
	// Mount a fresh input after the preceding modal has been dismissed.
	w.scope.Post(func() {
		if !w.busy.GetUntracked() && w.sheet.GetUntracked() == nil {
			w.sheet.Set(req)
		}
	})
}

func (w *preferencesWindow) importBackup() {
	if !w.beginBackup() {
		return
	}
	w.scope.PickFiles(core.PickFilesOptions{
		Title: i18n.T(i18n.BackupImportPanelTitle), Types: []string{"." + backup.Extension},
		TypesName: tr("EcoPaste 备份", "EcoPaste Backup"),
	}, func(files []core.File, err error) {
		if err != nil || (len(files) > 0 && !filepath.IsAbs(files[0].Path)) {
			w.busy.Set(false)
			w.message.Set(tr("无法访问所选文件", "Cannot access the selected file"))
			return
		}
		if len(files) == 0 {
			w.busy.Set(false)
			return
		}
		path := files[0].Path
		w.message.Set(i18n.T(i18n.NoticeBackupImporting))
		w.app.jobs.Go(func() {
			protected, err := backup.IsEncrypted(path)
			w.scope.Post(func() {
				w.busy.Set(false)
				w.message.Set("")
				if err != nil {
					w.message.Set(backupMessage(err, true))
					return
				}
				req := &prompt{
					title: i18n.T(i18n.BackupImportTitle), button: i18n.T(i18n.BackupImportMerge),
					detail: tr("只添加缺少的记录、分组和图片。现有记录、设置和应用权限保持不变。",
						"Only missing items, groups and images are added. Existing history, settings and app permissions are kept."),
					accept: func(password string) { w.runBackup(path, password, true) },
				}
				if protected {
					req.field = i18n.T(i18n.BackupPasswordField)
					req.masked, req.required = true, true
				}
				w.sheet.Set(req)
			})
		})
	})
}

func (w *preferencesWindow) runBackup(path, password string, importing bool) {
	if !w.beginBackup() {
		return
	}
	op, progress := backup.Export, i18n.NoticeBackupExporting
	if importing {
		op, progress = backup.Import, i18n.NoticeBackupMerging
	}
	w.message.Set(i18n.T(progress))
	a := w.app
	a.jobs.Go(func() {
		err := op(a.ctx, a.store, a.root, path, password)
		if a.ctx.Err() != nil {
			return
		}
		w.scope.Post(func() {
			w.busy.Set(false)
			if err != nil {
				w.message.Set(backupMessage(err, importing))
				return
			}
			if !importing {
				w.message.Set(i18n.T(i18n.BackupExportedTitle) + " · " + filepath.Base(path))
				return
			}
			w.message.Set(i18n.T(i18n.BackupMergedTitle))
			w.loadCounts()
			a.panel.refreshGroups()
			a.panel.reload(true)
		})
	})
}

// Filesystem and SQLite errors may include private paths or clipboard values.
// Allow only fixed translations into the UI.
func backupMessage(err error, importing bool) string {
	for _, key := range []i18n.Key{i18n.BackupInvalidFile, i18n.BackupInvalidHeader, i18n.BackupWrongPassword, i18n.BackupPasswordMissing, i18n.BackupLimitExceeded} {
		if text := i18n.T(key); err.Error() == text {
			return text
		}
	}
	switch {
	case errors.Is(err, os.ErrPermission):
		return tr("访问被拒绝，请检查文件或目录权限", "Access denied. Check file and folder permissions.")
	case errors.Is(err, os.ErrExist):
		return tr("同名备份已存在，请重新导出", "A backup with this name already exists. Export again.")
	case importing:
		return tr("导入失败，请检查 Windows 版备份是否完整及磁盘空间是否充足", "Import failed. Check the Windows backup and available disk space.")
	default:
		return tr("导出失败，请检查图片是否完整及磁盘空间是否充足", "Export failed. Check the stored images and available disk space.")
	}
}
