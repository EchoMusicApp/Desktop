package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
)

// displayCard holds how lists, lyrics and the start of the app look.
func (a *app) displayCard(c *ui.Context) {
	s := &a.settings
	toggle := func(title, body string, value *bool) {
		ui.Row(c.Key(title)).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, title, body).Grow(1)
			if m3.Switch(c, value, title).Changed() {
				a.saveSettings()
			}
		})
	}
	a.settingsCard(c, "Lists and lyrics", m3.IconQueue, func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
			settingLabel(c, "Open the app on", "The page you see first.").Grow(1)
			labels, picked := make([]string, len(startPages)), 0
			for i, page := range startPages {
				labels[i] = page.label
				if page.name == s.StartPage {
					picked = i
				}
			}
			if m3.ButtonGroup(c, "start-page", &picked, labels, nil) {
				s.StartPage = startPages[picked].name
				a.saveSettings()
			}
		})
		recent := !s.HideRecent
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Recently played on Home", "Show the last songs you played above the rest of the page.").Grow(1)
			if m3.Switch(c, &recent, "Recently played on Home").Changed() {
				s.HideRecent = !recent
				a.saveSettings()
			}
		})
		toggle("Compact lists", "Smaller rows, so more songs fit on the screen.", &s.CompactRows)
		toggle("Show the time left", "Count down on the player instead of showing the full length.", &s.ShowRemaining)
		toggle("Centred lyrics", "Put the lyrics in the middle instead of on the left.", &s.LyricsCentered)
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Lyrics size", "The text size in the player and in full screen.").Grow(1)
			size := float64(s.LyricsSize)
			ui.Row(c).Width(200).Shrink(0).Children(func() {
				slider := m3.Slider(c, &size, settings.MinLyricsSize, settings.MaxLyricsSize, m3.SliderSpec{Label: "Lyrics size", Key: "lyrics-size", Preview: func(v float64) string { return lyricSizeName(steps(v)) }})
				if slider.Changed() {
					s.LyricsSize = steps(size)
					a.saveSettings()
				}
			})
			m3.Text(c, m3.BodyMedium, lyricSizeName(s.LyricsSize)).Width(64).Shrink(0).TextColor(m3.Of(c).Scheme.OnSurfaceVariant)
		})
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Go back to the first look", "Colours, palette, zoom, lists and lyrics return to how they came.").Grow(1)
			if m3.Button(c, m3.ButtonSpec{Label: "Reset the look", Kind: m3.Outlined, Size: m3.Small40, Key: "reset-look"}).Clicked() {
				before := *s
				resetLook(s, settings.Defaults())
				a.saveSettings()
				a.say("The look is back to how it came", "Undo", func() {
					resetLook(&a.settings, before)
					a.saveSettings()
				})
			}
		})
	})
}

// resetLook copies only what changes the look.
func resetLook(s *settings.Settings, from settings.Settings) {
	s.Seed, s.Mode, s.Style, s.Dynamic, s.Matugen = from.Seed, from.Mode, from.Style, from.Dynamic, from.Matugen
	s.Zoom, s.WavyProgress, s.StartPage, s.HideRecent = from.Zoom, from.WavyProgress, from.StartPage, from.HideRecent
	s.CompactRows, s.ShowRemaining = from.CompactRows, from.ShowRemaining
	s.LyricsSize, s.LyricsCentered = from.LyricsSize, from.LyricsCentered
}

func steps(v float64) int {
	if v < 0 {
		return int(v - 0.5)
	}
	return int(v + 0.5)
}

func lyricSizeName(size int) string {
	return [...]string{"Tiny", "Small", "Normal", "Large", "Larger", "Huge", "Giant"}[min(max(size, settings.MinLyricsSize), settings.MaxLyricsSize)-settings.MinLyricsSize]
}
