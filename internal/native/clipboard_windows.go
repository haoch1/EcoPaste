//go:build windows

package native

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/png"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/haoch1/EcoPaste/internal/capture"
	"github.com/haoch1/EcoPaste/internal/clipboard"
	"github.com/haoch1/EcoPaste/internal/sourceapp"
	"golang.org/x/sys/windows"
)

const (
	cfDIB     = 8
	cfUnicode = 13
	cfDrop    = 15
	cfDIBV5   = 17
)

var (
	register   = user.NewProc("RegisterClipboardFormatW")
	open       = user.NewProc("OpenClipboard")
	closeClip  = user.NewProc("CloseClipboard")
	owner      = user.NewProc("GetClipboardOwner")
	empty      = user.NewProc("EmptyClipboard")
	available  = user.NewProc("IsClipboardFormatAvailable")
	getData    = user.NewProc("GetClipboardData")
	setData    = user.NewProc("SetClipboardData")
	sequence   = user.NewProc("GetClipboardSequenceNumber")
	alloc      = kernel.NewProc("GlobalAlloc")
	free       = kernel.NewProc("GlobalFree")
	lock       = kernel.NewProc("GlobalLock")
	unlock     = kernel.NewProc("GlobalUnlock")
	size       = kernel.NewProc("GlobalSize")
	moveMemory = kernel.NewProc("RtlMoveMemory")
	cfPNG      = format("PNG")
	cfHTML     = format("HTML Format")
	cfRTF      = format("Rich Text Format")
	cfSkip     = format("ExcludeClipboardContentFromMonitorProcessing")
	cfIgnore   = format("Clipboard Viewer Ignore")
	cfHistory  = format("CanIncludeInClipboardHistory")
	cfSelf     = format("EcoPaste.Win32.Write.v2")
	ErrBusy    = errors.New("剪贴板正被占用，请重试")
	ErrChanged = errors.New("其他应用已更新剪贴板，操作已取消")
	ErrWrite   = errors.New("无法写入剪贴板")
)

func format(name string) uintptr {
	p, _ := windows.UTF16PtrFromString(name)
	id, _, _ := register.Call(uintptr(unsafe.Pointer(p)))
	return id
}
func has(id uintptr) bool {
	if id == 0 {
		return false
	}
	r, _, _ := available.Call(id)
	return r != 0
}
func Sequence() uint32 { n, _, _ := sequence.Call(); return uint32(n) }

// Windows binds OpenClipboard to the calling OS thread.
func withClipboard(hwnd uintptr, fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for i := 0; i < 8; i++ {
		if ok, _, _ := open.Call(hwnd); ok != 0 {
			defer closeClip.Call()
			return fn()
		}
		time.Sleep(time.Duration(2+i*3) * time.Millisecond)
	}
	return ErrBusy
}

func readMemory(id uintptr, limit int) ([]byte, error) {
	h, _, _ := getData.Call(id)
	if h == 0 {
		return nil, ErrBusy
	}
	n, _, _ := size.Call(h)
	if n == 0 {
		return nil, ErrBusy
	}
	if n > uintptr(limit) {
		return nil, clipboard.ErrTooLarge
	}
	address, _, _ := lock.Call(h)
	if address == 0 {
		return nil, ErrBusy
	}
	defer unlock.Call(h)
	data := make([]byte, int(n))
	moveMemory.Call(uintptr(unsafe.Pointer(&data[0])), address, n)
	return data, nil
}

// DROPFILES uses a byte offset followed by a double-NUL-terminated list.
// Walk it once after CloseClipboard. DragQueryFileW by index would rescan
// the preceding names for each file in a large Explorer selection.
func decodeDrop(data []byte) ([]string, error) {
	if len(data) < 20 {
		return nil, clipboard.ErrCorrupt
	}
	start := int(le.Uint32(data))
	if start < 20 || start >= len(data) {
		return nil, clipboard.ErrCorrupt
	}
	step := 1
	if le.Uint32(data[16:]) != 0 {
		step = 2
	}
	var paths []string
	for i := start; i+step <= len(data); i += step {
		if i-start > 32767*step {
			return nil, clipboard.ErrTooLarge
		}
		if data[i] != 0 || step == 2 && data[i+1] != 0 {
			continue
		}
		if i == start {
			if len(paths) > 0 {
				return paths, nil
			}
			break
		}
		if len(paths) == 65536 {
			return nil, clipboard.ErrTooLarge
		}
		if step == 2 {
			paths = append(paths, parseText(data[start:i]))
		} else {
			// Older sources use the current Windows ANSI code page.
			buf := make([]uint16, i-start)
			const mbErrInvalidChars = 8
			n, err := windows.MultiByteToWideChar(0, mbErrInvalidChars, &data[start], int32(i-start), &buf[0], int32(len(buf)))
			if err != nil {
				return nil, clipboard.ErrCorrupt
			}
			paths = append(paths, windows.UTF16ToString(buf[:n]))
		}
		start = i + step
	}
	return nil, clipboard.ErrCorrupt
}

func parseText(data []byte) string {
	// Decode directly into UTF-8. A large clipboard should not require
	// separate UTF-16 and UTF-32 copies of the entire document.
	var text strings.Builder
	text.Grow(len(data) / 2)
	for len(data) >= 2 {
		u := rune(le.Uint16(data))
		if u == 0 {
			break
		}
		data = data[2:]
		if utf16.IsSurrogate(u) && len(data) >= 2 {
			if r := utf16.DecodeRune(u, rune(le.Uint16(data))); r != '\uFFFD' {
				u = r
				data = data[2:]
			}
		}
		text.WriteRune(u)
	}
	return text.String()
}

func excluded() bool {
	if cfSkip == 0 || cfHistory == 0 || has(cfSelf) || has(cfSkip) || has(cfIgnore) {
		return true
	}
	if has(cfHistory) {
		b, e := readMemory(cfHistory, 64)
		if e != nil || len(b) < 4 || le.Uint32(b) != 1 {
			return true
		}
	}
	return false
}

// GlobalSize can include uninitialized allocation padding. Do not save it
// along with rich text or let it defeat deduplication of identical images.
func richBytes(data []byte) []byte {
	if i := bytes.IndexByte(data, 0); i >= 0 {
		return data[:i:i]
	}
	return data
}

func pngBytes(data []byte) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || !clipboard.ValidSize(cfg.Width, cfg.Height) {
		return nil, clipboard.ErrImage
	}
	for i := 8; i+12 <= len(data); {
		size := binary.BigEndian.Uint32(data[i:])
		if size > uint32(len(data)-i-12) {
			break
		}
		if size == 0 && string(data[i+4:i+8]) == "IEND" {
			return data[: i+12 : i+12], nil
		}
		i += int(size) + 12
	}
	return nil, clipboard.ErrImage
}

// Rich formats are optional, and are only useful alongside usable plain
// text. Prefer the configured format when both cannot fit in the budget.
func readRich(id uintptr, limit int) []byte {
	if limit <= 0 || !has(id) {
		return nil
	}
	raw, _ := readMemory(id, limit)
	if len(raw) == 0 || raw[0] == 0 {
		return nil
	}
	return raw
}

func readImage() (encoded, bitmap []byte, err error) {
	for _, id := range [...]uintptr{cfPNG, cfDIBV5, cfDIB} {
		if !has(id) {
			continue
		}
		var raw []byte
		raw, err = readMemory(id, clipboard.MaxBytes)
		if err != nil {
			continue
		}
		if id == cfPNG {
			return raw, nil, nil
		}
		return nil, raw, nil
	}
	return nil, nil, err
}

// CaptureBuffer owns the selected format's bytes. No handle or pointer into
// the Windows clipboard survives CloseClipboard.
type CaptureBuffer struct {
	Sequence                uint32
	process                 string
	bitmap, text, drop, png []byte
	rich                    clipboard.Rich
}

func (b CaptureBuffer) Bytes() int {
	return len(b.bitmap) + len(b.text) + len(b.drop) + len(b.png) + len(b.rich.HTML) + len(b.rich.RTF)
}

// ReadClipboard holds the OS lock only for policy checks and copying bytes.
func ReadClipboard(order []capture.Kind, policy *sourceapp.Policy) (b CaptureBuffer, err error) {
	order = capture.NormalizeOrder(order)
	err = withClipboard(0, func() error {
		// Delayed rendering can change the sequence during GetClipboardData.
		defer func() { b.Sequence = Sequence() }()
		if excluded() {
			return nil
		}
		hwnd, _, _ := owner.Call()
		b.process = sourcePath(windows.HWND(hwnd))
		if b.process != "" && policy.BlocksCapture(filepath.Base(b.process)) {
			return nil
		}
		var e error
		var emptyText bool
		for _, kind := range order {
			switch kind {
			case capture.Files:
				if !has(cfDrop) {
					continue
				}
				b.drop, e = readMemory(cfDrop, clipboard.MaxBytes)
			case capture.Image:
				b.png, b.bitmap, e = readImage()
				if e == nil && b.png == nil && b.bitmap == nil {
					continue
				}
			case capture.HTML, capture.RTF, capture.Text:
				if emptyText || !has(cfUnicode) {
					continue
				}
				switch kind {
				case capture.HTML:
					b.rich.HTML = readRich(cfHTML, clipboard.MaxBytes)
					if len(b.rich.HTML) == 0 {
						continue
					}
					b.rich.RTF = readRich(cfRTF, clipboard.MaxBytes-len(b.rich.HTML))
				case capture.RTF:
					b.rich.RTF = readRich(cfRTF, clipboard.MaxBytes)
					if len(b.rich.RTF) == 0 {
						continue
					}
					b.rich.HTML = readRich(cfHTML, clipboard.MaxBytes-len(b.rich.RTF))
				}
				b.text, e = readMemory(cfUnicode, clipboard.MaxBytes)
				if e == nil && (len(b.text) < 2 || le.Uint16(b.text) == 0) {
					// Some applications publish an empty text placeholder
					// alongside a real image or file selection.
					b.text, b.rich, emptyText = nil, clipboard.Rich{}, true
					continue
				}
			}
			return e
		}
		return nil
	})
	if err != nil {
		return CaptureBuffer{}, err
	}
	return b, nil
}

// Decode runs on the ordered storage worker, never on the listener.
func (b CaptureBuffer) Decode() (p clipboard.Payload, source clipboard.Source, err error) {
	switch {
	case b.drop != nil:
		p.Files, err = decodeDrop(b.drop)
	case b.text != nil:
		p.Text = parseText(b.text)
		p.HTML, p.RTF = richBytes(b.rich.HTML), richBytes(b.rich.RTF)
	case b.png != nil:
		p.PNG, err = pngBytes(b.png)
	case b.bitmap != nil:
		p.PNG, err = decodeDIB(b.bitmap)
	}
	if err == nil && (p.Text != "" || len(p.Files) > 0 || len(p.PNG) > 0) {
		source = SourceInfo(b.process)
	}
	return
}

func encodeWide(s string) ([]byte, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return nil, err
	}
	b := make([]byte, len(u)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return b, nil
}

func encodeDrop(paths []string) ([]byte, error) {
	b := make([]byte, 20)
	le.PutUint32(b, 20)
	le.PutUint32(b[16:], 1)
	for _, path := range paths {
		data, err := encodeWide(path)
		if err != nil {
			return nil, err
		}
		b = append(b, data...)
	}
	return append(b, 0, 0), nil
}

type entry struct {
	id     uintptr
	data   []byte
	handle uintptr
}

func entries(p clipboard.Payload) ([]entry, error) {
	var out []entry
	add := func(id uintptr, b []byte) {
		if len(b) > 0 {
			out = append(out, entry{id: id, data: b})
		}
	}
	switch {
	case len(p.Files) > 0:
		b, e := encodeDrop(p.Files)
		if e != nil {
			return nil, e
		}
		add(cfDrop, b)
	case len(p.PNG) > 0:
		dib, err := encodeDIB(p.PNG)
		if err != nil {
			return nil, err
		}
		add(cfPNG, p.PNG)
		add(cfDIB, dib)
	case p.Text != "":
		b, e := encodeWide(p.Text)
		if e != nil {
			return nil, e
		}
		add(cfUnicode, b)
		for _, f := range []struct {
			id   uintptr
			data []byte
		}{{cfHTML, p.HTML}, {cfRTF, p.RTF}} {
			if len(f.data) > 0 {
				add(f.id, append(bytes.TrimRight(f.data, "\x00"), 0))
			}
		}
	default:
		return nil, clipboard.ErrCorrupt
	}
	add(cfSelf, []byte{1, 0, 0, 0})
	return out, nil
}

// All conversions and HGLOBAL allocations finish before EmptyClipboard.
// On success Windows takes ownership of each handle passed to SetClipboardData.
func Write(hwnd uintptr, p clipboard.Payload, expected uint32) (uint32, error) {
	if hwnd == 0 {
		return 0, ErrWrite
	}
	items, err := entries(p)
	if err != nil {
		return 0, err
	}
	return writeEntries(hwnd, items, expected)
}

func writeEntries(hwnd uintptr, items []entry, expected uint32) (uint32, error) {
	defer func() {
		for _, it := range items {
			if it.handle != 0 {
				free.Call(it.handle)
			}
		}
	}()
	for i := range items {
		it := &items[i]
		if it.id == 0 {
			return 0, ErrWrite
		}
		n := uintptr(len(it.data))
		it.handle, _, _ = alloc.Call(0x0042, n)
		if it.handle == 0 {
			return 0, ErrWrite
		}
		ptr, _, _ := lock.Call(it.handle)
		if ptr == 0 {
			return 0, ErrWrite
		}
		moveMemory.Call(ptr, uintptr(unsafe.Pointer(&it.data[0])), n)
		unlock.Call(it.handle)
	}
	var seq uint32
	err := withClipboard(hwnd, func() error {
		// A user may copy again while a large image is being prepared.
		// Compare under the clipboard lock, before clearing anything.
		if Sequence() != expected {
			return ErrChanged
		}
		if ok, _, _ := empty.Call(); ok == 0 {
			return ErrWrite
		}
		for i := range items {
			it := &items[i]
			if ok, _, _ := setData.Call(it.id, it.handle); ok == 0 {
				return ErrWrite
			}
			it.handle = 0
		}
		seq = Sequence()
		return nil
	})
	return seq, err
}
