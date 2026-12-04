package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMusicDNAPageOpens(t *testing.T) {
	a := newTestApp(t)
	a.current.Title = "Song"
	a.router.Push("/songdna")
	tt := ui.NewTester(a.view, 900, 900)
	tt.Frame()
	if !tt.HasText("Music DNA") || !tt.HasText("Song") {
		t.Fatal("Music DNA page did not render")
	}
	if !tt.HasText("Look up") {
		t.Fatal("lookup button missing")
	}
}
