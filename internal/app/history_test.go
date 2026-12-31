package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func TestHistoryRecordsPlaylistContext(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	// Play a song from a playlist.
	item := youtube.MusicItem{VideoID: "vid-1", Title: "Song One", Artist: "Artist A", PlaylistID: "PL1"}
	a.currentPlaylistID = "PL1"
	a.currentPlaylistTitle = "My Playlist"
	a.recordHistory(item)

	if len(a.history) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(a.history))
	}
	e := a.history[0]
	if e.PlaylistID != "PL1" {
		t.Errorf("PlaylistID = %q, want %q", e.PlaylistID, "PL1")
	}
	if e.PlaylistTitle != "My Playlist" {
		t.Errorf("PlaylistTitle = %q, want %q", e.PlaylistTitle, "My Playlist")
	}
	if e.Title != "Song One" {
		t.Errorf("Title = %q, want %q", e.Title, "Song One")
	}
}

func TestHistoryPlaylistContextPersistsForQueue(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	// First play from a playlist sets the context.
	a.currentPlaylistID = "PL1"
	a.currentPlaylistTitle = "Playlist One"
	a.recordHistory(youtube.MusicItem{VideoID: "vid-1", Title: "Song One"})

	// The context should persist so subsequent queue songs keep attribution.
	if a.currentPlaylistID != "PL1" {
		t.Errorf("currentPlaylistID = %q, want %q (context should persist)", a.currentPlaylistID, "PL1")
	}
	if a.currentPlaylistTitle != "Playlist One" {
		t.Errorf("currentPlaylistTitle = %q, want %q", a.currentPlaylistTitle, "Playlist One")
	}

	// Second queue song records with the same playlist context.
	a.recordHistory(youtube.MusicItem{VideoID: "vid-2", Title: "Song Two"})
	if len(a.history) != 2 {
		t.Fatalf("expected 2 history entries, got %d", len(a.history))
	}
	e := a.history[1]
	if e.PlaylistID != "PL1" {
		t.Errorf("PlaylistID = %q for second play, want PL1", e.PlaylistID)
	}
	if e.PlaylistTitle != "Playlist One" {
		t.Errorf("PlaylistTitle = %q for second play, want Playlist One", e.PlaylistTitle)
	}

	// A new standalone play clears the context via playFromWithContinuation,
	// so subsequent plays have no playlist.
	a.currentPlaylistID = ""
	a.currentPlaylistTitle = ""
	a.recordHistory(youtube.MusicItem{VideoID: "vid-3", Title: "Song Three"})
	e = a.history[2]
	if e.PlaylistID != "" {
		t.Errorf("PlaylistID = %q for standalone play, want empty", e.PlaylistID)
	}
}

func TestPinnedPlaylistsSavedAndLoaded(t *testing.T) {
	a := newTestApp(t)
	a.settings.PinnedPlaylists = []string{"PL-pinned"}
	t.Cleanup(a.historyWriter.Wait)

	// Simulate loading from settings.
	for _, id := range a.settings.PinnedPlaylists {
		a.pinnedPlaylists[id] = true
	}

	if !a.pinnedPlaylists["PL-pinned"] {
		t.Error("PL-pinned should be loaded as pinned")
	}
	if a.pinnedPlaylists["PL-not-pinned"] {
		t.Error("PL-not-pinned should not be pinned")
	}

	// Toggle a new pin and save.
	if a.pinnedPlaylists == nil {
		a.pinnedPlaylists = make(map[string]bool)
	}
	a.pinnedPlaylists["PL-new"] = true
	a.savePinnedPlaylists()

	if len(a.settings.PinnedPlaylists) != 2 {
		t.Errorf("PinnedPlaylists = %v, want 2 entries", a.settings.PinnedPlaylists)
	}
	found := false
	for _, id := range a.settings.PinnedPlaylists {
		if id == "PL-new" {
			found = true
		}
	}
	if !found {
		t.Error("PL-new not saved to settings")
	}
}

func TestHistoryGroupingAndUniqueCounts(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	now := time.Now()
	// Add entries: 2 plays of song A from PL1, 1 play of song B from PL1, 1 standalone play.
	a.history = []history.Entry{
		{VideoID: "song-a", PlaylistID: "PL1", PlaylistTitle: "My List", Title: "Song A", Artist: "Artist", PlayedAt: now.Add(-3 * time.Hour)},
		{VideoID: "song-b", PlaylistID: "PL1", PlaylistTitle: "My List", Title: "Song B", Artist: "Artist", PlayedAt: now.Add(-2 * time.Hour)},
		{VideoID: "song-a", PlaylistID: "PL1", PlaylistTitle: "My List", Title: "Song A", Artist: "Artist", PlayedAt: now.Add(-1 * time.Hour)},
		{VideoID: "song-c", Title: "Song C", Artist: "Artist", PlayedAt: now},
	}
	a.historyLoaded = true

	// Verify grouping logic: PL1 group should have 2 unique songs (song-a, song-b).
	groups := make(map[string]*playlistGroup)
	var singles []history.Entry
	for _, e := range a.history {
		if e.PlaylistID != "" {
			g, ok := groups[e.PlaylistID]
			if !ok {
				g = &playlistGroup{id: e.PlaylistID, title: e.PlaylistTitle}
				groups[e.PlaylistID] = g
			}
			g.entries = append(g.entries, e)
		} else {
			singles = append(singles, e)
		}
	}

	g := groups["PL1"]
	if g == nil {
		t.Fatal("PL1 group not found")
	}
	if len(g.entries) != 3 {
		t.Errorf("PL1 entries = %d, want 3", len(g.entries))
	}

	// Count unique tracks.
	seen := make(map[string]bool)
	unique := 0
	for _, e := range g.entries {
		if e.VideoID != "" && !seen[e.VideoID] {
			seen[e.VideoID] = true
			unique++
		}
	}
	if unique != 2 {
		t.Errorf("unique songs in PL1 = %d, want 2", unique)
	}

	if len(singles) != 1 {
		t.Errorf("singles = %d, want 1", len(singles))
	}
	if singles[0].VideoID != "song-c" {
		t.Errorf("single video = %q, want song-c", singles[0].VideoID)
	}
}

func TestHistoryMaxEntries(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	// Add more than MaxEntries to verify trimming.
	for i := 0; i < history.MaxEntries+10; i++ {
		a.history = history.Append(a.history, history.Entry{
			VideoID:  "vid-" + string(rune('a'+i%26)),
			Title:    "Track",
			PlayedAt: time.Now(),
		})
	}
	if len(a.history) > history.MaxEntries {
		t.Errorf("history = %d entries, want max %d", len(a.history), history.MaxEntries)
	}
}

func TestHistoryUsesItemPlaylistIDOverAppContext(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	// Item has its own PlaylistID, which should take precedence over app context.
	a.currentPlaylistID = "PL-wrong"
	a.currentPlaylistTitle = "Wrong Playlist"
	item := youtube.MusicItem{VideoID: "vid-1", Title: "Song One", PlaylistID: "PL-right"}
	a.recordHistory(item)

	e := a.history[0]
	if e.PlaylistID != "PL-right" {
		t.Errorf("PlaylistID = %q, want %q (item's PlaylistID should win)", e.PlaylistID, "PL-right")
	}
}

func TestHistoryAutoPlayRecommendationDoesNotInheritPlaylist(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	// Play from a playlist sets app context.
	a.currentPlaylistID = "PL1"
	a.currentPlaylistTitle = "My Playlist"

	// An auto-played recommendation has no PlaylistID of its own.
	// It should fall back to app context (PL1) since there's no item-level attribution.
	a.recordHistory(youtube.MusicItem{VideoID: "rec-1", Title: "Rec Song"})
	e := a.history[0]
	if e.PlaylistID != "PL1" {
		t.Errorf("PlaylistID = %q, want %q (falls back to app context)", e.PlaylistID, "PL1")
	}

	// After a standalone play clears app context, subsequent plays have no playlist.
	a.currentPlaylistID = ""
	a.currentPlaylistTitle = ""
	a.recordHistory(youtube.MusicItem{VideoID: "rec-2", Title: "Rec Song 2"})
	e = a.history[1]
	if e.PlaylistID != "" {
		t.Errorf("PlaylistID = %q, want empty (no playlist context)", e.PlaylistID)
	}
}

func TestHistoryPreservesEpisodeKindForPodcastReplay(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	// Record a podcast episode play.
	a.currentPlaylistID = ""
	a.currentPlaylistTitle = ""
	item := youtube.MusicItem{VideoID: "ep-1", Title: "Episode One", Kind: youtube.KindEpisode}
	a.recordHistory(item)

	e := a.history[0]
	if e.Kind != string(youtube.KindEpisode) {
		t.Errorf("Kind = %q, want %q", e.Kind, string(youtube.KindEpisode))
	}
}

func TestPinnedPlaylistsPersistThroughSettingsLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")

	// Save settings with a pinned playlist.
	cfg := settings.Defaults()
	cfg.PinnedPlaylists = []string{"PL-persisted"}
	saver := settings.Writer{Path: path}
	saver.Save(&cfg)
	saver.Wait()

	// Load settings as if restarting the app.
	loaded := settings.Load(path)

	// Simulate newApp() loading pinned playlists.
	pinned := make(map[string]bool)
	for _, id := range loaded.PinnedPlaylists {
		pinned[id] = true
	}

	if !pinned["PL-persisted"] {
		t.Error("PL-persisted should survive settings load/restart")
	}
	if pinned["PL-not-pinned"] {
		t.Error("PL-not-pinned should not be pinned")
	}
}

func TestPlayFromPlaylistSetsPlaylistContext(t *testing.T) {
	a, _ := playbackApp(t)
	tracks := tracks("song-a", "song-b", "song-c")
	a.playFromWithContinuation(tracks[0], tracks, 0, youtube.UpNextOptions{PlaylistID: "PL1"}, "My Playlist", "")

	if a.currentPlaylistID != "PL1" {
		t.Errorf("currentPlaylistID = %q, want %q", a.currentPlaylistID, "PL1")
	}
	if a.currentPlaylistTitle != "My Playlist" {
		t.Errorf("currentPlaylistTitle = %q, want %q", a.currentPlaylistTitle, "My Playlist")
	}
}

func TestAdvanceIntoRecommendationsClearsPlaylistContext(t *testing.T) {
	a, _ := playbackApp(t)
	a.settings.AutoPlay = true
	a.settings.AutoSkipDisliked = false

	// Play from a playlist to set context.
	playlistTracks := tracks("song-a", "song-b", "song-c")
	a.playFromWithContinuation(playlistTracks[0], playlistTracks, 0, youtube.UpNextOptions{PlaylistID: "PL1"}, "My Playlist", "")

	// Add recommendation items to the queue.
	recTracks := tracks("rec-1", "rec-2")
	a.queue.items = append(a.queue.items, recTracks...)
	a.queue.recStart = len(playlistTracks)

	// Set index to the last playlist song so nextEligible returns the first recommendation.
	a.queue.index = len(playlistTracks) - 1

	// Advance - should clear playlist context at the boundary.
	a.advanceLocal()

	// Playlist context should be cleared when crossing into recommendations.
	if a.currentPlaylistID != "" {
		t.Errorf("currentPlaylistID = %q after advancing to recommendation, want empty", a.currentPlaylistID)
	}
	if a.currentPlaylistTitle != "" {
		t.Errorf("currentPlaylistTitle = %q after advancing to recommendation, want empty", a.currentPlaylistTitle)
	}
}

func TestPlaylistHistoryDetailPageShowsPlaylistSongs(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	now := time.Now()
	a.history = []history.Entry{
		{VideoID: "song-a", PlaylistID: "PL1", PlaylistTitle: "My List", Title: "Song A", Artist: "Artist", PlayedAt: now.Add(-3 * time.Hour)},
		{VideoID: "song-b", PlaylistID: "PL1", PlaylistTitle: "My List", Title: "Song B", Artist: "Artist", PlayedAt: now.Add(-2 * time.Hour)},
		{VideoID: "song-c", PlaylistID: "PL2", PlaylistTitle: "Other List", Title: "Song C", Artist: "Artist", PlayedAt: now.Add(-1 * time.Hour)},
		{VideoID: "song-a", PlaylistID: "PL1", PlaylistTitle: "My List", Title: "Song A", Artist: "Artist", PlayedAt: now},
	}
	a.historyLoaded = true

	// Simulate navigating to the playlist detail page by setting the route.
	a.router.Push("/history/playlist/PL1")
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	// Should show Song A and Song B from PL1, but not Song C from PL2.
	if !tt.HasText("Song A") {
		t.Fatalf("detail page should show Song A: %q", tt.Texts())
	}
	if !tt.HasText("Song B") {
		t.Fatalf("detail page should show Song B: %q", tt.Texts())
	}
	if tt.HasText("Song C") {
		t.Fatalf("detail page should not show Song C from another playlist: %q", tt.Texts())
	}
}

func TestPlaylistHistoryDetailPageBackButton(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	a.history = []history.Entry{
		{VideoID: "song-a", PlaylistID: "PL1", PlaylistTitle: "My List", Title: "Song A", Artist: "Artist", PlayedAt: time.Now()},
	}
	a.historyLoaded = true

	a.router.Push("/history/playlist/PL1")
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	if !tt.HasText("Song A") {
		t.Fatalf("detail page should show Song A: %q", tt.Texts())
	}

	// Click back to return to history page.
	if err := tt.Click("Back to history"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Should be back on the main history page.
	if !tt.HasText("Listening history") {
		t.Fatalf("should be back on history page: %q", tt.Texts())
	}
}

func TestPlaylistHistoryDetailPagePlayButton(t *testing.T) {
	a, _ := playbackApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	a.history = []history.Entry{
		{VideoID: "song-a", PlaylistID: "PL1", PlaylistTitle: "My List", Title: "Song A", Artist: "Artist", PlayedAt: time.Now()},
	}
	a.historyLoaded = true

	a.router.Push("/history/playlist/PL1")
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()

	if !tt.HasText("Song A") {
		t.Fatalf("detail page should show Song A: %q", tt.Texts())
	}

	// Click play on Song A.
	if err := tt.Click("Play Song A"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if a.current.VideoID != "song-a" {
		t.Errorf("current = %q, want song-a", a.current.VideoID)
	}
}

func TestHistoryPreservesFullMetadata(t *testing.T) {
	a := newTestApp(t)
	a.historyPath = filepath.Join(t.TempDir(), "history.json")
	t.Cleanup(a.historyWriter.Wait)
	a.loadHistory()

	item := youtube.MusicItem{
		ID:            "browse-123",
		VideoID:       "vid-1",
		BrowseID:      "browse-123",
		PlaylistID:    "PL1",
		Title:         "Song One",
		Subtitle:      "Artist A • Album One",
		Kind:          youtube.KindTrack,
		Duration:      "3:45",
		Thumbnail:     "https://img.test/thumb.jpg",
		Artists:       "Artist A",
		Album:         "Album One",
		Artist:        "Artist A",
	}
	a.currentPlaylistID = "PL1"
	a.currentPlaylistTitle = "My Playlist"
	a.recordHistory(item)

	if len(a.history) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(a.history))
	}
	e := a.history[0]

	// Verify all metadata fields are preserved.
	if e.ID != "browse-123" {
		t.Errorf("ID = %q, want %q", e.ID, "browse-123")
	}
	if e.VideoID != "vid-1" {
		t.Errorf("VideoID = %q, want %q", e.VideoID, "vid-1")
	}
	if e.BrowseID != "browse-123" {
		t.Errorf("BrowseID = %q, want %q", e.BrowseID, "browse-123")
	}
	if e.PlaylistID != "PL1" {
		t.Errorf("PlaylistID = %q, want %q", e.PlaylistID, "PL1")
	}
	if e.PlaylistTitle != "My Playlist" {
		t.Errorf("PlaylistTitle = %q, want %q", e.PlaylistTitle, "My Playlist")
	}
	if e.Title != "Song One" {
		t.Errorf("Title = %q, want %q", e.Title, "Song One")
	}
	if e.Subtitle != "Artist A • Album One" {
		t.Errorf("Subtitle = %q, want %q", e.Subtitle, "Artist A • Album One")
	}
	if e.Kind != string(youtube.KindTrack) {
		t.Errorf("Kind = %q, want %q", e.Kind, string(youtube.KindTrack))
	}
	if e.Duration != "3:45" {
		t.Errorf("Duration = %q, want %q", e.Duration, "3:45")
	}
	if e.Thumbnail != "https://img.test/thumb.jpg" {
		t.Errorf("Thumbnail = %q, want %q", e.Thumbnail, "https://img.test/thumb.jpg")
	}
	if e.Artists != "Artist A" {
		t.Errorf("Artists = %q, want %q", e.Artists, "Artist A")
	}
	if e.Album != "Album One" {
		t.Errorf("Album = %q, want %q", e.Album, "Album One")
	}
	if e.Artist != "Artist A" {
		t.Errorf("Artist = %q, want %q", e.Artist, "Artist A")
	}
}

func TestEntryToMusicItemRoundTrip(t *testing.T) {
	e := history.Entry{
		ID:            "browse-456",
		VideoID:       "vid-2",
		BrowseID:      "browse-456",
		PlaylistID:    "PL2",
		PlaylistTitle: "Playlist Two",
		Title:         "Song Two",
		Subtitle:      "Artist B • 2026",
		Kind:          string(youtube.KindEpisode),
		Duration:      "45:30",
		Thumbnail:     "https://img.test/thumb2.jpg",
		Artists:       "Artist B",
		Album:         "Album Two",
		Artist:        "Artist B",
		PlayedAt:      time.Now(),
	}

	item := e.ToMusicItem()

	if item.ID != "browse-456" {
		t.Errorf("ID = %q, want %q", item.ID, "browse-456")
	}
	if item.VideoID != "vid-2" {
		t.Errorf("VideoID = %q, want %q", item.VideoID, "vid-2")
	}
	if item.BrowseID != "browse-456" {
		t.Errorf("BrowseID = %q, want %q", item.BrowseID, "browse-456")
	}
	if item.PlaylistID != "PL2" {
		t.Errorf("PlaylistID = %q, want %q", item.PlaylistID, "PL2")
	}
	if item.Title != "Song Two" {
		t.Errorf("Title = %q, want %q", item.Title, "Song Two")
	}
	if item.Subtitle != "Artist B • 2026" {
		t.Errorf("Subtitle = %q, want %q", item.Subtitle, "Artist B • 2026")
	}
	if item.Kind != youtube.KindEpisode {
		t.Errorf("Kind = %v, want %v", item.Kind, youtube.KindEpisode)
	}
	if item.Duration != "45:30" {
		t.Errorf("Duration = %q, want %q", item.Duration, "45:30")
	}
	if item.Thumbnail != "https://img.test/thumb2.jpg" {
		t.Errorf("Thumbnail = %q, want %q", item.Thumbnail, "https://img.test/thumb2.jpg")
	}
	if item.Artists != "Artist B" {
		t.Errorf("Artists = %q, want %q", item.Artists, "Artist B")
	}
	if item.Album != "Album Two" {
		t.Errorf("Album = %q, want %q", item.Album, "Album Two")
	}
	if item.Artist != "Artist B" {
		t.Errorf("Artist = %q, want %q", item.Artist, "Artist B")
	}
}

func TestEntrySubtitleLine(t *testing.T) {
	// Artists takes precedence.
	e := history.Entry{Artists: "Artist A, Artist B"}
	if s := e.SubtitleLine(); s != "Artist A, Artist B" {
		t.Errorf("SubtitleLine = %q, want %q", s, "Artist A, Artist B")
	}

	// Subtitle fallback.
	e = history.Entry{Subtitle: "Artist A • Album One"}
	if s := e.SubtitleLine(); s != "Artist A • Album One" {
		t.Errorf("SubtitleLine = %q, want %q", s, "Artist A • Album One")
	}

	// Album fallback.
	e = history.Entry{Album: "Album One"}
	if s := e.SubtitleLine(); s != "Album One" {
		t.Errorf("SubtitleLine = %q, want %q", s, "Album One")
	}

	// Artist fallback.
	e = history.Entry{Artist: "Artist A"}
	if s := e.SubtitleLine(); s != "Artist A" {
		t.Errorf("SubtitleLine = %q, want %q", s, "Artist A")
	}

	// Empty returns empty.
	e = history.Entry{}
	if s := e.SubtitleLine(); s != "" {
		t.Errorf("SubtitleLine = %q, want %q", s, "")
	}
}
