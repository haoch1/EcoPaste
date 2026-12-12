//go:build windows

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/haoch1/EcoPaste/internal/database"
	"golang.org/x/sys/windows"
)

// Exercise the packaged GUI, not a specially built test binary. This starts
// the actual clipboard listener, so only run on a disposable hosted desktop.
func TestPackagedWindows(t *testing.T) {
	if runtime.GOARCH != "amd64" || os.Getenv("GITHUB_ACTIONS") != "true" ||
		os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("ECOPASTE_TEST_BINARY") != "1" {
		t.Skip("仅在 GitHub 托管的 Windows x64 打包任务验证成品")
	}

	root := filepath.Join(t.TempDir(), "测试程序 EcoPaste")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "EcoPaste.exe")
	binary, err := os.ReadFile("../../dist/x64/EcoPaste.exe")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, binary, 0700); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	local := filepath.Join(t.TempDir(), "应用数据 Local")
	t.Setenv("LOCALAPPDATA", local)
	dbPath := filepath.Join(local, "EcoPaste", "2.0", "ecopaste.db")

	runPackaged(t, exe, work, false)
	// Check the header before database.Open, which can create an empty DB.
	f, err := os.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var header [16]byte
	_, err = io.ReadFull(f, header[:])
	f.Close()
	if err != nil || string(header[:]) != "SQLite format 3\x00" {
		t.Fatal("本地数据目录缺少有效的 SQLite 文件", err)
	}
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	text := "EcoPaste 成品重启测试"
	id, _, insertErr := db.Upsert(t.Context(), &database.Item{Kind: database.KindText, Content: text, SearchText: &text, Summary: &text})
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if insertErr != nil {
		t.Fatal(insertErr)
	}

	runPackaged(t, exe, work, true)
	if _, err := os.Stat(filepath.Join(work, "ecopaste.db")); !os.IsNotExist(err) {
		t.Fatal("程序不应在工作目录写数据库", err)
	}
	db, err = database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	item, err := db.FindByID(t.Context(), id)
	if err != nil || item == nil || item.Content != text {
		t.Fatal("重新启动后无法读回测试记录", err)
	}
}

// NSGo v0.5.0 uses two top-level NsgoWindow HWNDs: a hidden primary
// with WS_CAPTION, and the WS_POPUP clipboard panel. Closing only the
// panel leaves the tray process running. Target only our own child PID.
func runPackaged(t *testing.T, exe, work string, background bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	cmd := exec.CommandContext(ctx, exe)
	if background {
		cmd.Args = append(cmd.Args, "--background")
	}
	cmd.Dir = work
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	defer func() { cancel(); <-done }()

	user := windows.NewLazySystemDLL("user32.dll")
	find := user.NewProc("FindWindowExW")
	style := user.NewProc("GetWindowLongW")
	post := user.NewProc("PostMessageW")
	class, _ := windows.UTF16PtrFromString("NsgoWindow")
	const wsCaption = 0x00c00000
	const wsPopup = 0x80000000
	const wmClose = 0x0010
	poll := time.NewTicker(50 * time.Millisecond)
	defer poll.Stop()
	handoff := false
	for {
		select {
		case err := <-done:
			t.Fatalf("成品过早退出: %v", err)
		case <-ctx.Done():
			t.Fatal("等待根窗口和主面板超时")
		case <-poll.C:
		}
		var root, panel, hwnd uintptr
		for ctx.Err() == nil {
			hwnd, _, _ = find.Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0)
			if hwnd == 0 {
				break
			}
			var pid uint32
			windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
			if pid != uint32(cmd.Process.Pid) {
				continue
			}
			bits, _, _ := style.Call(hwnd, ^uintptr(15)) // GWL_STYLE = -16
			if bits&wsCaption == wsCaption {
				root = hwnd
			} else if bits&wsPopup != 0 {
				panel = hwnd
			}
		}
		if root != 0 && background && !handoff {
			if panel != 0 && windows.IsWindowVisible(windows.HWND(panel)) {
				t.Fatal("后台启动意外显示面板")
			}
			other := exec.CommandContext(ctx, exe)
			other.Dir = work
			if err := other.Run(); err != nil {
				t.Fatal("第二次启动应唤回原进程", err)
			}
			handoff = true
			continue
		}
		if root == 0 || panel == 0 || !windows.IsWindowVisible(windows.HWND(panel)) {
			continue
		}
		t.Logf("已启动成品，根窗口 %#x，面板 %#x，二次唤回 %v", root, panel, handoff)
		if ok, _, err := post.Call(root, wmClose, 0, 0); ok == 0 {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal("成品未正常退出", err)
		}
		return
	}
}
