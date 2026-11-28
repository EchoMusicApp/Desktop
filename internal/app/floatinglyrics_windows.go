//go:build windows

package app

import (
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
)

var procDwmSetWindowAttribute = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

const (
	dwmwaWindowCornerPreference = 33         // DWMWA_WINDOW_CORNER_PREFERENCE, Windows 11
	dwmwaBorderColor            = 34         // DWMWA_BORDER_COLOR, Windows 11
	dwmwcpDoNotRound            = 1          // DWMWCP_DONOTROUND
	dwmwaColorNone              = 0xFFFFFFFE // DWMWA_COLOR_NONE
)

// borderlessFloatingLyrics stops Windows 11 from rounding the floating
// lyrics window and drawing its thin border around it, which would outline
// the otherwise invisible window. Earlier Windows draws neither and refuses
// the attributes, which is fine.
func borderlessFloatingLyrics(w *mygo.Window) {
	hwnd := w.NativeHandle()
	if hwnd == 0 || procDwmSetWindowAttribute.Find() != nil {
		return
	}
	corner := uint32(dwmwcpDoNotRound)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&corner)), 4)
	border := uint32(dwmwaColorNone)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&border)), 4)
}
