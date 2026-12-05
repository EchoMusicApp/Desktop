package app

import (
	"context"
	"errors"
	"image"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/artwork"
	"github.com/EchoMusicApp/Echo-Music/internal/lansync"
	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
)

// floatingTestLines are a line timed word by word, sung from first, and a
// line timed whole after it.
func floatingTestLines(first time.Duration) []lyrics.Line {
	return []lyrics.Line{
		{At: first, Text: "Hello there world", Words: []lyrics.Word{
			{At: first, Text: "Hello "}, {At: first + time.Second, Text: "there "}, {At: first + 2*time.Second, Text: "world"},
		}},
		{At: first + 5*time.Second, Text: "Second line"},
	}
}

func floatingTestApp(t *testing.T) *app {
	t.Helper()
	a := notchTestApp(t)
	a.settings.FloatingLyrics = true
	// Moving colors draw frame after frame; TestTheCardResizesByItsCorner
	// draws them. Still, the other tests settle quickly.
	a.settings.FloatingLyricsStill = true
	l := &a.nowPlaying.lyrics
	l.videoID, l.total, l.synced = a.current.VideoID, a.total, floatingTestLines(0)
	return a
}

// Every type draws the line being sung in every style, font, animation,
// text size and width, and moves on from it to the next.
func TestFloatingLyricsDrawEveryLook(t *testing.T) {
	a := floatingTestApp(t)
	s := &a.settings
	draw := func(what string) {
		t.Helper()
		a.nowPlaying.lyrics.synced = floatingTestLines(0)
		tt := ui.NewTester(a.floatingLyricsView, 640, 300)
		tt.Advance(400 * time.Millisecond)
		if !tt.HasText("there") {
			t.Fatalf("%s: the line being sung is missing", what)
		}
		if s.FloatingLyricsLayout == "card" && !tt.HasText(a.current.Title) {
			t.Fatalf("%s: the card lacks the title", what)
		}
		// Before its first line, a song shows a note: the line being sung
		// changes, and the old one goes as the new one comes.
		a.nowPlaying.lyrics.synced = floatingTestLines(time.Minute)
		tt.Frame()
		tt.Advance(800 * time.Millisecond)
		if !tt.HasText("♪") {
			t.Fatalf("%s: the note before the first line is missing", what)
		}
	}
	for _, layout := range floatLayouts {
		s.FloatingLyricsLayout = layout.value
		for _, style := range floatStyles {
			s.FloatingLyricsStyle = style.value
			draw(layout.label + " in " + style.label)
		}
		s.FloatingLyricsStyle = ""
		for _, animation := range floatAnimations {
			s.FloatingLyricsAnimation = animation.value
			draw(layout.label + " with " + animation.label)
		}
		s.FloatingLyricsAnimation = ""
		for _, size := range floatSizes {
			for _, width := range floatWidths {
				s.FloatingLyricsSize, s.FloatingLyricsWide = size.value, width.value == "wide"
				draw(layout.label + ", " + size.label + ", " + width.label)
			}
		}
		s.FloatingLyricsSize, s.FloatingLyricsWide = "", false
	}
	s.FloatingLyricsLayout = ""
	for _, font := range floatFonts {
		s.FloatingLyricsFont = font.value
		draw("Lyrics in " + font.label)
	}
}

// The window fits each type: the pill is a strip, and larger text makes
// every type larger.
func TestFloatingLyricsWindowFitsItsType(t *testing.T) {
	for _, layout := range floatLayouts {
		w, h := floatingWindowSize(layout.value, "", false)
		bigW, bigH := floatingWindowSize(layout.value, "huge", false)
		if bigW <= w || bigH <= h {
			t.Fatalf("%s: huge text gets %dx%d, no larger than medium's %dx%d", layout.label, bigW, bigH, w, h)
		}
		if wideW, _ := floatingWindowSize(layout.value, "", true); wideW <= w {
			t.Fatalf("%s: the wide window is %d, no wider than the narrow %d", layout.label, wideW, w)
		}
	}
	if _, h := floatingWindowSize("pill", "", false); h > 100 {
		t.Fatalf("the pill is %d tall", h)
	}
}

// Syllables timed apart make one word on screen, and the spaces go.
func TestFloatingWordsKeepSyllablesTogether(t *testing.T) {
	groups := floatWordGroups([]ui.Span{{Text: "beau"}, {Text: "ti"}, {Text: "ful "}, {Text: "day"}, {Text: " "}, {Text: " now"}})
	var words []string
	for _, g := range groups {
		word := ""
		for _, s := range g {
			word += s.Text
		}
		words = append(words, word)
	}
	if len(words) != 3 || words[0] != "beautiful" || words[1] != "day" || words[2] != "now" {
		t.Fatalf("words = %q, want [beautiful day now]", words)
	}
}

// A style, animation or size no longer offered shows as the default, which
// it draws as.
func TestRemovedFloatingChoicesShowAsTheDefault(t *testing.T) {
	for _, c := range []struct {
		options      []floatOption
		value, label string
	}{
		{floatStyles, "outline", "Classic"},
		{floatStyles, "caption", "Classic"},
		{floatAnimations, "swipe", "Slide"},
		{floatSizes, "tiny", "Medium"},
		{floatStyles, "neon", "Neon"},
	} {
		if got := floatChosen(c.options, c.value).label; got != c.label {
			t.Errorf("%q shows as %q, want %q", c.value, got, c.label)
		}
	}
}

// The floating lyrics' choices show only while it is on, each in a menu.
func TestFloatingLyricsSettingsOpenAsMenus(t *testing.T) {
	a := newTestApp(t)
	a.saver.Path = filepath.Join(t.TempDir(), "settings.json")
	a.router.Push("/settings")
	tt := ui.NewTester(a.view, 1200, 3200)
	if err := tt.Click("Appearance"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("Floating lyrics") || tt.HasText("Cascade and Wave") {
		t.Fatal("while it is off, the floating lyrics card should show only its switch")
	}
	if err := tt.Click("Turn on floating lyrics"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !a.settings.FloatingLyrics || !tt.HasText("Cascade and Wave") {
		t.Fatal("turning floating lyrics on did not show its choices")
	}
	if err := tt.Click("Slide"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("Bounce"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.settings.FloatingLyricsAnimation != "bounce" {
		t.Fatalf("animation = %q, want bounce", a.settings.FloatingLyricsAnimation)
	}
	if tt.HasText("Dreamy") {
		t.Fatal("the menu stayed open after a choice")
	}
}

// The way through a line follows the letters sung, and within a word its
// time; without timed words, the time to the next line.
func TestLineProgressFollowsTheSinging(t *testing.T) {
	line := floatingTestLines(0)[0] // "Hello " at 0, "there " at 1s, "world" at 2s: 17 letters
	for _, c := range []struct {
		at   time.Duration
		want float64
	}{
		{-time.Second, 0},
		{0, 0},
		{time.Second, 6.0 / 17},
		{1500 * time.Millisecond, 9.0 / 17},
		{5 * time.Second, 1},
	} {
		if got := lineProgress(line, 5*time.Second, c.at); math.Abs(float64(got)-c.want) > 1e-4 {
			t.Errorf("at %v: progress %v, want %v", c.at, got, c.want)
		}
	}
	untimed := lyrics.Line{At: 10 * time.Second, Text: "no timed words"}
	if got := lineProgress(untimed, 20*time.Second, 15*time.Second); got != 0.5 {
		t.Errorf("halfway to the next line: progress %v, want 0.5", got)
	}
}

// A line far too long for the pill still draws, in every animation, and
// slides along as it is sung to show its end; a line that fits stays put.
func TestThePillShowsALongLine(t *testing.T) {
	a := floatingTestApp(t)
	a.settings.FloatingLyricsLayout = "pill"
	long := "This line goes on and on far past the end of the pill and then some more words still"
	// Untimed, so that it looks the same all the while it is sung: all that
	// changes is where it is.
	var end ui.Rect // the line's end, as far as the pill shows it, late in the line
	shots := func(text string) (early, late *image.RGBA, lastWord ui.Rect, lastWordLate ui.Rect) {
		a.nowPlaying.lyrics.synced = []lyrics.Line{{At: 0, Text: text}, {At: 10 * time.Second, Text: "Next"}}
		last := strings.Fields(text)[len(strings.Fields(text))-1]
		var imgs []*image.RGBA
		var boxes []ui.Rect
		for _, at := range []float64{0.5, 9.5} {
			a.scrub = at
			a.resumeID = a.current.VideoID
			tt := ui.NewTester(a.floatingLyricsView, 300, 72)
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			if !tt.HasText(last) {
				t.Fatalf("the line %q is missing", text)
			}
			img := tt.Image()
			shot := image.NewRGBA(img.Rect)
			copy(shot.Pix, img.Pix)
			imgs = append(imgs, shot)
			// The last word, or, drawn whole, the line ending with it, as far
			// as the pill shows it.
			name := last
			if _, ok := tt.Find(last); !ok {
				for _, s := range tt.Texts() {
					if strings.HasSuffix(s, last) {
						name = s
					}
				}
			}
			end, _ = tt.Find(name)
			box, _ := tt.Find(last)
			boxes = append(boxes, box)
		}
		return imgs[0], imgs[1], boxes[0], boxes[1]
	}
	differ := func(p, q *image.RGBA) int {
		n := 0
		for i := 0; i+3 < len(p.Pix); i += 4 {
			for k := 0; k < 3; k++ {
				if d := int(p.Pix[i+k]) - int(q.Pix[i+k]); d > 40 || d < -40 {
					n++
					break
				}
			}
		}
		return n
	}
	for _, animation := range floatAnimations {
		a.settings.FloatingLyricsAnimation = animation.value
		early, late, word, wordLate := shots(long)
		if n := differ(early, late); n < 200 {
			t.Fatalf("%s: the long line did not move as it was sung (%d pixels changed)", animation.label, n)
		}
		// Late in the line its end is in the pill.
		if end.W <= 0 || end.H <= 0 || end.X < 0 || end.X+end.W > 300 {
			t.Fatalf("%s: the long line's end does not show late in it: %+v", animation.label, end)
		}
		if word.W > 0 && word.X+word.W < 300 && word.X < 200 && wordLate.W > 0 && wordLate.X >= word.X {
			t.Fatalf("%s: the long line's last word did not move left: %+v, then %+v", animation.label, word, wordLate)
		}
		early, late, _, _ = shots("Short one")
		if n := differ(early, late); n > 0 {
			t.Fatalf("%s: a line that fits moved as it was sung (%d pixels changed)", animation.label, n)
		}
	}
}

// A font's own families come first, and the app font after them draws what
// the computer lacks; choosing the app font leaves the font to the theme.
func TestFloatingFontFallsBackToTheAppFont(t *testing.T) {
	display := floatingFont("display").fallingBackTo("Google Sans").family
	if !strings.HasPrefix(display, "Impact,") || !strings.HasSuffix(display, ", Google Sans") {
		t.Fatalf("the display font is %q, want its families, then the app font", display)
	}
	if got := floatingFont("").fallingBackTo("Google Sans").family; got != "" {
		t.Fatalf("the app font choice sets %q, want the theme's", got)
	}
	if got, want := floatingFont("serif").fallingBackTo("").family, floatingFont("serif").family; got != want {
		t.Fatalf("without an app font, the serif font is %q, want %q", got, want)
	}
}

// Each type, text size and width names its own fit, so that a window
// opening for others than its size was fitted to takes their size.
func TestEveryFloatingFitIsItsOwn(t *testing.T) {
	seen := map[string]bool{}
	for _, layout := range floatLayouts {
		for _, size := range floatSizes {
			for _, wide := range []bool{false, true} {
				fit := floatingFit(layout.value, size.value, wide)
				if seen[fit] {
					t.Fatalf("%q names two fits", fit)
				}
				seen[fit] = true
			}
		}
	}
}

// The pill offers a retry for a lookup that failed, which looks the lyrics
// up again, and none for a song without lyrics.
func TestThePillRetriesAFailedLookup(t *testing.T) {
	a := floatingTestApp(t)
	a.settings.FloatingLyricsLayout = "pill"
	asked := 0
	a.lyricsSource = func(context.Context, lyrics.Query) (lyrics.Result, error) {
		asked++
		return lyrics.Result{Synced: floatingTestLines(0)}, nil
	}
	l := &a.nowPlaying.lyrics
	l.synced, l.err = nil, "No lyrics for this song."
	tt := ui.NewTester(a.floatingLyricsView, 400, 72)
	tt.Frame()
	if _, ok := tt.Find("Retry"); ok || !tt.HasText(l.err) {
		t.Fatalf("a song without lyrics shows %q, want its message and no retry", tt.Texts())
	}
	l.err, l.videoID = "Couldn't load lyrics. Try again in a moment.", ""
	// The pointer comes onto the pill, which shows its controls, before it
	// clicks.
	tt.Move(200, 36)
	tt.Advance(300 * time.Millisecond)
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(400 * time.Millisecond)
	if asked != 1 || !tt.HasText("there") {
		t.Fatalf("the retry looked the lyrics up %d times and shows %q", asked, tt.Texts())
	}
}

// While Echo Connect controls another device, the floating lyrics follow
// the song there, not this device's player.
func TestFloatingLyricsFollowTheDeviceBeingControlled(t *testing.T) {
	a := floatingTestApp(t)
	a.resumeID = "" // this device has played none of the song
	a.lan = lansync.NewManager("desktop", "Desktop", "desktop", nil)
	a.lanPeers = []lansync.Peer{{ID: "phone", Name: "Phone"}}
	a.lanActivePeerID = "phone"
	a.lanRemoteStates = map[string]lansync.PeerState{"phone": {DeviceID: "phone", Playing: true}}
	a.scrub = 6 // the phone is on the second line
	tt := ui.NewTester(a.floatingLyricsView, 640, 300)
	tt.Advance(400 * time.Millisecond)
	if tt.HasText("there") || !tt.HasText("Second line") {
		t.Fatalf("the floating lyrics show %q, want the phone's line", tt.Texts())
	}
}

// When the device being controlled moves on to another song, its lyrics are
// looked up, once: not again as its position comes in.
func TestFloatingLyricsLookUpTheControlledDevicesNewSong(t *testing.T) {
	a := floatingTestApp(t)
	var asked []string
	a.lyricsSource = func(_ context.Context, q lyrics.Query) (lyrics.Result, error) {
		asked = append(asked, q.Title)
		return lyrics.Result{Synced: floatingTestLines(0)}, nil
	}
	a.lanActivePeerID = "phone"
	state := lansync.PeerState{DeviceID: "phone", Playing: true, Current: &lansync.TrackDTO{VideoID: "b", Title: "Track b", DurationSec: 50}}
	for _, ms := range []int64{1000, 2000, 3000} {
		state.PositionMs = ms
		a.syncUIFromRemotePeerState(state)
	}
	if len(asked) != 1 || asked[0] != "Track b" || a.nowPlaying.lyrics.videoID != "b" {
		t.Fatalf("looked up %q for the phone's new song", asked)
	}
}

// Turning the floating lyrics on in settings.json looks up the song's
// lyrics, as the switch does; changing how they look, or turning them off,
// does not.
func TestFloatingLyricsTurnedOnInTheSettingsFileLookUpTheLyrics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	a := notchTestApp(t)
	a.saver.Path = path
	writeSettingsFile(t, path, a.settings)
	a.settingsSeen, _ = os.ReadFile(path)
	asked := 0
	a.lyricsSource = func(context.Context, lyrics.Query) (lyrics.Result, error) {
		asked++
		// A lookup that failed goes out again whenever one is asked for.
		return lyrics.Result{}, errors.New("offline")
	}
	edit := func(change func(*settings.Settings)) {
		t.Helper()
		next := a.settings
		change(&next)
		writeSettingsFile(t, path, next)
		a.checkSettings()
	}
	edit(func(s *settings.Settings) { s.FloatingLyricsStyle = "neon" })
	if asked != 0 {
		t.Fatalf("changing the style while off looked the lyrics up %d times", asked)
	}
	edit(func(s *settings.Settings) { s.FloatingLyrics = true })
	if !a.settings.FloatingLyrics || asked != 1 {
		t.Fatalf("turning the floating lyrics on looked the lyrics up %d times, want 1", asked)
	}
	edit(func(s *settings.Settings) { s.FloatingLyricsStyle = "glow" })
	edit(func(s *settings.Settings) { s.FloatingLyrics = false })
	if a.settings.FloatingLyrics || asked != 1 {
		t.Fatalf("changing the style or turning off looked the lyrics up: %d lookups, want 1", asked)
	}
}

// Dragging the card's corner resizes it, and the size stays until the text
// size or width changes. Moving colors or not, the card draws.
func TestTheCardResizesByItsCorner(t *testing.T) {
	a := floatingTestApp(t)
	s := &a.settings
	s.FloatingLyricsLayout = "card"
	tt := ui.NewTester(a.floatingLyricsView, 360, 270)
	tt.Move(180, 115)
	tt.Advance(300 * time.Millisecond)
	grip, ok := tt.Find("Resize the card")
	if !ok {
		t.Fatal("the card has no resize grip")
	}
	x, y := grip.X+grip.W/2, grip.Y+grip.H/2
	tt.Press(x, y)
	tt.Move(x+20, y+15)
	tt.Move(x+40, y+30)
	tt.Release(x+40, y+30)
	tt.Frame()
	if s.FloatingLyricsCardWidth != 400 || s.FloatingLyricsCardHeight != 300 {
		t.Fatalf("card size = %dx%d, want 400x300", s.FloatingLyricsCardWidth, s.FloatingLyricsCardHeight)
	}
	if w, h := a.floatingSize("card", "", false); w != 400 || h != 300 {
		t.Fatalf("the window would be %dx%d, not the card's 400x300", w, h)
	}
	a.floatingLyricsRescaled()
	if s.FloatingLyricsCardWidth != 0 || s.FloatingLyricsCardHeight != 0 {
		t.Fatal("a new text size kept the dragged size")
	}
	for _, still := range []bool{false, true} {
		s.FloatingLyricsStill = still
		tt := ui.NewTester(a.floatingLyricsView, 360, 230)
		tt.Advance(time.Second)
		if !tt.HasText(a.current.Title) {
			t.Fatalf("still=%v: the card is missing its title", still)
		}
	}
}

// Over the card or pill, the light follows the pointer and the artwork
// lifts, or, with the hover effect off, nothing lights up.
func TestTheCardLightsUpUnderThePointer(t *testing.T) {
	a := floatingTestApp(t)
	s := &a.settings
	for _, layout := range []string{"card", "pill"} {
		for _, off := range []bool{false, true} {
			s.FloatingLyricsLayout, s.FloatingLyricsNoHover = layout, off
			a.floatUI.spotX, a.floatUI.spotY = 0, 0
			tt := ui.NewTester(a.floatingLyricsView, 360, 230)
			tt.Move(270, 60)
			tt.Advance(time.Second)
			lit := a.floatUI.spotX > 0.7 && a.floatUI.spotY > 0.1
			if lit == off {
				t.Fatalf("%s, hover effect off %v: the light is at %.2f, %.2f", layout, off, a.floatUI.spotX, a.floatUI.spotY)
			}
			tt.Move(-50, -50)
			tt.Advance(time.Second)
		}
	}
}

// The word being sung swells with the voice; the others, and every word in
// a line without timed words, stay their size.
func TestWordsFollowTheVoice(t *testing.T) {
	line := floatingTestLines(0)[0] // "Hello " at 0, "there " at 1s, "world" at 2s
	for _, c := range []struct {
		at   time.Duration
		want int
	}{{-time.Second, -1}, {0, 0}, {1200 * time.Millisecond, 1}, {3 * time.Second, 2}} {
		if got := activeWordGroup(line, c.at); got != c.want {
			t.Errorf("at %v the word sung is %d, want %d", c.at, got, c.want)
		}
	}
	syllables := lyrics.Line{Text: "beautiful day", Words: []lyrics.Word{
		{At: 0, Text: "beau"}, {At: time.Second, Text: "ti"}, {At: 2 * time.Second, Text: "ful "}, {At: 3 * time.Second, Text: "day"},
	}}
	if got := activeWordGroup(syllables, 1500*time.Millisecond); got != 0 {
		t.Errorf("a syllable of the first word is in word %d", got)
	}
	if got := activeWordGroup(syllables, 3*time.Second); got != 1 {
		t.Errorf("the second word is word %d", got)
	}

	sc := m3.New(m3.Config{Mode: m3.Dark}, true).Scheme
	look, o := floatingLook("", sc), floatBody{scale: 1, maxLines: 3, align: ui.Center, voice: true}
	for _, l := range []lyrics.Line{line, {Text: "no timed words"}} {
		for _, voice := range []float32{0, 1} {
			for _, animation := range []string{"", "wave"} {
				tt := ui.NewTester(func(c *ui.Context) {
					floatingVoiceWords(c, l, 0, 1200*time.Millisecond, look, floatFont{}, 26, o, voice, animation)
				}, 400, 160)
				tt.Advance(300 * time.Millisecond)
				if !tt.HasText("timed") && !tt.HasText("there") {
					t.Fatalf("%q with voice %v: the words are gone", l.Text, voice)
				}
			}
		}
	}

	a := floatingTestApp(t)
	for _, off := range []bool{false, true} {
		a.settings.FloatingLyricsVoiceOff = off
		tt := ui.NewTester(a.floatingLyricsView, 360, 210)
		tt.Advance(300 * time.Millisecond)
		if !tt.HasText("there") {
			t.Fatalf("voice off %v: the lyrics stopped drawing", off)
		}
	}
}

// The card can be dragged no smaller than fits all it shows, and no
// larger than a card, at every text size; a size saved beyond those comes
// back inside them.
func TestTheCardStaysBetweenItsLimits(t *testing.T) {
	for _, size := range floatSizes {
		k := floatingScale(size.value)
		w, h := floatingCardBounds(size.value, 10, 10)
		if w != 320*k || h != 245*k {
			t.Errorf("%s: the smallest card is %vx%v", size.label, w, h)
		}
		w, h = floatingCardBounds(size.value, 5000, 5000)
		if w != 760*k || h != 420*k {
			t.Errorf("%s: the largest card is %vx%v", size.label, w, h)
		}
		for _, wide := range []bool{false, true} {
			dw, dh := floatingWindowSize("card", size.value, wide)
			if bw, bh := floatingCardBounds(size.value, float32(dw), float32(dh)); int(bw) != dw || int(bh) != dh {
				t.Errorf("%s, wide %v: the card's own size %dx%d is out of its limits", size.label, wide, dw, dh)
			}
		}
	}
	a := floatingTestApp(t)
	a.settings.FloatingLyricsCardWidth, a.settings.FloatingLyricsCardHeight = 120, 2000
	if w, h := a.floatingSize("card", "", false); w != 320 || h != 420 {
		t.Fatalf("a saved 120x2000 card comes back %dx%d", w, h)
	}
}

// Every card look draws the card, and at the smallest a card gets, the
// lyrics stay clear of the progress bar, which plays from where it is
// clicked.
func TestEveryCardLookFitsAndSeeks(t *testing.T) {
	a := floatingTestApp(t)
	s := &a.settings
	s.FloatingLyricsLayout = "card"
	for _, look := range floatCardLooks {
		for _, size := range floatSizes {
			s.FloatingLyricsCardLook, s.FloatingLyricsSize = look.value, size.value
			w, h := floatingCardBounds(size.value, 0, 0)
			tt := ui.NewTester(a.floatingLyricsView, int(w), int(h))
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			next, ok := tt.Find("Second line")
			bar, okBar := tt.Find("Song position")
			if !ok || !okBar || !tt.HasText(a.current.Title) {
				t.Fatalf("%s, %s: the card lost its title, next line or progress bar", look.label, size.label)
			}
			if next.Y+next.H > bar.Y+4 {
				t.Fatalf("%s, %s: the next line (to %.0f) runs into the progress bar (from %.0f)", look.label, size.label, next.Y+next.H, bar.Y)
			}
		}
	}
	s.FloatingLyricsCardLook, s.FloatingLyricsSize = "", ""
	tt := ui.NewTester(a.floatingLyricsView, 360, 270)
	tt.Advance(300 * time.Millisecond)
	bar, _ := tt.Find("Song position")
	tt.Press(bar.X+bar.W*0.75, bar.Y+bar.H/2)
	tt.Release(bar.X+bar.W*0.75, bar.Y+bar.H/2)
	tt.Frame()
	if got := a.seekTarget.Seconds(); got < a.total.Seconds()*0.55 || got > a.total.Seconds()*0.95 {
		t.Fatalf("clicking three quarters along the bar played from %.1fs of %v", got, a.total)
	}
}

// In every card look the title shows over the background: its white
// letters are there to see, not under the album art.
func TestTheCardsWordsShowOverItsBackground(t *testing.T) {
	a := floatingTestApp(t)
	s := &a.settings
	s.FloatingLyricsLayout = "card"
	// A red cover, there to be seen, for the album cover look.
	a.thumbs = artwork.New(&http.Client{Transport: redArt{}}, func() {})
	a.current.Thumbnail = "https://lh3.googleusercontent.com/cover=w544-h544"
	red := func(img *image.RGBA) bool {
		for i := 0; i+3 < len(img.Pix); i += 4 {
			if r, g, b := int(img.Pix[i]), int(img.Pix[i+1]), int(img.Pix[i+2]); r > 90 && r > 3*g && r > 3*b {
				return true
			}
		}
		return false
	}
	for _, look := range floatCardLooks {
		s.FloatingLyricsCardLook = look.value
		tt := ui.NewTester(a.floatingLyricsView, 360, 270)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if look.value == "artwork" {
			// The cover comes in a moment: the title is looked at over it.
			for i := 0; i < 200 && !red(tt.Image()); i++ {
				time.Sleep(10 * time.Millisecond)
				tt.Advance(20 * time.Millisecond)
			}
			if !red(tt.Image()) {
				t.Fatal("album cover: the cover never showed in the card")
			}
		}
		title, ok := tt.Find(a.current.Title)
		if !ok {
			t.Fatalf("%s: no title", look.label)
		}
		img, brightest := tt.Image(), 0
		scale := float32(img.Bounds().Dx()) / 360
		for y := int(title.Y * scale); y < int((title.Y+title.H)*scale); y++ {
			for x := int(title.X * scale); x < int((title.X+title.W)*scale); x++ {
				p := img.RGBAAt(x, y)
				brightest = max(brightest, int(min(p.R, p.G, p.B)))
			}
		}
		if brightest < 220 {
			t.Fatalf("%s: the title is hidden: its brightest pixel is %d", look.label, brightest)
		}
	}
}

// The more see-through the card, the less of its background shows, in
// every look, while its title stays bright; the album cover look shows no
// second, small cover.
func TestTheCardCanBeSeenThrough(t *testing.T) {
	a := floatingTestApp(t)
	s := &a.settings
	s.FloatingLyricsLayout = "card"
	opacity := func(look string, seeThrough int) float64 {
		s.FloatingLyricsCardLook, s.FloatingLyricsSeeThrough = look, seeThrough
		tt := ui.NewTester(a.floatingLyricsView, 360, 270)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if !tt.HasText(a.current.Title) {
			t.Fatalf("%s at %d%%: the title is gone", look, seeThrough)
		}
		img, sum := tt.Image(), 0
		for i := 3; i < len(img.Pix); i += 4 {
			sum += int(img.Pix[i])
		}
		return float64(sum) / float64(len(img.Pix)/4)
	}
	for _, look := range floatCardLooks {
		solid, clear := opacity(look.value, 0), opacity(look.value, floatMaxSeeThrough)
		if clear >= solid {
			t.Errorf("%s: as see-through as it goes, the card covers %.0f, solid %.0f", look.label, clear, solid)
		}
	}
	s.FloatingLyricsSeeThrough = 500
	if solid := a.floatingSolid(); solid < 0.09 {
		t.Fatalf("a transparency past the limit leaves %.2f of the card", solid)
	}
	s.FloatingLyricsCardLook = "artwork"
	tt := ui.NewTester(a.floatingLyricsView, 360, 270)
	tt.Advance(300 * time.Millisecond)
	if _, ok := tt.Find("Open Echo Music"); ok {
		t.Fatal("the album cover card still shows the small cover")
	}
}

// Double-clicking a pin button opens Settings at the floating lyrics, and
// leaves them on or off as they were.
func TestDoubleClickingThePinOpensItsSettings(t *testing.T) {
	a := floatingTestApp(t)
	a.settings.FloatingLyrics = false
	tt := ui.NewTester(func(c *ui.Context) { a.floatingLyricsButton(c, "pin") }, 200, 100)
	tt.Frame()
	pin, ok := tt.Find("Pin lyrics on screen")
	if !ok {
		t.Fatal("no pin button")
	}
	x, y := pin.X+pin.W/2, pin.Y+pin.H/2
	for range 2 {
		tt.Press(x, y)
		tt.Release(x, y)
	}
	tt.Frame()
	if a.settings.FloatingLyrics {
		t.Fatal("a double click left the floating lyrics on")
	}
	if path := a.router.Path(); path != "/settings" {
		t.Fatalf("the double click went to %q, not Settings", path)
	}
	if category := settingsCategories[a.settingsTab]; category.title != "Appearance" {
		t.Fatalf("Settings opened at %q", category.title)
	}
}

// Opened from a pin button, Settings shows the floating lyrics' card, in
// the wide layout and the narrow one.
func TestThePinsSettingsShowTheCard(t *testing.T) {
	for _, width := range []int{1200, 700} {
		a := floatingTestApp(t)
		a.openFloatingLyricsSettings()
		tt := ui.NewTester(a.view, width, 600)
		tt.Advance(time.Second)
		card, ok := tt.Find("Floating lyrics")
		if !ok || card.Y < 0 || card.Y > 600 {
			t.Fatalf("%d wide: the floating lyrics card is at %v, not in view", width, card)
		}
	}
}

// With the pointer just inside the card's edge, the card lifts and leans
// and stays so: its tilt does not take it from under the pointer, which
// would drop it and lift it again, frame after frame.
func TestTheCardStaysLiftedAtItsEdge(t *testing.T) {
	a := floatingTestApp(t)
	s := &a.settings
	s.FloatingLyricsLayout, s.FloatingLyricsCardLook = "card", "artwork"
	tt := ui.NewTester(a.floatingLyricsView, 360, 270)
	tt.Advance(300 * time.Millisecond)
	card, ok := tt.Find("Floating music card")
	if !ok {
		t.Fatal("no card")
	}
	for _, at := range [][2]float32{
		{card.X + card.W - 2, card.Y + card.H/2},
		{card.X + 2, card.Y + card.H/2},
		{card.X + card.W/2, card.Y + 2},
		{card.X + card.W - 2, card.Y + card.H - 2},
	} {
		tt.Move(at[0], at[1])
		tt.Advance(400 * time.Millisecond)
		for i := 0; i < 30; i++ {
			tt.Advance(16 * time.Millisecond)
			if _, ok := tt.Find("Next"); !ok {
				t.Fatalf("at %v, frame %d: the card dropped from under the pointer", at, i)
			}
		}
	}
}

// The Lyrics type shows the words in each full screen theme too, in a
// window sized for it, with the controls while the pointer is on it.
func TestFloatingLyricsTakeTheFullScreenThemes(t *testing.T) {
	for _, theme := range fullScreenThemes[1:] {
		a := floatingTestApp(t)
		s := &a.settings
		s.FloatingLyricsTheme = theme.value
		if floatingShape(s) != theme.value {
			t.Fatalf("%s: the window is not fitted to the theme", theme.label)
		}
		plainW, plainH := floatingWindowSize("", "", false)
		w, h := floatingWindowSize(floatingShape(s), "", false)
		if w*h <= plainW*plainH {
			t.Fatalf("%s: the window is %dx%d, no larger than the line's %dx%d", theme.label, w, h, plainW, plainH)
		}
		a.resumeID = a.current.VideoID
		a.scrub = 1.2 // "Hello" at 0 s, "there" at 1 s
		tt := ui.NewTester(a.floatingLyricsView, w, h)
		for i := 0; i < 20; i++ {
			tt.Advance(50 * time.Millisecond)
		}
		// Messages types each word into its bubble, the words to come there but
		// not yet seen.
		if theme.value == "fisheye" { // letter by letter through the lens, the line named for a screen reader
			if !tt.HasText("Hello there world") || !tt.HasText("H") {
				t.Fatalf("fisheye: the line being sung is missing: %q", tt.Texts())
			}
			continue
		}
		if theme.value == "code" { // typed letter by letter
			if !tt.HasText("Hello th") {
				t.Fatalf("code: at 1.2 s \"Hello th\" should be typed: %q", tt.Texts())
			}
			continue
		}
		if !tt.HasText("Hello") || !tt.HasText("there") || theme.value != "messages" && tt.HasText("world") {
			t.Fatalf("%s: at 1.2 s the window should show \"Hello there\" so far: %q", theme.label, tt.Texts())
		}
		if theme.value == "messages" && !tt.HasText(a.current.Title) {
			t.Fatalf("messages: the song is not named: %q", tt.Texts())
		}
		for _, word := range []string{"Hello", "there"} {
			box, _ := tt.Find(word)
			if box.X < 0 || box.Y < 0 || box.X+box.W > float32(w) || box.Y+box.H > float32(h) {
				t.Fatalf("%s: %q is at %+v, out of the %dx%d window", theme.label, word, box, w, h)
			}
		}
		// Style, font and animation are the line's; the theme has its own.
		s.FloatingLyricsTheme = ""
		if floatingShape(s) != "" {
			t.Fatal("the line by line lyrics keep a theme's window")
		}
		s.FloatingLyricsLayout, s.FloatingLyricsTheme = "card", theme.value
		if floatingShape(s) != "card" {
			t.Fatal("a theme changes the music card's window")
		}
	}
}

// In the floating window the Constellation's words keep clear of each
// other, every line of the song, and stay in the window.
func TestThePinnedConstellationsWordsDoNotOverlap(t *testing.T) {
	a := floatingTestApp(t)
	a.settings.FloatingLyricsTheme = "constellation"
	texts := []string{
		"Oh I think they call this love",
		"but nobody told me so",
		"stars are falling on the city lights tonight",
		"and morning comes around again",
	}
	var lines []lyrics.Line
	for i, text := range texts {
		lines = append(lines, lyrics.Line{At: time.Duration(i) * 4 * time.Second, Text: text})
	}
	l := &a.nowPlaying.lyrics
	l.synced = lines
	a.resumeID = a.current.VideoID
	w, h := floatingWindowSize(floatingShape(&a.settings), "", false)
	tt := ui.NewTester(a.floatingLyricsView, w, h)
	for i, text := range texts {
		a.scrub = float64(i*4) + 3.9 // the line's last word being sung
		tt.Frame()
		for k := 0; k < 30; k++ {
			tt.Advance(50 * time.Millisecond)
		}
		words := strings.Fields(text)
		var boxes []ui.Rect
		for _, word := range words {
			box, ok := tt.Find(word)
			if !ok {
				t.Fatalf("line %d: %q is missing: %q", i, word, tt.Texts())
			}
			if box.X < 0 || box.Y < 0 || box.X+box.W > float32(w) || box.Y+box.H > float32(h) {
				t.Fatalf("line %d: %q is at %+v, out of the %dx%d window", i, word, box, w, h)
			}
			// The text in the box, without the room under its letters.
			box.Y, box.H = box.Y+box.H*0.15, box.H*0.7
			box.W = wordWidth(word, box.H/0.7/1.3) * 0.85
			boxes = append(boxes, box)
		}
		for j := range boxes {
			for k := 0; k < j; k++ {
				p, q := boxes[j], boxes[k]
				ow := min(p.X+p.W, q.X+q.W) - max(p.X, q.X)
				oh := min(p.Y+p.H, q.Y+q.H) - max(p.Y, q.Y)
				if ow > 2 && oh > 2 {
					t.Fatalf("line %d: %q (%+v) runs into %q (%+v)", i, words[j], p, words[k], q)
				}
			}
		}
	}
}

// The bar under the card seeks where it is dragged to only in the song,
// and on the device, it was dragged on: another song coming on while it is
// held leaves that song where it is.
func TestTheCardsBarSeeksOnlyTheSongItWasDraggedOn(t *testing.T) {
	for _, songChanges := range []bool{false, true} {
		a := floatingTestApp(t)
		a.settings.FloatingLyricsLayout = "card"
		a.resumeID = a.current.VideoID
		tt := ui.NewTester(a.floatingLyricsView, 360, 270)
		tt.Advance(300 * time.Millisecond)
		bar, ok := tt.Find("Song position")
		if !ok {
			t.Fatal("no progress bar")
		}
		y := bar.Y + bar.H/2
		tt.Press(bar.X+bar.W*0.3, y)
		tt.Frame()
		tt.Move(bar.X+bar.W*0.5, y)
		tt.Frame()
		tt.Move(bar.X+bar.W*0.75, y)
		tt.Frame()
		if !a.floatUI.scrubbing {
			t.Fatal("dragging the bar does not hold it")
		}
		if songChanges {
			a.current.VideoID, a.current.Title = "another", "Another song"
		}
		tt.Release(bar.X+bar.W*0.75, y)
		tt.Frame()
		switch {
		case songChanges && a.seekTarget != 0:
			t.Fatalf("the place dragged to in the song before was sought in the next: %v", a.seekTarget)
		case !songChanges && a.seekTarget.Seconds() < a.total.Seconds()*0.55:
			t.Fatalf("letting go three quarters along played from %v of %v", a.seekTarget, a.total)
		}
	}
}

// Unpinning the lyrics while the card's bar is dragged ends the drag:
// pinned again, the card seeks nowhere, and shows where the song is.
func TestUnpinningEndsADragOnTheCardsBar(t *testing.T) {
	a := floatingTestApp(t)
	a.settings.FloatingLyricsLayout = "card"
	a.resumeID = a.current.VideoID
	// Dragged on the song playing, on this device, as the bar is.
	a.floatUI.scrubSong, a.floatUI.scrubPeer = a.current.VideoID, a.playTarget()
	a.floatUI.scrubbing, a.floatUI.scrub = true, a.total.Seconds()*0.8
	a.setFloatingLyrics(false)
	a.setFloatingLyrics(true)
	tt := ui.NewTester(a.floatingLyricsView, 360, 270)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if a.floatUI.scrubbing || a.seekTarget != 0 || a.floatUI.scrub > a.total.Seconds()*0.5 {
		t.Fatalf("pinned again, the card kept the drag: scrubbing %v, sought %v, bar at %.1fs", a.floatUI.scrubbing, a.seekTarget, a.floatUI.scrub)
	}
}

// The themes need lyrics timed by the line: while the lyrics load, when
// they fail, or come untimed, or the episode has none, the window shows
// what the lyrics alone show, plain words and Retry.
func TestTheFloatingThemesWaitForTimedLyrics(t *testing.T) {
	for _, theme := range fullScreenThemes[1:] {
		a := floatingTestApp(t)
		a.settings.FloatingLyricsTheme = theme.value
		l := &a.nowPlaying.lyrics
		w, h := floatingWindowSize(floatingShape(&a.settings), "", false)
		show := func() *ui.Tester {
			tt := ui.NewTester(a.floatingLyricsView, w, h)
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			return tt
		}
		l.synced, l.text = nil, "Just plain words of the song"
		if tt := show(); !tt.HasText("Just plain words") {
			t.Fatalf("%s: untimed lyrics do not show: %q", theme.label, tt.Texts())
		}
		l.text, l.err = "", "No lyrics found"
		if tt := show(); !tt.HasText("No lyrics found") {
			t.Fatalf("%s: a failed lookup does not say so: %q", theme.label, tt.Texts())
		}
		l.err, l.synced = "", floatingTestLines(0)
		l.videoID = "an earlier song"
		if tt := show(); tt.HasText("Hello") {
			t.Fatalf("%s: the lyrics of the song before show: %q", theme.label, tt.Texts())
		}
	}
}

// Over the themes, the floating window takes the mouse only where its words
// and controls are: its empty sky lets it through to what is under it.
func TestTheThemedFloatingLyricsLetTheMouseThroughTheirEmptySky(t *testing.T) {
	for _, theme := range fullScreenThemes[1:] {
		a := floatingTestApp(t)
		a.settings.FloatingLyricsTheme = theme.value
		a.resumeID = a.current.VideoID
		a.scrub = 1.2
		w, h := floatingWindowSize(floatingShape(&a.settings), "", false)
		tt := ui.NewTester(a.floatingLyricsView, w, h)
		for i := 0; i < 20; i++ {
			tt.Advance(50 * time.Millisecond)
		}
		hits := a.floatUI.hits
		in := func(x, y float32) bool {
			for _, r := range hits {
				if r.Contains(x, y) {
					return true
				}
			}
			return false
		}
		if len(hits) < 2 {
			t.Fatalf("%s: the window takes the mouse on %d places", theme.label, len(hits))
		}
		for _, corner := range [][2]float32{{3, 3}, {float32(w) - 3, 3}} {
			if in(corner[0], corner[1]) {
				t.Fatalf("%s: the empty corner at %v takes the mouse: %+v", theme.label, corner, hits)
			}
		}
		next, ok := tt.Find("Next")
		if !ok || !in(next.X+next.W/2, next.Y+next.H/2) {
			t.Fatalf("%s: the controls do not take the mouse: %+v", theme.label, hits)
		}
		word := "Hello"
		if theme.value == "fisheye" {
			word = "H"
		}
		if theme.value == "code" {
			word = "Hello th"
			for _, s := range tt.Texts() {
				if strings.HasPrefix(s, "Hello") {
					word = s
				}
			}
		}
		box, ok := tt.Find(word)
		if !ok || !in(box.X+box.W/2, box.Y+box.H/2) {
			t.Fatalf("%s: the words (%q at %+v) do not take the mouse: %+v", theme.label, word, box, hits)
		}
	}
}

// When the device being controlled says how long its song is only after
// the lyrics were looked up without it, they are looked up again, once.
func TestTheControlledDevicesLyricsAreLookedUpAgainWithTheSongsLength(t *testing.T) {
	a := floatingTestApp(t)
	var asked []time.Duration
	a.lyricsSource = func(_ context.Context, q lyrics.Query) (lyrics.Result, error) {
		asked = append(asked, q.Duration)
		return lyrics.Result{Synced: floatingTestLines(0)}, nil
	}
	a.lanActivePeerID = "phone"
	state := lansync.PeerState{DeviceID: "phone", Playing: true, Current: &lansync.TrackDTO{VideoID: "b", Title: "Track b"}}
	a.syncUIFromRemotePeerState(state)
	state.DurationMs = 50_000
	for _, ms := range []int64{1000, 2000} {
		state.PositionMs = ms
		a.syncUIFromRemotePeerState(state)
	}
	if len(asked) != 2 || asked[0] != 0 || asked[1] != 50*time.Second {
		t.Fatalf("the lyrics were looked up with lengths %v", asked)
	}
}

// Between what the device being controlled says, where it is runs on by the
// clock while it plays, and stays while it is paused.
func TestTheControlledDevicesPositionRunsOnBetweenUpdates(t *testing.T) {
	a := floatingTestApp(t)
	a.lan = lansync.NewManager("desktop", "Desktop", "desktop", nil)
	a.lanPeers = []lansync.Peer{{ID: "phone", Name: "Phone"}}
	a.lanActivePeerID = "phone"
	state := lansync.PeerState{DeviceID: "phone", Playing: true, PositionMs: 10_000, DurationMs: 200_000,
		Current: &lansync.TrackDTO{VideoID: a.current.VideoID, Title: a.current.Title}}
	a.lanRemoteStates = map[string]lansync.PeerState{"phone": state}
	a.syncUIFromRemotePeerState(state)
	a.lanPosAt = a.lanPosAt.Add(-2 * time.Second) // two seconds on
	if got := a.effectivePosition().Seconds(); got < 11.9 || got > 12.5 {
		t.Fatalf("two seconds after it said 10 s, the device is at %.2fs", got)
	}
	state.Playing, state.PositionMs = false, 30_000
	a.lanRemoteStates["phone"] = state
	a.syncUIFromRemotePeerState(state)
	a.lanPosAt = a.lanPosAt.Add(-5 * time.Second)
	if got := a.effectivePosition().Seconds(); got != 30 {
		t.Fatalf("paused at 30 s, the device is at %.2fs", got)
	}
}

// Stars timed out of order all show once sung: at 3.5 s, of words sung at
// 0, 3, 2 and 9 s, the first three show and the last does not yet.
func TestTheConstellationShowsStarsSungOutOfOrder(t *testing.T) {
	a := floatingTestApp(t)
	a.settings.FloatingLyricsTheme = "constellation"
	a.nowPlaying.lyrics.synced = []lyrics.Line{{At: 0, Text: "one two three four", Words: []lyrics.Word{
		{At: 0, Text: "one "}, {At: 3 * time.Second, Text: "two "}, {At: 2 * time.Second, Text: "three "}, {At: 9 * time.Second, Text: "four"},
	}}}
	a.resumeID, a.scrub = a.current.VideoID, 3.5
	w, h := floatingWindowSize(floatingShape(&a.settings), "", false)
	tt := ui.NewTester(a.floatingLyricsView, w, h)
	for i := 0; i < 20; i++ {
		tt.Advance(50 * time.Millisecond)
	}
	for _, word := range []string{"one", "two", "three"} {
		if _, ok := tt.Find(word); !ok {
			t.Fatalf("%q, sung, is missing: %q", word, tt.Texts())
		}
	}
	if _, ok := tt.Find("four"); ok {
		t.Fatalf("\"four\", sung at 9 s, shows at 3.5 s: %q", tt.Texts())
	}
}

// Hebrew reads right to left, so the Fisheye theme draws it whole, as it
// draws joined scripts; English it draws letter by letter.
func TestTheFisheyeDrawsHebrewWhole(t *testing.T) {
	if !needsShaping("שלום") || needsShaping("hello") {
		t.Fatal("Hebrew should be drawn whole, English letter by letter")
	}
}

// Lyrics whose lookup failed before the song's length came are looked up
// again, once, when it does.
func TestAFailedLookupIsTriedAgainWithTheSongsLength(t *testing.T) {
	a := floatingTestApp(t)
	l := &a.nowPlaying.lyrics
	asked := 0
	a.lyricsSource = func(context.Context, lyrics.Query) (lyrics.Result, error) {
		asked++
		return lyrics.Result{Synced: floatingTestLines(0)}, nil
	}
	l.videoID, l.tried, l.total, l.err, l.synced = "", a.current.VideoID, 0, "Couldn't load lyrics. Try again in a moment.", nil
	a.total = 50 * time.Second
	a.refreshLyrics()
	a.refreshLyrics()
	if asked != 1 {
		t.Fatalf("looked up %d times once the length came, want 1", asked)
	}
}

// In the floating window, a verse of long messages taller than the window
// keeps its newest bubble in sight.
func TestTheNewestMessageShowsInALongThread(t *testing.T) {
	a := floatingTestApp(t)
	a.settings.FloatingLyricsTheme = "messages"
	var lines []lyrics.Line
	for i := 0; i < 6; i++ {
		text := "this is a rather long message that wraps over several lines of its bubble number " + strconv.Itoa(i)
		if i == 5 {
			text += " zebra"
		}
		lines = append(lines, lyrics.Line{At: time.Duration(i) * time.Second, Text: text})
	}
	a.nowPlaying.lyrics.synced = lines
	a.resumeID, a.scrub = a.current.VideoID, 9.9
	w, h := floatingWindowSize(floatingShape(&a.settings), "", false)
	tt := ui.NewTester(a.floatingLyricsView, w, h)
	for i := 0; i < 30; i++ {
		tt.Advance(50 * time.Millisecond)
	}
	box, ok := tt.Find("zebra")
	if !ok || box.H <= 0 || box.Y < 0 || box.Y+box.H > float32(h) {
		t.Fatalf("the newest message's last word is at %+v, not in the %dx%d window", box, w, h)
	}
}
