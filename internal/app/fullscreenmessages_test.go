package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
)

// Each verse is a conversation, the two sides taking turns of one to three
// lines, a question answered by the other side. Between verses there is
// no message being sung.
func TestTheSongIsAConversation(t *testing.T) {
	var verse []lyrics.Line
	for i, text := range []string{
		"streetlights hum when you walk in", "every clock in the city slows down",
		"I keep your name like a lucky coin", "dance with me till the morning sun",
		"is it love or just the night?", "tell me now before it's gone",
		"we were running out of time", "holding on to every line",
		"say the word and I'll be there", "under all the city glare",
	} {
		verse = append(verse, lyrics.Line{At: time.Duration(i) * 3 * time.Second, Text: text})
	}
	thread := messageThread(verse)
	if len(thread) != len(verse) || thread[0].sent {
		t.Fatalf("the verse should open with a message coming in: %+v", thread)
	}
	sides, run := map[bool]int{}, 0
	for i, m := range thread {
		sides[m.sent]++
		if i > 0 && thread[i-1].sent == m.sent {
			run++
		} else {
			run = 1
		}
		if run > 3 {
			t.Fatalf("one side sent more than 3 in a row: %+v", thread)
		}
		if i > 0 && strings.HasSuffix(verse[thread[i-1].line].Text, "?") && thread[i-1].sent == m.sent {
			t.Fatalf("the question %q was not answered by the other side", verse[thread[i-1].line].Text)
		}
	}
	if sides[true] < 3 || sides[false] < 3 {
		t.Fatalf("the sides do not take turns: %d sent, %d received", sides[true], sides[false])
	}

	lines := skyTestLines() // two lines, a pause, two lines; 4 s apart
	thread = messageThread(lines)
	if len(thread) != 4 || thread[2].sent {
		t.Fatalf("the next verse should open with a message coming in: %+v", thread)
	}
	if thread[1].verse != 0 || thread[2].verse != 1 {
		t.Fatalf("the pause did not start another verse: %+v", thread)
	}
	if cur := threadAt(lines, thread, 5*time.Second); cur != 1 {
		t.Fatalf("in the first verse's second line, message %d is being sung", cur)
	}
	if cur := threadAt(lines, thread, 9*time.Second); cur != -1 {
		t.Fatalf("in the pause, message %d is being sung", cur)
	}
	if cur := threadAt(lines, thread, 13*time.Second); cur != 2 {
		t.Fatalf("as the next verse starts, message %d is being sung", cur)
	}
}

// The full screen has its playback controls in every mode and lyrics
// theme, at the bottom, but only while the pointer is near them; Messages
// names the song at the top.
func TestTheFullScreenHasControlsInEveryMode(t *testing.T) {
	for _, mode := range []struct {
		name, theme string
		lyrics      bool
	}{{"music art", "", false}, {"constellation", "constellation", true}, {"messages", "messages", true}, {"code", "code", true}} {
		a := floatingTestApp(t)
		a.fullScreen.open, a.fullScreen.lyricsMode = true, mode.lyrics
		a.settings.FullScreenLyricsTheme = mode.theme
		a.resumeID = a.current.VideoID
		a.scrub = 1.2
		tt := ui.NewTester(a.fullScreenView, 1280, 720)
		settle := func() {
			for i := 0; i < 10; i++ {
				tt.Advance(50 * time.Millisecond)
			}
		}
		tt.Move(640, 300)
		settle()
		if _, ok := tt.Find("Next"); ok {
			t.Fatalf("in %s, the controls show with the pointer away from them", mode.name)
		}
		tt.Move(640, 690)
		settle()
		for _, label := range []string{"Previous", "Next", "Shuffle", "Repeat", "Position"} {
			box, ok := tt.Find(label)
			if !ok || box.Y < 360 || box.Y+box.H > 720 {
				t.Fatalf("in %s, %q is not in the controls at the bottom (%v, %+v)", mode.name, label, ok, box)
			}
		}
		if !tt.HasText("Pause") && !tt.HasText("Play") {
			if _, ok := tt.Find("Play"); !ok {
				if _, ok := tt.Find("Pause"); !ok {
					t.Fatalf("in %s, there is no play or pause button", mode.name)
				}
			}
		}
		if mode.theme == "messages" {
			title, ok := tt.Find(a.current.Title)
			if !ok || title.Y > 160 {
				t.Fatalf("Messages does not name the song at the top: %v, %+v", ok, title)
			}
		}
		tt.Move(640, 250)
		settle()
		if _, ok := tt.Find("Next"); ok {
			t.Fatalf("in %s, the controls stay after the pointer leaves them", mode.name)
		}
	}
}

// The message being sung types in word by word, the words to come not yet
// shown; the next line is sent as it is sung.
func TestTheMessageTypesInAsItIsSung(t *testing.T) {
	a := floatingTestApp(t)
	a.fullScreen.open, a.fullScreen.lyricsMode = true, true
	a.settings.FullScreenLyricsTheme = "messages"
	a.resumeID = a.current.VideoID
	a.scrub = 1.2
	tt := ui.NewTester(a.fullScreenView, 1280, 720)
	for i := 0; i < 20; i++ {
		tt.Advance(50 * time.Millisecond)
	}
	if !tt.HasText("Messages") {
		t.Fatal("the theme picker does not show the theme")
	}
	hello, ok1 := tt.Find("Hello")
	there, ok2 := tt.Find("there")
	world, ok3 := tt.Find("world")
	if !ok1 || !ok2 || !ok3 {
		t.Fatal("the line being sung is not a message")
	}
	if hello.H < 10 || there.H < 10 || world.H > there.H*0.7 {
		t.Fatalf("at 1.2 s, \"Hello there\" should be typed and \"world\" not yet: %.0f, %.0f, %.0f high", hello.H, there.H, world.H)
	}
	if _, sent := tt.Find("Second"); sent {
		t.Fatal("a line yet to come is already sent")
	}
	a.scrub = 5.5
	tt.Frame()
	for i := 0; i < 20; i++ {
		tt.Advance(50 * time.Millisecond)
	}
	if _, sent := tt.Find("Second"); !sent || !tt.HasText("Hello") {
		t.Fatal("the next line is not sent below the one before")
	}
}

// Classic shows the song beside its lyrics: its artwork, title, controls
// and volume on the left, always there, and the lyrics on the right, the
// line being sung bright and the others faint.
func TestClassicShowsTheSongBesideItsLyrics(t *testing.T) {
	a := floatingTestApp(t)
	a.fullScreen.open, a.fullScreen.lyricsMode = true, true
	a.resumeID = a.current.VideoID
	a.scrub = 1.2
	tt := ui.NewTester(a.fullScreenView, 1280, 720)
	tt.Move(900, 300) // away from the bottom
	for i := 0; i < 10; i++ {
		tt.Advance(50 * time.Millisecond)
	}
	for _, label := range []string{a.current.Title, "Previous", "Next", "Position", "Volume"} {
		box, ok := tt.Find(label)
		if !ok || box.X+box.W > fullScreenSide(1280)+2 {
			t.Fatalf("%q is not with the song on the left (%v, %+v)", label, ok, box)
		}
	}
	sung, ok := tt.Find("Hello there world")
	next, ok2 := tt.Find("Second line")
	if !ok || !ok2 || sung.X < fullScreenSide(1280) || next.Y <= sung.Y {
		t.Fatalf("the lyrics are not on the right, in order: %+v %+v", sung, next)
	}
	if a.fullScreen.controls {
		t.Fatal("the controls at the bottom come up as well")
	}
	// Narrow, the lyrics take the whole screen, the controls at the bottom.
	narrow := ui.NewTester(a.fullScreenView, 720, 720)
	narrow.Advance(500 * time.Millisecond)
	if box, ok := narrow.Find("Hello there world"); !ok || box.X > 200 {
		t.Fatalf("on a narrow screen the lyrics are at %+v", box)
	}
}

// A long gap between two lines ends a verse, as a line with no words does;
// lines close together stay in it.
func TestALongGapEndsAVerse(t *testing.T) {
	thread := messageThread(gapTestLines())
	if len(thread) != 3 || thread[1].verse != thread[0].verse || thread[2].verse != thread[1].verse+1 {
		t.Fatalf("the gap did not start another verse: %+v", thread)
	}
}

// gapTestLines are two lines close together, then, after a long gap, one
// more: no line without words between them.
func gapTestLines() []lyrics.Line {
	return []lyrics.Line{
		{At: 0, Text: "hello there friend"},
		{At: 3 * time.Second, Text: "how are you"},
		{At: 20 * time.Second, Text: "much later now"},
	}
}

// The keyboard brings the full screen's controls, with the pointer away
// from them, and they stay while it is in them, to the position bar, which
// its arrow keys move.
func TestTheKeyboardBringsTheFullScreenControls(t *testing.T) {
	a := floatingTestApp(t)
	a.fullScreen.open = true
	a.resumeID = a.current.VideoID
	a.scrub = 1.2
	tt := ui.NewTester(a.fullScreenView, 1280, 720)
	settle := func() {
		for i := 0; i < 10; i++ {
			tt.Advance(50 * time.Millisecond)
		}
	}
	tt.Move(640, 300)
	settle()
	if _, ok := tt.Find("Next"); ok {
		t.Fatal("the controls show with the pointer away from them")
	}
	shown := false
	for i := 0; i < 10 && !shown; i++ {
		tt.Key(0, ui.KeyTab)
		settle()
		_, shown = tt.Find("Next")
	}
	if !shown {
		t.Fatal("Tab does not bring the controls")
	}
	for i := 0; i < 30 && !tt.Focused("Position"); i++ {
		tt.Key(0, ui.KeyTab)
		settle()
		if _, ok := tt.Find("Next"); !ok {
			t.Fatalf("the controls went as Tab moved through them, %d presses in", i+1)
		}
	}
	if !tt.Focused("Position") {
		t.Fatal("Tab never comes to the position bar")
	}
	tt.Key(0, ui.KeyRight)
	settle()
	if a.seekTarget <= 0 {
		t.Fatal("the right arrow on the position bar did not seek")
	}
}
