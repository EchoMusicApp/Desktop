package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/player"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
)

var eqLabels = [player.EQBandCount]string{"31", "62", "125", "250", "500", "1k", "2k", "4k", "8k", "16k"}

// eqBoostRangeDB is the reach of each band slider, ±12 dB as in the Android app.
const eqBoostRangeDB = 12.0

// eqSimpleRangeDB is the reach of the Bass, Mid and Treble sliders in simple mode.
const eqSimpleRangeDB = 10.0

const (
	eqModeSimple = iota
	eqModeAdvanced
)

type eqPreset struct {
	name  string
	bands []float64
}

// eqPresetGroups are the Android app's presets (AxionEqScreen), converted from
// its 1/50 dB slider units to dB.
var eqPresetGroups = []struct {
	title   string
	presets []eqPreset
}{
	{"Echo Signature", []eqPreset{
		{"Flat", []float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},
		{"Signature", []float64{3, 2, 1, 0, -0.4, 0, 1.6, 3, 4, 3}},
		{"Acoustic", []float64{3, 3, 1, 1.5, 2, 1.5, 2.5, 3.5, 3, 1.5}},
		{"Bass Boost", []float64{10, 8, 5, 2, 0, -1, 0, 2, 4, 6}},
		{"Pure Clarity", []float64{-2, -1, 0, 1, 3, 5, 6, 5, 3, 2}},
		{"Soft Bass", []float64{4, 3.6, 2.8, 1.6, 0.6, 0.4, 1.2, 1.8, 2.2, 2.6}},
		{"Electronic", []float64{7, 5.6, 2.4, -1, -3, 1, 3.6, 6, 8, 10}},
		{"Rock", []float64{6, 4.4, 3, 1, -2, 2.4, 4, 5, 6.4, 7.6}},
		{"Pop", []float64{-3, 0, 2, 3.6, 5, 4.4, 3, 1.6, -1, -2.4}},
		{"Jazz", []float64{3, 2, 1.2, 2.8, 4, 3.6, 2.4, 3.6, 4.4, 4}},
		{"Voice", []float64{-5, -3, 0, 4, 8, 7.6, 4, 2.4, 0, -2.4}},
	}},
	{"Dolby Atmos", []eqPreset{
		{"Dolby Open", []float64{3, 3.6, 4.4, 3.6, 3.2, 4.2, 5, 5.6, 3.6, 1.6}},
		{"Dolby Rich", []float64{2, 3.2, 4, 4.4, 5.6, 5.2, 4.8, 4, 3, 1}},
		{"Dolby Focused", []float64{-6, -1, 2.6, 3.6, 4.4, 2.4, 2.8, 2, -1, -6}},
	}},
	{"Dirac Audio", []eqPreset{
		{"Dirac Music", []float64{4, 2.8, 1.6, 0, 0.6, 1.6, 2.8, 4, 5.6, 7}},
		{"Dirac Movie", []float64{6, 5, 3, 0, 1.4, 2.4, 3.6, 5, 6.4, 8}},
		{"Dirac Game", []float64{3, 5, 4, 0, 1.6, 3, 6, 9, 8, 5.6}},
	}},
}

// eqPresets lists every preset across the groups.
var eqPresets = func() []eqPreset {
	var all []eqPreset
	for _, group := range eqPresetGroups {
		all = append(all, group.presets...)
	}
	return all
}()

// eqSimpleLevels reads Bass, Mid and Treble back from the ten bands, the same
// way the Android app's simple mode does.
func eqSimpleLevels(bands []float64) (bass, mid, treble float64) {
	if len(bands) != player.EQBandCount {
		return 0, 0, 0
	}
	return bands[1], (bands[4] + bands[5]) / 2, bands[8]
}

// eqSimpleBands spreads Bass, Mid and Treble across the ten bands with the
// Android app's weights, so both apps shape the sound the same way.
func eqSimpleBands(bass, mid, treble float64) []float64 {
	limit := func(v float64) float64 { return min(max(v, -eqBoostRangeDB), eqBoostRangeDB) }
	bass, mid, treble = limit(bass), limit(mid), limit(treble)
	return []float64{
		bass * 1.1,
		bass,
		bass*0.7 + mid*0.3,
		bass*0.2 + mid*0.8,
		mid,
		mid,
		mid*0.8 + treble*0.2,
		mid*0.3 + treble*0.7,
		treble,
		treble * 1.15,
	}
}

func (a *app) eqBands() []float64 {
	if !a.settings.EQOn || len(a.settings.EQBands) != player.EQBandCount {
		return nil
	}
	return a.settings.EQBands
}

func (a *app) applyEQ() {
	a.eqDebounce.stop()
	a.player.SetEQ(a.eqBands())
	a.saveSettings()
}

func (a *app) scheduleEQ() {
	startTask(a, &a.eqDebounce, noTimeout,
		func(ctx context.Context) (struct{}, error) {
			if err := a.sleep(ctx, 250*time.Millisecond); err != nil {
				return struct{}{}, err
			}
			return struct{}{}, nil
		},
		func(_ struct{}, err error) {
			if err != nil {
				return
			}
			a.saveSettings()
		})
}

func (a *app) loadEQ() {
	a.normalizeEQBands()
	copy(a.eqApplied[:], a.settings.EQBands)
	a.player.SetEQ(a.eqBands())
}

// eqPresetState is the Sound settings' saved-preset form.
type eqPresetState struct {
	name string
	err  string
}

// saveEQPreset saves the current ten-band curve under the typed name. A name
// already used by a saved preset updates that preset instead of duplicating it.
func (a *app) saveEQPreset() bool {
	s := &a.eqPreset
	name := strings.TrimSpace(s.name)
	if name == "" {
		s.err = "Enter a name for the preset."
		return false
	}
	if len([]rune(name)) > settings.MaxEQPresetName {
		s.err = fmt.Sprintf("Use %d characters or fewer for the preset name.", settings.MaxEQPresetName)
		return false
	}
	a.normalizeEQBands()
	bands := slices.Clone(a.settings.EQBands)
	s.err = ""
	for i := range a.settings.EQPresets {
		if strings.EqualFold(strings.TrimSpace(a.settings.EQPresets[i].Name), name) {
			a.settings.EQPresets[i].Name = name
			a.settings.EQPresets[i].Bands = bands
			s.name = ""
			a.saveSettings()
			return true
		}
	}
	a.settings.EQPresets = append(a.settings.EQPresets, settings.EQPreset{Name: name, Bands: bands})
	s.name = ""
	a.saveSettings()
	return true
}

func (a *app) normalizeEQBands() {
	if len(a.settings.EQBands) == player.EQBandCount {
		return
	}
	bands := make([]float64, player.EQBandCount)
	copy(bands, a.settings.EQBands)
	a.settings.EQBands = bands
	copy(a.eqApplied[:], bands)
}
