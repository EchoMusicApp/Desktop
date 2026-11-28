package app

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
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

// A line far too long for the pill still draws, in every animation, and the
// pill takes the album's colors as they come.
func TestThePillShowsALongLine(t *testing.T) {
	a := floatingTestApp(t)
	a.settings.FloatingLyricsLayout = "pill"
	long := "This line goes on and on far past the end of the pill and then some more words still"
	var words []lyrics.Word
	for i, w := range strings.Fields(long) {
		words = append(words, lyrics.Word{At: time.Duration(i) * 200 * time.Millisecond, Text: w + " "})
	}
	a.nowPlaying.lyrics.synced = []lyrics.Line{{At: 0, Text: long, Words: words}}
	for _, animation := range floatAnimations {
		a.settings.FloatingLyricsAnimation = animation.value
		tt := ui.NewTester(a.floatingLyricsView, 300, 72)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if !tt.HasText("pill") {
			t.Fatalf("%s: the long line is missing", animation.label)
		}
	}
}
