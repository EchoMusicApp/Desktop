package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/autoeq"
)

func TestAutoEQPageAppliesPreset(t *testing.T) {
	a := newTestApp(t)
	a.autoEQ = autoeq.New(t.TempDir())
	a.router.Push("/autoeq")
	tt := ui.NewTester(a.view, 900, 900)
	tt.Frame()
	if !tt.HasText("AutoEq") {
		t.Fatal("AutoEq page did not render")
	}
	if err := tt.Click("Bass Boost"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settings.EQOn {
		t.Fatal("applying an AutoEq preset did not enable the equaliser")
	}
	if a.settings.EQBands[0] != 6 || a.settings.AutoEQProfile != "Bass Boost" {
		t.Fatalf("bands = %v, profile = %q", a.settings.EQBands, a.settings.AutoEQProfile)
	}
}
