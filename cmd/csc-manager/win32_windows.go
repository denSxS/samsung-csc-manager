//go:build windows

package main

// Minimal Win32 bindings used by the GUI. Only the procedures this app needs
// are bound, via lazily-loaded system DLLs. This keeps the dependency surface
// to golang.org/x/sys/windows (types + syscall helpers) and the OS itself — no
// third-party GUI toolkit.

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClassExW = user32.NewProc("RegisterClassExW")
	pCreateWindowExW  = user32.NewProc("CreateWindowExW")
	pDefWindowProcW   = user32.NewProc("DefWindowProcW")
	pGetMessageW      = user32.NewProc("GetMessageW")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pDispatchMessageW = user32.NewProc("DispatchMessageW")
	pPostQuitMessage  = user32.NewProc("PostQuitMessage")
	pShowWindow       = user32.NewProc("ShowWindow")
	pUpdateWindow     = user32.NewProc("UpdateWindow")
	pLoadCursorW      = user32.NewProc("LoadCursorW")
	pSendMessageW     = user32.NewProc("SendMessageW")
	pEnableWindow     = user32.NewProc("EnableWindow")
	pMessageBoxW      = user32.NewProc("MessageBoxW")

	pGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

// Window messages and styles used here.
const (
	wmDestroy  = 0x0002
	wmClose    = 0x0010
	wmCommand  = 0x0111
	wmSetText  = 0x000C

	wsOverlappedWindow = 0x00CF0000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsTabStop          = 0x00010000
	wsVScroll          = 0x00200000
	wsBorder           = 0x00800000
	wsGroup            = 0x00020000

	bsPushButton   = 0x00000000
	bsGroupBox     = 0x00000007
	bsAutoCheckBox = 0x00000003

	esMultiline  = 0x0004
	esReadonly   = 0x0800
	esAutoVscroll = 0x0040
	esLeft       = 0x0000

	lbsNotify       = 0x0001
	lbsNoIntegral   = 0x0100
	lbsHasStrings   = 0x0040

	swShow = 5

	idcArrow = 32512
	colorWindow = 5

	bmSetCheck = 0x00F1
	bmGetCheck = 0x00F0
	lbAddString   = 0x0180
	lbResetContent = 0x0184
	lbGetCurSel   = 0x0188
	emReplaceSel  = 0x00C2
	emSetSel      = 0x00B1

	mbIconWarning = 0x30
	mbIconInfo    = 0x40
	mbIconError   = 0x10
	mbYesNo       = 0x04
	idYes         = 6
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     windows.Handle
	hIcon         windows.Handle
	hCursor       windows.Handle
	hbrBackground windows.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       windows.Handle
}

type msg struct {
	hwnd    windows.Handle
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

func mustUTF16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}

func getModuleHandle() windows.Handle {
	h, _, _ := pGetModuleHandleW.Call(0)
	return windows.Handle(h)
}

func defWindowProc(hwnd windows.Handle, m uint32, w, l uintptr) uintptr {
	r, _, _ := pDefWindowProcW.Call(uintptr(hwnd), uintptr(m), w, l)
	return r
}

func createWindow(exStyle uint32, class, title string, style uint32, x, y, w, h int32, parent, menu windows.Handle, hinst windows.Handle) windows.Handle {
	r, _, _ := pCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(mustUTF16(class))),
		uintptr(unsafe.Pointer(mustUTF16(title))),
		uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		uintptr(parent), uintptr(menu), uintptr(hinst), 0,
	)
	return windows.Handle(r)
}

func setText(hwnd windows.Handle, s string) {
	pSendMessageW.Call(uintptr(hwnd), wmSetText, 0, uintptr(unsafe.Pointer(mustUTF16(s))))
}

func enable(hwnd windows.Handle, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	pEnableWindow.Call(uintptr(hwnd), v)
}


func listboxReset(hwnd windows.Handle) { pSendMessageW.Call(uintptr(hwnd), lbResetContent, 0, 0) }
func listboxAdd(hwnd windows.Handle, s string) {
	pSendMessageW.Call(uintptr(hwnd), lbAddString, 0, uintptr(unsafe.Pointer(mustUTF16(s))))
}
func listboxCurSel(hwnd windows.Handle) int {
	r, _, _ := pSendMessageW.Call(uintptr(hwnd), lbGetCurSel, 0, 0)
	return int(int32(r))
}

// appendLog appends text to a multiline edit control by selecting the end and
// replacing the selection — the standard Win32 "append" idiom.
func appendLog(hwnd windows.Handle, s string) {
	pSendMessageW.Call(uintptr(hwnd), emSetSel, ^uintptr(0), ^uintptr(0))
	pSendMessageW.Call(uintptr(hwnd), emReplaceSel, 0, uintptr(unsafe.Pointer(mustUTF16(s))))
}

func checkboxChecked(hwnd windows.Handle) bool {
	r, _, _ := pSendMessageW.Call(uintptr(hwnd), bmGetCheck, 0, 0)
	return r == 1
}

func messageBox(parent windows.Handle, text, caption string, flags uint32) int {
	r, _, _ := pMessageBoxW.Call(uintptr(parent),
		uintptr(unsafe.Pointer(mustUTF16(text))),
		uintptr(unsafe.Pointer(mustUTF16(caption))),
		uintptr(flags))
	return int(r)
}
