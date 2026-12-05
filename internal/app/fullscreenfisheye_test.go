package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
)

// The lens blows up its middle and squeezes all else toward its rim, which
// nothing reaches, more along the radius than around it: what is off the
// middle curves round it.
func TestTheFisheyeLensBulgesInTheMiddle(t *testing.T) {
	const R = 300
	d0, radial0, round0 := fishLens(0, R)
	if d0 != 0 || radial0 != fishZoom || round0 != fishZoom {
		t.Fatalf("the middle shows at %v, %vx and %vx", d0, radial0, round0)
	}
	last := float32(0)
	for _, r := range []float32{10, 60, 150, 300, 600, 1200, 5000} {
		d, radial, round := fishLens(r, R)
		if d <= last || d >= R {
			t.Fatalf("%v from the middle shows at %v, after %v, in a lens of %v", r, d, last, R)
		}
		if radial >= round {
			t.Fatalf("%v from the middle is no more squeezed along the radius (%v) than around (%v)", r, radial, round)
		}
		last = d
	}
	if _, radial, round := fishLens(600, R); radial > 0.4 || round > 0.9 {
		t.Fatalf("far from the middle, the page is not squeezed: %vx, %vx", radial, round)
	}
}

// Four words of the line being sung show at a time, stacked: the word
// before the one being sung above it, and the next two below; the lens is
// on the word being sung, and a new line starts afresh.
func TestTheFisheyeFollowsTheWordsSung(t *testing.T) {
	a := floatingTestApp(t)
	a.fullScreen.open, a.fullScreen.lyricsMode = true, true
	a.settings.FullScreenLyricsTheme = "fisheye"
	a.resumeID = a.current.VideoID
	a.scrub = 1.2 // "Hello" at 0 s, "there" at 1 s, "world" at 2 s
	tt := ui.NewTester(a.fullScreenView, 1280, 720)
	settle := func() {
		for i := 0; i < 30; i++ {
			tt.Advance(50 * time.Millisecond)
		}
	}
	settle()
	if !tt.HasText("Fisheye") || !tt.HasText("Hello there world") {
		t.Fatalf("the theme, or the line being sung for a screen reader, is missing: %q", tt.Texts())
	}
	middle := func(s string) ui.Point {
		t.Helper()
		box, ok := tt.Find(s)
		if !ok {
			t.Fatalf("%q is not in sight: %q", s, tt.Texts())
		}
		return ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}
	}
	hello, there, world := middle("H"), middle("t"), middle("w")
	if !(hello.Y < there.Y && there.Y < world.Y) || abs32(there.X-640) > 260 {
		t.Fatalf("the words are not stacked round \"there\": %+v %+v %+v", hello, there, world)
	}
	if _, shown := tt.Find("S"); shown { // the letter, not a label with it
		t.Fatal("the next line shows before it is sung")
	}
	a.scrub = 5.5 // "Second line"
	tt.Frame()
	settle()
	_, before := tt.Find("H")
	if now := middle("S"); abs32(now.Y-there.Y) > 40 || before {
		t.Fatalf("the next line does not start afresh in the middle: %+v, %q", now, tt.Texts())
	}
}

// Words whose letters join or stack are bent through the lens whole, for
// them to read; others letter by letter.
func TestTheFisheyeBendsJoinedWordsWhole(t *testing.T) {
	for word, joined := range map[string]bool{
		"नमस्ते": true, "مرحبا": true, "สวัสดี": true, "é": true,
		"hello": false, "café": false, "星": false, "Привет": false,
	} {
		if needsShaping(word) != joined {
			t.Errorf("%q: joined is %v, want %v", word, !joined, joined)
		}
	}
	a := floatingTestApp(t)
	a.fullScreen.open, a.fullScreen.lyricsMode = true, true
	a.settings.FullScreenLyricsTheme = "fisheye"
	a.nowPlaying.lyrics.synced = []lyrics.Line{{At: 0, Text: "नमस्ते hello"}, {At: 5 * time.Second, Text: "next"}}
	a.resumeID = a.current.VideoID
	a.scrub = 1
	tt := ui.NewTester(a.fullScreenView, 1280, 720)
	for i := 0; i < 30; i++ {
		tt.Advance(50 * time.Millisecond)
	}
	if _, ok := tt.Find("नमस्ते"); !ok {
		t.Fatalf("the Hindi word is not drawn whole: %q", tt.Texts())
	}
	if _, ok := tt.Find("h"); !ok {
		t.Fatalf("the English word is not drawn letter by letter: %q", tt.Texts())
	}
}

// The Fisheye's page is made again for other lyrics of the same song, its
// first and last lines the same.
func TestTheFisheyePageFollowsTheLyrics(t *testing.T) {
	a := floatingTestApp(t)
	l := &a.nowPlaying.lyrics
	tt := ui.NewTester(func(c *ui.Context) {
		a.fishPageFor(c, l.synced, 40, 500, false)
	}, 200, 200)
	tt.Frame()
	before := a.fullScreen.fish
	l.synced = append([]lyrics.Line{l.synced[0], {At: 3 * time.Second, Text: "a new middle"}}, l.synced[1:]...)
	l.rev++
	tt.Frame()
	if a.fullScreen.fish == before || len(a.fullScreen.fish.words) != len(before.words)+3 {
		t.Fatal("the Fisheye kept the page of the lyrics before")
	}
}
