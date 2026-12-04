package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/songdna"
)

func (a *app) lookupSongDNA() {
	if a.songDnaTask.busy() {
		return
	}
	if a.current.VideoID == "" {
		a.songDnaStatus = "Play a song first."
		return
	}
	if a.songDna == nil {
		a.songDna = songdna.New()
	}
	title, artist := a.current.Title, shownArtist(a.current)
	a.songDnaStatus = "Looking up background information…"
	startTask(a, &a.songDnaTask, 30*time.Second,
		func(ctx context.Context) (songdna.Result, error) {
			return a.songDna.Lookup(ctx, title, artist, a.settings.GeniusToken, a.settings.WikipediaLang)
		},
		func(result songdna.Result, err error) {
			if err != nil {
				a.songDnaStatus = err.Error()
				return
			}
			a.songDnaResult = result
			a.songDnaStatus = ""
		})
}

func (a *app) songDnaPage(c *ui.Context) {
	sc := m3.Of(c).Scheme
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(720).Gap(18).Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					m3.Text(c, m3.TitleLarge, "Music DNA").TextColor(sc.OnSurface)
					m3.Text(c, m3.BodyMedium, "Background information about the current song from Genius and Wikipedia.").TextColor(sc.OnSurfaceVariant)
				})
				ui.Box(c.Key("dna-song")).Radius(20).Padding(16, 20).Background(sc.SurfaceContainerLow).Children(func() {
					name := a.current.Title
					if name == "" {
						name = "No song playing"
					} else if artist := shownArtist(a.current); artist != "" {
						name += " — " + artist
					}
					m3.Text(c, m3.TitleMedium, name).TextColor(sc.OnSurface)
				})
				token, _, _ := m3.SearchBar(c, m3.SearchSpec{
					Value: &a.settings.GeniusToken, Placeholder: "Genius API token (optional)", Key: "dna-token",
				})
				if token.Changed || token.Cleared {
					a.saveSettings()
				}
				languages := []string{"en", "it", "es", "de", "fr"}
				picked := 0
				for i, language := range languages {
					if a.settings.WikipediaLang == language {
						picked = i
					}
				}
				if m3.ButtonGroup(c, "dna-language", &picked, languages, nil) {
					a.settings.WikipediaLang = languages[picked]
					a.saveSettings()
				}
				if m3.Button(c, m3.ButtonSpec{
					Label: "Look up", Kind: m3.Filled, Size: m3.Small40, Key: "dna-lookup", Disabled: a.songDnaTask.busy(),
				}).Clicked() {
					a.lookupSongDNA()
				}
				if a.songDnaStatus != "" {
					m3.Text(c, m3.BodyMedium, a.songDnaStatus).TextColor(sc.OnSurfaceVariant)
				}
				if result := a.songDnaResult; result.Title != "" {
					ui.Column(c).Gap(12).Children(func() {
						if result.GeniusTitle != "" {
							m3.Text(c, m3.TitleSmall, "Genius").TextColor(sc.OnSurfaceVariant)
							m3.Text(c, m3.BodyLarge, result.GeniusTitle).TextColor(sc.OnSurface)
						}
						if result.Wikipedia != "" {
							m3.Text(c, m3.TitleSmall, "Wikipedia ("+strings.ToUpper(result.Language)+")").TextColor(sc.OnSurfaceVariant)
							m3.Text(c, m3.BodyMedium, result.Wikipedia).TextColor(sc.OnSurface)
						}
					})
				}
			})
		})
	})
}
