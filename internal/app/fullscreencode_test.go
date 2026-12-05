package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
)

// A line is written as short rows of code, its words joined by dots,
// without their commas and stops: cut into rows of two or three words, a
// row inside the line calling its last word or not, and its last row
// ending on a semicolon or not.
func TestALineIsWrittenAsCode(t *testing.T) {
	for n, want := range map[int][]int{1: {1}, 3: {3}, 4: {2, 2}, 5: {3, 2}, 7: {3, 2, 2}, 9: {3, 3, 3}} {
		if got := codeSplit(n); len(got) != len(want) || got[0] != want[0] || got[len(got)-1] != want[len(want)-1] {
			t.Fatalf("%d words make rows of %v, not %v", n, got, want)
		}
	}
	words := codeWords(lyrics.Line{At: 0, Text: "Till the road, runs dry!"}, 4*time.Second)
	if len(words) != 5 || words[2].text != "road" || words[4].text != "dry" {
		t.Fatalf("the words are %v", words)
	}
	for shape, want := range map[codeShape]string{
		codePlain:     "Till.the.road",
		codeSemicolon: "Till.the.road;",
		codeCall:      "Till.the(road)",
	} {
		if got := codeText(words[:3], shape); got != want {
			t.Fatalf("shape %d wrote %q, not %q", shape, got, want)
		}
	}
	lines := []lyrics.Line{
		{At: 0, Text: "Till the road, runs dry!"},
		{At: 4 * time.Second, Text: ""},
		{At: 6 * time.Second, Text: "We're beautiful like diamonds in the sky"},
	}
	rows := codeRows(lines)
	if len(rows) != 5 || rows[0].line != 0 || rows[2].line != 2 || rows[4].part != 2 {
		t.Fatalf("the song made rows %+v", rows)
	}
	for i, r := range rows {
		if len(r.words) > codeMostWords || r.shape == codeCall && len(r.words) < 2 {
			t.Fatalf("row %d is %q", i, codeText(r.words, r.shape))
		}
		last := i+1 == len(rows) || rows[i+1].line != r.line
		if last && r.shape == codeCall || !last && r.shape == codeSemicolon {
			t.Fatalf("row %d, %q, ends wrongly for where it is in its line", i, codeText(r.words, r.shape))
		}
		if !last && r.end != rows[i+1].words[0].at {
			t.Fatalf("row %d ends at %v, not as the next starts", i, r.end)
		}
	}
	if codeWord("don't,") != "don't" || codeWord("—") != "" {
		t.Fatal("a word keeps its apostrophe and loses its marks")
	}
	// The row being sung is the last of the line's to start.
	if codeNow(rows, 2, 6*time.Second) != 2 || codeNow(rows, 1, 5*time.Second) != -1 || codeNow(rows, 2, 9*time.Second) < 3 {
		t.Fatal("the row being sung is wrong")
	}
}

// The line is typed as it is sung: each word letter by letter as it is
// sung, after a space until it is typed whole, then joined on by a dot.
func TestTheLineIsTypedAsItIsSung(t *testing.T) {
	words := []starWord{{"we", 0}, {"could", time.Second}, {"drive", 2 * time.Second}}
	end := 3 * time.Second
	typed := func(at time.Duration) string {
		whole, letters, _ := codeTyping(words, at, end)
		return codeTyped(words, whole, letters)
	}
	if got := typed(0); got != "w" {
		t.Fatalf("as the first word starts, %q is typed", got)
	}
	if got := typed(time.Second + 150*time.Millisecond); got != "we co" {
		t.Fatalf("a little into the second word, %q is typed", got)
	}
	if got := typed(time.Second + 800*time.Millisecond); got != "we.could" {
		t.Fatalf("once the second word is typed, %q is", got)
	}
	if _, _, done := codeTyping(words, 2*time.Second+100*time.Millisecond, end); done {
		t.Fatal("the line is done while its last word is typed")
	}
	if _, _, done := codeTyping(words, 2*time.Second+600*time.Millisecond, end); !done {
		t.Fatal("the line is not done once its last word is typed")
	}
}

// Full screen, the Code theme types the line being sung under the song's
// name as a comment, and writes it out as code once it is typed, with the
// line before above it.
func TestTheCodeThemeTypesTheLine(t *testing.T) {
	a := floatingTestApp(t)
	a.fullScreen.open, a.fullScreen.lyricsMode = true, true
	a.settings.FullScreenLyricsTheme = "code"
	a.resumeID = a.current.VideoID
	a.scrub = 1.2 // "Hello" at 0 s, "there" at 1 s, "world" at 2 s
	tt := ui.NewTester(a.fullScreenView, 1280, 720)
	for i := 0; i < 20; i++ {
		tt.Advance(50 * time.Millisecond)
	}
	if !tt.HasText("Code") || !tt.HasText("// "+a.current.Title) {
		t.Fatalf("the theme or the song's name is missing: %q", tt.Texts())
	}
	if !tt.HasText("Hello th") {
		t.Fatalf("at 1.2 s, \"Hello th\" should be typed: %q", tt.Texts())
	}
	a.scrub = 8.5 // "Second line", typed whole
	tt.Frame()
	for i := 0; i < 20; i++ {
		tt.Advance(50 * time.Millisecond)
	}
	rows := codeRows(floatingTestLines(0))
	above := codeText(rows[0].words, rows[0].shape)
	sung := codeText(rows[1].words, rows[1].shape)
	top, ok1 := tt.Find(above)
	bottom, ok2 := tt.Find(sung)
	if !ok1 || !ok2 {
		t.Fatalf("%q should be above %q: %q", above, sung, tt.Texts())
	}
	if top.Y >= bottom.Y {
		t.Fatalf("the line before (%+v) is not above the line being sung (%+v)", top, bottom)
	}
}

// The Code theme cuts the lyrics into rows once, not every frame, the
// full screen and the floating lyrics alike, and again for other lyrics.
func TestTheCodeRowsAreCutOnceForTheLyrics(t *testing.T) {
	a := floatingTestApp(t)
	l := &a.nowPlaying.lyrics
	first := a.codeRowsFor(l)
	if again := a.codeRowsFor(l); len(first) == 0 || &again[0] != &first[0] {
		t.Fatal("the rows were cut again for the same lyrics")
	}
	l.synced, l.rev = []lyrics.Line{{At: 0, Text: "another song entirely now"}}, l.rev+1
	if other := a.codeRowsFor(l); len(other) == 0 || other[0].words[0].text != "another" {
		t.Fatalf("the rows of the lyrics before stayed: %+v", other)
	}
}
