package app

import (
	"context"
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
