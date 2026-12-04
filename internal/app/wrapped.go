package app

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/wrapped"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

const wrappedSlideDuration = 8500 * time.Millisecond

var wrappedThemes = []ui.Color{
	ui.RGB(88, 28, 135), ui.RGB(15, 118, 110), ui.RGB(30, 64, 175),
	ui.RGB(190, 24, 93), ui.RGB(120, 53, 15), ui.RGB(67, 56, 202),
	ui.RGB(17, 94, 89), ui.RGB(136, 19, 55), ui.RGB(49, 46, 129),
}

func (a *app) wrappedPage(c *ui.Context) {
	a.loadHistory()
	now := c.Now()
	entries := wrappedEntries(a.history, now, a.wrappedRange)
	data := wrapped.Build(entries, now, -1)
	theme := wrappedThemes[a.wrappedSlide%len(wrappedThemes)]
	// mygo's After only schedules a repaint; the slide itself must be
	// advanced here, otherwise the stories never move on their own.
	if !a.wrappedPaused && a.wrappedSlide < 8 {
		if a.wrappedNextAt.IsZero() || now.After(a.wrappedNextAt) {
			a.wrappedSlide++
			a.wrappedNextAt = now.Add(wrappedSlideDuration)
		}
		c.After(time.Until(a.wrappedNextAt))
	} else {
		a.wrappedNextAt = time.Time{}
	}

	ui.Box(c.Key("wrapped-bg")).Absolute().Fill().PassThrough().Background(theme)
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(12, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(720).Gap(20).Children(func() {
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					m3.Text(c, m3.LabelMedium, fmt.Sprintf("YOUR %d WRAPPED", data.Year)).TextColor(ui.RGB(255, 255, 255).Alpha(0.8)).Grow(1)
					labels := []string{"This year", "Last year", "All time"}
					picked := a.wrappedRange
					if m3.ButtonGroup(c, "wrapped-range", &picked, labels, nil) {
						a.wrappedRange = picked
						a.wrappedSlide = 0
						a.wrappedNextAt = time.Time{}
					}
				})
				ui.Row(c).Gap(4).Children(func() {
					for i := 0; i < 9; i++ {
						alpha := ui.RGB(255, 255, 255).Alpha(0.25)
						if i <= a.wrappedSlide {
							alpha = ui.RGB(255, 255, 255)
						}
						ui.Box(c.Key("wrapped-seg-" + strconv.Itoa(i))).Height(4).Width(40).Background(alpha)
					}
				})
				ui.Box(c.Key("wrapped-slide")).MinHeight(460).Padding(24, 20).Children(func() {
					a.wrappedSlideView(c, data)
				})
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					if m3.Button(c, m3.ButtonSpec{Label: "Back", Kind: m3.Tonal, Size: m3.Small40, Key: "wrapped-back"}).Clicked() {
						a.wrappedSlide = max(0, a.wrappedSlide-1)
						a.wrappedNextAt = time.Time{}
					}
					if m3.Button(c, m3.ButtonSpec{Label: "Pause", Kind: m3.Tonal, Size: m3.Small40, Toggle: true, Selected: a.wrappedPaused, Key: "wrapped-pause"}).Clicked() {
						a.wrappedPaused = !a.wrappedPaused
						a.wrappedNextAt = time.Time{}
					}
					if m3.Button(c, m3.ButtonSpec{Label: "Next", Kind: m3.Filled, Size: m3.Small40, Key: "wrapped-next"}).Clicked() {
						a.wrappedSlide = min(8, a.wrappedSlide+1)
						a.wrappedNextAt = time.Time{}
					}
				})
			})
		})
	})
}

// wrappedEntries filters the local history by calendar year. The old
// "Last year" button only changed a label, which is fixed here.
func wrappedEntries(entries []history.Entry, now time.Time, selected int) []history.Entry {
	if selected == 2 {
		return entries
	}
	year := now.Year()
	if selected == 1 {
		year--
	}
	result := make([]history.Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.PlayedAt.Year() == year {
			result = append(result, entry)
		}
	}
	return result
}

func (a *app) wrappedSlideView(c *ui.Context, data wrapped.Data) {
	white := ui.RGB(255, 255, 255)
	column := func(children func()) {
		ui.Column(c).Gap(10).AlignItems(ui.Center).FillWidth().Children(children)
	}
	label := func(text string, role m3.Role, alpha float32) {
		m3.Text(c, role, text).TextColor(white.Alpha(alpha))
	}
	switch a.wrappedSlide {
	case 0:
		column(func() {
			label("WRAPPED", m3.DisplayLarge, 1)
			label(fmt.Sprintf("%d MIN", data.TotalMinutes), m3.TitleLarge, 0.9)
			label(fmt.Sprintf("%d CANZONI", data.UniqueSongs), m3.BodyLarge, 0.8)
			label(fmt.Sprintf("%d ARTISTI", data.UniqueArtists), m3.BodyLarge, 0.8)
			label("START YOUR REPLAY", m3.LabelMedium, 0.7)
		})
	case 1:
		column(func() {
			label("TOTAL LISTENING TIME", m3.LabelMedium, 0.8)
			label(strconv.Itoa(data.TotalMinutes), m3.DisplayLarge, 1)
			label("MINUTES", m3.TitleLarge, 1)
			label(fmt.Sprintf("%.1f ore di musica che hanno accompagnato la tua giornata.",
				float64(data.TotalMinutes)/60), m3.BodyMedium, 0.8)
		})
	case 2:
		column(func() {
			label("HORIZONS EXPLORED", m3.LabelMedium, 0.8)
			label(strconv.Itoa(data.UniqueSongs), m3.DisplayLarge, 1)
			label("CANZONI DIVERSE", m3.TitleLarge, 1)
			label(strconv.Itoa(data.UniqueArtists)+" ARTISTI SCOPERTI", m3.BodyLarge, 0.9)
			if data.TotalMinutes > 3000 {
				label("TOP 5%", m3.LabelMedium, 0.8)
			}
		})
	case 3:
		column(func() {
			label("Top Track", m3.LabelMedium, 0.8)
			if len(data.TopSongs) > 0 {
				song := data.TopSongs[0]
				label(song.Title, m3.HeadlineMedium, 1)
				label(song.Artist, m3.BodyLarge, 0.9)
				label(strconv.Itoa(song.Plays)+" VOLTE", m3.LabelMedium, 0.8)
				if m3.Button(c, m3.ButtonSpec{Label: "Riascolta", Kind: m3.Tonal, Size: m3.Small40, Key: "wrapped-replay"}).Clicked() {
					a.run(func() {
						result, err := a.client().Search(context.Background(), song.Title+" "+song.Artist, youtube.SearchOptions{Params: youtube.SearchSongsParams})
						if err != nil || result == nil || len(result.Items) == 0 {
							return
						}
						item := result.Items[0]
						a.update(func() { a.play(item, []youtube.MusicItem{item}) })
					})
				}
			} else {
				label("Nessun brano ascoltato", m3.BodyLarge, 0.8)
			}
		})
	case 4:
		column(func() {
			label("HEAVY ROTATION", m3.LabelMedium, 0.8)
			for i, song := range data.TopSongs {
				label(fmt.Sprintf("%d. %s — %d", i+1, song.Title, song.Plays), m3.BodyLarge, 1)
			}
		})
	case 5:
		column(func() {
			label("Top Artist", m3.LabelMedium, 0.8)
			if len(data.TopArtists) > 0 {
				label(data.TopArtists[0].Title, m3.HeadlineMedium, 1)
				label(strconv.Itoa(data.TopArtists[0].Plays)+" ASCOLTI", m3.LabelMedium, 0.8)
			} else {
				label("Nessun artista ascoltato", m3.BodyLarge, 0.8)
			}
		})
	case 6:
		column(func() {
			label("CREATOR CIRCLE", m3.LabelMedium, 0.8)
			for i, artist := range data.TopArtists {
				label(fmt.Sprintf("%d. %s — %d", i+1, artist.Title, artist.Plays), m3.BodyLarge, 1)
			}
		})
	case 7:
		axes := wrapped.RadarAxes(data)
		column(func() {
			label("LISTENING PERSONA", m3.LabelMedium, 0.8)
			label(data.Persona, m3.DisplaySmall, 1)
			label(fmt.Sprintf("Artisti %.0f%% · Minuti %.0f%% · Brani %.0f%%",
				axes[0]*100, axes[1]*100, axes[2]*100), m3.BodyMedium, 0.9)
		})
	case 8:
		column(func() {
			label(fmt.Sprintf("YOUR %d WRAPPED", data.Year), m3.LabelMedium, 0.8)
			label("WRAPPED", m3.DisplayLarge, 1)
			if len(data.TopSongs) > 0 {
				label("TOP TRACK: "+data.TopSongs[0].Title, m3.BodyLarge, 0.9)
			}
			if len(data.TopArtists) > 0 {
				label("TOP ARTIST: "+data.TopArtists[0].Title, m3.BodyLarge, 0.9)
			}
			label("TOTAL MINUTES: "+strconv.Itoa(data.TotalMinutes), m3.BodyLarge, 0.9)
			label("Canzoni: "+strconv.Itoa(data.UniqueSongs), m3.BodyLarge, 0.9)
		})
	}
}
