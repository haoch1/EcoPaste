package app

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"testing"
	"unsafe"

	"github.com/haoch1/EcoPaste/internal/native"
	"golang.org/x/sys/windows"
)

var (
	regionUser = windows.NewLazySystemDLL("user32.dll")
	regionGDI  = windows.NewLazySystemDLL("gdi32.dll")
)

// A renderer capture cannot show the final HWND clipping performed by DWM.
// Inspect a private copy of the region Windows actually applied instead.
func validatePanelRegion(hwnd uintptr, scale float32) (err error) {
	var bounds windows.Rect
	if ok, _, _ := regionUser.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		return fmt.Errorf("无法获取面板尺寸")
	}
	px := func(dip int) int32 { return int32(math.Round(float64(dip) * float64(scale))) }
	// Round absolute edges, not the gap in isolation. At 125% 42pt ends
	// at 53px and 52pt starts at 65px, leaving a 12px hole.
	bar, top := px(navHeight), px(navHeight+navGap)
	if bounds.Right <= 0 || bar <= 0 || top <= bar || top >= bounds.Bottom {
		return fmt.Errorf("面板尺寸异常 %v，缩放 %.2f", bounds, scale)
	}
	copyRgn, _, _ := regionGDI.NewProc("CreateRectRgn").Call(0, 0, 0, 0)
	if copyRgn == 0 {
		return fmt.Errorf("无法创建区域副本")
	}
	defer func() {
		if ok, _, _ := regionGDI.NewProc("DeleteObject").Call(copyRgn); ok == 0 && err == nil {
			err = fmt.Errorf("无法释放区域副本")
		}
	}()
	const complexRegion = 3
	if kind, _, _ := regionUser.NewProc("GetWindowRgn").Call(hwnd, copyRgn); kind != complexRegion {
		return fmt.Errorf("窗口未使用组合区域，GetWindowRgn = %d", kind)
	}
	point := regionGDI.NewProc("PtInRegion")
	x := bounds.Right / 2
	for _, y := range []int32{bar / 2, bar - 1, (bar + top) / 2, top, (top + bounds.Bottom) / 2, bounds.Bottom - 1} {
		inside, _, _ := point.Call(copyRgn, uintptr(x), uintptr(y))
		if (inside != 0) != (y < bar || y >= top) {
			return fmt.Errorf("窗口区域异常，坐标 (%d, %d)，预期间隙 [%d, %d)，缩放 %.2f", x, y, bar, top, scale)
		}
	}
	for _, y := range []int32{0, top} {
		if hit, _, _ := point.Call(copyRgn, 0, uintptr(y)); hit != 0 {
			return fmt.Errorf("窗口左上角未裁圆，坐标 (0, %d)，缩放 %.2f", y, scale)
		}
	}
	// A narrow bridge along either edge can be invisible in the center.
	gap := windows.Rect{Top: bar, Right: bounds.Right, Bottom: top}
	if hit, _, _ := regionGDI.NewProc("RectInRegion").Call(copyRgn, uintptr(unsafe.Pointer(&gap))); hit != 0 {
		return fmt.Errorf("导航栏与主体之间的间隙 %v 仍包含窗口像素，缩放 %.2f", gap, scale)
	}
	return nil
}

// Exercise the real GDI conversion at fractional scales on a hidden popup.
// No desktop display settings or windows belonging to other apps are touched.
func TestPanelRegionScaling(t *testing.T) {
	if os.Getenv("CI") != "true" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Skip("仅在 GitHub 托管的 Windows runner 测试窗口区域")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	const wsPopup = 0x80000000
	hwnd, _, err := regionUser.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, wsPopup, 0, 0, 420, 612, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal("无法创建测试窗口", err)
	}
	defer regionUser.NewProc("DestroyWindow").Call(hwnd)
	count := regionUser.NewProc("GetGuiResources")
	gdiObjects := func() uintptr {
		regionGDI.NewProc("GdiFlush").Call()
		n, _, _ := count.Call(uintptr(windows.CurrentProcess()), 0)
		return n
	}
	resize := regionUser.NewProc("MoveWindow")
	run := func() {
		for _, scale := range []float32{1, 1.25, 1.5, 1.75, 2} {
			if ok, _, _ := resize.Call(hwnd, 0, 0, uintptr(420*scale), uintptr(612*scale), 0); ok == 0 {
				t.Fatal("无法调整测试窗口尺寸")
			}
			if !native.ClipPanel(hwnd, scale, navHeight, navGap, panelRadius) {
				t.Fatalf("缩放 %.2f 时无法应用窗口区域", scale)
			}
			if err := validatePanelRegion(hwnd, scale); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Warm up GDI first. A leaked region would add 40 handles in this loop.
	run()
	before := gdiObjects()
	for range 8 {
		run()
	}
	if after := gdiObjects(); after > before+2 {
		t.Errorf("重复调整窗口区域后 GDI 对象增加 %d 个", after-before)
	}
}
