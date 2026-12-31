package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/audio"
	"github.com/EchoMusicApp/Echo-Music/internal/extensions"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func TestUpcomingWindowFollowsTheQueue(t *testing.T) {
	a := newTestApp(t)
	a.settings.AutoPlay = false
	items := tracks("a", "b", "c", "d", "e", "f")
	a.queue = newQueue()
	a.queue.items = items
	a.queue.index = 0
	a.current = items[0]

	a.queue.playNext = "d"
	if got, want := ids(a.upcomingWindow(3)), []string{"a", "d", "e", "f"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("with Play Next d, window = %v, want %v", got, want)
	}

	a.queue = newQueue()
	a.queue.items = items
	a.queue.index = 0
	items[1].Like = youtube.Disliked
	a.settings.AutoSkipDisliked = true
	if got, want := ids(a.upcomingWindow(3)), []string{"a", "c", "d", "e"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("with b disliked, window = %v, want %v", got, want)
	}
	a.settings.AutoSkipDisliked = false

	a.repeat = repeatTrack
	if got := ids(a.upcomingWindow(3)); len(got) != 1 || got[0] != "a" {
		t.Errorf("with repeat-one, window = %v, want [a]", got)
	}
	a.repeat = repeatOff

	a.queue = newQueue()
	a.queue.items = tracks("a", "b", "c")
	a.queue.index = 1
	a.current = a.queue.at(1)
	a.repeat = repeatQueue
	if got := ids(a.upcomingWindow(3)); len(got) != 3 || got[0] != "b" || got[1] != "c" || got[2] != "a" {
		t.Errorf("with repeat-all near the end, window = %v, want [b c a]", got)
	}
}

func TestUpcomingWindowSkipsOnlyMarkedAI(t *testing.T) {
	a := newTestApp(t)
	a.settings.AutoPlay = false
	a.settings.ExcludeAIGenerated = true
	items := tracks("a", "b", "c", "d", "e")
	items[1].AIDisclosure = youtube.AIAlteredOrGenerated
	items[2].AIDisclosure = youtube.AIUnknown
	a.queue = newQueue()
	a.queue.items = items
	a.queue.index = 0
	a.current = items[0]
	if got, want := ids(a.upcomingWindow(3)), []string{"a", "c", "d", "e"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("window = %v, want %v (marked AI skipped, unknown kept)", got, want)
	}
}

func TestUpcomingQueueSkipsDuplicatesAndKeepsFilling(t *testing.T) {
	a := newTestApp(t)
	a.settings.AutoPlay = false
	items := tracks("a", "b", "b", "c", "d", "e")
	a.queue = newQueue()
	a.queue.items = items
	a.queue.index = 0
	a.current = items[0]
	if got, want := ids(a.upcomingWindow(3)), []string{"a", "b", "c", "d"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("window = %v, want %v", got, want)
	}
}

func TestWarmUpcomingCachesCurrentAndNextThreeSongs(t *testing.T) {
	resetAddonStreams()
	t.Cleanup(resetAddonStreams)
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mp4")
		_, _ = w.Write([]byte("audio " + r.URL.Path))
	}))
	defer media.Close()
	a := newTestApp(t)
	a.settings.AutoPlay = false
	cache, _, err := audio.Open(t.TempDir(), 2)
	if err != nil {
		t.Fatal(err)
	}
	a.replaceAudioCache(cache)
	t.Cleanup(cache.Close)
	items := tracks("a", "b", "c", "d", "e", "f")
	a.queue = newQueue()
	a.queue.items = items
	a.queue.index = 0
	a.current = items[0]
	r := &resolved{}
	r.url = func(videoID string, _ int) (string, error) { return media.URL + "/" + videoID, nil }
	a.streams = audio.NewURLs(r.resolve)

	// Playback starts caching the song it is about to play.
	cache.Add("a", media.URL+"/a")
	a.warmUpcoming()

	for _, id := range []string{"a", "b", "c", "d"} {
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, ok := cache.Get(id); ok {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s was not cached for offline play", id)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if _, ok := cache.Get("e"); ok {
		t.Error("a song beyond the next three was cached")
	}
	if r.count("e") > 0 || r.count("f") > 0 {
		t.Errorf("resolved songs beyond the window: %v", r.ids)
	}
}

func TestRemoteStreamsArePlayedThroughTheLocalBuffer(t *testing.T) {
	resetAddonStreams()
	t.Cleanup(resetAddonStreams)
	item := youtube.MusicItem{VideoID: "buffered-test-song"}
	remote := "https://media.test/videoplayback?itag=251&mime=audio%2Fwebm"
	got := bufferedPlaybackURL(item, resolvedAudio{url: remote, origin: "YouTube"})
	if got == remote || !strings.HasPrefix(got, "http://127.0.0.1:") {
		t.Fatalf("a remote stream was not buffered locally: %q", got)
	}
	if again := bufferedPlaybackURL(item, resolvedAudio{url: got}); again != got {
		t.Errorf("a loopback stream was buffered again: %q, want %q", again, got)
	}
	for _, url := range []string{"/tmp/song.m4a"} {
		if kept := bufferedPlaybackURL(item, resolvedAudio{url: url, fromCache: true}); kept != url {
			t.Errorf("a local file was changed to %q", kept)
		}
		if kept := bufferedPlaybackURL(item, resolvedAudio{url: url}); kept != url {
			t.Errorf("a local path was changed to %q", kept)
		}
	}
}

func TestWarmUpcomingCachesAddonSongsFromTheAddon(t *testing.T) {
	resetAddonStreams()
	t.Cleanup(resetAddonStreams)
	audioData := func(id string) string { return "flac bytes for " + id }
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/flac")
		_, _ = w.Write([]byte(audioData(strings.TrimPrefix(r.URL.Path, "/"))))
	}))
	defer media.Close()
	var mu sync.Mutex
	var streamed []string
	items := make([]youtube.MusicItem, 5)
	addonTracks := make([]map[string]any, len(items))
	for i, id := range []string{"a", "b", "c", "d", "e"} {
		items[i] = youtube.MusicItem{
			VideoID: "addon-" + id, Title: "Track " + id, Artists: "Artist " + id, Duration: "3:00",
		}
		addonTracks[i] = map[string]any{"id": id, "title": items[i].Title, "artist": items[i].Artists, "duration": 180}
	}
	addon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/manifest.json":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "offline", "name": "Offline Addon", "version": "1"})
		case r.URL.Path == "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"tracks": addonTracks})
		case strings.HasPrefix(r.URL.Path, "/stream/"):
			id := strings.TrimPrefix(r.URL.Path, "/stream/")
			mu.Lock()
			streamed = append(streamed, id)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url": media.URL + "/addon-" + id, "format": "flac", "quality": "LOSSLESS",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer addon.Close()
	for i := range items {
		forgetLookup(items[i].VideoID)
	}

	a := newTestApp(t)
	a.settings.AutoPlay = false
	a.settings.AudioQuality = "lossless"
	a.settings.PreferAddons = new(bool)
	a.settings.Addons = []extensions.Addon{{ID: "offline", Name: "Offline Addon", URL: addon.URL, Enabled: true}}
	cache, _, err := audio.Open(t.TempDir(), 2)
	if err != nil {
		t.Fatal(err)
	}
	a.replaceAudioCache(cache)
	t.Cleanup(cache.Close)
	a.queue = newQueue()
	a.queue.items = items
	a.queue.index = 0
	a.current = items[0]
	// The player is reading the current song through the local buffer.
	playingURL := media.URL + "/addon-a"
	a.playing = playingAudio{videoID: items[0].VideoID, url: playingURL, playURL: playingURL}
	var resolvedFromYouTube atomic.Bool
	a.streams = audio.NewURLs(func(context.Context, string) (string, time.Duration, error) {
		resolvedFromYouTube.Store(true)
		return "", 0, errors.New("offline")
	})

	a.warmUpcoming()
	for _, item := range items[:4] {
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, ok := cache.Get(item.VideoID); ok {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s was not cached for offline play", item.VideoID)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if resolvedFromYouTube.Load() {
		t.Error("an add-on song was resolved from YouTube")
	}
	for _, item := range items[1:4] {
		path, ok := cache.Get(item.VideoID)
		if !ok {
			t.Fatalf("%s is not cached", item.VideoID)
		}
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(body), audioData(item.VideoID); got != want {
			t.Errorf("%s cached %q, want the add-on's bytes %q", item.VideoID, got, want)
		}
	}
	mu.Lock()
	got := strings.Join(streamed, ",")
	mu.Unlock()
	for _, id := range []string{"b", "c", "d"} {
		if !strings.Contains(got, id) {
			t.Errorf("the add-on was not asked for %s: %s", id, got)
		}
	}
	if strings.Contains(got, "e") {
		t.Errorf("a song beyond the next three was asked for: %s", got)
	}
}

func TestABrokenStreamResumesFromTheSongCacheWhileOffline(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	tone := filepath.Join(t.TempDir(), "tone.wav")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=duration=15", tone).CombinedOutput(); err != nil {
		t.Fatalf("making a tone: %v: %s", err, out)
	}
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, tone)
	}))
	defer media.Close()
	cache, _, err := audio.Open(t.TempDir(), 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cache.Close)
	a, r := playbackApp(t)
	a.replaceAudioCache(cache)
	r.url = func(string, int) (string, error) {
		return media.URL + "/a.wav?itag=251&mime=audio%2Fwebm", nil
	}
	a.play(tracks("a")[0], nil)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, ok := cache.Get("a"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the playing song was never cached")
		}
		time.Sleep(10 * time.Millisecond)
	}
	waitFor(t, func() bool { return a.player.Playing() })
	if a.playing.file {
		t.Fatal("the song should start from the stream, not the cache")
	}

	r.mu.Lock()
	r.err["a"] = errors.New("offline")
	r.mu.Unlock()
	var slept atomic.Int32
	a.sleep = func(ctx context.Context, _ time.Duration) error {
		slept.Add(1)
		return ctx.Err()
	}
	if !a.recoverStream("connection lost") {
		t.Fatal("recovery did not start")
	}
	waitFor(t, func() bool { return a.playing.file })
	if got := slept.Load(); got != 0 {
		t.Errorf("cached recovery waited on the network %d times", got)
	}
	if got := r.count("a"); got != 1 {
		t.Errorf("resolved %d times, want 1: the cached copy needed no network", got)
	}
	if !a.player.Playing() && !a.player.Paused() {
		t.Errorf("the cached copy did not play: failure %q", a.player.Failure())
	}
	if a.playErr != "" || a.current.VideoID != "a" {
		t.Errorf("playErr %q, current %q", a.playErr, a.current.VideoID)
	}
}
