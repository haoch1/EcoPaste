//go:build windows

package native

import (
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	foreground = user.NewProc("SetForegroundWindow")
	sendInput  = user.NewProc("SendInput")
	asyncKey   = user.NewProc("GetAsyncKeyState")
	eventHook  = user.NewProc("SetWinEventHook")
	unhook     = user.NewProc("UnhookWinEvent")
	lastTarget atomic.Pointer[Target]
)

type Target struct {
	hwnd windows.HWND
	pid  uint32
}

// The tray and this app are transient. A desktop click or a target that
// can no longer be inspected must not resurrect the previous editor.
func inspectTarget(hwnd windows.HWND) (target Target, transient bool) {
	if hwnd == 0 || !windows.IsWindowVisible(hwnd) {
		return Target{}, false
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid == 0 {
		return Target{}, false
	}
	if pid == windows.GetCurrentProcessId() {
		return Target{}, true
	}
	var class [128]uint16
	if n, _ := windows.GetClassName(hwnd, &class[0], int32(len(class))); n == 0 {
		return Target{}, false
	}
	switch windows.UTF16ToString(class[:]) {
	case "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "NotifyIconOverflowWindow", "TopLevelWindowForOverflowXamlIsland":
		return Target{}, true
	case "Progman", "WorkerW":
		return Target{}, false
	}
	return Target{hwnd, pid}, false
}

func remember(hwnd windows.HWND) {
	if t, transient := inspectTarget(hwnd); !transient {
		lastTarget.Store(&t)
	}
}

// Track foreground changes, including when the pinned panel is clicked
// from a different app. No window titles or user-entered text are read.
func watchFocus() func() {
	remember(windows.GetForegroundWindow())
	callback := windows.NewCallback(func(_ uintptr, _ uint32, hwnd uintptr, _ int32, _ int32, _ uint32, _ uint32) uintptr {
		remember(windows.HWND(hwnd))
		return 0
	})
	const eventSystemForeground = 3
	handle, _, _ := eventHook.Call(eventSystemForeground, eventSystemForeground, 0, callback, 0, 0, 2)
	return func() {
		if handle != 0 {
			unhook.Call(handle)
		}
	}
}

func Previous() Target {
	if t := lastTarget.Load(); t != nil {
		return *t
	}
	return Target{}
}

func RememberCurrent() { remember(windows.GetForegroundWindow()) }

type keyboardInput struct {
	Kind        uint32
	_           uint32
	Key, Scan   uint16
	Flags, Time uint32
	Extra       uintptr
	_           [8]byte
}

func modifiersDown() bool {
	for _, vk := range []uintptr{0x10, 0x11, 0x12, 0x5b, 0x5c} {
		if down, _, _ := asyncKey.Call(vk); down&0x8000 != 0 {
			return true
		}
	}
	return false
}

// Never send Ctrl+V to another process if the original target disappeared,
// focus changed, or the clipboard was overwritten during the handoff.
func (t Target) Paste(panel uintptr, seq uint32) bool {
	if panel == 0 || seq == 0 || t.hwnd == 0 || Sequence() != seq {
		return false
	}
	if current, _ := inspectTarget(t.hwnd); current != t {
		return false
	}
	active := windows.GetForegroundWindow()
	if uintptr(active) != panel && active != t.hwnd {
		return false
	}
	if active != t.hwnd {
		foreground.Call(uintptr(t.hwnd))
	}
	for range 40 {
		if Sequence() != seq {
			return false
		}
		active = windows.GetForegroundWindow()
		if active == t.hwnd && !modifiersDown() {
			if current, _ := inspectTarget(active); t != current || windows.GetForegroundWindow() != active || Sequence() != seq {
				return false
			}
			const ctrl = 0x11
			const up = 2
			inputs := [...]keyboardInput{
				{Kind: 1, Key: ctrl}, {Kind: 1, Key: 'V'}, {Kind: 1, Key: 'V', Flags: up}, {Kind: 1, Key: ctrl, Flags: up},
			}
			n, _, _ := sendInput.Call(4, uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
			return n == 4
		}
		if active != 0 && active != t.hwnd && uintptr(active) != panel {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func sourcePath(hwnd windows.HWND) string {
	if hwnd == 0 {
		hwnd = windows.GetForegroundWindow()
	}
	var pid uint32
	windows.GetWindowThreadProcessId(hwnd, &pid)
	return processPath(pid)
}

// ForegroundApp matches the executable IDs used by the wake exclusion list.
func ForegroundApp() string {
	var pid uint32
	windows.GetWindowThreadProcessId(windows.GetForegroundWindow(), &pid)
	if pid == windows.GetCurrentProcessId() {
		return ""
	}
	if path := processPath(pid); path != "" {
		return strings.ToLower(filepath.Base(path))
	}
	return ""
}

func processPath(pid uint32) string {
	if pid == 0 {
		return ""
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(proc)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func Dialog(msg string) {
	title, _ := windows.UTF16PtrFromString("EcoPaste")
	text, _ := windows.UTF16PtrFromString(msg)
	windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)
}

// Confirm defaults to Cancel. Dismissing the window or a failed dialog
// must never authorize the operation.
func Confirm(title, detail string) bool {
	caption, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return false
	}
	text, err := windows.UTF16PtrFromString(detail)
	if err != nil {
		return false
	}
	selection, err := windows.MessageBox(0, text, caption, windows.MB_OKCANCEL|windows.MB_DEFBUTTON2|windows.MB_ICONWARNING|windows.MB_SETFOREGROUND)
	const idOK = 1
	return err == nil && selection == idOK
}

// One capture service per interactive Windows session, including portable copies.
func SingleInstance() (func(), error) {
	name, _ := windows.UTF16PtrFromString("Local\\haoch1.EcoPaste.NSGo")
	handle, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return nil, errors.New("EcoPaste 已在运行，请使用 Alt+Q 唤起。")
		}
		return nil, err
	}
	return func() { windows.CloseHandle(handle) }, nil
}
