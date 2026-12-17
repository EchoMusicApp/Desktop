package app

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lansync"
	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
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

// The floating lyrics follow the lyrics' sync offset, as the lyrics panel
// does.
func TestFloatingLyricsFollowTheSyncOffset(t *testing.T) {
	a := floatingTestApp(t)
	a.resumeID, a.scrub = a.current.VideoID, 1
	a.nowPlaying.lyrics.offset = 5 * time.Second // the lyrics run 5s ahead
	tt := ui.NewTester(a.floatingLyricsView, 640, 300)
	tt.Advance(400 * time.Millisecond)
	if tt.HasText("there") || !tt.HasText("Second line") {
		t.Fatalf("the floating lyrics show %q, want the line 5s ahead", tt.Texts())
	}
}

// A song that comes on without the panels looking its lyrics up, as one
// handed over from another device without playing does, is looked up for
// the floating lyrics, once.
func TestFloatingLyricsLookUpASongThatCameOnQuietly(t *testing.T) {
	a := floatingTestApp(t)
	asked := 0
	a.lyricsSource = func(context.Context, lyrics.Query) (lyrics.Result, error) {
		asked++
		return lyrics.Result{Synced: floatingTestLines(0)}, nil
	}
	a.current = youtube.MusicItem{VideoID: "b", Title: "Track b"}
	a.syncFloatingLyrics()
	a.syncFloatingLyrics()
	if asked != 1 || a.nowPlaying.lyrics.videoID != "b" {
		t.Fatalf("looked up %d times for the song that came on, lyrics for %q", asked, a.nowPlaying.lyrics.videoID)
	}
}

// Podcasts have no lyrics: turning the floating lyrics on during one
// looks nothing up.
func TestFloatingLyricsLookNothingUpForAPodcast(t *testing.T) {
	a := floatingTestApp(t)
	a.settings.FloatingLyrics = false
	asked := 0
	a.lyricsSource = func(context.Context, lyrics.Query) (lyrics.Result, error) {
		asked++
		return lyrics.Result{}, nil
	}
	a.current = youtube.MusicItem{VideoID: "ep", Title: "An episode", Kind: youtube.KindEpisode}
	a.setFloatingLyrics(true)
	if asked != 0 {
		t.Fatalf("looked up lyrics %d times for a podcast", asked)
	}
}

// Searching Settings for the floating lyrics finds their card.
func TestSettingsSearchFindsTheFloatingLyrics(t *testing.T) {
	for _, query := range []string{"floating", "pin", "lyrics on screen"} {
		found := false
		for _, row := range settingsRowsFor(query) {
			found = found || row.key == "floating-lyrics"
		}
		if !found {
			t.Fatalf("searching settings for %q does not find the floating lyrics", query)
		}
	}
}
