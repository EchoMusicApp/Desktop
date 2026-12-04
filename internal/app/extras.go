package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

type extraCard struct {
	title, body string
	icon        *ui.SVG
	key         string
	route       routeID
}

// extrasPage is the single entry point for the optional features: a small
// grid of cards instead of burying them in the settings search.
func (a *app) extrasPage(c *ui.Context) {
	sc := m3.Of(c).Scheme
	cards := []extraCard{
		{"Wrapped", "Your listening year in nine stories.", m3.IconTrending, "extra-wrapped", routeWrapped},
		{"Echo Find", "Identify a song playing around you, offline.", m3.IconSearch, "extra-recognition", routeRecognition},
		{"AutoEq", "Measured headphone corrections for the equaliser.", m3.IconAutoAwesome, "extra-autoeq", routeAutoEQ},
		{"Google Cast", "Play on a Chromecast or Cast TV on your network.", m3.IconComputer, "extra-cast", routeCast},
		{"Listening stats", "Plays per day, top tracks and artists.", m3.IconHistory, "extra-stats", routeStats},
		{"Music DNA", "Background notes about the song you are playing.", m3.IconInfo, "extra-dna", routeSongDna},
	}
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(900).Gap(20).Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					m3.Text(c, m3.TitleLarge, "More").TextColor(sc.OnSurface)
					m3.Text(c, m3.BodyMedium, "Optional features that do not fit in the main navigation.").TextColor(sc.OnSurfaceVariant)
				})
				ui.Row(c).Gap(16).Wrap().Children(func() {
					for _, card := range cards {
						card := card
						ui.Column(c).Width(260).Gap(10).Padding(20).Children(func() {
							ui.Icon(c, card.icon).Size(28, 28)
							m3.Text(c, m3.TitleMedium, card.title).TextColor(sc.OnSurface)
							m3.Text(c, m3.BodySmall, card.body).TextColor(sc.OnSurfaceVariant)
							if m3.Button(c, m3.ButtonSpec{
								Label: "Open", Kind: m3.Tonal, Size: m3.Small40, Key: card.key,
							}).Clicked() {
								a.navigate(card.route)
							}
						})
					}
				})
			})
		})
	})
}
