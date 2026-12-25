package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

const (
	blockedReason     = "You blocked this artist."
	videoHiddenReason = "Video songs are hidden in the settings."
)

func (a *app) hidesSongs() bool { return a.settings.HideVideos || len(a.settings.BlockedArtists) > 0 }

func (a *app) hidesItem(item youtube.MusicItem) bool {
	return a.settings.HideVideos && item.IsVideo() || a.blocksArtistOf(item)
}

func (a *app) artistBlocked(id string) bool {
	return id != "" && slices.ContainsFunc(a.settings.BlockedArtists, func(b settings.BlockedArtist) bool { return b.ID == id })
}

func (a *app) blocksArtistOf(item youtube.MusicItem) bool {
	if len(a.settings.BlockedArtists) == 0 || item.IsEpisode() {
		return false
	}
	target := item.Target()
	if target.Kind == youtube.TargetArtist {
		return a.artistBlocked(target.ID)
	}
	if a.artistBlocked(item.ArtistID()) {
		return true
	}
	linked := item.ArtistID() != ""
	if item.Byline != nil {
		for _, part := range item.Byline.Parts {
			if part.Target().Kind == youtube.TargetArtist {
				if a.artistBlocked(part.BrowseID) {
					return true
				}
				linked = true
			}
		}
	}
	// Names are shared by different artists, so they decide only when YouTube gives no artist page.
	if linked || item.VideoID == "" {
		return false
	}
	names := strings.Split(item.Artists, ", ")
	return slices.ContainsFunc(a.settings.BlockedArtists, func(b settings.BlockedArtist) bool {
		return b.Name != "" && (strings.EqualFold(b.Name, item.Artist) ||
			slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(b.Name, name) }))
	})
}

func (a *app) setArtistBlocked(id, name string, blocked bool) {
	if id == "" || a.artistBlocked(id) == blocked {
		return
	}
	if name = strings.TrimSpace(name); name == "" {
		name = "This artist"
	}
	if blocked {
		a.settings.BlockedArtists = append(a.settings.BlockedArtists, settings.BlockedArtist{ID: id, Name: name})
		a.notice = "Blocked " + name + ". Undo it in Settings, Playback & Sound"
	} else {
		a.settings.BlockedArtists = slices.DeleteFunc(a.settings.BlockedArtists, func(b settings.BlockedArtist) bool { return b.ID == id })
		a.notice = "Unblocked " + name
	}
	a.saveSettings()
	a.applyAIFilterChange()
}

func (a *app) hiddenSongsCard(c *ui.Context) {
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "Hidden songs", m3.IconVisibilityOff, func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Hide video songs", "Leave music videos and other uploads out of every list and queue, and play only album versions.").Grow(1)
			on := a.settings.HideVideos
			if m3.Switch(c, &on, "Hide video songs").Changed() {
				a.settings.HideVideos = on
				a.saveSettings()
				a.applyAIFilterChange()
			}
		})
		settingLabel(c, "Blocked artists", "Their songs are hidden and never played. To block an artist, open the menu of one of their songs.")
		blocked := slices.Clone(a.settings.BlockedArtists)
		if len(blocked) == 0 {
			m3.Text(c, m3.BodyMedium, "No artist is blocked.").TextColor(sc.OnSurfaceVariant)
			return
		}
		ui.Column(c).Gap(4).Children(func() {
			for _, artist := range blocked {
				ui.Row(c.Key("blocked-" + artist.ID)).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, m3.IconPerson).FontSize(20).TextColor(sc.OnSurfaceVariant)
					m3.Text(c, m3.BodyLarge, artist.Name).Grow(1).MinWidth(0).SingleLine().TextColor(sc.OnSurface)
					button := m3.Button(c, m3.ButtonSpec{Label: "Unblock", Kind: m3.TextOnly, Size: m3.Small40, Key: "unblock-" + artist.ID})
					button.Label("Unblock " + artist.Name)
					if button.Clicked() {
						a.setArtistBlocked(artist.ID, artist.Name, false)
					}
				})
			}
		})
	})
}
