package native

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	getClientRect      = user.NewProc("GetClientRect")
	setWindowRgn       = user.NewProc("SetWindowRgn")
	createRoundRectRgn = gdi.NewProc("CreateRoundRectRgn")
	combineRgn         = gdi.NewProc("CombineRgn")
)

// ClipPanel gives a single, draggable HWND two independent silhouettes.
// The gap is outside the input region, including with DWM Acrylic enabled.
func ClipPanel(hwnd uintptr, scale float32, bar, gap, radius int) bool {
	var rect windows.Rect
	if ok, _, _ := getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect))); ok == 0 || scale <= 0 || rect.Right <= 0 {
		return false
	}
	px := func(dip int) uintptr { return uintptr(math.Round(float64(scale) * float64(dip))) }
	h, top, diameter := px(bar), px(bar+gap), px(2*radius)
	if h == 0 || rect.Bottom <= 0 || uintptr(rect.Bottom) <= top+diameter {
		return false
	}
	right := uintptr(rect.Right) + 1
	nav, _, _ := createRoundRectRgn.Call(0, 0, right, h+1, h, h)
	if nav == 0 {
		return false
	}
	defer deleteObject.Call(nav)
	body, _, _ := createRoundRectRgn.Call(0, top, right, uintptr(rect.Bottom)+1, diameter, diameter)
	if body == 0 {
		return false
	}
	const rgnOr = 2
	if merged, _, _ := combineRgn.Call(body, body, nav, rgnOr); merged != 0 {
		if ok, _, _ := setWindowRgn.Call(hwnd, body, 1); ok != 0 {
			return true // The OS owns body after SetWindowRgn succeeds.
		}
	}
	deleteObject.Call(body)
	return false
}
