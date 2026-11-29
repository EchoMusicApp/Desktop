package app

import (
	"context"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/autoeq"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

func (a *app) initAutoEQ(root string) {
	if root == "" {
		return
	}
	a.autoEQ = autoeq.New(root + "/Echo Music AutoEQ Cache")
}

func (a *app) loadAutoEQ(force bool) {
	if a.autoEQ == nil || a.autoEQTask.busy() {
		return
	}
	a.autoEQStatus = "Loading the AutoEq index…"
	startTask(a, &a.autoEQTask, noTimeout,
		func(ctx context.Context) ([]autoeq.Profile, error) {
			return a.autoEQ.Load(ctx, force)
		},
		func(profiles []autoeq.Profile, err error) {
			if err != nil {
				a.autoEQStatus = "AutoEq index unavailable: " + err.Error()
				return
			}
			a.autoEQResults = a.autoEQ.Search(a.autoEQQuery, 60)
			a.autoEQStatus = itoa(len(profiles)) + " profiles available."
		})
}

func (a *app) searchAutoEQ() {
	if a.autoEQ == nil {
		return
	}
	a.autoEQResults = a.autoEQ.Search(a.autoEQQuery, 60)
}

func (a *app) applyAutoEQ(profile autoeq.Profile) {
	if a.autoEQ == nil || a.autoEQTask.busy() {
		return
	}
	a.autoEQStatus = "Fetching " + profile.Name + "…"
	startTask(a, &a.autoEQTask, noTimeout,
		func(ctx context.Context) ([]float64, error) {
			return a.autoEQ.FetchGains(ctx, profile)
		},
		func(gains []float64, err error) {
			if err != nil {
				a.autoEQStatus = "Could not load " + profile.Name + ": " + err.Error()
				return
			}
			a.normalizeEQBands()
			copy(a.settings.EQBands, gains)
			copy(a.eqApplied[:], a.settings.EQBands)
			a.settings.EQOn = true
			a.settings.AutoEQProfile = profile.Name
			a.applyEQ()
			a.autoEQStatus = "AutoEq applied: " + profile.Name
		})
}

func (a *app) applyAutoEQGains(name string, gains []float64) {
	a.normalizeEQBands()
	copy(a.settings.EQBands, gains)
	copy(a.eqApplied[:], a.settings.EQBands)
	a.settings.EQOn = true
	a.settings.AutoEQProfile = name
	a.applyEQ()
	a.autoEQStatus = "Preset applied: " + name
}

func (a *app) autoEQPage(c *ui.Context) {
	sc := m3.Of(c).Scheme
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(760).Gap(16).Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					m3.Text(c, m3.TitleLarge, "AutoEq").TextColor(sc.OnSurface)
					m3.Text(c, m3.BodyMedium, "Search measured headphone corrections and apply them to the ten-band equaliser.").TextColor(sc.OnSurfaceVariant)
				})
				search, _, _ := m3.SearchBar(c, m3.SearchSpec{
					Value: &a.autoEQQuery, Placeholder: "Search AutoEq profiles", Key: "autoeq-search",
				})
				if search.Changed || search.Submitted || search.Cleared {
					a.searchAutoEQ()
				}
				if a.autoEQStatus != "" {
					m3.Text(c, m3.BodyMedium, a.autoEQStatus).TextColor(sc.OnSurfaceVariant)
				}
				ui.Row(c).Gap(8).Wrap().Children(func() {
					if m3.Button(c, m3.ButtonSpec{Label: "Refresh index", Kind: m3.Tonal, Size: m3.Small40, Key: "autoeq-refresh"}).Clicked() {
						a.loadAutoEQ(true)
					}
					for _, preset := range autoeq.Presets() {
						preset := preset
						if m3.Button(c, m3.ButtonSpec{Label: preset.Name, Kind: m3.Outlined, Size: m3.Small40, Key: "autoeq-preset-" + preset.Name}).Clicked() {
							a.applyAutoEQGains(preset.Name, preset.Gains)
						}
					}
				})
				if len(a.autoEQResults) == 0 {
					if m3.Button(c, m3.ButtonSpec{Label: "Load profile index", Kind: m3.Filled, Size: m3.Small40, Key: "autoeq-load"}).Clicked() {
						a.loadAutoEQ(false)
					}
					return
				}
				ui.Column(c).Gap(4).Children(func() {
					for _, profile := range a.autoEQResults {
						profile := profile
						subtitle := profile.Author
						if profile.Source != "" {
							subtitle += " · " + profile.Source
						}
						if profile.Target != "" {
							subtitle += " · " + profile.Target
						}
						ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Column(c).Gap(2).Grow(1).Children(func() {
								m3.Text(c, m3.BodyLarge, profile.Name).TextColor(sc.OnSurface)
								m3.Text(c, m3.BodySmall, subtitle).TextColor(sc.OnSurfaceVariant)
							})
							if m3.Button(c, m3.ButtonSpec{Label: "Apply", Kind: m3.Tonal, Size: m3.Small40, Key: "autoeq-apply-" + profile.Path}).Clicked() {
								a.applyAutoEQ(profile)
							}
						})
					}
				})
			})
		})
	})
}
