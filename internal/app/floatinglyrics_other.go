//go:build !windows

package app

import "github.com/egoist/mygo"

func borderlessFloatingLyrics(*mygo.Window) {}

// keepFloatingOnTop has nothing to do: the window is a panel, which floats
// over full-screen apps of its own.
func keepFloatingOnTop(*mygo.Window) func() { return func() {} }
