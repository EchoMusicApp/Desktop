package app

import (
	"fmt"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

type playlistGroup struct {
	id          string
	title       string
	entries     []history.Entry
	lastPlayed  time.Time
	pinned      bool
}

func (a *app) historyPage(c *ui.Context) {
	if !a.historyLoaded {
		a.message(c, m3.IconHistory, "Listening history", "Loading your plays…", "", nil)
		return
	}
	if len(a.history) == 0 {
		a.message(c, m3.IconHistory, "No plays yet", "Songs you listen to in Echo Music show up here, most recent first.", "", nil)
		return
	}

	// Group entries by playlist.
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
			if e.PlayedAt.After(g.lastPlayed) {
				g.lastPlayed = e.PlayedAt
			}
		} else {
			singles = append(singles, e)
		}
	}
	// Sort groups: pinned first, then by last played (most recent first).
	var groupList []*playlistGroup
	for _, g := range groups {
		g.pinned = a.pinnedPlaylists != nil && a.pinnedPlaylists[g.id]
		groupList = append(groupList, g)
	}
	sort.Slice(groupList, func(i, j int) bool {
		if groupList[i].pinned != groupList[j].pinned {
			return groupList[i].pinned // pinned first
		}
		return groupList[i].lastPlayed.After(groupList[j].lastPlayed)
	})
	// Sort singles by played at (most recent first).
	sort.Slice(singles, func(i, j int) bool {
		return singles[i].PlayedAt.After(singles[j].PlayedAt)
	})

	sc := m3.Of(c).Scheme
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(840).Gap(16).Children(func() {
				m3.EmphasizedText(c, m3.HeadlineMedium, "Listening history").TextColor(sc.OnSurface).MinWidth(0).Shrink(1)
				ui.Box(c).Height(1).FillWidth().Background(sc.OutlineVariant.Alpha(0.25)).Margin(0, 8)

				// Playlists section.
				if len(groupList) > 0 {
					m3.EmphasizedText(c, m3.TitleMedium, "Playlists").TextColor(sc.OnSurfaceVariant).MinWidth(0).Shrink(1).Margin(8, 0, 4, 0)
					for _, g := range groupList {
						a.playlistHistoryRow(c, g)
					}
					ui.Box(c).Height(1).FillWidth().Background(sc.OutlineVariant.Alpha(0.12)).Margin(8, 0)
				}

				// Recent singles section.
				if len(singles) > 0 {
					m3.EmphasizedText(c, m3.TitleMedium, "Recent plays").TextColor(sc.OnSurfaceVariant).MinWidth(0).Shrink(1).Margin(8, 0, 4, 0)
					for _, e := range singles {
						a.historyRow(c, e)
					}
				}
			})
		})
	})
}

func (a *app) playlistHistoryRow(c *ui.Context, g *playlistGroup) {
	sc := m3.Of(c).Scheme
	title := g.title
	if title == "" {
		title = "Playlist " + g.id
	}
	playedAt := relativeTime(g.lastPlayed)

	// Count unique tracks in this playlist group.
	seen := make(map[string]bool)
	uniqueSongs := 0
	for _, e := range g.entries {
		if e.VideoID != "" && !seen[e.VideoID] {
			seen[e.VideoID] = true
			uniqueSongs++
		}
	}

	pinned := a.pinnedPlaylists[g.id]
	ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(10, 4).Children(func() {
		ui.Icon(c, m3.IconLibrary).FontSize(20).TextColor(sc.Primary).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			// Playlist title is clickable to view individual songs from this playlist.
			if m3.Button(c, m3.ButtonSpec{Label: title, Icon: nil, Kind: m3.TextOnly, Size: m3.Small40, Key: "history-playlist-title-" + g.id}).Clicked() {
				a.navigate(routeHistoryPlaylist)
			}
			m3.Text(c, m3.BodySmall, fmt.Sprintf("%d songs • %s", uniqueSongs, playedAt)).SingleLine().TextColor(sc.OnSurfaceVariant)
		})
		if pinned {
			if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconFavorite, Label: "Unpin " + title, Size: m3.ExtraSmall32, Key: "history-unpin-" + g.id}).Clicked() {
				delete(a.pinnedPlaylists, g.id)
				a.savePinnedPlaylists()
			}
		} else {
			if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconFavoriteBorder, Label: "Pin " + title, Size: m3.ExtraSmall32, Key: "history-pin-" + g.id}).Clicked() {
				if a.pinnedPlaylists == nil {
					a.pinnedPlaylists = make(map[string]bool)
				}
				a.pinnedPlaylists[g.id] = true
				a.savePinnedPlaylists()
			}
		}
		if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconPlay, Label: "Play " + title, Size: m3.ExtraSmall32, Key: "history-play-playlist-" + g.id}).Clicked() {
			a.playPlaylistGroup(g)
		}
	})
	ui.Box(c).Height(1).FillWidth().Background(sc.OutlineVariant.Alpha(0.12))
}

func (a *app) playlistHistoryDetailPage(c *ui.Context) {
	if !a.historyLoaded {
		a.message(c, m3.IconHistory, "Playlist history", "Loading your plays…", "", nil)
		return
	}
	r, id := a.route()
	if r.id != routeHistoryPlaylist || id == "" {
		a.message(c, m3.IconError, "Not found", "That page does not exist.", "", nil)
		return
	}

	// Filter entries for this playlist, most recent first, deduplicated by track.
	seen := make(map[string]bool)
	var entries []history.Entry
	for i := len(a.history) - 1; i >= 0; i-- {
		e := a.history[i]
		if e.PlaylistID != id {
			continue
		}
		if e.VideoID == "" || seen[e.VideoID] {
			continue
		}
		seen[e.VideoID] = true
		entries = append(entries, e)
	}

	if len(entries) == 0 {
		a.message(c, m3.IconHistory, "No plays yet", "No songs from this playlist have been played.", "", nil)
		return
	}

	sc := m3.Of(c).Scheme
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(840).Gap(16).Children(func() {
				// Back button to return to the main history page.
				if m3.Button(c, m3.ButtonSpec{Icon: m3.IconArrowBack, Label: "Back to history", Kind: m3.Tonal, Size: m3.Small40, Key: "history-back"}).Clicked() {
					a.navigate(routeHistory)
				}
				ui.Box(c).Height(1).FillWidth().Background(sc.OutlineVariant.Alpha(0.25)).Margin(0, 8)

				for _, e := range entries {
					a.historyRow(c, e)
				}
			})
		})
	})
}

func (a *app) savePinnedPlaylists() {
	ids := make([]string, 0, len(a.pinnedPlaylists))
	for id := range a.pinnedPlaylists {
		ids = append(ids, id)
	}
	a.settings.PinnedPlaylists = ids
	a.saveSettings()
}

func (a *app) playPlaylistGroup(g *playlistGroup) {
	// Reconstruct unique tracks from the group, most recent first.
	seen := make(map[string]bool)
	var tracks []youtube.MusicItem
	for i := len(g.entries) - 1; i >= 0; i-- {
		e := g.entries[i]
		if e.VideoID == "" || seen[e.VideoID] {
			continue
		}
		seen[e.VideoID] = true
		tracks = append(tracks, youtube.MusicItem{VideoID: e.VideoID, Title: e.Title, Artist: e.Artist, PlaylistID: g.id, Kind: youtube.ItemKind(e.Kind)})
	}
	if len(tracks) == 0 {
		return
	}
	// Play with playlist context so replays are attributed to the same source.
	a.playFrom(tracks[0], tracks, 0, youtube.UpNextOptions{PlaylistID: g.id}, g.title)
}

func (a *app) historyRow(c *ui.Context, e history.Entry) {
	sc := m3.Of(c).Scheme
	playedAt := relativeTime(e.PlayedAt)
	item := youtube.MusicItem{VideoID: e.VideoID, Title: e.Title, Artist: e.Artist, Kind: youtube.ItemKind(e.Kind)}
	ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(10, 4).Children(func() {
		ui.Icon(c, m3.IconHistory).FontSize(16).TextColor(sc.OnSurfaceVariant).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			m3.EmphasizedText(c, m3.BodyMedium, e.Title).SingleLine().TextColor(sc.OnSurface)
			if e.Artist != "" {
				m3.Text(c, m3.BodySmall, e.Artist+" • "+playedAt).SingleLine().TextColor(sc.OnSurfaceVariant)
			} else {
				m3.Text(c, m3.BodySmall, playedAt).SingleLine().TextColor(sc.OnSurfaceVariant)
			}
		})
		if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconPlay, Label: "Play " + e.Title, Size: m3.ExtraSmall32, Key: "history-play-" + e.VideoID}).Clicked() {
			a.play(item, []youtube.MusicItem{item})
		}
	})
	ui.Box(c).Height(1).FillWidth().Background(sc.OutlineVariant.Alpha(0.12))
}

func relativeTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d d ago", int(d.Hours()/24))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d wk ago", int(d.Hours()/24/7))
	default:
		return t.Format("Jan 2, 2006")
	}
}
