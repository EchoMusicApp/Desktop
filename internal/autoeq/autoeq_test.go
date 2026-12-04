package autoeq

import (
	"strings"
	"testing"
)

func TestParseIndex(t *testing.T) {
	markdown := `# AutoEq
- [AKG K420](./oratory1990/AKG%20K420/ParametricEQ.txt) by oratory1990 on over-ear
- [Some Headphones (Special)](./Rtings/Some%20Headphones/ParametricEQ.txt) by Rtings
not a profile
`
	profiles := ParseIndex(markdown)
	if len(profiles) != 2 {
		t.Fatalf("profiles = %+v", profiles)
	}
	if profiles[0].Name != "AKG K420" || profiles[0].Source != "oratory1990" ||
		profiles[0].Target != "over-ear" {
		t.Fatalf("first profile = %+v", profiles[0])
	}
	if !strings.HasSuffix(profiles[0].RawURL, "AKG%20K420%20ParametricEQ.txt") {
		t.Fatalf("raw URL = %q", profiles[0].RawURL)
	}
	if profiles[1].Name != "Some Headphones (Special)" || profiles[1].Source != "Rtings" {
		t.Fatalf("second profile = %+v", profiles[1])
	}
}

func TestParseProfileBands(t *testing.T) {
	text := `Preamp: -3.0 dB
Filter 1: ON PK Fc 31 Hz Gain 4.5 dB Q 1.0
Filter 2: ON PK Fc 60 Hz Gain -2 dB Q 1.0
Filter 3: ON PK Fc 10000 Hz Gain -3 dB Q 1.0
Filter 4: ON PK Fc 3000 Hz Gain 99 dB Q 1.0
`
	gains := ParseProfile(text)
	if len(gains) != bandCount {
		t.Fatalf("bands = %d", len(gains))
	}
	if gains[0] != 4.5 {
		t.Fatalf("31 Hz band = %f", gains[0])
	}
	if gains[1] != -2 {
		t.Fatalf("60 Hz band = %f", gains[1])
	}
	if gains[8] != -3 {
		t.Fatalf("10 kHz band = %f", gains[8])
	}
	if gains[6] != maxGainDB {
		t.Fatalf("3 kHz band = %f", gains[6])
	}
}

func TestPresets(t *testing.T) {
	for _, preset := range Presets() {
		if len(preset.Gains) != bandCount {
			t.Fatalf("%s has %d bands", preset.Name, len(preset.Gains))
		}
		for _, gain := range preset.Gains {
			if gain < -maxGainDB || gain > maxGainDB {
				t.Fatalf("%s has gain %f", preset.Name, gain)
			}
		}
	}
}

func TestGainsFromText(t *testing.T) {
	gains, err := gainsFromText("Filter 1: ON PK Fc 100 Hz Gain 3 dB Q 1.0\n")
	if err != nil || gains[2] != 3 {
		t.Fatalf("gains = %v, err = %v", gains, err)
	}
	if _, err := gainsFromText("Preamp: 0 dB\n"); err == nil {
		t.Fatal("a profile without gains was accepted")
	}
}

func TestSearch(t *testing.T) {
	s := New(t.TempDir())
	s.profiles = []Profile{
		{Name: "AKG K420", Author: "oratory1990", Source: "oratory1990"},
		{Name: "HD 600", Author: "Rtings", Source: "Rtings"},
	}
	if got := len(s.Search("rtings", 0)); got != 1 {
		t.Fatalf("search returned %d profiles", got)
	}
	if got := len(s.Search("", 1)); got != 1 {
		t.Fatalf("limited search returned %d profiles", got)
	}
}
