//go:build windows && amd64

// SPDX-License-Identifier: GPL-3.0-only
package main

// Ray's own window: a plain Win32 window that hosts Microsoft Edge WebView2 (part of Windows 11,
// and of Windows 10 through Windows Update), showing the same control panel the browser used to
// show. No browser tab, no address bar; closing the window quits Ray.
//
// Pure Go: the WebView2 COM interfaces are called through their vtables (slot numbers follow
// Microsoft's WebView2.h). WebView2Loader.dll — Microsoft's small redistributable loader, BSD
// licensed (res/WebView2Loader-LICENSE.txt) — is embedded and written to %LocalAppData%\Ray on
// first start. If WebView2 can't start, Ray falls back to opening the panel in the browser.

import (
	"bytes"
	"embed"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

//go:embed res/WebView2Loader.dll
var webview2LoaderDLL []byte

//go:embed res/icons/*.ico
var iconFiles embed.FS

const (
	windowClass   = "RayPCWindow"
	loaderVersion = "1.0.992.28"

	wmDestroy        = 0x0002
	wmMove           = 0x0003
	wmSize           = 0x0005
	wmActivate       = 0x0006
	wmSetFocus       = 0x0007
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmEndSession     = 0x0016
	wmSettingChange  = 0x001A
	wmGetMinMaxInfo  = 0x0024
	wmSetIcon        = 0x0080
	wmMoving         = 0x0216
	wmDpiChanged     = 0x02E0
	wmAppLook        = 0x8001 // WM_APP+1: settings changed the theme or icon colour
	wmAppRestartView = 0x8002 // WM_APP+2: the WebView2 browser process died, start it again

	sizeRestored  = 0
	sizeMinimized = 1
	sizeMaximized = 2

	swShowNormal    = 1
	swShowMaximized = 3
	swRestore       = 9

	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010

	wsOverlappedWindow = 0x00CF0000
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")
	modDwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")

	pRegisterClassExW              = modUser32.NewProc("RegisterClassExW")
	pCreateWindowExW               = modUser32.NewProc("CreateWindowExW")
	pDefWindowProcW                = modUser32.NewProc("DefWindowProcW")
	pDestroyWindow                 = modUser32.NewProc("DestroyWindow")
	pShowWindow                    = modUser32.NewProc("ShowWindow")
	pUpdateWindow                  = modUser32.NewProc("UpdateWindow")
	pGetMessageW                   = modUser32.NewProc("GetMessageW")
	pTranslateMessage              = modUser32.NewProc("TranslateMessage")
	pDispatchMessageW              = modUser32.NewProc("DispatchMessageW")
	pPostMessageW                  = modUser32.NewProc("PostMessageW")
	pSendMessageW                  = modUser32.NewProc("SendMessageW")
	pPostQuitMessage               = modUser32.NewProc("PostQuitMessage")
	pGetClientRect                 = modUser32.NewProc("GetClientRect")
	pGetWindowRect                 = modUser32.NewProc("GetWindowRect")
	pSetWindowPos                  = modUser32.NewProc("SetWindowPos")
	pIsIconic                      = modUser32.NewProc("IsIconic")
	pIsZoomed                      = modUser32.NewProc("IsZoomed")
	pFindWindowW                   = modUser32.NewProc("FindWindowW")
	pSetForegroundWindow           = modUser32.NewProc("SetForegroundWindow")
	pGetForegroundWindow           = modUser32.NewProc("GetForegroundWindow")
	pLoadCursorW                   = modUser32.NewProc("LoadCursorW")
	pFillRect                      = modUser32.NewProc("FillRect")
	pInvalidateRect                = modUser32.NewProc("InvalidateRect")
	pMonitorFromRect               = modUser32.NewProc("MonitorFromRect")
	pMonitorFromWindow             = modUser32.NewProc("MonitorFromWindow")
	pGetMonitorInfoW               = modUser32.NewProc("GetMonitorInfoW")
	pGetDpiForWindow               = modUser32.NewProc("GetDpiForWindow")
	pGetSystemMetrics              = modUser32.NewProc("GetSystemMetrics")
	pGetSystemMetricsForDpi        = modUser32.NewProc("GetSystemMetricsForDpi")
	pSetProcessDpiAwarenessContext = modUser32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware            = modUser32.NewProc("SetProcessDPIAware")
	pCreateIconFromResourceEx      = modUser32.NewProc("CreateIconFromResourceEx")
	pDestroyIcon                   = modUser32.NewProc("DestroyIcon")
	pGetModuleHandleW              = modKernel32.NewProc("GetModuleHandleW")
	pCreateSolidBrush              = modGdi32.NewProc("CreateSolidBrush")
	pDeleteObject                  = modGdi32.NewProc("DeleteObject")
	pDwmSetWindowAttribute         = modDwmapi.NewProc("DwmSetWindowAttribute")
	pShellExecuteW                 = modShell32.NewProc("ShellExecuteW")
)

type rect struct{ l, t, r, b int32 }

type point struct{ x, y int32 }

type minMaxInfo struct {
	reserved, maxSize, maxPosition, minTrack, maxTrack point
}

type monitorInfo struct {
	size    uint32
	monitor rect
	work    rect
	flags   uint32
}

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

func init() {
	// The window and WebView2 live on the main thread (an STA COM thread with a message loop).
	runtime.LockOSThread()
	// Sharp text on high-DPI screens: per-monitor v2 where available, else system DPI aware.
	if pSetProcessDpiAwarenessContext.Find() == nil {
		if r, _, _ := pSetProcessDpiAwarenessContext.Call(^uintptr(3)); r != 0 { // -4 = PER_MONITOR_AWARE_V2
			return
		}
	}
	if pSetProcessDPIAware.Find() == nil {
		pSetProcessDPIAware.Call()
	}
}

// ---- minimal COM plumbing -------------------------------------------------------------------

// ptrAt turns an address handed over by Windows into a pointer.
func ptrAt(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// vt returns slot i of a COM object's vtable.
func vt(obj uintptr, i int) uintptr {
	tbl := *(*uintptr)(ptrAt(obj))
	return *(*uintptr)(ptrAt(tbl + uintptr(i)*unsafe.Sizeof(uintptr(0))))
}

func comRelease(obj uintptr) {
	if obj != 0 {
		syscall.SyscallN(vt(obj, 2), obj)
	}
}

// comHandler is a callback object WebView2 calls back into: IUnknown plus one Invoke method.
// They live for the whole run (kept in handlers), so AddRef/Release don't count.
type comHandler struct {
	vtbl *[4]uintptr
	iid  guid
}

var (
	handlerMu sync.Mutex
	handlers  = map[uintptr]*comHandler{}

	iidIUnknown = guid{0x00000000, 0x0000, 0x0000, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}

	cbQueryInterface = syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
		if ppv == 0 {
			return 0x80004003 // E_POINTER
		}
		handlerMu.Lock()
		h := handlers[this]
		handlerMu.Unlock()
		want := *(*guid)(ptrAt(riid))
		if h != nil && (want == iidIUnknown || want == h.iid) {
			*(*uintptr)(ptrAt(ppv)) = this
			return 0
		}
		*(*uintptr)(ptrAt(ppv)) = 0
		return 0x80004002 // E_NOINTERFACE
	})
	cbAddRef  = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	cbRelease = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
)

func newHandler(iid guid, invoke uintptr) *comHandler {
	h := &comHandler{vtbl: &[4]uintptr{cbQueryInterface, cbAddRef, cbRelease, invoke}, iid: iid}
	handlerMu.Lock()
	handlers[uintptr(unsafe.Pointer(h))] = h
	handlerMu.Unlock()
	return h
}

var (
	iidEnvironmentCompleted = guid{0x4E8A3389, 0xC9D8, 0x4BD2, [8]byte{0xB6, 0xB5, 0x12, 0x4F, 0xEE, 0x6C, 0xC1, 0x4D}}
	iidControllerCompleted  = guid{0x6C4819F3, 0xC9B7, 0x4260, [8]byte{0x81, 0x27, 0xC9, 0xF5, 0xBD, 0xE7, 0xF6, 0x8C}}
	iidNavigationStarting   = guid{0x9ADBE429, 0xF36D, 0x432B, [8]byte{0x9D, 0xDC, 0xF8, 0x88, 0x1F, 0xBD, 0x76, 0xE3}}
	iidNewWindowRequested   = guid{0xD4C185FE, 0xC81C, 0x4989, [8]byte{0x97, 0xAF, 0x2D, 0x3F, 0xA7, 0xAB, 0x56, 0x51}}
	iidProcessFailed        = guid{0x79E0AEA4, 0x990B, 0x42D9, [8]byte{0xAA, 0x1D, 0x0F, 0xCC, 0x2E, 0x5B, 0xC7, 0xF1}}
	iidController2          = guid{0xC979903E, 0xD4CA, 0x4228, [8]byte{0x92, 0xEB, 0x47, 0xEE, 0x3F, 0xA9, 0x6E, 0xAB}}
	iidSettings3            = guid{0xFDB5AB74, 0xAF33, 0x4854, [8]byte{0x84, 0xF0, 0x0A, 0x63, 0x1D, 0xEB, 0x5E, 0xBA}}

	hEnvCompleted, hCtrlCompleted, hNavStarting, hNewWindow, hProcFailed *comHandler
	handlersOnce                                                         sync.Once
)

// WebView2 vtable slots used here (WebView2.h order, IUnknown is 0..2).
const (
	envCreateController = 3

	ctrlPutIsVisible       = 4
	ctrlPutBounds          = 6
	ctrlMoveFocus          = 12
	ctrlNotifyParentMoved  = 23
	ctrlClose              = 24
	ctrlGetCoreWebView2    = 25
	ctrl2PutDefaultBgColor = 27

	wvGetSettings          = 3
	wvNavigate             = 5
	wvAddNavStarting       = 7
	wvAddProcessFailed     = 25
	wvReload               = 31
	wvAddNewWindowRequestd = 44

	setPutStatusBar      = 10
	setPutDevTools       = 12
	setPutContextMenus   = 14
	set3PutAcceleratorKs = 24

	navArgsGetURI    = 3
	navArgsPutCancel = 8

	newWinArgsGetURI     = 3
	newWinArgsPutHandled = 6

	failArgsGetKind = 3
)

func setupHandlers() {
	handlersOnce.Do(func() {
		hEnvCompleted = newHandler(iidEnvironmentCompleted, syscall.NewCallback(onEnvironmentReady))
		hCtrlCompleted = newHandler(iidControllerCompleted, syscall.NewCallback(onControllerReady))
		hNavStarting = newHandler(iidNavigationStarting, syscall.NewCallback(onNavigationStarting))
		hNewWindow = newHandler(iidNewWindowRequested, syscall.NewCallback(onNewWindowRequested))
		hProcFailed = newHandler(iidProcessFailed, syscall.NewCallback(onProcessFailed))
	})
}

// ---- the window -----------------------------------------------------------------------------

type rayWindow struct {
	hwnd    uintptr
	url     string
	loader  *syscall.Proc
	dataDir *uint16
	onEnd   func(*WinPlace)

	env, ctrl, wv uintptr
	ready         bool
	failed        bool
	userClosed    bool
	restarts      int

	look       winLook
	brush      uintptr
	bigIcon    uintptr
	smallIcon  uintptr
	normal     rect
	haveNormal bool
	maxed      bool
	last       *WinPlace
}

var (
	rw        *rayWindow     // only touched on the main thread
	winHandle atomic.Uintptr // for other goroutines
	lookMu    sync.Mutex
	nextLook  winLook

	cbWndProc = syscall.NewCallback(wndProc)
)

// runWindow opens Ray's window and runs it until the user closes it. It returns false when
// WebView2 couldn't be used (the caller then opens the browser), and the window's last place.
// onEnd runs when Windows is shutting down or logging off while the window is open.
func runWindow(url string, look winLook, place *WinPlace, onEnd func(*WinPlace)) (bool, *WinPlace) {
	loader, err := loadWebView2Loader()
	if err != nil {
		log.Printf("window: WebView2 loader unavailable: %v", err)
		return false, place
	}
	data := filepath.Join(rayDataDir(), "WebView2")
	w := &rayWindow{url: url, loader: loader, look: look, onEnd: onEnd, last: place}
	w.dataDir, _ = syscall.UTF16PtrFromString(data)
	rw = w
	procCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
	setupHandlers()

	if !w.create(place) {
		return false, place
	}
	if !w.startWebView() {
		w.failed = true
		pDestroyWindow.Call(w.hwnd)
	}
	var m winMsg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	winHandle.Store(0)
	if w.failed && !w.userClosed {
		return false, w.last
	}
	return true, w.last
}

// windowLook passes new theme/icon settings to the window (from any goroutine).
func windowLook(l winLook) {
	lookMu.Lock()
	nextLook = l
	lookMu.Unlock()
	if h := winHandle.Load(); h != 0 {
		pPostMessageW.Call(h, wmAppLook, 0, 0)
	}
}

// focusExistingWindow brings an already running Ray to the front (second start).
func focusExistingWindow() bool {
	cls, _ := syscall.UTF16PtrFromString(windowClass)
	h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
	if h == 0 {
		return false
	}
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, swRestore)
	}
	pSetForegroundWindow.Call(h)
	return true
}

func (w *rayWindow) create(place *WinPlace) bool {
	inst, _, _ := pGetModuleHandleW.Call(0)
	cls, _ := syscall.UTF16PtrFromString(windowClass)
	title, _ := syscall.UTF16PtrFromString("Ray")
	cursor, _, _ := pLoadCursorW.Call(0, 32512) // IDC_ARROW
	wc := wndClassEx{
		style:     0x0003, // CS_HREDRAW | CS_VREDRAW
		wndProc:   cbWndProc,
		instance:  inst,
		cursor:    cursor,
		className: cls,
	}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		log.Printf("window: RegisterClassEx failed: %v", err)
		return false
	}
	usePlace := place != nil && place.W >= 300 && place.H >= 300 && placeVisible(place)
	x, y, cw, ch := 0, 0, 400, 400
	if usePlace {
		x, y, cw, ch = place.X, place.Y, place.W, place.H
	}
	hwnd, _, err := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow, uintptr(x), uintptr(y), uintptr(cw), uintptr(ch), 0, 0, inst, 0)
	if hwnd == 0 {
		log.Printf("window: CreateWindowEx failed: %v", err)
		return false
	}
	w.hwnd = hwnd
	winHandle.Store(hwnd)
	if !usePlace {
		w.centre()
	}
	lookMu.Lock()
	nextLook = w.look
	lookMu.Unlock()
	w.applyLook()
	show := uintptr(swShowNormal)
	if usePlace {
		w.normal = rect{int32(x), int32(y), int32(x + cw), int32(y + ch)}
		w.haveNormal = true
		if place.Max {
			show = swShowMaximized
			w.maxed = true
		}
	}
	pShowWindow.Call(hwnd, show)
	pUpdateWindow.Call(hwnd)
	w.rememberNormal()
	log.Printf("window: opened (dpi %d)", w.dpi())
	return true
}

// placeVisible: the saved title bar is still on a screen (monitors may have changed).
func placeVisible(p *WinPlace) bool {
	r := rect{int32(p.X + 40), int32(p.Y), int32(p.X + p.W - 40), int32(p.Y + 30)}
	m, _, _ := pMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), 0) // MONITOR_DEFAULTTONULL
	return m != 0
}

func (w *rayWindow) dpi() int {
	if pGetDpiForWindow.Find() == nil && w.hwnd != 0 {
		if d, _, _ := pGetDpiForWindow.Call(w.hwnd); d != 0 {
			return int(d)
		}
	}
	return 96
}

func scale(v, dpi int) int { return v * dpi / 96 }

func (w *rayWindow) workArea() rect {
	m, _, _ := pMonitorFromWindow.Call(w.hwnd, 1) // MONITOR_DEFAULTTOPRIMARY
	mi := monitorInfo{}
	mi.size = uint32(unsafe.Sizeof(mi))
	if r, _, _ := pGetMonitorInfoW.Call(m, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return rect{0, 0, 1280, 720}
	}
	return mi.work
}

// centre gives a first-run window: big enough for the two-pane settings, never more than
// ~90% of the screen.
func (w *rayWindow) centre() {
	d := w.dpi()
	wa := w.workArea()
	aw, ah := int(wa.r-wa.l), int(wa.b-wa.t)
	cw, ch := scale(1000, d), scale(740, d)
	if cw > aw*92/100 {
		cw = aw * 92 / 100
	}
	if ch > ah*92/100 {
		ch = ah * 92 / 100
	}
	x := int(wa.l) + (aw-cw)/2
	y := int(wa.t) + (ah-ch)/2
	pSetWindowPos.Call(w.hwnd, 0, uintptr(x), uintptr(y), uintptr(cw), uintptr(ch), swpNoZOrder|swpNoActivate)
}

func (w *rayWindow) rememberNormal() {
	if r, _, _ := pIsIconic.Call(w.hwnd); r != 0 {
		return
	}
	if r, _, _ := pIsZoomed.Call(w.hwnd); r != 0 {
		return
	}
	var r rect
	if ok, _, _ := pGetWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r))); ok != 0 {
		w.normal, w.haveNormal = r, true
	}
}

func (w *rayWindow) savePlace() {
	if !w.haveNormal {
		return
	}
	n := w.normal
	w.last = &WinPlace{X: int(n.l), Y: int(n.t), W: int(n.r - n.l), H: int(n.b - n.t), Max: w.maxed}
}

// ---- look: caption colours and icon ---------------------------------------------------------

func colorref(r, g, b byte) uint32 { return uint32(r) | uint32(g)<<8 | uint32(b)<<16 }

func dwmSet(hwnd uintptr, attr int, v uint32) bool {
	r, _, _ := pDwmSetWindowAttribute.Call(hwnd, uintptr(attr), uintptr(unsafe.Pointer(&v)), 4)
	return int32(r) >= 0
}

// themeIsDark follows the panel: light/dark, or Windows' app theme for "system".
func themeIsDark(theme string) bool {
	switch theme {
	case "light":
		return false
	case "dark":
		return true
	}
	var k syscall.Handle
	path, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, path, 0, syscall.KEY_READ, &k) != nil {
		return false
	}
	defer syscall.RegCloseKey(k)
	name, _ := syscall.UTF16PtrFromString("AppsUseLightTheme")
	var v, typ uint32
	n := uint32(4)
	if syscall.RegQueryValueEx(k, name, nil, &typ, (*byte)(unsafe.Pointer(&v)), &n) != nil {
		return false
	}
	return v == 0
}

// pageColours are the panel's --bg and --txt for the theme (ui.go).
func pageColours(dark bool) (bg, txt [3]byte) {
	if dark {
		return [3]byte{0x0E, 0x11, 0x16}, [3]byte{0xFF, 0xFF, 0xFF}
	}
	return [3]byte{0xEE, 0xF1, 0xF5}, [3]byte{0x11, 0x16, 0x1C}
}

// applyLook paints the title bar like the panel (Windows 11; Windows 10 gets dark/light only),
// fills the window with the panel's background before the page draws, and sets the icon colour.
func (w *rayWindow) applyLook() {
	dark := themeIsDark(w.look.Theme)
	bg, txt := pageColours(dark)
	on := uint32(0)
	if dark {
		on = 1
	}
	if !dwmSet(w.hwnd, 20, on) { // DWMWA_USE_IMMERSIVE_DARK_MODE
		dwmSet(w.hwnd, 19, on) // the same before Windows 10 20H1
	}
	dwmSet(w.hwnd, 35, colorref(bg[0], bg[1], bg[2]))    // DWMWA_CAPTION_COLOR (Windows 11)
	dwmSet(w.hwnd, 36, colorref(txt[0], txt[1], txt[2])) // DWMWA_TEXT_COLOR (Windows 11)
	if w.brush != 0 {
		pDeleteObject.Call(w.brush)
	}
	w.brush, _, _ = pCreateSolidBrush.Call(uintptr(colorref(bg[0], bg[1], bg[2])))
	pInvalidateRect.Call(w.hwnd, 0, 1)
	w.setWebBackground(bg)
	w.setIcons()
}

func (w *rayWindow) setWebBackground(bg [3]byte) {
	if w.ctrl == 0 {
		return
	}
	var c2 uintptr
	r, _, _ := syscall.SyscallN(vt(w.ctrl, 0), w.ctrl, uintptr(unsafe.Pointer(&iidController2)), uintptr(unsafe.Pointer(&c2)))
	if int32(r) < 0 || c2 == 0 {
		return
	}
	// COREWEBVIEW2_COLOR {A, R, G, B} passed by value in one register
	col := uint32(0xFF) | uint32(bg[0])<<8 | uint32(bg[1])<<16 | uint32(bg[2])<<24
	syscall.SyscallN(vt(c2, ctrl2PutDefaultBgColor), c2, uintptr(col))
	comRelease(c2)
}

func systemMetric(index, dpi, fallback int) int {
	if pGetSystemMetricsForDpi.Find() == nil {
		if v, _, _ := pGetSystemMetricsForDpi.Call(uintptr(index), uintptr(dpi)); v != 0 {
			return int(v)
		}
	}
	if v, _, _ := pGetSystemMetrics.Call(uintptr(index)); v != 0 {
		return int(v)
	}
	return fallback
}

// setIcons uses the phone's launcher icon in the chosen colour for the title bar, taskbar
// and Alt+Tab, sized for the window's screen.
func (w *rayWindow) setIcons() {
	d := w.dpi()
	big := iconFor(w.look.Icon, systemMetric(11, d, 32))   // SM_CXICON
	small := iconFor(w.look.Icon, systemMetric(49, d, 16)) // SM_CXSMICON
	if big != 0 {
		pSendMessageW.Call(w.hwnd, wmSetIcon, 1, big) // ICON_BIG
	}
	if small != 0 {
		pSendMessageW.Call(w.hwnd, wmSetIcon, 0, small) // ICON_SMALL
	}
	if big != 0 && w.bigIcon != 0 {
		pDestroyIcon.Call(w.bigIcon)
	}
	if small != 0 && w.smallIcon != 0 {
		pDestroyIcon.Call(w.smallIcon)
	}
	if big != 0 {
		w.bigIcon = big
	}
	if small != 0 {
		w.smallIcon = small
	}
}

func iconFor(colour string, size int) uintptr {
	ico, err := iconFiles.ReadFile("res/icons/" + colour + ".ico")
	if err != nil {
		if ico, err = iconFiles.ReadFile("res/icons/blue.ico"); err != nil {
			return 0
		}
	}
	img := iconPick(ico, size)
	if len(img) == 0 {
		return 0
	}
	h, _, _ := pCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&img[0])), uintptr(len(img)), 1,
		0x00030000, uintptr(size), uintptr(size), 0)
	return h
}

// ---- WebView2 -------------------------------------------------------------------------------

func loadWebView2Loader() (*syscall.Proc, error) {
	// the Store package ships WebView2Loader.dll next to raywin.exe
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "WebView2Loader.dll")
		if _, err := os.Stat(p); err == nil {
			if dll, err := syscall.LoadDLL(p); err == nil {
				return dll.FindProc("CreateCoreWebView2EnvironmentWithOptions")
			}
		}
	}
	dir := rayDataDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, "WebView2Loader-"+loaderVersion+".dll")
	if have, err := os.ReadFile(p); err != nil || !bytes.Equal(have, webview2LoaderDLL) {
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, webview2LoaderDLL, 0644); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, p); err != nil {
			os.Remove(tmp)
			return nil, err
		}
	}
	dll, err := syscall.LoadDLL(p)
	if err != nil {
		return nil, err
	}
	return dll.FindProc("CreateCoreWebView2EnvironmentWithOptions")
}

func (w *rayWindow) startWebView() bool {
	hr, _, _ := w.loader.Call(0, uintptr(unsafe.Pointer(w.dataDir)), 0, uintptr(unsafe.Pointer(hEnvCompleted)))
	if int32(hr) < 0 {
		log.Printf("window: WebView2 runtime not available (0x%08X)", uint32(hr))
		return false
	}
	return true
}

func (w *rayWindow) fail(what string, hr uintptr) {
	log.Printf("window: WebView2 %s failed (0x%08X)", what, uint32(hr))
	w.failed = true
	pDestroyWindow.Call(w.hwnd)
}

func onEnvironmentReady(this, hr, env uintptr) uintptr {
	w := rw
	if w == nil || w.userClosed {
		return 0
	}
	if int32(hr) < 0 || env == 0 {
		w.fail("environment", hr)
		return 0
	}
	syscall.SyscallN(vt(env, 1), env) // AddRef: we keep it
	w.env = env
	if r, _, _ := syscall.SyscallN(vt(env, envCreateController), env, w.hwnd, uintptr(unsafe.Pointer(hCtrlCompleted))); int32(r) < 0 {
		w.fail("controller", r)
	}
	return 0
}

func onControllerReady(this, hr, ctrl uintptr) uintptr {
	w := rw
	if w == nil || w.userClosed {
		return 0
	}
	if int32(hr) < 0 || ctrl == 0 {
		w.fail("controller", hr)
		return 0
	}
	syscall.SyscallN(vt(ctrl, 1), ctrl) // AddRef: we keep it
	w.ctrl = ctrl
	var wv uintptr
	syscall.SyscallN(vt(ctrl, ctrlGetCoreWebView2), ctrl, uintptr(unsafe.Pointer(&wv)))
	if wv == 0 {
		w.fail("view", 0)
		return 0
	}
	w.wv = wv

	bg, _ := pageColours(themeIsDark(w.look.Theme))
	w.setWebBackground(bg)

	// an app, not a browser: no status bar, no right-click menu, no dev tools, no browser keys
	dbg := uintptr(0)
	if os.Getenv("RAY_DEBUG") != "" {
		dbg = 1
	}
	var s uintptr
	if r, _, _ := syscall.SyscallN(vt(wv, wvGetSettings), wv, uintptr(unsafe.Pointer(&s))); int32(r) >= 0 && s != 0 {
		syscall.SyscallN(vt(s, setPutStatusBar), s, 0)
		syscall.SyscallN(vt(s, setPutDevTools), s, dbg)
		syscall.SyscallN(vt(s, setPutContextMenus), s, dbg)
		var s3 uintptr
		if r, _, _ := syscall.SyscallN(vt(s, 0), s, uintptr(unsafe.Pointer(&iidSettings3)), uintptr(unsafe.Pointer(&s3))); int32(r) >= 0 && s3 != 0 {
			syscall.SyscallN(vt(s3, set3PutAcceleratorKs), s3, dbg)
			comRelease(s3)
		}
		comRelease(s)
	}

	var tok int64
	syscall.SyscallN(vt(wv, wvAddNavStarting), wv, uintptr(unsafe.Pointer(hNavStarting)), uintptr(unsafe.Pointer(&tok)))
	syscall.SyscallN(vt(wv, wvAddNewWindowRequestd), wv, uintptr(unsafe.Pointer(hNewWindow)), uintptr(unsafe.Pointer(&tok)))
	syscall.SyscallN(vt(wv, wvAddProcessFailed), wv, uintptr(unsafe.Pointer(hProcFailed)), uintptr(unsafe.Pointer(&tok)))

	w.resize()
	if r, _, _ := pIsIconic.Call(w.hwnd); r != 0 {
		syscall.SyscallN(vt(ctrl, ctrlPutIsVisible), ctrl, 0)
	}
	u, _ := syscall.UTF16PtrFromString(w.url)
	syscall.SyscallN(vt(wv, wvNavigate), wv, uintptr(unsafe.Pointer(u)))
	runtime.KeepAlive(u)
	if !w.ready {
		log.Printf("window: WebView2 ready")
	}
	w.ready = true
	if fg, _, _ := pGetForegroundWindow.Call(); fg == w.hwnd {
		w.focusWeb()
	}
	return 0
}

// wstr reads a NUL-terminated UTF-16 string that WebView2 allocated.
func wstr(p uintptr) string {
	if p == 0 {
		return ""
	}
	var s []uint16
	for i := uintptr(0); i < 1<<16; i++ {
		c := *(*uint16)(ptrAt(p + 2*i))
		if c == 0 {
			break
		}
		s = append(s, c)
	}
	return syscall.UTF16ToString(s)
}

func takeString(p uintptr) string {
	s := wstr(p)
	if p != 0 {
		procCoTaskMemFree.Call(p)
	}
	return s
}

func openExternal(u string) {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	target, _ := syscall.UTF16PtrFromString(u)
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, swShowNormal)
}

func onNavigationStarting(this, sender, args uintptr) uintptr {
	w := rw
	if w == nil || args == 0 {
		return 0
	}
	var p uintptr
	syscall.SyscallN(vt(args, navArgsGetURI), args, uintptr(unsafe.Pointer(&p)))
	u := takeString(p)
	if !panelURL(w.url, u) {
		syscall.SyscallN(vt(args, navArgsPutCancel), args, 1)
		openExternal(u)
	}
	return 0
}

// onNewWindowRequested: links that would open a new window (the DJI driver link) go to the
// user's browser.
func onNewWindowRequested(this, sender, args uintptr) uintptr {
	if args == 0 {
		return 0
	}
	var p uintptr
	syscall.SyscallN(vt(args, newWinArgsGetURI), args, uintptr(unsafe.Pointer(&p)))
	u := takeString(p)
	syscall.SyscallN(vt(args, newWinArgsPutHandled), args, 1)
	openExternal(u)
	return 0
}

func onProcessFailed(this, sender, args uintptr) uintptr {
	w := rw
	if w == nil || args == 0 {
		return 0
	}
	var kind uint32
	syscall.SyscallN(vt(args, failArgsGetKind), args, uintptr(unsafe.Pointer(&kind)))
	log.Printf("window: WebView2 process failed (kind %d)", kind)
	switch kind {
	case 0: // the browser process exited: everything has to be created again
		pPostMessageW.Call(w.hwnd, wmAppRestartView, 0, 0)
	case 1, 2: // the page crashed or hung
		if w.wv != 0 {
			syscall.SyscallN(vt(w.wv, wvReload), w.wv)
		}
	}
	return 0
}

func (w *rayWindow) closeWebView() {
	if w.ctrl != 0 {
		syscall.SyscallN(vt(w.ctrl, ctrlClose), w.ctrl)
	}
	comRelease(w.wv)
	comRelease(w.ctrl)
	comRelease(w.env)
	w.wv, w.ctrl, w.env = 0, 0, 0
}

func (w *rayWindow) restartWebView() {
	w.closeWebView()
	w.restarts++
	if w.restarts > 3 || !w.startWebView() {
		w.fail("restart", 0)
	}
}

func (w *rayWindow) resize() {
	if w.ctrl == 0 {
		return
	}
	var r rect
	pGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	// RECT is passed by value; the x64 ABI passes a 16-byte struct by reference
	syscall.SyscallN(vt(w.ctrl, ctrlPutBounds), w.ctrl, uintptr(unsafe.Pointer(&r)))
}

func (w *rayWindow) focusWeb() {
	if w.ctrl != 0 {
		syscall.SyscallN(vt(w.ctrl, ctrlMoveFocus), w.ctrl, 0) // COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC
	}
}

func defProc(hwnd, msg, wp, lp uintptr) uintptr {
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	w := rw
	if w == nil || hwnd != w.hwnd {
		return defProc(hwnd, msg, wp, lp)
	}
	switch msg {
	case wmSize:
		if w.ctrl != 0 {
			if wp == sizeMinimized { // hidden page: no drawing while minimised
				syscall.SyscallN(vt(w.ctrl, ctrlPutIsVisible), w.ctrl, 0)
			} else {
				syscall.SyscallN(vt(w.ctrl, ctrlPutIsVisible), w.ctrl, 1)
				w.resize()
			}
		}
		switch wp {
		case sizeMaximized:
			w.maxed = true
		case sizeRestored:
			w.maxed = false
			w.rememberNormal()
		}
		return 0
	case wmMove:
		if w.ctrl != 0 {
			syscall.SyscallN(vt(w.ctrl, ctrlNotifyParentMoved), w.ctrl)
		}
		w.rememberNormal()
		return 0
	case wmMoving:
		if w.ctrl != 0 {
			syscall.SyscallN(vt(w.ctrl, ctrlNotifyParentMoved), w.ctrl)
		}
	case wmGetMinMaxInfo:
		d := w.dpi()
		mmi := (*minMaxInfo)(ptrAt(lp))
		mmi.minTrack = point{int32(scale(420, d)), int32(scale(560, d))}
		return 0
	case wmDpiChanged:
		r := *(*rect)(ptrAt(lp))
		pSetWindowPos.Call(hwnd, 0, uintptr(r.l), uintptr(r.t), uintptr(r.r-r.l), uintptr(r.b-r.t), swpNoZOrder|swpNoActivate)
		w.setIcons()
		return 0
	case wmActivate:
		res := defProc(hwnd, msg, wp, lp)
		if wp&0xFFFF != 0 {
			w.focusWeb()
		}
		return res
	case wmSetFocus:
		w.focusWeb()
		return 0
	case wmEraseBkgnd:
		if w.brush != 0 {
			var r rect
			pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			pFillRect.Call(wp, uintptr(unsafe.Pointer(&r)), w.brush)
			return 1
		}
	case wmSettingChange:
		if lp != 0 && wstr(lp) == "ImmersiveColorSet" && w.look.Theme == "system" {
			w.applyLook()
		}
	case wmAppLook:
		lookMu.Lock()
		w.look = nextLook
		lookMu.Unlock()
		w.applyLook()
		return 0
	case wmAppRestartView:
		w.restartWebView()
		return 0
	case wmEndSession:
		if wp != 0 && w.onEnd != nil { // Windows is shutting down: finish recordings first
			w.savePlace()
			w.onEnd(w.last)
		}
		return 0
	case wmClose:
		w.userClosed = true
		w.savePlace()
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		w.savePlace()
		w.closeWebView()
		winHandle.Store(0)
		pPostQuitMessage.Call(0)
		return 0
	}
	return defProc(hwnd, msg, wp, lp)
}
