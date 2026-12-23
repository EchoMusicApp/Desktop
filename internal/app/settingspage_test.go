package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

func TestSettingsRailScrollsIndependently(t *testing.T) {
	const width, height = 1000, 360
	a := newTestApp(t)
	a.current.VideoID = "playing"
	tt := ui.NewTester(func(c *ui.Context) {
		m3.Provide(c, a.resolveTheme(c))
		a.settingsCategorizedPage(c, m3.Of(c).Scheme, width)
	}, width, height)
	tt.Frame()

	first := settingsCategories[0].title
	last := settingsCategories[len(settingsCategories)-1].title
	start, ok := tt.Find(first)
	if !ok || start.H <= 0 {
		t.Fatalf("first category missing: %+v", start)
	}
	x, y := start.X+start.W/2, start.Y+start.H/2
	tt.Scroll(x, y, 0, 2000)
	tt.Frame()
	end, ok := tt.Find(last)
	if !ok || end.H <= 0 || end.Y < 0 || end.Y+end.H > height-playerHeight {
		t.Fatalf("last category did not scroll above the player: %+v", end)
	}
	if offset := a.settingsScrolls[0].Y; offset != 0 {
		t.Fatalf("scrolling the rail moved the content pane by %v", offset)
	}

	tt.Scroll(x, y, 0, -2000)
	tt.Frame()
	if top, ok := tt.Find(first); !ok || top.H <= 0 || top.Y != start.Y {
		t.Fatalf("scrolling back did not restore the first category: %+v", top)
	}
}
