package native

import (
	"context"
	"errors"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unsafe"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"golang.org/x/sys/windows"
)

var (
	parseDisplayName = shell.NewProc("SHParseDisplayName")
	selectInExplorer = shell.NewProc("SHOpenFolderAndSelectItems")
)

// Only URLs handled by a browser or mail client may reach ShellExecute.
// In particular, paths, file: URLs and custom protocols are not commands.
func externalURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	invalid := errors.New("仅支持网页链接和电子邮件地址")
	if value == "" || len(value) > 32767 || strings.ContainsAny(value, "\"\\") || strings.IndexFunc(value, unicode.IsSpace) >= 0 {
		return "", invalid
	}
	u, err := url.Parse(value)
	if err != nil || u.User != nil {
		return "", invalid
	}
	switch u.Scheme {
	case "http", "https":
		if u.Hostname() == "" {
			return "", invalid
		}
	case "mailto":
		address, err := url.PathUnescape(u.Opaque)
		if err != nil {
			return "", invalid
		}
		if a, err := mail.ParseAddress(address); err != nil || a.Address != address {
			return "", invalid
		}
	default:
		return "", invalid
	}
	return u.String(), nil
}

func ExportURL(value string) error {
	raw, err := externalURL(value)
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(raw)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("open")
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
}

// OpenFolder is for app directories, never a generic "open this file" action.
func OpenFolder(path string) error {
	if !filepath.IsAbs(path) {
		return clipboard.ErrMissing
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return clipboard.ErrMissing
	}
	target, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("explore")
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
}

// RevealFile selects an item in its parent directory, including executables
// and shortcuts. Never pass the item itself to ShellExecute or a command line.
func RevealFile(path string) error {
	path = filepath.Clean(path)
	if err := clipboard.CheckFiles(context.Background(), []string{path}); err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	switch err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err {
	case nil, windows.Errno(windows.S_FALSE):
		defer windows.CoUninitialize()
	case windows.Errno(windows.RPC_E_CHANGED_MODE):
		// An existing apartment belongs to the caller.
	default:
		return err
	}
	var pidl unsafe.Pointer
	hr, _, _ := parseDisplayName.Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0)
	if int32(hr) < 0 || pidl == nil {
		return clipboard.ErrMissing
	}
	defer windows.CoTaskMemFree(pidl)
	// cidl=0 means pidl is a single absolute item to select in its parent.
	hr, _, _ = selectInExplorer.Call(uintptr(pidl), 0, 0, 0)
	if int32(hr) < 0 {
		return windows.Errno(uint32(hr))
	}
	return nil
}
