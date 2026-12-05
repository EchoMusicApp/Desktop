package app

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
)

// Floating lyrics: a borderless window that stays above every other window
// (games, browsers, full-screen apps) and shows the line being sung, alone
// or in a music card, a pill or beside a turning record. The window itself
// is invisible, and lets the mouse through but where it shows something.
// Drag it anywhere; its position is remembered. What it shows and how is
// chosen in Settings > Appearance > Floating lyrics.

const (
	floatLyricsMinWidth  = 200
	floatLyricsMinHeight = 50
	floatLyricsRadius    = 20
	floatLyricsStateKey  = "echomusic-floating-lyrics"
	floatControlsHeight  = 40
	floatCardRadius      = 22
	floatCardRoom        = 12 // around the card, to lift and tilt into
	floatMaxSeeThrough   = 90 // percent: the card's edge and words still show where it is
)

// floatShadow darkens the edges of the words so they stay readable over
// any window, light or dark, with no panel behind them.
var floatShadow = ui.RGB(0, 0, 0).Alpha(0.85)

// A floatOption is one choice of a floating lyrics setting: its value in
// settings.json ("" is the default) and its label.
type floatOption struct{ value, label string }

var (
	floatLayouts = []floatOption{{"", "Lyrics"}, {"card", "Music card"}, {"pill", "Pill"}, {"vinyl", "Vinyl"}}
	floatStyles  = []floatOption{
		{"", "Classic"}, {"glow", "Glow"}, {"karaoke", "Karaoke"}, {"highlight", "Highlight"},
		{"neon", "Neon"}, {"sunset", "Sunset"}, {"ice", "Ice"}, {"rainbow", "Rainbow"}, {"minimal", "Minimal"},
	}
	floatAnimations = []floatOption{
		{"", "Slide"}, {"fade", "Fade"}, {"zoom", "Zoom"}, {"blur", "Blur"},
		{"bounce", "Bounce"}, {"pop", "Pop"}, {"dreamy", "Dreamy"}, {"cascade", "Cascade"},
		{"wave", "Wave"}, {"none", "None"},
	}
	floatFonts = []floatOption{
		{"", "App font"}, {"serif", "Serif"}, {"elegant", "Elegant"}, {"mono", "Mono"},
		{"typewriter", "Typewriter"}, {"display", "Display"}, {"condensed", "Condensed"},
		{"hand", "Handwritten"}, {"script", "Script"}, {"comic", "Comic"},
	}
	floatCardLooks = []floatOption{
		{"", "Album colours"}, {"artwork", "Album cover"}, {"vivid", "Vivid"}, {"glass", "Glass"}, {"dark", "Dark"},
	}
	floatSizes  = []floatOption{{"small", "Small"}, {"", "Medium"}, {"large", "Large"}, {"huge", "Huge"}}
	floatWidths = []floatOption{{"", "Narrow"}, {"wide", "Wide"}}
)

// floatingLyricsWindow is the window, and the part of it that takes the
// mouse.
type floatingLyricsWindow struct {
	win atomic.Pointer[mygo.Window]
	// region is what was last given the window to take the mouse on: nil
	// before any was.
	region []mygo.Rectangle
	// stopOnTop stops keeping the window over full-screen apps.
	stopOnTop func()
}

// floatingUI is what the app keeps for the floating lyrics: the artwork it
// shows and the settings menu that is open.
type floatingUI struct {
	cover, disc, backdrop coverState
	menu                  string
	// scrub is where the card's progress bar is, which scrubbing is set
	// while it is dragged.
	scrub     float64
	scrubbing bool
	// scrubSong and scrubPeer are the song, and the device, the bar was
	// dragged on: it seeks there as it lets go only if they still play.
	scrubSong, scrubPeer string
	// barDrawn is whether the card's progress bar was drawn this frame: one
	// gone from sight, as the card goes, ends its drag, seeking nowhere.
	barDrawn bool
	// seeing is set while the transparency slider is dragged, which saves
	// the setting once it lets go.
	seeing bool
	// reveal brings the floating lyrics' settings card into view once it
	// is laid out.
	reveal bool
	// resizing is set while the card's grip is dragged, the card's size
	// following it.
	resizing     bool
	cardW, cardH float32
	// spotX and spotY are where the pointer was last over the card or
	// pill, as fractions of its width and height.
	spotX, spotY float32
	// hits are what the themed lyrics show in the window this frame, in its
	// coordinates: the mouse goes through the rest of it.
	hits []ui.Rect
}

// floatSpot is the light that follows the pointer over a card or pill: at
// x, y, as fractions of its width and height, as strong as strength, 0
// for none. in is whether the pointer is over it.
type floatSpot struct {
	x, y, strength float32
	in             bool
}

// floatingHover lights e up under the pointer, unless the setting says
// not to: the light follows the pointer, and fades in as it comes over e
// and out as it leaves. The window's root follows the pointer, not e: an
// element that follows it is no longer one that only drags the window,
// and pressing e would no longer move it.
//
// Whether the pointer is over e is by e's place before it lifts and tilts,
// not by e.Hovered(), which follows the tilted shape: at its edge, the
// tilt would take the card from under the pointer, which would let it
// fall flat and come back under the pointer, over and over.
func (a *app) floatingHover(c *ui.Context, e ui.Element) floatSpot {
	x, y, over := c.Root().PointerPosition()
	b := e.LayoutBounds()
	in := over && b.W > 0 && b.H > 0 && b.Contains(x, y)
	if a.settings.FloatingLyricsNoHover {
		return floatSpot{in: in}
	}
	u := &a.floatUI
	if in {
		u.spotX, u.spotY = (x-b.X)/b.W, (y-b.Y)/b.H
	}
	follow := ui.Animation{Spring: ui.SpringOptions{Duration: 350 * time.Millisecond}}
	return floatSpot{
		x:        e.AnimateTo("spot-x", u.spotX, follow),
		y:        e.AnimateTo("spot-y", u.spotY, follow),
		strength: e.AnimateTo("spot", pick[float32](in, 1, 0), ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseInOut, NonMotion: true}),
		in:       in,
	}
}

func (a *app) floatingLyricsOn() bool {
	return a.settings.FloatingLyrics
}

func (a *app) setFloatingLyrics(on bool) {
	if a.settings.FloatingLyrics == on {
		return
	}
	a.settings.FloatingLyrics = on
	if on {
		a.loadFloatingLyrics()
	}
	a.syncFloatingLyrics()
	a.saveSettings()
}

// loadFloatingLyrics looks up the lyrics of the song playing, if any, for
// the floating lyrics turning on.
func (a *app) loadFloatingLyrics() { a.loadLyrics() }

// floatingResizable reports whether the window can be resized by hand. On
// Windows it cannot, as its frame would show over the clear window, so its
// size follows the settings instead.
func floatingResizable() bool { return runtime.GOOS != "windows" }

// floatingScale is how much larger than medium the text size is; the
// window and what is in it grow with it.
func floatingScale(size string) float32 { return floatingFontSize(size) / floatingFontSize("") }

// floatingWindowSize is the window's size for a type, text size and width.
// Narrow, the line being sung wraps onto two or three lines; wide, it
// mostly fits on one.
func floatingWindowSize(layout, size string, wide bool) (width, height int) {
	narrow, long := [2]float32{340, 210}, [2]float32{640, 170}
	switch layout {
	case "card":
		narrow, long = [2]float32{360, 270}, [2]float32{560, 250}
	case "pill":
		narrow, long = [2]float32{400, 72}, [2]float32{640, 72}
	case "vinyl":
		narrow, long = [2]float32{470, 180}, [2]float32{700, 180}
	// The lyrics in a full screen theme, which needs room around the line.
	case "constellation":
		narrow, long = [2]float32{460, 320}, [2]float32{660, 340}
	case "messages":
		narrow, long = [2]float32{340, 420}, [2]float32{460, 440}
	case "fisheye":
		narrow, long = [2]float32{340, 380}, [2]float32{420, 460} // a round lens
	case "code":
		narrow, long = [2]float32{420, 200}, [2]float32{660, 200}
	}
	wh := narrow
	if wide {
		wh = long
	}
	k := floatingScale(size)
	return int(wh[0] * k), int(wh[1] * k)
}

func (a *app) syncFloatingLyrics() {
	if !a.floatingLyricsOn() {
		// A drag on its progress bar ends as the window goes: opened again,
		// it shows where the song is, and seeks nowhere it was dragged to.
		a.floatUI.scrubbing = false
	}
	d := a.desktop
	if d == nil {
		return
	}
	if !a.floatingLyricsOn() || d.quitting {
		d.closeFloatingLyrics()
		return
	}
	if w := d.floating.win.Load(); w != nil {
		w.Invalidate()
		return
	}
	// Opening, it shows the song's lyrics, a song paused since the app
	// started too: looked up once, unless they are already.
	a.loadFloatingLyrics()
	s := &a.settings
	width, height := a.floatingSize(floatingShape(s), s.FloatingLyricsSize, s.FloatingLyricsWide)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     "Echo Music Lyrics",
		Width:     width,
		Height:    height,
		MinWidth:  floatLyricsMinWidth,
		MinHeight: floatLyricsMinHeight,
		StateKey:  floatLyricsStateKey,
		// On Windows a panel is a tool window, and a resizable window keeps a
		// frame: DWM draws both as a dark box and a line over what should
		// be clear. AlwaysOnTop and SkipTaskbar do the rest of a panel's job.
		Panel:         runtime.GOOS == "darwin",
		DisableResize: !floatingResizable(),
		AlwaysOnTop:   true,
		SkipTaskbar:   true,
		Hidden:        true,
		Frameless:     true,
		Transparent:   true,
		DisableShadow: runtime.GOOS != "darwin",
		CornerRadius:  pick(runtime.GOOS == "darwin", floatLyricsRadius, 0), // Windows 11 outlines rounded frameless windows
		Content:       ui.View(a.floatingLyricsView),
	})
	d.floating.win.Store(w)
	borderlessFloatingLyrics(w)
	// The window comes back where it was, at the size it had: the size of
	// the type, text size and width it was fitted to, or one the user gave
	// it by hand, which stays. For others, chosen while it was closed, it
	// takes theirs where it is. On Windows, which cannot resize it by
	// hand, it always does: the size may be from a build that could.
	if !floatingResizable() || s.FloatingLyricsFit != floatingFit(floatingShape(s), s.FloatingLyricsSize, s.FloatingLyricsWide) {
		a.fitFloatingLyrics(floatingShape(s), s.FloatingLyricsSize, s.FloatingLyricsWide)
	}
	w.OnClose(func(e *mygo.CloseEvent) {
		if d.quitting {
			return
		}
		// Closing the window (Alt+F4, its close button) turns the feature off.
		e.PreventDefault()
		d.update(func() { a.setFloatingLyrics(false) })
	})
	w.OnClosed(func() { d.floating.win.CompareAndSwap(w, nil) })
	w.ShowInactive()
	d.floating.stopOnTop = keepFloatingOnTop(w)
}

// fitFloatingLyrics sizes the window, where it is, for a type, text size
// and width, and remembers that its size is theirs. A window that is
// closed is fitted when it opens.
func (a *app) fitFloatingLyrics(layout, size string, wide bool) {
	if a.desktop == nil {
		return
	}
	w := a.desktop.floating.win.Load()
	if w == nil {
		return
	}
	w.SetSize(a.floatingSize(layout, size, wide))
	if fit := floatingFit(layout, size, wide); a.settings.FloatingLyricsFit != fit {
		a.settings.FloatingLyricsFit = fit
		a.saveSettings()
	}
}

// floatingSize is the window's size for a type, text size and width: for
// the card, the size it was dragged to, if it was.
func (a *app) floatingSize(layout, size string, wide bool) (width, height int) {
	s := &a.settings
	if layout == "card" && s.FloatingLyricsCardWidth > 0 && s.FloatingLyricsCardHeight > 0 {
		w, h := floatingCardBounds(size, float32(s.FloatingLyricsCardWidth), float32(s.FloatingLyricsCardHeight))
		return int(w), int(h)
	}
	return floatingWindowSize(layout, size, wide)
}

// floatingShape is what the window's size is fitted to: its type, or for
// the lyrics alone in a full screen theme, the theme.
func floatingShape(s *settings.Settings) string {
	if s.FloatingLyricsLayout == "" && floatingThemed(s.FloatingLyricsTheme) {
		return s.FloatingLyricsTheme
	}
	return s.FloatingLyricsLayout
}

// floatingThemed reports whether theme is one of the full screen's themes
// other than the line by line one.
func floatingThemed(theme string) bool {
	return theme != "" && floatChosen(fullScreenThemes, theme).value == theme
}

// floatingCardBounds keeps a card's window, of width w and height h, as
// large as its title, two lines of lyrics, the next line and the progress
// need at the text size, so that none of them runs into another, and as
// small as stays a card rather than a box of empty room.
func floatingCardBounds(size string, w, h float32) (float32, float32) {
	k := floatingScale(size)
	return min(max(w, 320*k), 760*k), min(max(h, 245*k), 420*k)
}

// floatingFit names a type, text size and width, for which a window size
// was chosen.
func floatingFit(layout, size string, wide bool) string {
	return layout + "|" + size + "|" + pick(wide, "wide", "narrow")
}

func (d *desktop) closeFloatingLyrics() {
	if d == nil {
		return
	}
	if stop := d.floating.stopOnTop; stop != nil {
		d.floating.stopOnTop = nil
		stop()
	}
	if w := d.floating.win.Swap(nil); w != nil {
		w.Destroy()
	}
	d.floating.region = nil
}

func (d *desktop) invalidateFloatingLyrics() {
	if w := d.floating.win.Load(); w != nil {
		w.Invalidate()
	}
}

// floatingInputRegion lets the mouse through the window but on hits, what
// it shows, so that its invisible rest never blocks the app under it. With
// none, as before the themed lyrics show anything, all of it lets the
// mouse through.
func (a *app) floatingInputRegion(hits ...ui.Rect) {
	d := a.desktop
	if d == nil {
		return
	}
	w := d.floating.win.Load()
	if w == nil {
		return
	}
	const pad = 6
	region := []mygo.Rectangle{} // not nil, which is all of the window
	for _, hit := range hits {
		if hit.W <= 0 || hit.H <= 0 {
			continue
		}
		x, y := int(math.Floor(float64(hit.X)))-pad, int(math.Floor(float64(hit.Y)))-pad
		region = append(region, mygo.Rectangle{
			X: x, Y: y,
			Width:  int(math.Ceil(float64(hit.X+hit.W))) + pad - x,
			Height: int(math.Ceil(float64(hit.Y+hit.H))) + pad - y,
		})
	}
	if d.floating.region != nil && slices.Equal(d.floating.region, region) {
		return
	}
	d.floating.region = region
	w.SetInputRegion(region)
}

// floatHit marks hit, in the window's coordinates, as showing some of the
// themed lyrics in the floating window, which the mouse does not go
// through there.
func (a *app) floatHit(hit ui.Rect) {
	if hit.W > 0 && hit.H > 0 {
		a.floatUI.hits = append(a.floatUI.hits, hit)
	}
}

// rectAcross is where r and clip overlap, empty where they do not.
func rectAcross(r, clip ui.Rect) ui.Rect {
	x, y := max(r.X, clip.X), max(r.Y, clip.Y)
	return ui.Rect{X: x, Y: y, W: max(min(r.X+r.W, clip.X+clip.W)-x, 0), H: max(min(r.Y+r.H, clip.Y+clip.H)-y, 0)}
}

// rectAround is the smallest rectangle around r and s, either of which
// may be empty.
func rectAround(r, s ui.Rect) ui.Rect {
	switch {
	case r.W <= 0 || r.H <= 0:
		return s
	case s.W <= 0 || s.H <= 0:
		return r
	}
	x, y := min(r.X, s.X), min(r.Y, s.Y)
	return ui.Rect{X: x, Y: y, W: max(r.X+r.W, s.X+s.W) - x, H: max(r.Y+r.H, s.Y+s.H) - y}
}

// floatingLyricsButton is the pin toggle shown in the player bar and the
// lyrics panel.
func (a *app) floatingLyricsButton(c *ui.Context, key string) {
	on := a.floatingLyricsOn()
	label := "Pin lyrics on screen"
	if on {
		label = "Unpin lyrics from screen"
	}
	pin := m3.IconButton(c, m3.IconButtonSpec{
		Icon: m3.IconPushPin, Label: label, Key: key, Toggle: true, Selected: on,
	}).Tooltip("Double-click for floating lyrics settings")
	if pin.Clicked() {
		a.setFloatingLyrics(!on)
	}
	if pin.DoubleClicked() {
		// Its two clicks turned the lyrics on and off again: as they were.
		a.openFloatingLyricsSettings()
	}
}

// appearanceTab is the Settings tab that holds the floating lyrics' card.
// It is found once settingsCategories is made: the categories draw the
// card, whose pin button opens this tab.
var appearanceTab = -1

func init() {
	for i, category := range settingsCategories {
		if category.title == "Appearance" {
			appearanceTab = i
		}
	}
}

// openFloatingLyricsSettings shows Settings at the floating lyrics' card,
// the last of Appearance.
func (a *app) openFloatingLyricsSettings() {
	if i := appearanceTab; i >= 0 {
		a.settingsTab = i
		a.floatUI.reveal = true
	}
	a.navigate(routeSettings)
}

// floatingOpensApp brings Echo Music back when handle, which moves the
// floating window, is double-clicked.
func (a *app) floatingOpensApp(handle ui.Element) {
	if handle.WindowDoubleClicked() && a.desktop != nil {
		a.desktop.bringToFront()
	}
}

func (a *app) floatingLyricsView(c *ui.Context) {
	a.beginArtFrame()
	base := a.resolveTheme(c)
	seed, style := base.Seed, base.Style
	if colour, ok := a.albumColour(); ok {
		// The window takes the colors of the album playing, whatever colors
		// the app has.
		seed, style = colour, m3.Vibrant
	} else if style == m3.Gradient {
		style = m3.Vibrant
	}
	theme := *m3.New(m3.Config{Seed: seed, Mode: m3.Dark, Style: style, Font: base.Font}, true)
	white := ui.RGB(255, 255, 255)
	theme.Scheme.OnSurface = white
	theme.Scheme.OnSurfaceVariant = white.Alpha(0.75)
	m3.Provide(c, &theme)
	// After Provide: setting the theme paints the root with its surface. The
	// window shows nothing of its own.
	c.Root().Background(ui.Transparent)
	sc := theme.Scheme
	k := floatingScale(a.settings.FloatingLyricsSize)
	if !a.floatUI.barDrawn {
		a.floatUI.scrubbing = false
	}
	a.floatUI.barDrawn = false
	var hit ui.Element
	switch a.settings.FloatingLyricsLayout {
	case "card":
		hit = a.floatingCard(c, sc, k)
	case "pill":
		hit = a.floatingPill(c, sc, k)
	case "vinyl":
		hit = a.floatingVinyl(c, sc, k)
	default:
		if floatingThemed(a.settings.FloatingLyricsTheme) && a.floatingShowsSyncedLyrics() {
			// The themes show their words here and there in the window, which
			// takes the mouse only on them and on the controls.
			a.floatUI.hits = a.floatUI.hits[:0]
			a.floatingThemedLyrics(c, k)
			a.floatingInputRegion(a.floatUI.hits...)
			return
		}
		hit = a.floatingLyricsOnly(c, sc)
	}
	if b := hit.LayoutBounds(); b.W > 0 && b.H > 0 {
		a.floatingInputRegion(b)
	} else {
		// Not measured yet, as just after the themes gave way to it: the
		// window takes the mouse all over until it is, next frame.
		a.floatUI.hits = a.floatUI.hits[:0]
		if a.floatingWholeWindow() {
			c.AnimationFrame()
		}
	}
}

// floatingWholeWindow lets the floating window take the mouse all over,
// reporting whether it did not before.
func (a *app) floatingWholeWindow() bool {
	d := a.desktop
	if d == nil {
		return false
	}
	if w := d.floating.win.Load(); w != nil && d.floating.region != nil {
		d.floating.region = nil
		w.SetInputRegion(nil)
		return true
	}
	return false
}

// floatingThemedLyrics shows the lyrics as the full screen does in one of
// its themes, Constellation, Messages or Fisheye, with nothing behind them,
// as the lyrics alone are: the words read over any window by their
// shadows. The controls come at the foot while the pointer is on it.
func (a *app) floatingThemedLyrics(c *ui.Context, k float32) ui.Element {
	panel := ui.Column(c.Key("float-theme")).Fill().DragWindow().Label("Floating lyrics")
	a.floatingOpensApp(panel)
	hovered := panel.Hovered()
	fade := floatingFade(panel, hovered)
	panel.Children(func() {
		switch a.settings.FloatingLyricsTheme {
		case "constellation":
			a.constellationLyrics(c, true)
		case "messages":
			w, _ := c.Size()
			a.messagesPage(c, messagesRoom{size: 14 * k, width: w - 28*k, top: 14 * k, side: 14 * k, bottom: true, shadow: true})
		case "fisheye":
			a.fisheyeLyrics(c, true)
		case "code":
			a.codeLyrics(c, 19*k, true)
		}
		ui.Row(c.Key("float-theme-foot")).FillWidth().Shrink(0).Justify(ui.Center).Padding(0, 0, 8).Children(func() {
			// The controls take the mouse while hidden too, for it to bring
			// them, as under the lyrics alone.
			foot := a.floatingControls(c, fade, hovered, ui.Center).LayoutBounds()
			if foot.W <= 0 {
				c.AnimationFrame() // where they are is known from the next frame
			}
			a.floatHit(foot)
		})
	})
	return panel
}

// floatingLyricsOnly shows just the words, with the controls under them
// while the pointer is on them.
func (a *app) floatingLyricsOnly(c *ui.Context, sc m3.Scheme) ui.Element {
	var group ui.Element
	ui.Column(c.Key("float-lyrics")).Fill().Padding(10, 18).Justify(ui.Center).DragWindow().Label("Floating lyrics").Children(func() {
		plain := a.floatingShowsPlainLyrics()
		group = ui.Column(c.Key("float-group")).FillWidth().MinHeight(0).Shrink(1).Gap(12).DragWindow()
		a.floatingOpensApp(group)
		if plain {
			group.Grow(1)
		}
		hovered := group.Hovered()
		fade := floatingFade(group, hovered)
		group.Children(func() {
			body := ui.Column(c.Key("float-body")).FillWidth().MinHeight(0).Shrink(1).AlignItems(ui.Center)
			if plain {
				body.Grow(1) // plain lyrics scroll in all the room there is
			}
			body.Children(func() {
				a.floatingLyricsBody(c, sc, floatBody{scale: 1, maxLines: 3, align: ui.Center, next: true, voice: true})
			})
			a.floatingControls(c, fade, hovered, ui.Center)
		})
	})
	return group
}

// floatingCard is a see-through music card: the artwork, title and artist,
// the lyrics and how far the song has played.
func (a *app) floatingCard(c *ui.Context, sc m3.Scheme, k float32) ui.Element {
	white := sc.OnSurface
	if a.effectivePlaying() {
		c.After(250 * time.Millisecond) // the progress moves on
	}
	var card ui.Element
	room := ui.Box(c.Key("float-card-room")).Fill().Padding(floatCardRoom)
	room.Children(func() {
		card = ui.Column(c.Key("float-card")).Fill().Padding(14*k, 16*k).Gap(10 * k).Radius(floatCardRadius).Clip().
			DragWindow().Label("Floating music card")
		a.floatingOpensApp(card)
		spot := a.floatingHover(c, card)
		floatingSurface(card, sc, floatCardRadius, a.settings.FloatingLyricsCardLook, a.floatingSolid(), !a.settings.FloatingLyricsStill, a.effectivePlaying(), spot)
		// Under the pointer the whole card lifts and leans toward it, over a
		// shadow; not while its corner is dragged, which a tilt would throw.
		if lift := spot.strength; lift > 0.01 && !a.floatUI.resizing {
			grow := 1 + 0.035*lift
			card.TransformOrigin(0.5, 0.5).Scale(grow, grow).
				RotateX((0.5-spot.y)*8*lift).RotateY((spot.x-0.5)*10*lift).Perspective(900).
				Shadow(0, 8*lift, 18*lift, 0, ui.RGB(0, 0, 0).Alpha(0.35*lift))
		}
		a.floatingCardBody(c, sc, k, card, room, white, spot.in)
	})
	return card
}

func (a *app) floatingCardBody(c *ui.Context, sc m3.Scheme, k float32, card, room ui.Element, white ui.Color, hovered bool) {
	card.Children(func() {
		if a.settings.FloatingLyricsCardLook == "artwork" {
			a.floatingBackdrop(c, card)
		}
		ui.Row(c.Key("card-head")).FillWidth().Shrink(0).Gap(12 * k).AlignItems(ui.Center).Children(func() {
			art := 52 * k
			if a.settings.FloatingLyricsCardLook != "artwork" { // the cover is the card already
				a.floatingArt(c, &a.floatUI.cover, art, 12*k)
			}
			title, artist := a.floatingTitle()
			ui.Column(c.Key("card-title")).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(15*k).FontWeight(700).TextColor(white).TextShadow(0, 1, 4, floatShadow).SingleLine()
				if artist != "" {
					ui.Text(c, artist).FontSize(12.5*k).TextColor(white.Alpha(0.8)).TextShadow(0, 1, 4, floatShadow).SingleLine()
				}
			})
			a.floatingCorner(c, sc, hovered)
		})
		ui.Column(c.Key("card-lyrics")).FillWidth().Grow(1).MinHeight(0).Justify(ui.Center).Clip().Children(func() {
			a.floatingLyricsBody(c, sc, floatBody{scale: 0.78, maxLines: 2, align: ui.Start, next: true})
		})
		a.floatingProgress(c, sc, k)
		a.floatingCardGrip(c, room, hovered)
	})
}

// floatingPill is a capsule with the artwork and the line being sung, as
// small as the lyrics get.
func (a *app) floatingPill(c *ui.Context, sc m3.Scheme, k float32) ui.Element {
	pill := ui.Row(c.Key("float-pill")).Fill().Padding(6*k, 12*k, 6*k, 6*k).Gap(10 * k).AlignItems(ui.Center).
		Radius(m3.Full).Clip().DragWindow().Label("Floating lyrics pill")
	a.floatingOpensApp(pill)
	spot := a.floatingHover(c, pill)
	floatingSurface(pill, sc, m3.Full, "", a.floatingSolid(), !a.settings.FloatingLyricsStill, a.effectivePlaying(), spot)
	hovered := spot.in
	pill.Children(func() {
		art := 46 * k
		a.floatingArt(c, &a.floatUI.cover, art, art/2)
		ui.Column(c.Key("pill-lyrics")).Grow(1).Basis(0).MinWidth(0).FillHeight().Justify(ui.Center).Children(func() {
			a.floatingLyricsBody(c, sc, floatBody{scale: 0.62, maxLines: 1, align: ui.Start})
		})
		a.floatingCorner(c, sc, hovered)
	})
	return pill
}

// floatingVinyl turns the artwork on a record while the song plays, with
// the lyrics beside it.
func (a *app) floatingVinyl(c *ui.Context, sc m3.Scheme, k float32) ui.Element {
	white := sc.OnSurface
	row := ui.Row(c.Key("float-vinyl")).Fill().Padding(10*k, 16*k).Gap(16 * k).AlignItems(ui.Center).
		DragWindow().Label("Floating lyrics record")
	a.floatingOpensApp(row)
	hovered := row.Hovered()
	fade := floatingFade(row, hovered)
	row.Children(func() {
		a.floatingDisc(c, 160*k)
		ui.Column(c.Key("vinyl-text")).Grow(1).Basis(0).MinWidth(0).Gap(6 * k).Justify(ui.Center).Children(func() {
			title, artist := a.floatingTitle()
			if artist != "" {
				title += " · " + artist
			}
			ui.Text(c, title).FontSize(12*k).FontWeight(600).TextColor(white.Alpha(0.75)).
				TextShadow(0, 1, 4, floatShadow).SingleLine()
			a.floatingLyricsBody(c, sc, floatBody{scale: 0.8, maxLines: 2, align: ui.Start, next: true})
			a.floatingControls(c, fade, hovered, ui.Start)
		})
	})
	return row
}

// floatingDisc is a record of diameter d with the artwork as its label,
// turning at 33⅓ rpm while the song plays.
func (a *app) floatingDisc(c *ui.Context, d float32) {
	white, vinyl := ui.RGB(255, 255, 255), ui.RGB(17, 17, 19)
	angle := float32(math.Mod(a.effectivePosition().Seconds()*200, 360))
	if a.effectivePlaying() {
		c.AnimationFrame()
	}
	ui.Box(c.Key("vinyl-wrap")).Size(d, d).Shrink(0).Children(func() {
		ui.Box(c.Key("vinyl-disc")).Size(d, d).Radius(d/2).Clip().Center().Background(vinyl).
			TransformOrigin(0.5, 0.5).Rotate(angle).Children(func() {
			for i, f := range []float32{0.94, 0.84, 0.74, 0.64} { // the grooves
				ring := d * f
				ui.Box(c.Key(i)).Absolute().Left((d-ring)/2).Top((d-ring)/2).Size(ring, ring).Radius(ring/2).
					Border(1, white.Alpha(0.07)).PassThrough()
			}
			label := d * 0.46
			a.playerArtwork(&a.floatUI.disc, c, a.current.Thumbnail, 256, label, label/2)
			ui.Box(c.Key("hole")).Absolute().Left(d/2-4).Top(d/2-4).Size(8, 8).Radius(4).Background(vinyl).PassThrough()
		})
		// A light that stays where it is as the record turns under it.
		ui.Box(c.Key("vinyl-sheen")).Absolute().Left(0).Top(0).Size(d, d).Radius(d/2).
			Gradient(white.Alpha(0.12), ui.Transparent, 135).PassThrough()
	})
}

// albumColour is the color of the playing song's artwork, once it is known.
func (a *app) albumColour() (ui.Color, bool) {
	if a.thumbs == nil || a.current.Thumbnail == "" {
		return ui.Color{}, false
	}
	colour, has, _ := a.thumbs.Colour(a.current.Thumbnail)
	return colour, has
}

// floatingSurface paints a card or pill in the colors of the album, from a
// glow at the corner of its artwork to dark, and glides to the next
// album's as the song changes. Moving, two glows of the album's colors
// drift slowly around it while the song plays. Under the pointer, a
// light follows it and the edge glows (spot).
//
// solid is how much of the background shows, from 1 for all of it down to
// nearly none, for a card that is see-through; the words, controls and
// edge stay as they are.
func floatingSurface(e ui.Element, sc m3.Scheme, radius float32, look string, solid float32, moving, playing bool, spot floatSpot) {
	glide := ui.Animation{Duration: 700 * time.Millisecond, Ease: ui.EaseInOut, Oklab: true}
	tint := e.AnimateColor("tint", sc.PrimaryContainer, glide)
	glow := e.AnimateColor("glow", sc.Primary, glide).Alpha(0.4 * solid)
	glow2 := e.AnimateColor("glow2", sc.Tertiary, glide).Alpha(0.3 * solid)
	edge := e.AnimateColor("edge", sc.Primary, glide).Alpha(0.22 + 0.5*spot.strength)
	light := e.AnimateColor("light", sc.Primary, glide)
	white, dark := ui.RGB(255, 255, 255), ui.RGB(10, 10, 14)
	glows := true // the album's colors glowing in it
	switch look {
	case "artwork": // floatingBackdrop draws the album art in it
		// Nothing over the cover but a soft white light under the pointer:
		// no edge in the album's color, which outlines it.
		light = white
		glows = false
	case "vivid":
		deep := e.AnimateColor("deep", sc.TertiaryContainer, glide)
		e.Gradient(tint.Alpha(0.95*solid), deep.Alpha(0.95*solid), 135).Border(1, edge)
	case "glass":
		e.Gradient(white.Alpha(0.18*solid), white.Alpha(0.05*solid), 160).Border(1, white.Alpha(0.28+0.3*spot.strength))
	case "dark":
		e.Background(dark.Alpha(0.94*solid)).Border(1, white.Alpha(0.08+0.3*spot.strength))
		glows = false
	default:
		e.Gradient(tint.Alpha(0.8*solid), dark.Alpha(0.74*solid), 135).Border(1, edge)
	}
	e.Draw(func(p *ui.Painter, r ui.Rect) {
		fill := func(center ui.Point, size float32, color ui.Color) {
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: center,
				Radius: r.W * size,
				Oklab:  true,
				Stops: []ui.GradientStop{
					{Color: color, At: 0},
					{Color: ui.Transparent, At: 1},
				},
			}, 0)
		}
		p.Clip(r, min(radius, r.H/2), func() {
			if spot.strength > 0.01 {
				defer fill(ui.Point{X: spot.x, Y: spot.y}, 0.45, light.Alpha(0.35*spot.strength))
			}
			switch {
			case !glows:
				return
			case !moving:
				fill(ui.Point{X: 0.1, Y: 0.15}, 0.7, glow)
				return
			}
			if playing {
				p.AnimationFrameRate(30)
			}
			t := float64(p.Now().UnixMilli()) / 1000
			fill(ui.Point{X: float32(0.5 + 0.45*math.Cos(t*0.35)), Y: float32(0.5 + 0.4*math.Sin(t*0.5))}, 0.7, glow)
			fill(ui.Point{X: float32(0.5 + 0.45*math.Cos(t*0.27+2.5)), Y: float32(0.5 + 0.4*math.Sin(t*0.41+1.2))}, 0.6, glow2)
		})
	})
}

// floatingBackdrop fills the card with the album art, sharp and cropped to
// the card's shape, as it is: nothing darkens it, and the words read over
// it by their shadows. It is under what the card shows by its z-index, as
// an element placed absolutely paints over those that are not.
func (a *app) floatingBackdrop(c *ui.Context, card ui.Element) {
	b := card.LayoutBounds()
	if b.W <= 0 || b.H <= 0 {
		return
	}
	side := max(b.W, b.H) // the square cover, covering the card
	ui.Box(c.Key("card-backdrop")).Absolute().Left((b.W-side)/2).Top((b.H-side)/2).Size(side, side).
		ZIndex(-1).PassThrough().Opacity(a.floatingSolid()).Children(func() {
		a.playerArtwork(&a.floatUI.backdrop, c, a.current.Thumbnail, 1200, side, 0)
	})
}

// floatingSolid is how much of a card's or pill's background shows, by the
// transparency the user chose: 1 for all of it, 0.1 at the most see-through.
func (a *app) floatingSolid() float32 {
	return 1 - float32(min(max(a.settings.FloatingLyricsSeeThrough, 0), floatMaxSeeThrough))/100
}

// floatingCardGrip is the handle in the card's corner that resizes it, and
// the window, which room fills.
func (a *app) floatingCardGrip(c *ui.Context, room ui.Element, hovered bool) {
	u, s := &a.floatUI, &a.settings
	grip := ui.ButtonBase(c.Key("card-grip")).Absolute().Right(4).Bottom(4).Size(20, 20).
		Cursor(ui.CursorResizeNWSE).Label("Resize the card").Tooltip("Drag to resize")
	dx, dy, dragging := grip.Dragged()
	switch {
	case dragging:
		if !u.resizing {
			b := room.LayoutBounds()
			u.resizing, u.cardW, u.cardH = true, b.W, b.H
		}
		u.cardW, u.cardH = floatingCardBounds(s.FloatingLyricsSize, u.cardW+dx, u.cardH+dy)
		if a.desktop != nil {
			if w := a.desktop.floating.win.Load(); w != nil {
				w.SetSize(int(u.cardW), int(u.cardH))
			}
		}
	case u.resizing:
		u.resizing = false
		s.FloatingLyricsCardWidth, s.FloatingLyricsCardHeight = int(u.cardW), int(u.cardH)
		a.saveSettings()
	}
	dot := ui.RGB(255, 255, 255).Alpha(0.55)
	grip.Opacity(pick[float32](hovered || u.resizing, 1, 0)).Draw(func(p *ui.Painter, r ui.Rect) {
		for _, d := range [][2]float32{{1, 1}, {2, 1}, {3, 1}, {1, 2}, {2, 2}, {1, 3}} {
			p.Fill(ui.Rect{X: r.X + r.W - d[0]*5, Y: r.Y + r.H - d[1]*5, W: 2.5, H: 2.5}, dot, 1.25)
		}
	})
}

func (a *app) floatingTitle() (title, artist string) {
	if a.current.VideoID == "" {
		return "Nothing playing", ""
	}
	return a.current.Title, shownArtist(a.current)
}

// floatingArt is the artwork; clicking it brings Echo Music back.
func (a *app) floatingArt(c *ui.Context, st *coverState, size, radius float32) ui.Element {
	b := ui.ButtonBase(c.Key("float-art")).Size(size, size).Shrink(0).Radius(radius).TransformOrigin(0.5, 0.5).
		Label("Open Echo Music").Tooltip("Open Echo Music").Cursor(ui.CursorPointer)
	b.Children(func() {
		a.playerArtwork(st, c, a.current.Thumbnail, 192, size, radius)
	})
	if b.Clicked() && a.desktop != nil {
		a.desktop.bringToFront()
	}
	return b
}

// floatingProgress is how far the song has played, as a thin bar over the
// times.
// The bar can be clicked or dragged to play from elsewhere in the song.
func (a *app) floatingProgress(c *ui.Context, sc m3.Scheme, k float32) {
	u := &a.floatUI
	u.barDrawn = true
	white := sc.OnSurface
	known := a.total > 0
	total, pos := a.total.Seconds(), &u.scrub
	if !known {
		var zero float64
		total, pos = 1, &zero
	} else if !u.scrubbing {
		u.scrub = min(max(a.effectivePosition().Seconds(), 0), total)
	}
	ui.Column(c.Key("float-progress")).FillWidth().Shrink(0).Children(func() {
		slider := m3.Slider(c, pos, 0, total, m3.SliderSpec{
			Label: "Song position", Key: "float-position", Thickness: 4,
			Wavy: a.settings.WavyProgress, Waving: a.effectivePlaying(), Disabled: !known,
		})
		changed := slider.Changed()
		was := u.scrubbing
		_, _, dragging := slider.Dragged()
		u.scrubbing = known && dragging
		switch {
		case u.scrubbing && !was:
			u.scrubSong, u.scrubPeer = a.current.VideoID, a.playTarget()
		case !known || u.scrubbing:
		case was && (u.scrubSong != a.current.VideoID || u.scrubPeer != a.playTarget()):
			// Another song, or device, came on while it was dragged: the place
			// was in the one before.
			u.scrub = min(max(a.effectivePosition().Seconds(), 0), total)
		case was || changed:
			a.scrub = u.scrub
			a.seek(time.Duration(u.scrub * float64(time.Second)))
		}
		ui.Row(c.Key("float-times")).FillWidth().Justify(ui.SpaceBetween).Children(func() {
			end := "--:--"
			if known {
				end = clock(a.total)
			}
			for _, s := range []string{clock(time.Duration(*pos * float64(time.Second))), end} {
				ui.Text(c, s).FontSize(10*k).TextColor(white.Alpha(0.75)).TextShadow(0, 1, 3, floatShadow).FontFeatures("tnum").SingleLine()
			}
		})
	})
}

func floatingFade(e ui.Element, hovered bool) float32 {
	return e.AnimateTo("controls", pick[float32](hovered, 1, 0), ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseInOut, NonMotion: true})
}

// floatingControls are the playback controls under the lyrics, shown while
// the pointer is on them. They keep their room while hidden so the words
// do not jump.
func (a *app) floatingControls(c *ui.Context, opacity float32, hovered bool, align ui.Align) ui.Element {
	return ui.Row(c.Key("float-controls")).AlignSelf(align).Shrink(0).Height(floatControlsHeight).
		Gap(2).Padding(0, 6).Radius(m3.Full).AlignItems(ui.Center).
		Background(ui.RGB(10, 10, 12).Alpha(0.78)).Opacity(opacity).Disabled(!hovered).Children(func() {
		a.floatingTransport(c)
		if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconOpenInNew, Label: "Open Echo Music", Size: m3.ExtraSmall32, Key: "float-open"}).Clicked() && a.desktop != nil {
			a.desktop.bringToFront()
		}
		a.floatingCloseButton(c)
	})
}

// floatingCorner shows playback bars in a card or pill, and the controls
// in their place while the pointer is on it.
func (a *app) floatingCorner(c *ui.Context, sc m3.Scheme, hovered bool) {
	ui.Row(c.Key("float-corner")).Shrink(0).Gap(2).AlignItems(ui.Center).Children(func() {
		switch {
		case hovered:
			a.floatingTransport(c)
			a.floatingCloseButton(c)
		case a.current.VideoID != "":
			notchBars(c, a.effectivePlaying() && a.playErr == "", sc.Primary)
		}
	})
}

func (a *app) floatingCloseButton(c *ui.Context) {
	if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconClose, Label: "Unpin lyrics", Size: m3.ExtraSmall32, Key: "float-close"}).Clicked() {
		a.setFloatingLyrics(false)
	}
}

func (a *app) floatingTransport(c *ui.Context) {
	if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconPrevious, Label: "Previous", Size: m3.ExtraSmall32, Key: "float-previous"}).Clicked() {
		a.previous()
	}
	loading := a.loading()
	icon, label := m3.IconPlay, "Play"
	if loading {
		label = "Loading"
	} else if a.effectivePlaying() {
		icon, label = m3.IconPause, "Pause"
	}
	if m3.IconButton(c, m3.IconButtonSpec{Icon: icon, Label: label, Size: m3.ExtraSmall32, Loading: loading, Key: "float-play-pause"}).Clicked() {
		a.togglePlay()
	}
	if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconNext, Label: "Next", Size: m3.ExtraSmall32, Key: "float-next"}).Clicked() {
		a.advance()
	}
}

// floatingShowsSyncedLyrics reports whether the window has the playing
// song's timed lyrics to show, which its themes need: while they load,
// fail or come without timing, it shows the lyrics alone, which say so.
func (a *app) floatingShowsSyncedLyrics() bool {
	l := &a.nowPlaying.lyrics
	return a.current.VideoID != "" && !a.current.IsEpisode() && !l.load.busy() &&
		l.videoID == a.current.VideoID && l.err == "" && len(l.synced) > 0
}

// floatingShowsPlainLyrics reports whether the window shows lyrics without
// timing, which scroll.
func (a *app) floatingShowsPlainLyrics() bool {
	l := &a.nowPlaying.lyrics
	return a.current.VideoID != "" && !a.current.IsEpisode() && !l.load.busy() &&
		l.videoID == a.current.VideoID && l.err == "" && len(l.synced) == 0
}

// textShadow is a text shadow that can be given both to an element and to
// a span; its zero value casts none.
type textShadow struct {
	x, y, blur float32
	color      ui.Color
}

func (s textShadow) span() ui.TextShadow { return ui.NewTextShadow(s.x, s.y, s.blur, s.color) }

func (s textShadow) apply(t ui.Element, scale float32) {
	if s.color.A > 0 {
		t.TextShadow(s.x*scale, s.y*scale, s.blur*scale, s.color)
	}
}

// floatLook is how a style draws the words.
type floatLook struct {
	sung, unsung ui.Color   // words sung so far (or a whole line) and the rest
	shadow       textShadow // the words not being sung
	sungShadow   textShadow // the word being sung, or a line without word timing
	highlight    ui.Color   // a pill behind the word being sung
	onHighlight  ui.Color   // the word in the pill
	rainbow      bool       // every word its own color, the colors flowing
	weight       int
}

func floatingLook(style string, sc m3.Scheme) floatLook {
	white, black := ui.RGB(255, 255, 255), ui.RGB(0, 0, 0)
	dark := textShadow{0, 2, 8, floatShadow}
	glow := func(c ui.Color, blur float32) textShadow { return textShadow{0, 0, blur, c} }
	look := floatLook{sung: white, unsung: white.Alpha(0.55), shadow: dark, sungShadow: dark, weight: 800}
	switch style {
	case "glow":
		look.unsung = white.Alpha(0.5)
		look.sungShadow = glow(sc.Primary.Alpha(0.95), 18)
	case "karaoke":
		look.sung, look.unsung = sc.Primary, white.Alpha(0.95)
	case "highlight":
		look.highlight, look.onHighlight = sc.Primary, sc.OnPrimary
	case "neon":
		look.sung, look.unsung = sc.Primary, sc.Primary.Alpha(0.45)
		look.shadow, look.sungShadow = glow(sc.Primary.Alpha(0.9), 14), glow(sc.Primary, 24)
		look.weight = 700
	case "sunset":
		look.sung, look.unsung = ui.RGB(255, 200, 96), white.Alpha(0.6)
		look.sungShadow = glow(ui.RGB(255, 112, 48).Alpha(0.95), 20)
	case "ice":
		look.sung, look.unsung = ui.RGB(186, 236, 255), white.Alpha(0.55)
		look.sungShadow = glow(ui.RGB(64, 190, 255).Alpha(0.95), 18)
	case "rainbow":
		look.rainbow = true
	case "minimal":
		look.unsung = white.Alpha(0.4)
		look.shadow = textShadow{0, 1, 3, black.Alpha(0.55)}
		look.sungShadow = look.shadow
		look.weight = 500
	}
	return look
}

// spans returns the words of a line in the look: the words sung so far
// lit, the one being sung in its own shadow or pill, and the rest dim. A
// line without word timing is lit whole, a span for each word, so that its
// words can come in one by one too.
func (look floatLook) spans(line lyrics.Line, index int, at time.Duration) []ui.Span {
	type word struct {
		text  string
		state int // -1 sung, 0 being sung, 1 not yet
	}
	var words []word
	whole := len(line.Words) == 0
	if whole {
		text := line.Text
		if strings.TrimSpace(text) == "" {
			text = "♪"
		}
		fields := strings.Fields(text)
		for i, f := range fields {
			if i < len(fields)-1 {
				f += " "
			}
			words = append(words, word{f, 0})
		}
	} else {
		sung := lyrics.IndexWordAt(line.Words, at)
		for i, w := range line.Words {
			state := 1
			switch {
			case i < sung:
				state = -1
			case i == sung:
				state = 0
			}
			words = append(words, word{w.Text, state})
		}
	}
	spans := make([]ui.Span, 0, len(words)+1)
	for i, w := range words {
		color, shadow := look.unsung, look.shadow
		switch w.state {
		case -1:
			color = look.sung
		case 0:
			color, shadow = look.sung, look.sungShadow
		}
		if look.rainbow {
			hue := rainbow(float64(index*47+i*36) + at.Seconds()*24)
			color = hue
			if w.state > 0 {
				color = hue.Alpha(0.5)
			}
			if w.state == 0 {
				shadow = textShadow{0, 0, 16, hue}
			}
		}
		if w.state == 0 && !whole && look.highlight.A > 0 {
			// The pill hugs the word, not the space after it.
			text := strings.TrimRight(w.text, " ")
			spans = append(spans, ui.Span{Text: text, Color: look.onHighlight, Background: look.highlight, Radius: 8, PaddingY: 2})
			if rest := w.text[len(text):]; rest != "" {
				spans = append(spans, ui.Span{Text: rest})
			}
			continue
		}
		spans = append(spans, ui.Span{Text: w.text, Color: color, Shadow: shadow.span()})
	}
	return spans
}

// style gives text the look's font and weight, at scale times the size for
// the smaller lines.
func (look floatLook) style(t ui.Element, font floatFont, size, scale float32) {
	weight := look.weight
	if scale < 1 {
		weight = max(weight-200, 400)
	}
	if font.maxWeight > 0 {
		weight = min(weight, font.maxWeight)
	}
	t.FontSize(size * scale).FontWeight(weight)
	if font.family != "" {
		t.Font(font.family)
	}
}

// rainbow is a bright color of the hue h, in degrees.
func rainbow(h float64) ui.Color {
	const s, v = 0.5, 1.0
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	chroma := v * s
	x := chroma * (1 - math.Abs(math.Mod(h/60, 2)-1))
	var r, g, b float64
	switch {
	case h < 60:
		r, g = chroma, x
	case h < 120:
		r, g = x, chroma
	case h < 180:
		g, b = chroma, x
	case h < 240:
		g, b = x, chroma
	case h < 300:
		r, b = x, chroma
	default:
		r, b = chroma, x
	}
	m := v - chroma
	channel := func(c float64) uint8 { return uint8(math.Round((c + m) * 255)) }
	return ui.RGB(channel(r), channel(g), channel(b))
}

// floatFont is a font for the lyrics: families to try in order, the
// Windows one, then the macOS one, then others, and the heaviest weight
// the font has, so that it is not made bold by smearing; 0 for no limit.
type floatFont struct {
	family    string
	maxWeight int
}

// fallingBackTo puts the app font after the font's own families, so that
// a computer with none of them, or a character none of them has, draws in
// the app font rather than the system's. A family the computer has still
// comes first.
func (f floatFont) fallingBackTo(app string) floatFont {
	if f.family != "" && app != "" {
		f.family += ", " + app
	}
	return f
}

func floatingFont(name string) floatFont {
	switch name {
	case "serif":
		return floatFont{"Georgia, Times New Roman, serif", 700}
	case "elegant":
		return floatFont{"Palatino Linotype, Didot, Palatino, Book Antiqua, serif", 700}
	case "mono":
		return floatFont{"Cascadia Mono, Consolas, Menlo, monospace", 700}
	case "typewriter":
		return floatFont{"Courier New, American Typewriter, Courier, monospace", 700}
	case "display":
		return floatFont{"Impact, Haettenschweiler, Arial Black", 400}
	case "condensed":
		return floatFont{"Bahnschrift Condensed, Bahnschrift, Avenir Next Condensed, Arial Narrow", 700}
	case "hand":
		return floatFont{"Ink Free, Marker Felt, Segoe Print", 400}
	case "script":
		return floatFont{"Segoe Script, Snell Roundhand, Brush Script MT", 700}
	case "comic":
		return floatFont{"Comic Sans MS, Chalkboard SE, Comic Neue", 700}
	}
	return floatFont{}
}

// floatingTransition is how a new line comes in and the old one goes.
func floatingTransition(animation string) ui.ElementTransition {
	t := ui.ElementTransition{Duration: 320 * time.Millisecond, Ease: ui.EaseOut, Position: true}
	switch animation {
	case "fade":
		t.Duration = 420 * time.Millisecond
		t.Enter, t.Exit = &ui.Motion{}, &ui.Motion{}
	case "zoom":
		t.Enter, t.Exit = &ui.Motion{Scale: 0.8}, &ui.Motion{Scale: 1.15}
	case "blur":
		t.Duration = 380 * time.Millisecond
		t.Enter, t.Exit = &ui.Motion{Blur: 10}, &ui.Motion{Blur: 10}
	case "bounce":
		t = m3.SpatialFast.Motion()
		t.Position = true
		t.Enter, t.Exit = &ui.Motion{Y: 28, Scale: 0.9}, &ui.Motion{Y: -12}
	case "pop": // springs up from small, and bursts on its way out
		t = m3.Spring{Stiffness: 520, Damping: 0.5}.Motion()
		t.Position = true
		t.Enter, t.Exit = &ui.Motion{Scale: 0.55}, &ui.Motion{Scale: 1.25, Blur: 6}
		t.ExitDuration = 180 * time.Millisecond
	case "dreamy": // slow, out of focus
		t.Duration = 650 * time.Millisecond
		t.Ease = ui.EaseInOut
		t.Enter, t.Exit = &ui.Motion{Blur: 14, Scale: 1.08}, &ui.Motion{Blur: 14, Scale: 0.94}
	case "none":
		t.Duration = -1
	default: // slide: the lines roll up
		t.Enter, t.Exit = &ui.Motion{Y: 18}, &ui.Motion{Y: -18}
	}
	return t
}

// floatWordTransition is how the i-th word of a new line comes in for the
// animations that bring the words in one after another; the old line goes
// all at once.
func floatWordTransition(i int, wave bool) ui.ElementTransition {
	delay := time.Duration(i) * 45 * time.Millisecond
	if wave { // each word springs up from below
		return ui.ElementTransition{
			Animation:    &ui.Animation{Spring: ui.SpringOptions{Duration: 560 * time.Millisecond, Bounce: 0.45}, Delay: delay},
			Position:     true,
			Enter:        &ui.Motion{Y: 22, Scale: 0.85},
			Exit:         &ui.Motion{Y: -10},
			ExitDuration: 160 * time.Millisecond,
			ExitDelay:    -1,
		}
	}
	// cascade: each word comes into focus
	return ui.ElementTransition{
		Animation:    &ui.Animation{Duration: 280 * time.Millisecond, Ease: ui.EaseOut, Delay: delay},
		Position:     true,
		Enter:        &ui.Motion{Y: 6, Blur: 8},
		Exit:         &ui.Motion{Blur: 6},
		ExitDuration: 160 * time.Millisecond,
		ExitDelay:    -1,
	}
}

func floatingFontSize(size string) float32 {
	switch size {
	case "small":
		return 20
	case "large":
		return 34
	case "huge":
		return 44
	}
	return 26
}

// Keys of the lines and words, of types of their own so that the line being
// sung never takes the key the next line had: it would move up rather than
// come in as its animation says.
type (
	floatLineKey struct {
		line int
		next bool
	}
	floatWordKey struct{ line, word int }
)

// floatBody is how a type shows the lyrics: at scale times the text size,
// the line being sung in up to maxLines lines, aligned so, and the next
// line under it if next.
type floatBody struct {
	scale    float32
	maxLines int
	align    ui.Align
	next     bool
	voice    bool // the words may follow the singer's voice
}

func (a *app) floatingLyricsBody(c *ui.Context, sc m3.Scheme, o floatBody) {
	l := &a.nowPlaying.lyrics
	white := sc.OnSurface
	look := floatingLook(a.settings.FloatingLyricsStyle, sc)
	font := floatingFont(a.settings.FloatingLyricsFont).fallingBackTo(m3.Of(c).Font)
	size := floatingFontSize(a.settings.FloatingLyricsSize) * o.scale
	dim := func(msg string) ui.Element {
		return ui.Text(c, msg).FontSize(max(13, 15*o.scale)).FontWeight(600).TextColor(white.Alpha(0.8)).TextShadow(0, 1, 6, floatShadow).
			TextAlign(o.align).MaxLines(min(2, o.maxLines))
	}
	switch {
	case a.current.VideoID == "":
		dim("Play a song to see its lyrics here").FillWidth()
	case a.current.IsEpisode():
		dim("Lyrics aren't available for podcasts").FillWidth()
	case l.load.busy() || l.videoID != a.current.VideoID && l.err == "":
		m3.LoadingIndicatorIn(c, 24, white).Label("Loading lyrics")
	case l.err != "":
		retry := l.videoID == "" // the lookup failed; a song without lyrics has none to retry
		if o.maxLines > 1 {
			dim(l.err).FillWidth()
			if retry && m3.Button(c, m3.ButtonSpec{Label: "Retry", Size: m3.ExtraSmall32, Kind: m3.TextOnly, Key: "float-retry"}).Clicked() {
				a.loadLyrics()
			}
			break
		}
		// One line of room, in the pill: the retry goes beside the message.
		ui.Row(c.Key("float-error")).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			dim(l.err).Grow(1).Basis(0).MinWidth(0)
			if retry && m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconRefresh, Label: "Retry", Size: m3.ExtraSmall32, Key: "float-retry"}).Clicked() {
				a.loadLyrics()
			}
		})
	case len(l.synced) > 0:
		at := a.effectivePosition()
		if a.effectivePlaying() {
			c.AnimationFrame()
		}
		now := lyrics.IndexAt(l.synced, at)
		line, _ := lineAt(l.synced, now)
		end := line.At + 4*time.Second
		if next, ok := lineAt(l.synced, now+1); ok {
			end = next.At
		}
		progress := lineProgress(line, end, at)
		animation := a.settings.FloatingLyricsAnimation
		ui.Column(c.Key(l.videoID)).FillWidth().AlignItems(o.align).Gap(6 * o.scale).Children(func() {
			box := ui.Column(c.Key("float-current")).FillWidth().AlignItems(o.align)
			box.Children(func() {
				voice, voiced := a.floatingVoice(o)
				switch {
				case voiced:
					words := func() {
						floatingVoiceWords(c, line, now, at, look, font, size, o, voice, animation)
					}
					if animation == "cascade" || animation == "wave" {
						words() // its words come in one by one
						return
					}
					ui.Column(c.Key(floatLineKey{line: now})).FillWidth().AlignItems(o.align).Transition(floatingTransition(animation)).Children(words)
				case animation == "cascade" || animation == "wave":
					words := func() ui.Element {
						return floatingWords(c, line, now, at, look, font, size, o, animation == "wave")
					}
					if o.maxLines == 1 {
						floatingTicker(c, progress, words)
					} else {
						words()
					}
				default:
					ui.Column(c.Key(floatLineKey{line: now})).FillWidth().AlignItems(o.align).Transition(floatingTransition(animation)).Children(func() {
						floatingLine(c, line, now, at, look, font, size, o, progress)
					})
				}
			})
			if !o.next || a.settings.FloatingLyricsHideNext {
				return
			}
			next, ok := lineAt(l.synced, now+1)
			if !ok || strings.TrimSpace(next.Text) == "" {
				return
			}
			fade := ui.ElementTransition{Duration: 300 * time.Millisecond, Enter: &ui.Motion{}}
			ui.Column(c.Key(floatLineKey{line: now + 1, next: true})).FillWidth().AlignItems(o.align).Transition(fade).Children(func() {
				t := ui.Text(c, next.Text).TextColor(look.unsung).TextAlign(o.align).SingleLine().FillWidth()
				look.style(t, font, size, 0.58)
				look.shadow.apply(t, 0.6)
			})
		})
	default:
		// Only plain lyrics: let the user scroll through them.
		ui.Scroll(c.Key("float-static")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			t := ui.Text(c, l.text).LineHeight(1.45).TextColor(look.sung).TextAlign(o.align).FillWidth()
			look.style(t, font, size, 0.6)
			look.shadow.apply(t, 0.7)
		})
	}
}

// floatingVoice is how loudly the singer sings now, for the words to follow
// in the Lyrics type, 0 while nothing plays; voiced is false where the
// words do not follow the voice.
func (a *app) floatingVoice(o floatBody) (level float32, voiced bool) {
	if !o.voice || a.settings.FloatingLyricsVoiceOff {
		return 0, false
	}
	if _, remote := a.activeLANPeer(); remote {
		return 0, false // the voice is on the device being controlled
	}
	if a.player != nil && a.player.Playing() {
		level, _ = a.player.Voice()
	}
	return level, true
}

// floatingVoiceWords draws the line being sung word by word: the word
// being sung swells and lifts with the singer's voice, and settles back
// once sung. A line without timed words swells whole, a little.
func floatingVoiceWords(c *ui.Context, line lyrics.Line, index int, at time.Duration, look floatLook, font floatFont, size float32, o floatBody, voice float32, animation string) {
	active := activeWordGroup(line, at)
	perWord := animation == "cascade" || animation == "wave"
	follow := ui.Animation{Spring: ui.SpringOptions{Duration: 140 * time.Millisecond}}
	row := ui.Row(c.Key("float-voice")).FillWidth().Wrap().Justify(o.align).AlignItems(ui.End).Gap(size * 0.24)
	if len(line.Words) == 0 {
		swell := row.AnimateTo("voice", voice, follow)
		row.TransformOrigin(pick[float32](o.align == ui.Center, 0.5, 0), 1).Scale(1+0.06*swell, 1+0.06*swell)
	}
	row.Children(func() {
		for i, word := range floatWordGroups(look.spans(line, index, at)) {
			t := ui.RichText(c.Key(floatWordKey{index, i}), word...)
			look.style(t, font, size, 1)
			t.LineHeight(1.2).Shrink(0).TransformOrigin(0.5, 1)
			if perWord {
				t.Transition(floatWordTransition(i, animation == "wave"))
			}
			swell := t.AnimateTo("voice", pick(i == active, voice, 0), follow)
			t.Scale(1+0.22*swell, 1+0.22*swell).Translate(0, -0.18*size*swell)
		}
	})
}

// activeWordGroup is which of the words floatWordGroups makes of the line
// holds the word being sung, or -1.
func activeWordGroup(line lyrics.Line, at time.Duration) int {
	sung := lyrics.IndexWordAt(line.Words, at)
	if sung < 0 {
		return -1
	}
	group, inGroup := 0, 0
	for i, w := range line.Words {
		if strings.HasPrefix(w.Text, " ") && inGroup > 0 {
			group, inGroup = group+1, 0
		}
		if strings.Trim(w.Text, " ") == "" {
			if i == sung {
				return -1
			}
		} else {
			if i == sung {
				return group
			}
			inGroup++
		}
		if strings.HasSuffix(w.Text, " ") && inGroup > 0 {
			group, inGroup = group+1, 0
		}
	}
	return -1
}

// floatingLine draws the line being sung as one text, word by word when
// the lyrics time each word. In one line of room, it slides along as it is
// sung, progress of the way through it.
func floatingLine(c *ui.Context, line lyrics.Line, index int, at time.Duration, look floatLook, font floatFont, size float32, o floatBody, progress float32) {
	text := func() ui.Element {
		t := ui.RichText(c.Key("float-line"), look.spans(line, index, at)...)
		look.style(t, font, size, 1)
		return t.LineHeight(1.25).TextAlign(o.align)
	}
	if o.maxLines == 1 {
		floatingTicker(c, progress, text)
		return
	}
	text().MaxLines(o.maxLines).FillWidth()
}

// floatingWords draws the line being sung with each word its own element,
// for the animations that bring the words in one after another. The row
// stays from line to line, so that the words of each new line come into it.
// Words never shrink: in a row too narrow for them, each would end in "…".
func floatingWords(c *ui.Context, line lyrics.Line, index int, at time.Duration, look floatLook, font floatFont, size float32, o floatBody, wave bool) ui.Element {
	row := ui.Row(c.Key("float-words")).Justify(o.align).AlignItems(ui.Center).Gap(size * 0.24)
	if o.maxLines > 1 {
		row.FillWidth().Wrap()
	}
	row.Children(func() {
		for i, word := range floatWordGroups(look.spans(line, index, at)) {
			t := ui.RichText(c.Key(floatWordKey{index, i}), word...)
			look.style(t, font, size, 1)
			t.LineHeight(1.2).Shrink(0).Transition(floatWordTransition(i, wave))
		}
	})
	return row
}

// floatingTicker shows a line in one line of room. A line too long for it
// slides along as it is sung, progress of the way through, keeping the
// words being sung in the middle of the room; a line that fits stays put.
func floatingTicker(c *ui.Context, progress float32, content func() ui.Element) {
	// Room above and below, outside the layout, for glows and shadows,
	// which the clip would cut off.
	const halo = 14
	view := ui.Row(c.Key("float-ticker")).FillWidth().Padding(halo, 0).Margin(-halo, 0).Clip().AlignItems(ui.Center)
	room := view.LayoutBounds().W
	view.Children(func() {
		line := content().Shrink(0)
		if width := line.LayoutBounds().W; room > 0 && width > room {
			line.Translate(-min(max(progress*width-room/2, 0), width-room), 0)
		}
	})
}

// lineProgress is how far through a line the singing is at, from 0 to 1:
// by the letters of the words sung, and of the one being sung by its time,
// when the lyrics time each word; else by the time until the next line,
// which starts at end.
func lineProgress(line lyrics.Line, end, at time.Duration) float32 {
	fraction := func(from, to time.Duration) float64 {
		if to <= from {
			return 1
		}
		return min(max(float64(at-from)/float64(to-from), 0), 1)
	}
	words := line.Words
	if len(words) == 0 {
		return float32(fraction(line.At, end))
	}
	i := lyrics.IndexWordAt(words, at)
	if i < 0 {
		return 0
	}
	total, before := 0, 0
	for j, w := range words {
		n := utf8.RuneCountInString(w.Text)
		total += n
		if j < i {
			before += n
		}
	}
	if total == 0 {
		return 0
	}
	wordEnd := end
	if i+1 < len(words) {
		wordEnd = words[i+1].At
	}
	sung := float64(before) + fraction(words[i].At, wordEnd)*float64(utf8.RuneCountInString(words[i].Text))
	return float32(sung / float64(total))
}

// floatWordGroups gathers spans into the words on screen: syllables timed
// apart stay together until a space. The spaces go, as the row spaces the
// words.
func floatWordGroups(spans []ui.Span) [][]ui.Span {
	var groups [][]ui.Span
	var word []ui.Span
	flush := func() {
		if len(word) > 0 {
			groups = append(groups, word)
			word = nil
		}
	}
	for _, s := range spans {
		if strings.HasPrefix(s.Text, " ") {
			flush()
		}
		end := strings.HasSuffix(s.Text, " ")
		if s.Text = strings.Trim(s.Text, " "); s.Text != "" {
			word = append(word, s)
		}
		if end {
			flush()
		}
	}
	flush()
	return groups
}

// floatingLyricsCard is the settings card for the floating lyrics window.
// Its choices show only while the window is on.
func (a *app) floatingLyricsCard(c *ui.Context) {
	// Opened from a pin button, the card comes into view, in whichever
	// layout's scroll holds it, once the page is laid out.
	holder := ui.Column(c.Key("float-settings")).FillWidth()
	if a.floatUI.reveal {
		a.floatUI.reveal = false
		holder.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
	}
	holder.Children(func() { a.floatingLyricsCardBody(c) })
}

func (a *app) floatingLyricsCardBody(c *ui.Context) {
	a.settingsCard(c, "Floating lyrics", m3.IconPushPin, func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Pin lyrics on screen", "Show the line being sung in an invisible window above every app. Drag it anywhere.").Grow(1)
			on := a.floatingLyricsOn()
			if m3.Switch(c, &on, "Turn on floating lyrics").Changed() {
				a.setFloatingLyrics(on)
			}
		})
		if !a.floatingLyricsOn() {
			return
		}
		s := &a.settings
		a.floatDropdown(c, "Type", "Just the lyrics, or with them a music card, a pill or a turning record.", "float-type", floatLayouts, &s.FloatingLyricsLayout, a.floatingLyricsResized)
		themed := false
		if s.FloatingLyricsLayout == "" {
			a.floatDropdown(c, "Lyrics theme", "The line being sung, or the full screen's Constellation, Messages, Fisheye or Code.", "float-theme", fullScreenThemes, &s.FloatingLyricsTheme, a.floatingLyricsResized)
			themed = floatingThemed(s.FloatingLyricsTheme)
		}
		if !themed {
			a.floatDropdown(c, "Style", "How the words look.", "float-style", floatStyles, &s.FloatingLyricsStyle, a.floatingLyricsChanged)
			a.floatDropdown(c, "Font", "A font your computer lacks falls back to the app font.", "float-font", floatFonts, &s.FloatingLyricsFont, a.floatingLyricsChanged)
			a.floatDropdown(c, "Animation", "How each new line comes in. Cascade and Wave bring the words in one by one.", "float-animation", floatAnimations, &s.FloatingLyricsAnimation, a.floatingLyricsChanged)
		}
		if s.FloatingLyricsLayout == "" && !themed {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				settingLabel(c, "Words follow the voice", "The word being sung swells and lifts as the singer sings it, bigger as they sing louder.").Grow(1)
				on := !s.FloatingLyricsVoiceOff
				if m3.Switch(c, &on, "Follow the singer's voice").Changed() {
					s.FloatingLyricsVoiceOff = !on
					a.floatingLyricsChanged()
				}
			})
		}
		a.floatDropdown(c, "Text size", "The window grows with it.", "float-size", floatSizes, &s.FloatingLyricsSize, a.floatingLyricsRescaled)
		width := pick(s.FloatingLyricsWide, "wide", "")
		a.floatDropdown(c, "Width", "Narrow wraps each line onto two or three lines. Wide keeps it on one.", "float-width", floatWidths, &width, func() {
			s.FloatingLyricsWide = width == "wide"
			a.floatingLyricsRescaled()
		})
		if s.FloatingLyricsLayout == "card" {
			a.floatDropdown(c, "Card look", "What is behind the card: the album's colours, its art, or a plain glass or dark card.", "float-card-look", floatCardLooks, &s.FloatingLyricsCardLook, a.floatingLyricsChanged)
		}
		if s.FloatingLyricsLayout == "card" || s.FloatingLyricsLayout == "pill" {
			a.floatingSeeThroughSetting(c)
		}
		if s.FloatingLyricsLayout == "card" || s.FloatingLyricsLayout == "pill" {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				settingLabel(c, "Moving colours", "The album's colours drift slowly across the card while music plays.").Grow(1)
				on := !s.FloatingLyricsStill
				if m3.Switch(c, &on, "Move the colours").Changed() {
					s.FloatingLyricsStill = !on
					a.floatingLyricsChanged()
				}
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				settingLabel(c, "Hover effect", "The card lifts and leans toward the pointer, and a light follows it.").Grow(1)
				on := !s.FloatingLyricsNoHover
				if m3.Switch(c, &on, "Light up under the pointer").Changed() {
					s.FloatingLyricsNoHover = !on
					a.floatingLyricsChanged()
				}
			})
		}
		if s.FloatingLyricsLayout == "card" && s.FloatingLyricsCardWidth > 0 {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				settingLabel(c, "Card size", "You resized the card by its corner.").Grow(1)
				if m3.Button(c, m3.ButtonSpec{Label: "Reset size", Kind: m3.Tonal, Size: m3.Small40, Key: "float-card-reset"}).Clicked() {
					a.floatingLyricsRescaled()
				}
			})
		}
		if s.FloatingLyricsLayout != "pill" && !themed {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				settingLabel(c, "Show next line", "Preview the line that comes next, smaller, under the current one.").Grow(1)
				on := !s.FloatingLyricsHideNext
				if m3.Switch(c, &on, "Show next line").Changed() {
					s.FloatingLyricsHideNext = !on
					a.floatingLyricsChanged()
				}
			})
		}
	})
}

// floatingSeeThroughSetting is the slider for how see-through the card's or
// pill's background is. The window follows it as it moves, and the setting
// is saved as it lets go.
func (a *app) floatingSeeThroughSetting(c *ui.Context) {
	u, s := &a.floatUI, &a.settings
	ui.Column(c.Key("float-see-through")).Gap(6).Children(func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Transparency", "How much you see through the card. The words and controls stay clear.").Grow(1)
			m3.EmphasizedText(c, m3.TitleMedium, fmt.Sprintf("%d%%", s.FloatingLyricsSeeThrough)).
				Width(56).TextAlign(ui.End).TextColor(m3.Of(c).Scheme.OnSurface)
		})
		value := float64(s.FloatingLyricsSeeThrough)
		slider := m3.Slider(c, &value, 0, floatMaxSeeThrough, m3.SliderSpec{Label: "Card transparency", Key: "float-see-through-slider"})
		changed := slider.Changed()
		was := u.seeing
		_, _, u.seeing = slider.Dragged()
		if changed {
			s.FloatingLyricsSeeThrough = int(math.Round(value))
			if a.desktop != nil {
				a.desktop.invalidateFloatingLyrics()
			}
		}
		if !u.seeing && (was || changed) {
			a.saveSettings()
		}
	})
}

// floatDropdown is a settings row whose choices open in a menu from a
// button that names the one chosen.
func (a *app) floatDropdown(c *ui.Context, title, body, key string, options []floatOption, value *string, changed func()) {
	sc := m3.Of(c).Scheme
	ui.Row(c.Key(key + "-row")).Gap(16).AlignItems(ui.Center).Children(func() {
		settingLabel(c, title, body).Grow(1)
		chosen := floatChosen(options, *value)
		open := a.floatUI.menu == key
		anchor := m3.Button(c, m3.ButtonSpec{
			Label: chosen.label, Icon: m3.IconExpandMore, IconRotation: pick[float32](open, 180, 0),
			Kind: m3.Tonal, Size: m3.Small40, Key: key,
		})
		if anchor.Clicked() {
			open = !open
		}
		if open {
			m3.Menu(c, anchor, &open, 220, func() {
				ui.Scroll(c.Key(key + "-menu")).MaxHeight(400).Children(func() {
					for _, o := range options {
						item := m3.MenuItem(c, o.label, nil)
						if o.value == chosen.value {
							item.Background(sc.SecondaryContainer)
						}
						if item.Clicked() {
							open = false
							if *value != o.value {
								*value = o.value
								changed()
							}
						}
					}
				})
			})
		}
		switch {
		case open:
			a.floatUI.menu = key
		case a.floatUI.menu == key:
			a.floatUI.menu = ""
		}
	})
}

// floatChosen is the option a setting's value picks: the default for a
// value no longer offered, which draws as the default.
func floatChosen(options []floatOption, value string) floatOption {
	chosen := options[0]
	for _, o := range options {
		if o.value == value {
			return o
		}
		if o.value == "" {
			chosen = o
		}
	}
	return chosen
}

// floatingLyricsChanged redraws the floating window in the new look and
// saves it.
func (a *app) floatingLyricsChanged() {
	if a.desktop != nil {
		a.desktop.invalidateFloatingLyrics()
	}
	a.saveSettings()
}

// floatingLyricsResized sizes the window for a new type, text size or
// width, and saves it.
func (a *app) floatingLyricsResized() {
	s := &a.settings
	a.fitFloatingLyrics(floatingShape(s), s.FloatingLyricsSize, s.FloatingLyricsWide)
	a.floatingLyricsChanged()
}

// floatingLyricsRescaled sizes the window for a new text size or width,
// which the card follows too, forgetting the size it was dragged to.
func (a *app) floatingLyricsRescaled() {
	s := &a.settings
	s.FloatingLyricsCardWidth, s.FloatingLyricsCardHeight = 0, 0
	a.floatingLyricsResized()
}

func lineAt(lines []lyrics.Line, i int) (lyrics.Line, bool) {
	if i < 0 || i >= len(lines) {
		return lyrics.Line{}, false
	}
	return lines[i], true
}

func pick[T any](cond bool, yes, no T) T {
	if cond {
		return yes
	}
	return no
}
