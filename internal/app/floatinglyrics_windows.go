//go:build windows

package app

import (
	"sync"
	"syscall"
	"time"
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

var procSetWindowPos = syscall.NewLazyDLL("user32.dll").NewProc("SetWindowPos")

const (
	hwndTopmost      = ^uintptr(0) // HWND_TOPMOST, (HWND)-1
	swpNoSize        = 0x0001
	swpNoMove        = 0x0002
	swpNoActivate    = 0x0010
	swpNoOwnerZOrder = 0x0200
	keepOnTopEvery   = 500 * time.Millisecond
)

// keepFloatingOnTop puts the floating lyrics back over the other windows
// that stay on top, every half second, without taking the keyboard from
// the app in front. A game in full screen (F11) is one of them, and the
// one clicked last is in front of the others: without this, the game
// would hide the lyrics. The returned function stops it.
func keepFloatingOnTop(w *mygo.Window) (stop func()) {
	hwnd := w.NativeHandle()
	if hwnd == 0 || procSetWindowPos.Find() != nil {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(keepOnTopEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate|swpNoOwnerZOrder)
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done) }) }
}
