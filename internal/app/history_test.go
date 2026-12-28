package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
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
