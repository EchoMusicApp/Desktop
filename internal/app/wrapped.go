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

	// A normal filled container paints the theme *behind* its children. An
	// Absolute sibling can end up above the scroll in the real window and
	// hide the whole story, which is what happened on the desktop build.
	ui.Box(c.Key("wrapped-root")).Fill().Background(theme).Children(func() {
		ui.Scroll(c).FillWidth().Grow(1).Children(func() {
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
	label := func(text string, role m3.Role, alpha float32) {
		m3.Text(c, role, text).TextColor(white.Alpha(alpha))
	}
	pill := func(text string) {
		ui.Box(c).Radius(999).Padding(8, 16).Background(white.Alpha(0.12)).Children(func() {
			label(text, m3.LabelLarge, 0.95)
		})
	}
	stat := func(value, caption string) {
		ui.Column(c).Gap(4).AlignItems(ui.Center).Children(func() {
			label(value, m3.DisplayLarge, 1)
			label(caption, m3.LabelMedium, 0.8)
		})
	}
	rank := func(name, value string, fraction float32) {
		ui.Column(c).Gap(6).FillWidth().Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				m3.Text(c, m3.BodyMedium, name).TextColor(white).Grow(1).SingleLine()
				m3.Text(c, m3.LabelMedium, value).TextColor(white.Alpha(0.8))
			})
			ui.Box(c).FillWidth().Height(8).Radius(4).Background(white.Alpha(0.14)).Children(func() {
				ui.Box(c).Height(8).Width(max(12, 300*fraction)).Radius(4).Background(white)
			})
		})
	}
	card := ui.Box(c.Key("wrapped-card")).FillWidth().MinHeight(430).Radius(28).Padding(32, 32).
		Background(white.Alpha(0.07)).Border(1, white.Alpha(0.14)).
		Shadow(0, 12, 40, 2, ui.RGB(0, 0, 0).Alpha(0.30))
	card.Children(func() {
		ui.Column(c).Gap(18).AlignItems(ui.Center).FillWidth().Children(func() {
			a.wrappedSlideContent(c, data, label, pill, stat, rank)
		})
	})
}

func (a *app) wrappedSlideContent(c *ui.Context, data wrapped.Data,
	label func(string, m3.Role, float32), pill func(string),
	stat func(string, string), rank func(string, string, float32)) {
	switch a.wrappedSlide {
	case 0:
		label("WRAPPED", m3.DisplayLarge, 1)
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			pill(fmt.Sprintf("%d MIN", data.TotalMinutes))
			pill(fmt.Sprintf("%d CANZONI", data.UniqueSongs))
			pill(fmt.Sprintf("%d ARTISTI", data.UniqueArtists))
		})
		label("START YOUR REPLAY", m3.LabelLarge, 0.75)
	case 1:
		label("TOTAL LISTENING TIME", m3.LabelMedium, 0.8)
		stat(strconv.Itoa(data.TotalMinutes), "MINUTES")
		label(fmt.Sprintf("%.1f ore di musica che hanno accompagnato la tua giornata.",
			float64(data.TotalMinutes)/60), m3.BodyMedium, 0.85)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			for _, height := range []float32{28, 52, 36, 68, 44, 60, 32} {
				ui.Box(c).Width(8).Height(height).Radius(4).Background(ui.RGB(255, 255, 255).Alpha(0.6))
			}
		})
	case 2:
		label("HORIZONS EXPLORED", m3.LabelMedium, 0.8)
		ui.Row(c).Gap(48).AlignItems(ui.Center).Children(func() {
			stat(strconv.Itoa(data.UniqueSongs), "CANZONI DIVERSE")
			stat(strconv.Itoa(data.UniqueArtists), "ARTISTI SCOPERTI")
		})
		if data.TotalMinutes > 3000 {
			pill("TOP 5%")
		}
	case 3:
		label("Top Track", m3.LabelMedium, 0.8)
		if len(data.TopSongs) > 0 {
			song := data.TopSongs[0]
			label(song.Title, m3.HeadlineMedium, 1)
			label(song.Artist, m3.BodyLarge, 0.9)
			pill(strconv.Itoa(song.Plays) + " VOLTE")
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
	case 4:
		label("HEAVY ROTATION", m3.LabelMedium, 0.8)
		if len(data.TopSongs) > 0 {
			for i, song := range data.TopSongs {
				rank(fmt.Sprintf("%d. %s", i+1, song.Title), strconv.Itoa(song.Plays),
					float32(song.Plays)/float32(data.TopSongs[0].Plays))
			}
		}
	case 5:
		label("Top Artist", m3.LabelMedium, 0.8)
		if len(data.TopArtists) > 0 {
			label(data.TopArtists[0].Title, m3.HeadlineMedium, 1)
			pill(strconv.Itoa(data.TopArtists[0].Plays) + " ASCOLTI")
		} else {
			label("Nessun artista ascoltato", m3.BodyLarge, 0.8)
		}
	case 6:
		label("CREATOR CIRCLE", m3.LabelMedium, 0.8)
		if len(data.TopArtists) > 0 {
			for i, artist := range data.TopArtists {
				rank(fmt.Sprintf("%d. %s", i+1, artist.Title), strconv.Itoa(artist.Plays),
					float32(artist.Plays)/float32(data.TopArtists[0].Plays))
			}
		}
	case 7:
		axes := wrapped.RadarAxes(data)
		label("LISTENING PERSONA", m3.LabelMedium, 0.8)
		label(data.Persona, m3.DisplaySmall, 1)
		ui.Column(c).Gap(8).FillWidth().Children(func() {
			for _, item := range []struct {
				name  string
				value float64
			}{
				{"Artisti", axes[0]}, {"Minuti", axes[1]}, {"Brani", axes[2]},
				{"Top track", axes[3]}, {"Costanza", axes[4]},
			} {
				rank(item.name, fmt.Sprintf("%.0f%%", item.value*100), float32(item.value))
			}
		})
	case 8:
		label(fmt.Sprintf("YOUR %d WRAPPED", data.Year), m3.LabelMedium, 0.8)
		label("WRAPPED", m3.DisplayLarge, 1)
		ui.Column(c).Gap(8).FillWidth().Children(func() {
			if len(data.TopSongs) > 0 {
				label("TOP TRACK: "+data.TopSongs[0].Title, m3.BodyLarge, 0.95)
			}
			if len(data.TopArtists) > 0 {
				label("TOP ARTIST: "+data.TopArtists[0].Title, m3.BodyLarge, 0.95)
			}
			label("TOTAL MINUTES: "+strconv.Itoa(data.TotalMinutes), m3.BodyLarge, 0.95)
			label("Canzoni: "+strconv.Itoa(data.UniqueSongs), m3.BodyLarge, 0.95)
		})
	}
}
