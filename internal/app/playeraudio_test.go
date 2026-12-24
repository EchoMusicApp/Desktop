package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/extensions"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func TestStreamCodecNamesYouTubeFormats(t *testing.T) {
	cases := map[string]string{
		"https://rr1---sn.googlevideo.com/videoplayback?itag=251&mime=audio%2Fwebm": "OPUS • 130 kbps",
		"https://rr1---sn.googlevideo.com/videoplayback?itag=140&mime=audio%2Fmp4":  "AAC • 128 kbps",
		"https://rr1---sn.googlevideo.com/videoplayback?itag=999&mime=audio%2Fwebm": "OPUS",
		"https://cdn.example/file": "",
	}
	for in, want := range cases {
		if got := streamCodec(in); got != want {
			t.Errorf("streamCodec(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAddonCodec(t *testing.T) {
	cases := []struct {
		stream extensions.Stream
		want   string
	}{
		{extensions.Stream{Format: "flac", Quality: "LOSSLESS"}, "FLAC • Lossless"},
		{extensions.Stream{Format: "flac", Codec: "alac", AudioQuality: "AUDIO_QUALITY_HI_RES"}, "ALAC • Hi-Res"},
		{extensions.Stream{Format: "mp3", Quality: "320kbps"}, "MP3 • 320kbps"},
		{extensions.Stream{Format: "flac", Quality: "flac"}, "FLAC"},
		{extensions.Stream{}, ""},
	}
	for _, c := range cases {
		if got := addonCodec(c.stream); got != c.want {
			t.Errorf("addonCodec(%+v) = %q, want %q", c.stream, got, c.want)
		}
	}
}

func TestFileCodecSniffsCommonFormats(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"fLaC\x00\x00\x00\x22":                         "FLAC",
		"OggS\x00\x02" + "........OpusHead":            "OPUS",
		"\x1aE\xdf\xa3....webm....A_OPUS":              "OPUS",
		"\x00\x00\x00\x18ftypM4A \x00\x00\x00\x00mp4a": "AAC",
		"ID3\x04\x00":                                  "MP3",
		"nothing known":                                "",
	}
	i := 0
	for head, want := range cases {
		path := filepath.Join(dir, "f"+string(rune('a'+i)))
		i++
		if err := os.WriteFile(path, []byte(head), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := fileCodec(path); got != want {
			t.Errorf("fileCodec(%q) = %q, want %q", head, got, want)
		}
	}
	if got := fileCodec(filepath.Join(dir, "missing")); got != "" {
		t.Errorf("a missing file gave %q", got)
	}
}

func TestTheCodecShowsOnlyWhenSwitchedOnAndForTheCurrentSong(t *testing.T) {
	a := newTestApp(t)
	a.current.VideoID = "v1"
	a.playing = playingAudio{videoID: "v1", codec: "OPUS • 130 kbps"}
	if got := a.playingCodec(); got != "" {
		t.Errorf("codec shown with the setting off: %q", got)
	}
	a.settings.ShowCodec = true
	if got := a.playingCodec(); got != "OPUS • 130 kbps" {
		t.Errorf("playingCodec = %q", got)
	}
	a.current.VideoID = "v2"
	if got := a.playingCodec(); got != "" {
		t.Errorf("the previous song's codec showed for the next one: %q", got)
	}
}

func TestClickingTheCodecOpensPlaybackDetails(t *testing.T) {
	a := newTestApp(t)
	a.settings.ShowCodec = true
	a.settings.NormalizeLoudness = true
	a.settings.EQOn = true
	a.current = youtube.MusicItem{VideoID: "v1", Title: "Song One", Artists: "Artist"}
	a.playing = playingAudio{
		videoID: "v1",
		url:     "https://rr1---sn.googlevideo.com/videoplayback?itag=251&mime=audio%2Fwebm&clen=1000000&dur=60",
		codec:   "OPUS • 130 kbps",
		origin:  "YouTube",
		stages: []resolveStep{
			{stage: "Download", result: "not downloaded"},
			{stage: "Song cache", result: "miss"},
			{stage: "Add-ons", result: "no match"},
			{stage: "YouTube", result: "stream resolved"},
		},
		resolvedIn: 1500 * time.Millisecond,
	}
	tt := ui.NewTester(a.view, 1280, 1600)
	tt.Frame()
	a.openPlayer(tabQueue, false)
	afterAnimations(tt)
	if err := tt.Click("Playback details: OPUS • 130 kbps"); err != nil {
		t.Fatalf("the codec below the timeline is not clickable: %v", err)
	}
	afterAnimations(tt)
	if a.nerd == nil || !a.nerd.open {
		t.Fatal("clicking the codec did not open the playback details")
	}
	for _, want := range []string{
		"OPUS • 130 kbps", "itag 251: Opus, ~130 kbps", "rr1---sn.googlevideo.com",
		"Resolution", "Download", "not downloaded", "Song cache", "miss", "Add-ons", "no match",
		"YouTube", "stream resolved", "Resolved in", "1.5s",
		"Stream", "Playback", "Loudness normalization", "Loudness preset", "Normal",
		"Equaliser", "Crossfade", "Output",
	} {
		if !tt.HasText(want) {
			t.Errorf("the playback details do not mention %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	afterAnimations(tt)
	if a.nerd != nil {
		t.Error("Close did not dismiss the playback details")
	}
}

func TestPlaybackDetailsNameTheCodecAndAddonSource(t *testing.T) {
	a := newTestApp(t)
	a.current = youtube.MusicItem{VideoID: "v1", Title: "Song One", Artists: "Artist"}
	a.playing = playingAudio{
		videoID: "v1", url: "http://127.0.0.1:5000/cache/v1", codec: "FLAC • Lossless",
		addon: "NetEase Lossless", addonFormat: "FLAC", addonQuality: "LOSSLESS",
		origin: "Add-on", resolvedIn: time.Second,
		stages: []resolveStep{
			{stage: "Download", result: "not downloaded"},
			{stage: "Song cache", result: "miss"},
			{stage: "Add-ons", result: "NetEase Lossless — FLAC • Lossless"},
		},
	}
	rows := map[string]string{}
	var labels []string
	for _, row := range a.playbackDetails() {
		if !row.heading {
			rows[row.label] = row.value
			labels = append(labels, row.label)
		}
	}
	if rows["Codec"] != "FLAC • Lossless" {
		t.Errorf("Codec row = %q, want the playing codec even with the player chip off", rows["Codec"])
	}
	if rows["Source"] != "Add-on: NetEase Lossless" {
		t.Errorf("Source row = %q, want the add-on that served the stream", rows["Source"])
	}
	for label, want := range map[string]string{
		"Download":       "not downloaded",
		"Song cache":     "miss",
		"Add-ons":        "NetEase Lossless — FLAC • Lossless",
		"Add-on format":  "FLAC",
		"Add-on quality": "LOSSLESS",
		"Resolved in":    "1s",
	} {
		if rows[label] != want {
			t.Errorf("%s row = %q, want %q", label, rows[label], want)
		}
	}
	if !slices.Contains(labels, "Loudness normalization") || !slices.Contains(labels, "Output") {
		t.Errorf("playback pipeline rows missing from %v", labels)
	}
}

func TestShowCodecSwitchIsInAppearance(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/settings")
	tt := ui.NewTester(a.view, 1000, 4400)
	tt.Frame()
	if err := tt.Click("Appearance"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Show the codec on the player"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settings.ShowCodec {
		t.Error("the switch did not turn the codec on")
	}
}

func TestAudioQualityAndLoudnessPresetReachThePlayer(t *testing.T) {
	a := newTestApp(t)
	a.router.Push("/settings")
	tt := ui.NewTester(a.view, 1000, 4400)
	tt.Frame()
	openSoundSettings(t, tt)
	if a.settings.AudioQuality.Valid() != settings.QualityAuto {
		t.Fatalf("default quality = %q, want Auto (the best stream, as desktop has always played)", a.settings.AudioQuality)
	}
	if err := tt.Click("Medium"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.AudioQuality != settings.QualityMedium || a.audioAuth.audioQuality() != settings.QualityMedium {
		t.Errorf("quality = %q, resolver = %q; want Medium in both", a.settings.AudioQuality, a.audioAuth.audioQuality())
	}
	if err := tt.Click("Loud"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.settings.LoudnessPreset != settings.LoudnessLoud {
		t.Errorf("preset = %q, want loud", a.settings.LoudnessPreset)
	}
}

func TestQualityRules(t *testing.T) {
	cases := []struct {
		q       settings.AudioQuality
		kbps    int
		addons  bool
		opus    bool
		ytdlpOK bool
	}{
		{settings.QualityAuto, 0, true, false, true},
		{settings.QualityLow, 64, false, false, true},
		{settings.QualityMedium, 160, false, false, true},
		{settings.QualityHigh, 0, true, false, true},
		{settings.QualityLossless, 0, true, false, true},
		{settings.QualityOpus, 160, false, true, true},
		{"unknown", 0, true, false, true},
	}
	for _, c := range cases {
		if c.q.MaxKbps() != c.kbps || c.q.PermitsAddons() != c.addons || c.q.OpusOnly() != c.opus || c.q.YTDLPFormat() == "" {
			t.Errorf("%q: kbps=%d addons=%v opus=%v ytdlp=%q", c.q, c.q.MaxKbps(), c.q.PermitsAddons(), c.q.OpusOnly(), c.q.YTDLPFormat())
		}
	}
	for p, want := range map[settings.LoudnessPreset]float64{"quiet": -6, "normal": 0, "loud": 3, "aggressive": 7, "": 0} {
		if got := p.GainDB(); got != want {
			t.Errorf("%q gain = %v, want %v", p, got, want)
		}
	}
}
