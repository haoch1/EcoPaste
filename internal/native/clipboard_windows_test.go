package native

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"
	"unsafe"

	"github.com/haoch1/EcoPaste/internal/clipboard"
)

func TestTextFormats(t *testing.T) {
	const text = "剪贴板 🍃\r\n一行"
	b, err := encodeWide(text)
	if err != nil || parseText(append(b, 'x', 0)) != text {
		t.Fatal("UTF-16 round trip or NUL terminator")
	}
	if got := parseText([]byte{0x00, 0xd8, 'A', 0, 0x00, 0xdc, 1}); got != "�A�" {
		t.Errorf("bad surrogate: %q", got)
	}
	if _, err := encodeWide("a\x00b"); err == nil {
		t.Fatal("embedded NUL accepted")
	}
	if string(richBytes([]byte("html\x00unused"))) != "html" {
		t.Fatal("unexpected padding in rich text")
	}
	if !privateApp("C:\\Program Files\\BitWarden.EXE") || privateApp("C:\\Editor\\my-keepass.exe") {
		t.Fatal("invalid private application match")
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && (unsafe.Sizeof(keyboardInput{}) != 40 || unsafe.Offsetof(keyboardInput{}.Key) != 8 || unsafe.Sizeof(message{}) != 48) {
		t.Fatal("unexpected Win32 ABI layout")
	}
}

func TestPNGAllocation(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	extra := append(slices.Clone(b.Bytes()), 'x', 0, 'z')
	raw, err := pngBytes(extra)
	if err != nil || !bytes.Equal(raw, b.Bytes()) {
		t.Fatal("PNG capture included allocation padding")
	}
	if _, err := pngBytes(b.Bytes()[:b.Len()-1]); err == nil {
		t.Fatal("truncated PNG accepted")
	}
}

// This test exclusively owns an ephemeral Windows runner's clipboard. Never
// exercise the desktop of a local developer or a self-hosted runner.
func TestSystemClipboard(t *testing.T) {
	if os.Getenv("CI") != "true" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Skip("仅在 GitHub 托管的 Windows runner 测试系统剪贴板")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hwnd, err := messageWindow()
	if err != nil {
		t.Fatal(err)
	}
	defer destroyWindow.Call(hwnd)
	changed := make(chan struct{}, 1)
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())
	go func() { done <- Listen(ctx, changed) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("listener did not exit after cancellation")
		}
	}()
	p := clipboard.Payload{Text: "测试 EcoPaste 🖊", Rich: clipboard.Rich{HTML: []byte("<b>示例</b>"), RTF: []byte("{\\rtf1 example}")}}
	// A write can precede AddClipboardFormatListener on the other thread.
	wait := time.After(3 * time.Second)
	for {
		if _, err := Write(hwnd, p, Sequence()); err != nil {
			t.Fatal(err)
		}
		select {
		case <-changed:
			goto listening
		case <-wait:
			t.Fatal("no clipboard change notification")
		case <-time.After(50 * time.Millisecond):
		}
	}
listening:
	expectEmpty := func() {
		t.Helper()
		port, _, err := Snapshot()
		if err != nil || port.Text != "" || len(port.Files)+len(port.PNG)+len(port.HTML)+len(port.RTF) != 0 {
			t.Fatal("private clip or self-write captured", err)
		}
	}
	expectEmpty()
	put := func(data clipboard.Payload, flag *entry) {
		t.Helper()
		items, err := entries(data)
		if err != nil {
			t.Fatal(err)
		}
		// Model an outside app by removing only our own marker.
		items = items[:len(items)-1]
		if flag != nil {
			items = append(items, *flag)
		}
		if _, err := writeEntries(hwnd, items, Sequence()); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []uintptr{cfSkip, cfIgnore, cfHistory} {
		put(p, &entry{id: id, data: []byte{0, 0, 0, 0}})
		expectEmpty()
	}
	put(p, &entry{id: cfHistory, data: []byte{1, 0, 0, 0}})
	got, _, err := Snapshot()
	if err != nil || got.Text != p.Text || !bytes.Equal(got.HTML, p.HTML) || !bytes.Equal(got.RTF, p.RTF) {
		t.Fatal("rich text round trip", err)
	}
	before := Sequence()
	if _, err := Write(hwnd, p, before-1); err != ErrChanged || Sequence() != before {
		t.Fatal("overwrote newer clipboard")
	}
	if _, err := Write(hwnd, clipboard.Payload{PNG: []byte("broken")}, before); err == nil || before != Sequence() {
		t.Fatal("malformed image changed clipboard")
	}
	files := []string{"C:\\资料\\报告 1.pdf", "C:\\文档\\图片.png"}
	put(clipboard.Payload{Files: files}, nil)
	got, _, err = Snapshot()
	if err != nil || !slices.Equal(got.Files, files) {
		t.Fatal("file names changed", err)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	put(clipboard.Payload{PNG: data.Bytes()}, nil)
	got, _, err = Snapshot()
	if err != nil || !bytes.Equal(got.PNG, data.Bytes()) {
		t.Fatal("PNG round trip", err)
	}
}
