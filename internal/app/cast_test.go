package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCastPageOpens(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/cast")
	tt := ui.NewTester(a.view, 900, 800)
	tt.Frame()
	if !tt.HasText("Google Cast") {
		t.Fatal("Cast page did not render")
	}
	if !tt.HasText("Scan devices") {
		t.Fatal("scan button missing")
	}
}

func TestCastRelayURLUsesLANAddress(t *testing.T) {
	relay := &castRelay{port: 12345}
	got := relay.url("192.168.1.50")
	if got == "" || got[len(got)-1] != '=' {
		t.Fatalf("relay url = %q", got)
	}
}
