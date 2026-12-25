package app

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

const moodsTimeout = 30 * time.Second

type moodsState struct {
	groups []youtube.MoodGroup
	load   task
	err    string
}

func (a *app) loadMoods() {
	s := &a.moods
	if len(s.groups) > 0 || s.load.busy() {
		return
	}
	s.err = ""
	client := a.client()
	startTask(a, &s.load, moodsTimeout, client.GetMoods, func(groups []youtube.MoodGroup, err error) {
		switch {
		case err != nil:
			s.err, _ = failure(err)
		case len(groups) == 0:
			s.err = "YouTube Music returned no moods or genres."
		default:
			s.groups = groups
		}
	})
}

func (a *app) openMood(mood youtube.Mood) {
	path := routeByID(routeMood).path(mood.Params)
	a.details.Put(path, detail{title: mood.Title})
	a.router.Push(path)
}

func (a *app) moodsPage(c *ui.Context) {
	s := &a.moods
	if len(s.groups) == 0 {
		ui.Column(c).Fill().Center().Children(func() {
			if s.err != "" {
				a.message(c, m3.IconError, "Could not load this page", firstLine(s.err), "Retry", a.loadMoods)
				return
			}
			m3.LoadingIndicator(c, 48, true)
		})
		return
	}
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().Padding(8, pageGutter, a.clearance()).Gap(28).Children(func() {
			for _, group := range s.groups {
				a.moodGroup(c, group)
			}
		})
	})
}

const (
	moodGap     = 12
	moodMinimum = 180
)

func (a *app) moodGroup(c *ui.Context, group youtube.MoodGroup) {
	sc := m3.Of(c).Scheme
	ui.Column(c.Key("moods-" + group.Title)).Gap(12).Children(func() {
		m3.EmphasizedText(c, m3.HeadlineSmall, group.Title).TextColor(sc.OnSurface)
		grid := ui.Row(c).FillWidth().Gap(moodGap).Wrap()
		width := grid.Bounds().W
		if width <= 0 {
			c.Invalidate()
			width = moodMinimum
		}
		columns := max(int((width+moodGap)/(moodMinimum+moodGap)), 1)
		tile := float32(int((width - float32(columns-1)*moodGap) / float32(columns)))
		grid.Children(func() {
			for _, mood := range group.Moods {
				a.moodTile(c, mood, tile)
			}
		})
	})
}

func (a *app) moodTile(c *ui.Context, mood youtube.Mood, width float32) {
	sc := m3.Of(c).Scheme
	stripe := sc.Primary
	if mood.Color != 0 {
		stripe = ui.RGB(uint8(mood.Color>>16), uint8(mood.Color>>8), uint8(mood.Color))
	}
	b := ui.ButtonBase(c.Key("mood-" + mood.Params))
	b.Width(width).Height(60).Radius(m3.Large).PaddingX(14).Gap(12).AlignItems(ui.Center).Cursor(ui.CursorPointer).
		Label(mood.Title).Border(1, sc.Hairline()).
		Background(m3.StateFill(sc.SurfaceContainerHigh.Mix(stripe, 0.14), sc.OnSurface, b.Hovered(), b.Pressed(), b.FocusVisible()))
	b.Children(func() {
		ui.Box(c).Size(5, 28).Radius(m3.Full).Background(stripe).Shrink(0)
		m3.EmphasizedText(c, m3.TitleSmall, mood.Title).Grow(1).MinWidth(0).SingleLine().TextColor(sc.OnSurface)
	})
	if b.Clicked() {
		a.openMood(mood)
	}
}

func (a *app) exploreLinks(c *ui.Context) {
	ui.Row(c).Padding(8, pageGutter, 4).Gap(12).Wrap().Children(func() {
		if m3.Button(c, m3.ButtonSpec{Label: "Moods & genres", Icon: m3.IconPalette, Kind: m3.Tonal, Size: m3.Regular48, Key: "open-moods"}).Clicked() {
			a.navigate(routeMoods)
		}
		if m3.Button(c, m3.ButtonSpec{Label: "Charts", Icon: m3.IconTrending, Kind: m3.Tonal, Size: m3.Regular48, Key: "open-charts"}).Clicked() {
			a.navigate(routeCharts)
		}
	})
}

func loadMood(ctx context.Context, c *youtube.Client, params string, _ func(*youtube.BrowseResult)) (*youtube.BrowseResult, error) {
	return c.GetMood(ctx, params)
}
