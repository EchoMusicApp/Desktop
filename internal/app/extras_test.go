package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMoreMenuOpensAndNavigates(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/extras")
	tt := ui.NewTester(a.view, 1000, 900)
	tt.Frame()
	if !tt.HasText("Wrapped") || !tt.HasText("Echo Find") {
		t.Fatal("More menu did not show the feature cards")
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.router.Path() == "/extras" {
		t.Fatal("the card did not navigate away from the More menu")
	}
}
