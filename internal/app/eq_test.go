package app

import (
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/player"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
)

func TestTheSoundCardSwitchAndPreset(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/settings")
	tt := ui.NewTester(a.view, 1000, 4400)
	tt.Frame()
	openSoundSettings(t, tt)

	if err := tt.Click("Equaliser on"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settings.EQOn {
		t.Fatal("the equaliser switch did not turn the equaliser on")
	}

	var rock []float64
	for _, preset := range eqPresets {
		if preset.name == "Rock" {
			rock = preset.bands
		}
	}
	if err := tt.Click("Rock"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(a.settings.EQBands, rock) {
		t.Errorf("bands = %v, want the Rock preset %v", a.settings.EQBands, rock)
	}
	if !slices.Equal(a.eqApplied[:], rock) {
		t.Errorf("eqApplied = %v, want the Rock preset %v", a.eqApplied, rock)
	}

	if err := tt.Click("Equaliser on"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.EQOn {
		t.Error("the equaliser switch did not turn the equaliser off")
	}
	if got := a.eqBands(); got != nil {
		t.Errorf("eqBands with the equaliser off = %v, want nil", got)
	}
}

func TestTheEqualiserModeSwitchIsRemembered(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/settings")
	tt := ui.NewTester(a.view, 1000, 4400)
	tt.Frame()
	openSoundSettings(t, tt)
	if a.settings.EQMode != eqModeSimple {
		t.Fatalf("the equaliser starts in mode %d, want simple like the Android app", a.settings.EQMode)
	}
	if err := tt.Click("Advanced"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.EQMode != eqModeAdvanced {
		t.Fatalf("mode = %d after choosing Advanced", a.settings.EQMode)
	}
	if err := tt.Click("Simple"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.EQMode != eqModeSimple {
		t.Fatalf("mode = %d after choosing Simple", a.settings.EQMode)
	}
}

func TestSimpleModeSpreadsBassMidAndTrebleLikeTheAndroidApp(t *testing.T) {
	got := eqSimpleBands(10, -4, 6)
	want := []float64{11, 10, 5.8, -1.2, -4, -4, -2, 3, 6, 6.9}
	for i := range want {
		if math.Abs(got[i]-want[i]) > 1e-9 {
			t.Fatalf("bands = %v, want %v", got, want)
		}
	}
	bass, mid, treble := eqSimpleLevels(got)
	if bass != 10 || mid != -4 || treble != 6 {
		t.Errorf("reading the levels back gave %v, %v, %v; want 10, -4, 6", bass, mid, treble)
	}
}

func TestPresetsMatchTheAndroidApp(t *testing.T) {
	seen := map[string]bool{}
	for _, preset := range eqPresets {
		if seen[preset.name] {
			t.Errorf("preset %q is listed twice", preset.name)
		}
		seen[preset.name] = true
		if len(preset.bands) != player.EQBandCount {
			t.Errorf("preset %q has %d bands", preset.name, len(preset.bands))
		}
		for _, gain := range preset.bands {
			if math.Abs(gain) > eqBoostRangeDB {
				t.Errorf("preset %q has %v dB, beyond the ±%v dB sliders", preset.name, gain, eqBoostRangeDB)
			}
		}
	}
	// Android stores sliders in 1/50 dB: its Bass Boost is 500, 400, 250, ...
	for _, preset := range eqPresets {
		if preset.name == "Bass Boost" && !slices.Equal(preset.bands, []float64{10, 8, 5, 2, 0, -1, 0, 2, 4, 6}) {
			t.Errorf("Bass Boost = %v, want the Android values in dB", preset.bands)
		}
	}
	if len(eqPresets) != 17 {
		t.Errorf("%d presets, want the Android app's 17", len(eqPresets))
	}
}

func TestCrossfadeSwitchAndSliderReachThePlayerAndSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	a := newTestApp(t)
	a.saver.Path = path
	a.router.Push("/settings")
	tt := ui.NewTester(a.view, 1000, 4400)
	tt.Frame()
	openSoundSettings(t, tt)
	if got := a.player.Crossfade(); got != 0 {
		t.Fatalf("crossfade starts at %v, want off", got)
	}

	if err := tt.Click("Crossfade on"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if want := settings.DefaultCrossfade * time.Second; a.player.Crossfade() != want {
		t.Errorf("switching it on gave the player %v, want the default %v", a.player.Crossfade(), want)
	}

	if err := tt.Click("Crossfade duration"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	seconds := a.settings.CrossfadeSeconds
	if seconds <= settings.DefaultCrossfade || seconds >= settings.MaxCrossfade || a.player.Crossfade() != time.Duration(seconds)*time.Second {
		t.Errorf("the slider set %d s, and the player holds %v", seconds, a.player.Crossfade())
	}

	a.saver.Save(&a.settings)
	a.saver.Wait()
	restarted := newTestApp(t)
	restarted.settings = settings.Load(path)
	restarted.applyCrossfade()
	if restarted.player.Crossfade() != time.Duration(seconds)*time.Second {
		t.Errorf("after a restart the player holds %v, want %d s", restarted.player.Crossfade(), seconds)
	}

	if err := tt.Click("Crossfade on"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.player.Crossfade() != 0 || a.settings.CrossfadeSeconds != seconds {
		t.Errorf("switching it off left the player at %v and the length at %d s; want 0 and %d s kept", a.player.Crossfade(), a.settings.CrossfadeSeconds, seconds)
	}
}

// openSoundSettings picks the settings category that holds the Sound card.
func openSoundSettings(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("Playback & Sound"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}
