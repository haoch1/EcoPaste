//go:build windows

package native

import (
	"context"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user            = windows.NewLazySystemDLL("user32.dll")
	kernel          = windows.NewLazySystemDLL("kernel32.dll")
	shell           = windows.NewLazySystemDLL("shell32.dll")
	createWindow    = user.NewProc("CreateWindowExW")
	destroyWindow   = user.NewProc("DestroyWindow")
	listen          = user.NewProc("AddClipboardFormatListener")
	unlisten        = user.NewProc("RemoveClipboardFormatListener")
	getMessage      = user.NewProc("GetMessageW")
	dispatchMessage = user.NewProc("DispatchMessageW")
	postThread      = user.NewProc("PostThreadMessageW")
)

type message struct {
	Window         uintptr
	Code           uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

const (
	wmClipboardUpdate = 0x031d
	wmQuit            = 0x0012
)

// The caller owns the message-only HWND and must stay on the creating
// thread until DestroyWindow. No top-level window is shown.
func messageWindow() (uintptr, error) {
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, ^uintptr(2), 0, 0, 0)
	if hwnd == 0 {
		return 0, err
	}
	return hwnd, nil
}

// Listen owns a message-only HWND on one Windows thread. Its message pump
// never waits for PNG encoders, SQLite, or the UI. Coalescing is safe: the
// Windows clipboard exposes only the most recent snapshot.
func Listen(ctx context.Context, changed chan<- struct{}) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hwnd, err := messageWindow()
	if err != nil {
		return err
	}
	defer destroyWindow.Call(hwnd)
	if ok, _, e := listen.Call(hwnd); ok == 0 {
		return e
	}
	defer unlisten.Call(hwnd)
	stopFocus := watchFocus()
	defer stopFocus()
	tid := windows.GetCurrentThreadId()
	stop := context.AfterFunc(ctx, func() { postThread.Call(uintptr(tid), wmQuit, 0, 0) })
	defer stop()
	for {
		var m message
		r, _, e := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		switch int32(r) {
		case -1:
			return e
		case 0:
			return nil
		}
		if m.Code == wmClipboardUpdate {
			select {
			case changed <- struct{}{}:
			default:
			}
		} else {
			dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}
