package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func TestSharedLinkReadsYouTubeLinksOnly(t *testing.T) {
	track := func(id string) youtube.Target { return youtube.Target{Kind: youtube.TargetTrack, ID: id} }
	for text, want := range map[string]youtube.Target{
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ&list=RDAMVM": track("dQw4w9WgXcQ"),
		" youtu.be/dQw4w9WgXcQ?t=3 ":                                track("dQw4w9WgXcQ"),
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":                track("dQw4w9WgXcQ"),
		"https://music.youtube.com/playlist?list=PLabc":             {Kind: youtube.TargetPlaylist, ID: "VLPLabc"},
		"https://music.youtube.com/browse/MPREb_test":               {Kind: youtube.TargetAlbum, ID: "MPREb_test"},
		"https://music.youtube.com/channel/UCabc":                   {Kind: youtube.TargetArtist, ID: "UCabc"},
	} {
		if got, ok := sharedLink(text); !ok || got != want {
			t.Errorf("%q = %+v, %v", text, got, ok)
		}
	}
	for _, text := range []string{"", "daft punk", "what is youtube.com", "https://evil.example/watch?v=dQw4w9WgXcQ",
		"https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ", "https://youtube.com/watch?v=short", "https://youtu.be/../../etc", "https://youtube.com/feed/you"} {
		if got, ok := sharedLink(text); ok {
			t.Errorf("%q was read as %+v", text, got)
		}
	}
}

func TestLibraryViewFiltersACopy(t *testing.T) {
	sections := []youtube.MusicSection{{Items: []youtube.MusicItem{
		{Title: "b mix", BrowseID: "VLPLb"}, {Title: "An album", BrowseID: "MPREa"}, {Title: "A mix", BrowseID: "VLPLa"},
	}}}
	got := libraryView{kind: youtube.TargetPlaylist, sorted: true, filter: " MIX "}.apply(sections)
	if len(got) != 1 || len(got[0].Items) != 2 || got[0].Items[0].Title != "A mix" {
		t.Fatalf("view = %+v", got)
	}
	if sections[0].Items[0].Title != "b mix" || len(sections[0].Items) != 3 {
		t.Fatalf("the loaded page changed: %+v", sections)
	}
	if got := (libraryView{filter: "nothing"}).apply(sections); len(got) != 0 {
		t.Fatalf("no match = %+v", got)
	}
}

func TestTheQueueComesBackAfterUndo(t *testing.T) {
	a, _ := tonesApp(t, 600)
	items := tracks("a", "b", "c", "d")
	a.play(items[0], items)
	a.clearUpcoming()
	if a.queue.len() != 1 || a.noticeAction.label != "Undo" {
		t.Fatalf("queue of %d, action %q", a.queue.len(), a.noticeAction.label)
	}
	a.noticeAction.run()
	if a.queue.len() != 4 || a.queue.index != 0 {
		t.Fatalf("restored %d songs at %d", a.queue.len(), a.queue.index)
	}
	a.removeFromQueue(2)
	undo := a.noticeAction.run
	a.start(a.queue.moveTo(1))
	undo()
	if a.queue.len() != 4 || a.queue.current().VideoID != a.current.VideoID {
		t.Fatalf("the queue plays %q, the player %q", a.queue.current().Title, a.current.Title)
	}
	a.shuffleRest()
	if a.queue.index != 1 || !slices.Equal(a.queue.items[:2], items[:2]) {
		t.Fatal("mixing the rest moved songs that already played")
	}
}

func TestNoticeActionBelongsToItsNotice(t *testing.T) {
	a := newTestApp(t)
	ran := false
	a.say("Removed a song", "Undo", func() { ran = true })
	a.notice = "Another message"
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	if tt.HasText("Undo") || ran {
		t.Fatal("an old action shows under a new message")
	}
}

func TestTheShortcutListOpensAndCloses(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeySlash)
	tt.Frame()
	if !tt.HasText("Forward 10 seconds") {
		t.Fatalf("no list: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.keyboard.help {
		t.Fatal("Escape left the list open")
	}
}

func TestHistoryRowsGroupByDay(t *testing.T) {
	now := time.Date(2026, 3, 10, 20, 0, 0, 0, time.UTC)
	play := func(id string, at time.Time) history.Entry {
		return history.Entry{VideoID: id, Title: id, PlayedAt: at}
	}
	entries := []history.Entry{play("old", now.AddDate(-1, 0, 0)), play("b", now.AddDate(0, 0, -1)), play("a", now.Add(-time.Hour)), play("a", now)}
	rows, songs := historyRows(entries, now)
	var days []string
	for _, r := range rows {
		if r.day != "" {
			days = append(days, r.day)
		}
	}
	if !slices.Equal(days, []string{"Today", "Yesterday", "10 March 2025"}) || len(songs) != 4 {
		t.Fatalf("days %q, %d songs", days, len(songs))
	}
	if recent := recentSongs(entries, 2); len(recent) != 2 || recent[0].VideoID != "a" || recent[1].VideoID != "b" {
		t.Fatalf("recent = %+v", recent)
	}
}

func TestSmallTexts(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "", 20 * time.Second: "1 min", 45 * time.Minute: "45 min", time.Hour: "1 hr", 92 * time.Minute: "1 hr 32 min"} {
		if got := longTime(d); got != want {
			t.Errorf("longTime(%v) = %q", d, got)
		}
	}
	song := func(length string) youtube.MusicItem { return youtube.MusicItem{Duration: length} }
	if got := songTotals([]youtube.MusicItem{song("3:00"), song("4:00")}); got != "2 songs · 7 min" {
		t.Errorf("totals = %q", got)
	}
	if got := songTotals([]youtube.MusicItem{song("3:00"), song("")}); got != "2 songs" {
		t.Errorf("totals with an unknown length = %q", got)
	}
	if same, rest := splitTyped("Daft Punk", "daft "); same != "Daft" || rest != " Punk" {
		t.Errorf("split = %q, %q", same, rest)
	}
	if same, rest := splitTyped("Ünal", "xyzzy"); same != "" || rest != "Ünal" {
		t.Errorf("split = %q, %q", same, rest)
	}
	for _, c := range []struct {
		now, before int
		want        string
	}{{3, 0, "New"}, {5, 4, "+25%"}, {2, 4, "-50%"}, {4, 4, "0%"}} {
		if got := change(c.now, c.before); got != c.want {
			t.Errorf("change(%d, %d) = %q", c.now, c.before, got)
		}
	}
	for size := settings.MinLyricsSize; size <= settings.MaxLyricsSize; size++ {
		if lyricSizeName(size) == "" {
			t.Errorf("no name for size %d", size)
		}
	}
}

func TestResetLookKeepsEverythingElse(t *testing.T) {
	s := settings.Defaults()
	s.Volume, s.Recent, s.Zoom, s.LyricsSize = 12, []string{"kept"}, 150, 3
	resetLook(&s, settings.Defaults())
	if s.Volume != 12 || len(s.Recent) != 1 || s.Zoom != settings.DefaultZoom || s.LyricsSize != 0 {
		t.Fatalf("settings = %+v", s)
	}
}

func TestFullScreenControlsRestWithThePointer(t *testing.T) {
	a, _ := tonesApp(t, 600)
	items := tracks("a", "b")
	a.play(items[0], items)
	pollUntil(t, a, "a to play", func() bool { return a.player.Playing() })
	a.fullScreen.open = true
	tt := ui.NewTester(a.view, 1180, 850)
	tt.Frame()
	first := a.fullScreen.movedAt
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if first.IsZero() || a.volume != a.settings.Volume || a.flash.text == "" {
		t.Fatalf("moved %v, volume %v, flash %q", first, a.volume, a.flash.text)
	}
}
