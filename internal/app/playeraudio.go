package app

import (
	"bytes"
	"net/url"
	"os"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/extensions"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
)

// applyAudioSettings hands the streaming quality to the resolver and the
// loudness preset to the player.
func (a *app) applyAudioSettings() {
	a.syncAudioAuth()
	a.player.SetPreamp(a.settings.LoudnessPreset.GainDB())
}

// youtubeFormats names YouTube's audio itags the way the Android app's
// player shows them ("OPUS • 130 kbps").
var youtubeFormats = map[string]string{
	"139": "AAC • 48 kbps", "140": "AAC • 128 kbps", "141": "AAC • 256 kbps",
	"249": "OPUS • 50 kbps", "250": "OPUS • 70 kbps", "251": "OPUS • 130 kbps", "774": "OPUS • 256 kbps",
}

// streamCodec reads the codec from a YouTube stream address.
func streamCodec(stream string) string {
	parsed, err := url.Parse(stream)
	if err != nil {
		return ""
	}
	q := parsed.Query()
	if label := youtubeFormats[q.Get("itag")]; label != "" {
		return label
	}
	switch mime := q.Get("mime"); {
	case strings.Contains(mime, "webm") || strings.Contains(mime, "opus"):
		return "OPUS"
	case strings.Contains(mime, "mp4"):
		return "AAC"
	}
	return ""
}

// addonCodec labels an add-on stream from what the add-on said about it.
func addonCodec(stream extensions.Stream) string {
	codec := strings.ToUpper(strings.TrimSpace(stream.Codec))
	if codec == "" {
		codec = strings.ToUpper(strings.TrimSpace(stream.Format))
	}
	quality := strings.TrimSpace(stream.AudioQuality)
	if quality == "" {
		quality = strings.TrimSpace(stream.Quality)
	}
	switch strings.TrimPrefix(strings.ToUpper(quality), "AUDIO_QUALITY_") {
	case "LOSSLESS":
		quality = "Lossless"
	case "HI_RES", "HI_RES_LOSSLESS", "HIRES":
		quality = "Hi-Res"
	case "HIGH":
		quality = "High"
	}
	var parts []string
	if codec != "" {
		parts = append(parts, codec)
	}
	if quality != "" && !strings.EqualFold(quality, codec) {
		parts = append(parts, quality)
	}
	return strings.Join(parts, " • ")
}

// fileCodec sniffs a downloaded or cached file's codec from its first bytes.
func fileCodec(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 4096)
	n, _ := f.Read(head)
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, []byte("fLaC")):
		return "FLAC"
	case bytes.HasPrefix(head, []byte("OggS")):
		if bytes.Contains(head, []byte("OpusHead")) {
			return "OPUS"
		}
		if bytes.Contains(head, []byte("vorbis")) {
			return "VORBIS"
		}
		return "OGG"
	case bytes.HasPrefix(head, []byte("\x1aE\xdf\xa3")):
		if bytes.Contains(head, []byte("A_OPUS")) {
			return "OPUS"
		}
		return "WEBM"
	case len(head) >= 8 && string(head[4:8]) == "ftyp":
		if bytes.Contains(head, []byte("alac")) {
			return "ALAC"
		}
		return "AAC"
	case bytes.HasPrefix(head, []byte("ID3")) || len(head) >= 2 && head[0] == 0xff && head[1]&0xe0 == 0xe0:
		return "MP3"
	case bytes.HasPrefix(head, []byte("RIFF")):
		return "WAV"
	}
	return ""
}

// currentCodec is the codec label for the song on screen, whether or not the
// player shows it below the timeline.
func (a *app) currentCodec() string {
	if a.playing.videoID == "" || a.playing.videoID != a.current.VideoID {
		return ""
	}
	return a.playing.codec
}

// playingCodec is the codec label for the song on screen, or "".
func (a *app) playingCodec() string {
	if !a.settings.ShowCodec {
		return ""
	}
	return a.currentCodec()
}

// codecLine draws the codec under the timeline, as the Android player does.
// Clicking it opens the playback details.
func (a *app) codecLine(c *ui.Context) {
	label := a.playingCodec()
	if label == "" {
		return
	}
	sc := m3.Of(c).Scheme
	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		chip := ui.ButtonBase(c.Key("codec"))
		chip.Padding(2, 10).Radius(m3.Full).AlignItems(ui.Center).Cursor(ui.CursorPointer).
			Background(m3.StateFill(sc.SurfaceContainerHighest.Alpha(0.88), sc.OnSurface, chip.Hovered(), chip.Pressed(), chip.FocusVisible())).
			Label("Playback details: " + label).Tooltip("Playback details")
		chip.Children(func() {
			m3.Text(c, m3.LabelSmall, label).TextColor(sc.OnSurfaceVariant).FontFeatures("tnum").SingleLine()
		})
		if chip.Clicked() {
			a.nerd = &nerdState{open: true}
		}
	})
}

// audioQualityCard is the Android app's audio quality and loudness preset.
func (a *app) audioQualityCard(c *ui.Context) {
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "Audio quality", m3.IconHighQuality, func() {
		current := a.settings.AudioQuality.Valid()
		settingLabel(c, "Streaming quality", current.Label()+": "+current.Detail())
		ui.Row(c).Gap(8).Wrap().Children(func() {
			for _, quality := range settings.AudioQualities() {
				if m3.Button(c, m3.ButtonSpec{
					Label: quality.Label(), Kind: m3.Tonal, Size: m3.ExtraSmall32,
					Toggle: true, Selected: current == quality, Key: "audio-quality-" + string(quality),
				}).Clicked() {
					a.settings.AudioQuality = quality
					a.saveSettings()
					a.applyAudioSettings()
				}
			}
		})
		m3.Text(c, m3.BodySmall, "Applies from the next song. Auto, High and Lossless also use your add-ons when \"Prefer extension audio\" is off.").
			TextColor(sc.OnSurfaceVariant).LineHeight(1.35)
		preset := a.settings.LoudnessPreset.Valid()
		settingLabel(c, "Loudness preset", "Shifts the playback level, with a limiter so louder presets do not distort.")
		ui.Row(c).Gap(8).Wrap().Children(func() {
			for _, p := range settings.LoudnessPresets() {
				if m3.Button(c, m3.ButtonSpec{
					Label: p.Label(), Kind: m3.Tonal, Size: m3.ExtraSmall32,
					Toggle: true, Selected: preset == p, Key: "loudness-preset-" + string(p),
				}).Clicked() {
					a.settings.LoudnessPreset = p
					a.saveSettings()
					a.applyAudioSettings()
				}
			}
		})
	})
}

// showCodecSetting is the Android app's Appearance switch.
func (a *app) showCodecSetting(c *ui.Context) {
	ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
		settingLabel(c, "Show codec on player", "Display the audio codec, such as OPUS • 130 kbps or FLAC • Lossless, below the timeline.").Grow(1)
		on := a.settings.ShowCodec
		if m3.Switch(c, &on, "Show the codec on the player").Changed() {
			a.settings.ShowCodec = on
			a.saveSettings()
		}
	})
}
