package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
)

func TestWrappedPageShowsStories(t *testing.T) {
	a := newTestApp(t)
	a.historyLoaded = true
	a.history = []history.Entry{
		{VideoID: "a", Title: "Song A", Artist: "Artist A", PlayedAt: time.Now(), Duration: 3 * time.Minute},
	}
	a.wrappedPaused = true
	a.router.Push("/wrapped")
	tt := ui.NewTester(a.view, 900, 900)
	tt.Frame()
	if !tt.HasText("WRAPPED") {
		t.Fatal("Wrapped intro did not render")
	}
	if err := tt.Click("Next"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.wrappedSlide != 1 {
		t.Fatalf("slide = %d", a.wrappedSlide)
	}
	if !tt.HasText("TOTAL LISTENING TIME") {
		t.Fatal("second slide did not render")
	}
}
