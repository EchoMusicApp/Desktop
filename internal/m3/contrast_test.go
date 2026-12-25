package m3

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Text must stay readable whatever cover the colours come from.
func TestTextKeepsItsContrastInEveryPalette(t *testing.T) {
	for _, style := range Styles() {
		for hue := 0.0; hue < 360; hue += 30 {
			for _, dark := range []bool{false, true} {
				s := NewScheme(NewPalettes(FromHue(hue), style), dark)
				playing := s.Primary.Alpha(0.14).Over(s.Surface)
				bar := s.Raised().Mix(s.Primary, 0.07)
				for _, pair := range []struct {
					name       string
					ink, paper ui.Color
				}{
					{"text", s.OnSurface, s.Surface},
					{"muted text", s.OnSurfaceVariant, s.Surface},
					{"muted text on a card", s.OnSurfaceVariant, s.SurfaceContainerHighest},
					{"button label", s.OnPrimary, s.Primary},
					{"tonal label", s.OnSecondaryContainer, s.SecondaryContainer},
					{"delete label", s.OnError, s.Error},
					{"playing title", s.Primary, playing},
					{"playing subtitle", s.OnSurfaceVariant, playing},
					{"player bar text", s.OnSurfaceVariant, bar},
				} {
					if got := Contrast(pair.ink, pair.paper); got < 4.5 {
						t.Errorf("%v hue %v dark %v: %s has contrast %.2f, want 4.5", style, hue, dark, pair.name, got)
					}
				}
			}
		}
	}
}

// The colours people start with are the brand's; the new look is a choice.
func TestTheDefaultPaletteKeepsItsColours(t *testing.T) {
	s := NewScheme(NewPalettes(DefaultSeed, Gradient), true)
	grey := func(tone float64) ui.Color { return Palette{}.Tone(tone) }
	for name, pair := range map[string][2]ui.Color{
		"primary": {s.Primary, grey(80)}, "container": {s.PrimaryContainer, grey(30)}, "page": {s.Surface, grey(6)},
		"text": {s.OnSurface, grey(90)}, "card": {s.SurfaceContainerLow, grey(10)}, "raised": {s.SurfaceContainerHighest, grey(22)},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s is %v, want %v", name, pair[0], pair[1])
		}
	}
}
