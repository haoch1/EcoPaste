package native

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/haoch1/EcoPaste/internal/clipboard"
	"golang.org/x/sys/windows"
)

var (
	gdi          = windows.NewLazySystemDLL("gdi32.dll")
	extract      = shell.NewProc("ExtractIconExW")
	drawIcon     = user.NewProc("DrawIconEx")
	destroyIcon  = user.NewProc("DestroyIcon")
	createDC     = gdi.NewProc("CreateCompatibleDC")
	createDIB    = gdi.NewProc("CreateDIBSection")
	selectObject = gdi.NewProc("SelectObject")
	deleteObject = gdi.NewProc("DeleteObject")
	deleteDC     = gdi.NewProc("DeleteDC")
	flush        = gdi.NewProc("GdiFlush")
	sourceCache  = map[string]string{}
	cacheMu      sync.Mutex
)

// SourceInfo resolves a source executable to its basename and cached PNG icon.
func SourceInfo(path string) clipboard.Source {
	if path == "" {
		return clipboard.Source{}
	}
	name := filepath.Base(path)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	icon, ok := sourceCache[path]
	if !ok {
		if len(sourceCache) >= 128 {
			clear(sourceCache)
		}
		if !strings.HasPrefix(path, "\\\\") {
			icon = appIcon(path)
		}
		sourceCache[path] = icon
	}
	return clipboard.Source{Name: name, Icon: icon}
}

// Draw only the actual source application's icon, never a copied file.
func appIcon(path string) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	var icon uintptr
	extract.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&icon)), 0, 1)
	if icon == 0 {
		return ""
	}
	defer destroyIcon.Call(icon)
	dc, _, _ := createDC.Call(0)
	if dc == 0 {
		return ""
	}
	defer deleteDC.Call(dc)
	const n = 32
	header := [10]int32{40, n, -n, 32<<16 | 1}
	var pixels uintptr
	bmp, _, _ := createDIB.Call(dc, uintptr(unsafe.Pointer(&header[0])), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bmp == 0 {
		return ""
	}
	defer deleteObject.Call(bmp)
	prev, _, _ := selectObject.Call(dc, bmp)
	defer selectObject.Call(dc, prev)
	if ok, _, _ := drawIcon.Call(dc, 0, 0, icon, n, n, 0, 0, 3); ok == 0 {
		return ""
	}
	flush.Call()
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	moveMemory.Call(uintptr(unsafe.Pointer(&img.Pix[0])), pixels, n*n*4)
	visible := false
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
		visible = visible || img.Pix[i+3] != 0
	}
	if !visible {
		return ""
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}
