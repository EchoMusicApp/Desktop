package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/lastfm"
	"github.com/EchoMusicApp/Echo-Music/internal/listenbrainz"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/sponsorblock"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func blockable(ids ...string) []youtube.MusicItem {
	songs := tracks(ids...)
	for i := range songs {
		songs[i].Byline = &youtube.TrackByline{Parts: []youtube.BylinePart{{Text: "Artist " + ids[i], BrowseID: "UC" + ids[i]}}}
	}
	return songs
}

func TestBlockingTheArtistOfTheSongLeavesIt(t *testing.T) {
	a, _ := tonesApp(t, 60)
	songs := blockable("a", "b")
	a.play(songs[0], songs)
	pollUntil(t, a, "a to play", a.player.Playing)
	a.setArtistBlocked("UCa", "Ada", true)
	pollUntil(t, a, "b to play", func() bool { return a.current.VideoID == "b" && a.player.Playing() })
	if a.notice != "Blocked Ada. Undo it in Settings, Playback & Sound" {
		t.Errorf("notice = %q", a.notice)
	}
	a.setArtistBlocked("UCb", "Bea", true)
	if a.player.Playing() || a.playErr != blockedReason {
		t.Errorf("the last song of the queue: playing %v, error %q", a.player.Playing(), a.playErr)
	}
}

func TestBlockingWhilePausedStartsNoMusic(t *testing.T) {
	a, _ := tonesApp(t, 60)
	songs := blockable("a", "b")
	a.play(songs[0], songs)
	pollUntil(t, a, "a to play", a.player.Playing)
	a.pauseLocal()
	a.setArtistBlocked("UCa", "Ada", true)
	for range 5 {
		a.poll()
	}
	if a.player.Playing() || a.current.VideoID != "a" {
		t.Fatalf("blocking started %q", a.current.VideoID)
	}
	a.resumeLocal()
	pollUntil(t, a, "b to play", func() bool { return a.current.VideoID == "b" && a.player.Playing() })
}

func TestOldListenBrainzPlaysAreStillSent(t *testing.T) {
	sent := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sent++
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	a := newTestApp(t)
	path := filepath.Join(t.TempDir(), "plays.json")
	a.listenBrainz.outbox = lastfm.OpenOutbox(path)
	a.listenBrainz.outbox.Add(lastfm.Scrobble{Track: lastfm.Track{Artist: "Ada", Title: "Low Sun"}, Started: time.Now().AddDate(0, -2, 0)})
	a.listenBrainz.outbox.Wait()
	a.openListenBrainz(a.listenBrainz.store, path)
	if err := sendListens(context.Background(), listenbrainz.Client{BaseURL: server.URL}, "token", a.listenBrainz.outbox); err != nil {
		t.Fatal(err)
	}
	a.listenBrainz.outbox.Wait()
	if sent != 1 || a.listenBrainz.outbox.Len() != 0 {
		t.Errorf("sent %d times, %d waiting", sent, a.listenBrainz.outbox.Len())
	}
}

func TestYearFollowsPlaysOnceTheHistoryIsFull(t *testing.T) {
	a := newTestApp(t)
	a.historyLoaded = true
	start := time.Now().Add(-time.Hour)
	entries := make([]history.Entry, history.MaxEntries)
	for i := range entries {
		entries[i] = history.Entry{VideoID: "old", Title: "Old", Artist: "Ada", PlayedAt: start.Add(time.Duration(i) * time.Millisecond)}
	}
	a.setHistory(entries)
	before := len(a.yearSummary().summary.TopTracks)
	a.statsSummary(time.Now(), 7)
	a.recordHistory(youtube.MusicItem{VideoID: "new", Title: "New", Artist: "Bea"})
	if len(a.history) != history.MaxEntries {
		t.Fatalf("history holds %d", len(a.history))
	}
	if got := len(a.yearSummary().summary.TopTracks); before != 1 || got != 2 {
		t.Errorf("top songs went from %d to %d, want 1 and 2", before, got)
	}
	if got := a.statsSummary(time.Now(), 7).Songs; got != 2 {
		t.Errorf("stats count %d songs, want 2", got)
	}
}

func TestSleepTimerCanBeTurnedOffWhileItFades(t *testing.T) {
	a, _ := tonesApp(t, 60)
	a.play(tracks("a")[0], nil)
	pollUntil(t, a, "playing", a.player.Playing)
	drain := deferredRunner(a)
	a.sleepAfter(15)
	drain()
	if !a.sleepTimer.on() || a.sleepTimer.label(time.Now()) != "Stopping now" {
		t.Fatalf("while fading: on %v, label %q", a.sleepTimer.on(), a.sleepTimer.label(time.Now()))
	}
	a.cancelSleepTimer()
	drain()
	if a.sleepTimer.on() || !a.player.Playing() {
		t.Errorf("after turning it off: on %v, playing %v", a.sleepTimer.on(), a.player.Playing())
	}
}

func TestUpdatesComeFromTheWebsite(t *testing.T) {
	if updateDownloadURL != "https://desktop.echomusic.fun/update" ||
		githubLatestReleaseURL != "https://api.github.com/repos/EchoMusicApp/Desktop/releases/latest" {
		t.Errorf("updates come from %s and %s", updateDownloadURL, githubLatestReleaseURL)
	}
}

func TestPlaybackIsUnchangedUntilSkippingIsTurnedOn(t *testing.T) {
	if s := settings.Defaults(); s.SkipSegments || s.HideVideos || s.PauseOnMute || len(s.BlockedArtists) > 0 {
		t.Fatalf("on by default: %+v", s)
	}
	a, _ := tonesApp(t, 60)
	asked := false
	a.findSegments = func(context.Context, string) ([]sponsorblock.Segment, error) {
		asked = true
		return []sponsorblock.Segment{{End: 20 * time.Second, What: "the intro", Length: 60 * time.Second}}, nil
	}
	a.play(tracks("a")[0], nil)
	pollUntil(t, a, "playing", a.player.Playing)
	for range 5 {
		a.poll()
	}
	if asked || a.player.Position() > 10*time.Second {
		t.Errorf("asked %v, at %s", asked, a.player.Position())
	}
}
