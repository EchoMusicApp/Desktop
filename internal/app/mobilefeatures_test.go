package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/lastfm"
	"github.com/EchoMusicApp/Echo-Music/internal/listenbrainz"
	"github.com/EchoMusicApp/Echo-Music/internal/playlistfile"
	"github.com/EchoMusicApp/Echo-Music/internal/secretfile"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/sponsorblock"
	"github.com/EchoMusicApp/Echo-Music/internal/wikipedia"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func TestSleepTimerFadesOutAndPauses(t *testing.T) {
	a, _ := tonesApp(t, 60)
	a.play(tracks("a")[0], nil)
	pollUntil(t, a, "playing", a.player.Playing)
	drain := deferredRunner(a)
	a.sleepAfter(15)
	if !a.sleepTimer.on() || a.sleepTimer.label(time.Now()) != "15 min" || !a.player.Playing() {
		t.Fatalf("after setting it: label %q, playing %v", a.sleepTimer.label(time.Now()), a.player.Playing())
	}
	drain()
	drain()
	if a.player.Playing() || a.sleepTimer.on() || a.notice != sleptNotice {
		t.Errorf("after the time: playing %v, on %v, notice %q", a.player.Playing(), a.sleepTimer.on(), a.notice)
	}

	a.resumeLocal()
	a.sleepAfter(5)
	a.cancelSleepTimer()
	drain()
	if !a.player.Playing() || a.sleepTimer.on() {
		t.Error("a cancelled timer still stopped the music")
	}
}

func TestSleepTimerStopsAtTheEndOfTheSong(t *testing.T) {
	a, r := tonesApp(t, 1)
	q := tracks("a", "b")
	a.play(q[0], q)
	pollUntil(t, a, "b to be readied", func() bool { return a.player.Preloaded() == "b" })
	a.sleepAtEndOfSong()
	pollUntil(t, a, "the timer", func() bool { return !a.sleepTimer.on() })
	for range 5 {
		a.poll()
	}
	if a.current.VideoID != "a" || a.player.Active() {
		t.Errorf("after the song: current %s, active %v, resolved %v", a.current.VideoID, a.player.Active(), r.ids)
	}
}

func TestPartsWithoutMusicAreSkippedOnce(t *testing.T) {
	a, _ := tonesApp(t, 60)
	a.settings.SkipSegments = true
	a.findSegments = func(_ context.Context, id string) ([]sponsorblock.Segment, error) {
		return []sponsorblock.Segment{
			{Start: 0, End: 20 * time.Second, What: "the intro", Length: 60 * time.Second},
			{Start: 0, End: 40 * time.Second, What: "another edit", Length: 300 * time.Second},
		}, nil
	}
	a.play(tracks("a")[0], nil)
	a.total = 60 * time.Second
	pollUntil(t, a, "the skip", func() bool { return a.player.Position() >= 20*time.Second })
	if a.notice != "Skipped the intro" || a.player.Position() > 30*time.Second {
		t.Errorf("notice %q at %s", a.notice, a.player.Position())
	}
	a.seekLocal(2 * time.Second)
	for range 5 {
		a.poll()
	}
	if at := a.player.Position(); at >= 20*time.Second {
		t.Errorf("going back into the part skipped it again, at %s", at)
	}
}

func TestPauseWhenMuted(t *testing.T) {
	a, _ := tonesApp(t, 60)
	a.settings.PauseOnMute = true
	a.play(tracks("a")[0], nil)
	pollUntil(t, a, "playing", a.player.Playing)
	a.toggleMute()
	if a.player.Playing() {
		t.Error("muting did not pause")
	}
	a.toggleMute()
	if !a.player.Playing() {
		t.Error("unmuting did not resume")
	}
	a.pauseLocal()
	a.setVolume(0)
	a.setVolume(50)
	if a.player.Playing() {
		t.Error("the volume resumed music the listener had paused")
	}
}

func TestBlockedArtistsAndVideosAreHidden(t *testing.T) {
	a := newTestApp(t)
	byline := func(id, name string) *youtube.TrackByline {
		return &youtube.TrackByline{Parts: []youtube.BylinePart{{Text: name, BrowseID: id}}}
	}
	song := youtube.MusicItem{VideoID: "s", Kind: youtube.KindTrack, Artist: "Ada", Artists: "Kite, Ada", Byline: byline("UCada", "Ada")}
	namesake := youtube.MusicItem{VideoID: "n", Kind: youtube.KindTrack, Artist: "Ada", Artists: "Ada", Byline: byline("UCother", "Ada")}
	unlinked := youtube.MusicItem{VideoID: "u", Kind: youtube.KindTrack, Artist: "Kite", Artists: "Kite, Ada"}
	video := youtube.MusicItem{VideoID: "v", Kind: youtube.KindVideo, Artist: "Sela"}
	artist := youtube.MusicItem{BrowseID: "UCada", Title: "Ada"}
	all := []youtube.MusicItem{song, namesake, unlinked, video, artist}
	if got := a.visibleItems(all); len(got) != len(all) {
		t.Fatalf("%d of %d items are visible with no filter", len(got), len(all))
	}
	a.current = video
	a.queue.replace(video, []youtube.MusicItem{video, song, namesake}, 0, "")
	a.setArtistBlocked("UCada", "Ada", true)
	if got := ids(a.visibleItems(all)); strings.Join(got, ",") != "n,v" {
		t.Errorf("visible after blocking = %v; want the namesake and the video", got)
	}
	if a.queue.find("s") >= 0 || a.queue.find("n") < 0 {
		t.Errorf("queue after blocking = %v", ids(a.queue.items))
	}
	a.settings.HideVideos = true
	if a.excludesItem(namesake) || a.excludedReason(video) != videoHiddenReason {
		t.Error("hiding videos hid the wrong songs")
	}
	a.setArtistBlocked("UCada", "Ada", false)
	if a.excludesItem(song) || len(a.settings.BlockedArtists) != 0 {
		t.Error("unblocking left the artist hidden")
	}
}

func TestBackupRoundTripKeepsTheAccountOfThisComputer(t *testing.T) {
	from := newTestApp(t)
	from.historyLoaded = true
	from.settings.Mode, from.settings.HideVideos, from.settings.PairToken = "light", true, "secret-token"
	from.history = []history.Entry{{VideoID: "a", Title: "A", PlayedAt: time.Unix(100, 0)}}
	data, err := from.backupData()
	if err != nil || strings.Contains(string(data), "secret-token") {
		t.Fatalf("backup = %s, %v", data, err)
	}

	to := newTestApp(t)
	to.historyLoaded = true
	to.saver.Path = filepath.Join(t.TempDir(), "settings.json")
	to.settings.LastFMUser, to.settings.PairToken = "me", "mine"
	to.history = []history.Entry{{VideoID: "b", PlayedAt: time.Unix(200, 0)}}
	if err := to.restoreBackup(data); err != nil {
		t.Fatal(err)
	}
	to.saver.Wait()
	saved := settings.Load(to.saver.Path)
	if saved.Mode != "light" || !saved.HideVideos || saved.LastFMUser != "me" || saved.PairToken != "mine" {
		t.Errorf("restored settings = %+v", saved)
	}
	if len(to.history) != 2 || to.history[0].VideoID != "a" {
		t.Errorf("restored history = %+v", to.history)
	}
	before := to.settings
	for _, bad := range []string{"", "[]", `{"kind":"other"}`, `{"kind":"` + backupKind + `","version":9}`, `{"kind":"` + backupKind + `","version":1,"settings":[]}`} {
		if to.restoreBackup([]byte(bad)) == nil {
			t.Errorf("accepted %q as a backup", bad)
		}
	}
	if to.settings.Mode != before.Mode {
		t.Error("a bad backup changed the settings")
	}
}

func TestImportFindsSongsAndPlaysThem(t *testing.T) {
	resetFakes()
	a, _ := playbackApp(t)
	a.importPlaylist("Road trip.csv", []byte("Title,Artist\nFiltered Song,\n"))
	d := a.importing
	if d == nil || d.err != "" || len(d.found) != 1 || d.done != 1 {
		t.Fatalf("import = %+v", d)
	}
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	if err := tt.Click("Play"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.current.VideoID != d.found[0].VideoID || a.queue.source != "Road trip" {
		t.Errorf("playing %q from %q", a.current.VideoID, a.queue.source)
	}
	a.importPlaylist("notes.csv", []byte("a,b\n1,2\n"))
	if a.importing.err == "" {
		t.Error("a file with no songs gave no message")
	}
}

func TestImportTakesOnlyTheSameSong(t *testing.T) {
	song := playlistfile.Song{Title: "Yellow (Bonus)", Artist: "Coldplay; Guest"}
	for _, c := range []struct {
		title, artist string
		want          bool
	}{
		{"Yellow", "Coldplay", true},
		{"Coldplay - Yellow", "Uploader", true},
		{"Yellow", "Chase Eagleson", false},
		{"Clocks", "Coldplay", false},
	} {
		if got := isSong(youtube.MusicItem{VideoID: "v", Title: c.title, Artist: c.artist}, song); got != c.want {
			t.Errorf("%q by %q is the song = %v", c.title, c.artist, got)
		}
	}
	if !isSong(youtube.MusicItem{VideoID: "v", Title: "夜に駆ける", Artist: "YOASOBI"}, playlistfile.Song{Title: "夜に駆ける", Artist: "YOASOBI"}) ||
		isSong(youtube.MusicItem{VideoID: "v", Title: "群青", Artist: "YOASOBI"}, playlistfile.Song{Title: "夜に駆ける", Artist: "YOASOBI"}) {
		t.Error("titles in other scripts are not told apart")
	}
}

func TestAboutThisSongOpensFromThePlayerMenu(t *testing.T) {
	a := newTestApp(t)
	a.current = youtube.MusicItem{VideoID: "s", Title: "Low Sun", Artist: "Ada"}
	a.findAbout = func(_ context.Context, title, artist string) (wikipedia.About, error) {
		return wikipedia.About{Artist: wikipedia.Article{Title: artist, Text: "A singer, seen for " + title, URL: "https://en.wikipedia.org/wiki/Ada"}}, nil
	}
	opened := ""
	a.openURL = func(url string) error { opened = url; return nil }
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	a.openAboutSong(a.current)
	tt.Frame()
	if err := tt.Click("Read more"); err != nil || opened != "https://en.wikipedia.org/wiki/Ada" {
		t.Errorf("opened %q, %v", opened, err)
	}
}

func TestListenBrainzGetsPlaysAndKeepsThemWhenItIsDown(t *testing.T) {
	down, got := true, ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/1/validate-token" {
			_, _ = w.Write([]byte(`{"valid":true,"user_name":"ada"}`))
			return
		}
		if down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		body := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(body)
		got = string(body)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	a := newTestApp(t)
	a.listenBrainz.client = listenbrainz.Client{BaseURL: server.URL}
	a.openListenBrainz(secretfile.File{Path: filepath.Join(t.TempDir(), "token.txt"), Keychain: secretfile.NoKeychain{}}, "")
	a.listenBrainz.input = " token "
	a.connectListenBrainz()
	if a.settings.ListenBrainzUser != "ada" || a.listenBrainz.token != "token" {
		t.Fatalf("connected as %q: %s", a.settings.ListenBrainzUser, a.listenBrainz.err)
	}
	a.listenBrainzPlayed(lastfm.Scrobble{Track: lastfm.Track{Artist: "Ada", Title: "Low Sun"}, Started: time.Now()})
	if a.listenBrainz.outbox.Len() != 1 {
		t.Fatal("the play was lost while ListenBrainz was down")
	}
	down = false
	a.flushListenBrainz()
	if a.listenBrainz.outbox.Len() != 0 || !strings.Contains(got, "Low Sun") {
		t.Errorf("sent %q, %d still waiting", got, a.listenBrainz.outbox.Len())
	}
	a.disconnectListenBrainz()
	if a.followsListens() || a.listenBrainz.token != "" {
		t.Error("still connected")
	}
}

func TestExploreLeadsToMoodsAndCharts(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/explore")
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	if err := tt.Click("Moods & genres"); err != nil {
		t.Fatal(err)
	}
	a.moods.groups, a.moods.err = []youtube.MoodGroup{{Title: "Moods", Moods: []youtube.Mood{{Title: "Chill", Params: "ggMPOg1uX3JB"}}}}, ""
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Chill"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r, id := a.route(); r.id != routeMood || id != "ggMPOg1uX3JB" || a.page.detail.title != "Chill" {
		t.Errorf("opened route %v with %q titled %q", r.id, id, a.page.detail.title)
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r, _ := a.route(); r.id != routeMoods {
		t.Errorf("Back led to route %v", r.id)
	}
}
