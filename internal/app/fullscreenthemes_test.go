package app

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
)

// A line's timed pieces join into its words, each sung when its first
// piece is; a line without timed words spreads them by their letters.
func TestLineWordsJoinTimedPiecesIntoWords(t *testing.T) {
	timed := lyrics.Line{At: 0, Text: "beautiful day", Words: []lyrics.Word{
		{At: 0, Text: "beau"}, {At: time.Second, Text: "ti"}, {At: 2 * time.Second, Text: "ful "}, {At: 3 * time.Second, Text: "day"},
	}}
	got := lineWords(timed, 5*time.Second)
	if len(got) != 2 || got[0] != (starWord{"beautiful", 0}) || got[1] != (starWord{"day", 3 * time.Second}) {
		t.Fatalf("timed pieces made %v", got)
	}
	plain := lyrics.Line{At: 5 * time.Second, Text: "Second line"}
	got = lineWords(plain, 9*time.Second)
	if len(got) != 2 || got[0].at != 5*time.Second || got[1].at != 5*time.Second+4*time.Second*6/10 {
		t.Fatalf("an untimed line made %v", got)
	}
}

func skyTestLines() []lyrics.Line {
	var lines []lyrics.Line
	at := time.Duration(0)
	for _, text := range []string{
		"stars are falling on the city lights tonight",
		"and I am still awake",
		"", // a pause
		"morning comes and everything is alright",
		"wake up in the night",
	} {
		lines = append(lines, lyrics.Line{At: at, Text: text})
		at += 4 * time.Second
	}
	return lines
}

// A song's words make the same constellations every time: each star a
// little way on from the one before and clear of the others, a pause in
// the song starting another constellation.
func TestTheSkyGrowsWordByWord(t *testing.T) {
	lines := skyTestLines()
	a, b := buildStarSky(lines, 7, skyMaxStars), buildStarSky(lines, 7, skyMaxStars)
	words := 0
	for _, l := range lines {
		words += len(strings.Fields(l.Text))
	}
	if len(a) != words {
		t.Fatalf("%d words made %d stars", words, len(a))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("star %d is not the same twice: %+v and %+v", i, a[i], b[i])
		}
		if a[i].text == "morning" && (a[i].section != a[i-1].section+1 || a[i].from != -1) {
			t.Fatalf("the pause did not start another constellation: %+v", a[i])
		}
		if a[i].from >= 0 {
			from := a[a[i].from]
			if d := math.Hypot(float64(a[i].x-from.x), float64(a[i].y-from.y)); d < 0.45 || d > 2 {
				t.Fatalf("%q is %.2f from %q, the star before it", a[i].text, d, from.text)
			}
		}
		for j := 0; j < i; j++ {
			if a[j].section != a[i].section {
				continue
			}
			if d := math.Hypot(float64(a[i].x-a[j].x), float64(a[i].y-a[j].y)); d < 0.5 {
				t.Fatalf("%q is on top of %q (%.2f apart)", a[i].text, a[j].text, d)
			}
		}
	}
}

// Each constellation is all in sight, clear of the screen's edges, from its
// first star, and the next goes to another part of the screen.
func TestEachConstellationHasAPlaceOfItsOwn(t *testing.T) {
	stars := buildStarSky(skyTestLines(), 7, skyMaxStars)
	const w, h = 1280, 720
	var middles []ui.Point
	for first := range stars {
		if first > 0 && stars[first-1].section == stars[first].section {
			continue
		}
		ox, oy, scale := skyFrame(stars, first, w, h)
		var sum ui.Point
		n := 0
		for i := first; i < len(stars) && stars[i].section == stars[first].section; i++ {
			x, y := ox+stars[i].x*scale, oy+stars[i].y*scale
			if x < w*0.05 || x > w*0.95 || y < h*0.06 || y > h*0.9 {
				t.Fatalf("%q is at %.0f, %.0f, off the sky", stars[i].text, x, y)
			}
			sum.X, sum.Y, n = sum.X+x, sum.Y+y, n+1
		}
		middles = append(middles, ui.Point{X: sum.X / float32(n), Y: sum.Y / float32(n)})
	}
	if len(middles) < 2 {
		t.Fatalf("the test song made %d constellations", len(middles))
	}
	if d := math.Hypot(float64(middles[0].X-middles[1].X), float64(middles[0].Y-middles[1].Y)); d < 80 {
		t.Fatalf("the second constellation is in the same place as the first (%.0f apart)", d)
	}
}

// The line draws out to the next star while a word is sung, and the star
// before dims once the next word is.
func TestTheLineDrawsOnAndTheStarBeforeDims(t *testing.T) {
	stars := buildStarSky(skyTestLines(), 7, skyMaxStars)
	a, b := stars[0].at, stars[1].at
	if next, part := skyTrace(stars, 0, a); next != 1 || part != 0 {
		t.Fatalf("as the first word starts, the line is %v of the way to star %d", part, next)
	}
	_, half := skyTrace(stars, 0, a+(b-a)/2)
	_, whole := skyTrace(stars, 0, b)
	if half <= 0.5 || half >= 1 || whole != 1 {
		t.Fatalf("the line is %v of the way half through the word, %v at its end", half, whole)
	}
	if skyLit(stars, 0, 1, b) != 1 || skyLit(stars, 0, 1, b+skyFadeOut/2) >= 1 || skyLit(stars, 0, 1, b+skyFadeOut) != 0 {
		t.Fatal("the star before does not dim over skyFadeOut")
	}
	last := 0
	for last+1 < len(stars) && stars[last+1].section == stars[0].section {
		last++
	}
	if next, _ := skyTrace(stars, last, stars[last].at); next != -1 {
		t.Fatal("the line runs on from a constellation's last star into the next")
	}
}

// In the Constellation theme, the words come out as they are sung: the
// one being sung large, the ones before it small and whole, and the ones
// to come not yet.
func TestTheConstellationGrowsAsTheLineIsSung(t *testing.T) {
	a := floatingTestApp(t)
	a.fullScreen.open, a.fullScreen.lyricsMode = true, true
	a.settings.FullScreenLyricsTheme = "constellation"
	a.resumeID = a.current.VideoID
	a.scrub = 0.2
	tt := ui.NewTester(a.fullScreenView, 1280, 720)
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText("Constellation") {
		t.Fatal("the theme picker does not show the theme")
	}
	if !tt.HasText("Hello") || tt.HasText("world") {
		t.Fatal("at the line's first word, the sky should hold it alone")
	}
	a.scrub = 2.4
	tt.Frame() // as a seek does
	for i := 0; i < 30; i++ {
		tt.Advance(50 * time.Millisecond)
	}
	sung, ok1 := tt.Find("world")
	before, ok2 := tt.Find("Hello")
	if !ok1 || !ok2 || !tt.HasText("there") {
		t.Fatal("the words sung so far are not all there")
	}
	if sung.H < before.H*1.5 {
		t.Fatalf("the word being sung (%.0f high) is not larger than the ones before (%.0f)", sung.H, before.H)
	}
	// Each word has room for all of itself.
	for _, word := range []string{"Hello", "there", "world"} {
		box, _ := tt.Find(word)
		if box.W < wordWidth(word, box.H/1.4)*0.9 {
			t.Fatalf("%q is %.0f wide, too narrow for it", word, box.W)
		}
	}
}

// When the next song comes on while the full screen shows the lyrics, its
// lyrics come in every theme, without going to the music art and back.
func TestTheNextSongsLyricsComeInTheFullScreen(t *testing.T) {
	for _, theme := range fullScreenThemes {
		a := notchTestApp(t)
		a.lyricsSource = func(_ context.Context, q lyrics.Query) (lyrics.Result, error) {
			return lyrics.Result{Synced: []lyrics.Line{{At: 0, Text: q.Title + " sings"}}}, nil
		}
		a.settings.FullScreenLyricsTheme = theme.value
		a.openFullScreen()
		a.fullScreen.lyricsMode = true
		a.loadLyrics()
		tt := ui.NewTester(a.fullScreenView, 1280, 720)
		tt.Advance(time.Second)
		l := &a.nowPlaying.lyrics
		if l.videoID != "a" || len(l.synced) == 0 {
			t.Fatalf("%s: the first song's lyrics did not come", theme.label)
		}
		a.advance()
		tt.Frame() // as the song changing does
		tt.Advance(time.Second)
		if a.current.VideoID != "b" || l.videoID != "b" || l.load.busy() || len(l.synced) == 0 || l.synced[0].Text != "Track b sings" {
			t.Fatalf("%s: the next song's lyrics did not come: %+v", theme.label, l.synced)
		}
		if theme.value == "" && !tt.HasText("Track b sings") {
			t.Fatalf("the next song's lyrics are not shown: %q", tt.Texts())
		}
	}
}

// Now and then a shooting star falls across the night sky, down and to the
// left, and burns out; the same ones fall at the same moments every time.
func TestShootingStarsFallAcrossTheNightSky(t *testing.T) {
	sky := ui.Rect{W: 1280, H: 720}
	seen := 0
	for at := time.Duration(0); at < time.Minute; at += 50 * time.Millisecond {
		now := meteorsAt(sky, at)
		if len(now) != len(meteorsAt(sky, at)) {
			t.Fatal("the sky is not the same twice")
		}
		later := meteorsAt(sky, at+50*time.Millisecond)
		for _, m := range now {
			if m.dx >= 0 || m.dy <= 0 || m.bright < 0 || m.bright > 1 {
				t.Fatalf("a meteor does not fall down to the left: %+v", m)
			}
			for _, n := range later {
				if n.dx == m.dx && n.dy == m.dy && !(n.head.Y > m.head.Y && n.head.X < m.head.X) {
					t.Fatalf("a meteor does not move on as it falls: %+v then %+v", m, n)
				}
			}
		}
		seen += len(now)
	}
	if seen == 0 {
		t.Fatal("no shooting star falls in a minute")
	}
	if len(meteorsAt(sky, 7*time.Hour+13*time.Second)) > 3 {
		t.Fatal("too many shooting stars fall at once")
	}
}

// A line of one word, its syllables timed, is the one word, not a word for
// each syllable; a line in a language without spaces keeps its timed
// pieces as its words.
func TestASingleWordLineKeepsItsSyllablesTogether(t *testing.T) {
	word := lyrics.Line{At: 0, Text: "Hallelujah", Words: []lyrics.Word{
		{At: 0, Text: "Hal"}, {At: 300 * time.Millisecond, Text: "le"},
		{At: 600 * time.Millisecond, Text: "lu"}, {At: 900 * time.Millisecond, Text: "jah"},
	}}
	if got := lineWords(word, 2*time.Second); len(got) != 1 || got[0] != (starWord{"Hallelujah", 0}) {
		t.Fatalf("a one word line made %v", got)
	}
	cjk := lyrics.Line{At: 0, Text: "星の歌", Words: []lyrics.Word{
		{At: 0, Text: "星"}, {At: 300 * time.Millisecond, Text: "の"}, {At: 600 * time.Millisecond, Text: "歌"},
	}}
	if got := lineWords(cjk, 2*time.Second); len(got) != 3 || got[2] != (starWord{"歌", 600 * time.Millisecond}) {
		t.Fatalf("timed pieces without spaces made %v", got)
	}
}

// A long pause starts another constellation, without a line with no words
// before it.
func TestALongPauseStartsAnotherConstellation(t *testing.T) {
	stars := buildStarSky(gapTestLines(), 7, skyMaxStars)
	byWord := map[string]skyStar{}
	for _, s := range stars {
		byWord[s.text] = s
	}
	how, much := byWord["how"], byWord["much"]
	if how.section != byWord["hello"].section || much.section != how.section+1 || much.from != -1 {
		t.Fatalf("the pause did not start another constellation: %+v", stars)
	}
}

// Other lyrics of the same song, its first and last lines the same, make a
// sky of their own; the same lyrics looked up again make the same sky.
func TestOtherLyricsOfTheSameSongMakeAnotherSky(t *testing.T) {
	a := floatingTestApp(t)
	l := &a.nowPlaying.lyrics
	lines := func(middle string) []lyrics.Line {
		return []lyrics.Line{{At: 0, Text: "first"}, {At: 4 * time.Second, Text: middle}, {At: 8 * time.Second, Text: "last"}}
	}
	l.synced = lines("one two")
	before := a.starSky(false)
	l.synced, l.rev = lines("one two three four"), l.rev+1
	after := a.starSky(false)
	if len(before) != 4 || len(after) != 6 {
		t.Fatalf("the sky kept the stars of the lyrics before: %d, then %d stars", len(before), len(after))
	}
	if pinned := a.starSky(true); len(pinned) != 6 {
		t.Fatalf("the floating lyrics' sky kept the lyrics before: %d stars", len(pinned))
	}
	l.synced, l.rev = lines("one two"), l.rev+1
	if again := a.starSky(false); !slices.Equal(again, before) {
		t.Fatal("the same lyrics looked up again made another sky")
	}
}

// The star being sung is the latest to start by the song's time, wherever
// it is in the list.
func TestTheStarBeingSungIsTheLatestToStart(t *testing.T) {
	stars := []skyStar{{at: 0}, {at: 3 * time.Second}, {at: 2 * time.Second}, {at: 9 * time.Second}}
	if got := skyNow(stars, 3500*time.Millisecond); got != 1 {
		t.Fatalf("at 3.5 s the star being sung is %d, want 1", got)
	}
	if got := skyNow(stars, -time.Second); got != -1 {
		t.Fatalf("before the first star, %d is being sung", got)
	}
}

// On a full screen of any shape, the Constellation's words, as large as
// they grow, stay on it.
func TestTheConstellationsWordsStayOnTheScreen(t *testing.T) {
	texts := []string{
		"extraordinarily magnificent unbelievable",
		"wonderfully overwhelming",
		"stars are falling on the city lights tonight",
	}
	var lines []lyrics.Line
	for i, text := range texts {
		lines = append(lines, lyrics.Line{At: time.Duration(i) * 4 * time.Second, Text: text})
	}
	for _, size := range [][2]int{{1280, 720}, {800, 600}, {1400, 500}} {
		a := floatingTestApp(t)
		a.fullScreen.open, a.fullScreen.lyricsMode = true, true
		a.settings.FullScreenLyricsTheme = "constellation"
		a.nowPlaying.lyrics.synced = lines
		a.resumeID = a.current.VideoID
		w, h := size[0], size[1]
		tt := ui.NewTester(a.fullScreenView, w, h)
		tt.Move(float32(w)/2, 10)
		for i, text := range texts {
			a.scrub = float64(i*4) + 3.9
			tt.Frame()
			for k := 0; k < 30; k++ {
				tt.Advance(50 * time.Millisecond)
			}
			for _, word := range strings.Fields(text) {
				// A word off the screen is cut at its edge, which a word on it
				// keeps clear of.
				box, ok := tt.Find(word)
				if !ok || box.X < 1 || box.Y < 1 || box.X+box.W > float32(w)-1 || box.Y+box.H > float32(h)-1 {
					t.Fatalf("%dx%d, line %d: %q is at %+v, off the screen (%v)", w, h, i, word, box, ok)
				}
			}
		}
	}
}
