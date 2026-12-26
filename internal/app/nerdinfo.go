package app

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/player"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/ytdlp"
)

type resolveTrace struct {
	VideoID     string
	Source      string
	Signed      bool
	URL         string
	DirectError string
	Elapsed     time.Duration
	Run         ytdlp.Run
}

const traceLimit = 16

type resolveTraces struct {
	mu    sync.Mutex
	items []resolveTrace
}

func (t *resolveTraces) put(trace resolveTrace) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, old := range t.items {
		if old.VideoID == trace.VideoID {
			t.items = append(t.items[:i], t.items[i+1:]...)
			break
		}
	}
	t.items = append(t.items, trace)
	if len(t.items) > traceLimit {
		t.items = t.items[1:]
	}
}

func (t *resolveTraces) get(videoID string) (resolveTrace, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, trace := range t.items {
		if trace.VideoID == videoID {
			return trace, true
		}
	}
	return resolveTrace{}, false
}

type playingAudio struct {
	videoID      string
	url          string
	playURL      string // local buffered address the player reads, when different from url
	file         bool
	codec        string
	addon        string // name of the add-on that served the stream, if any
	addonFormat  string
	addonQuality string
	origin       string // where the stream came from
	stages       []resolveStep
	resolvedIn   time.Duration
}

type nerdState struct{ open bool }

var audioFormats = map[string]string{
	"139": "AAC, 48 kbps", "140": "AAC, 128 kbps", "141": "AAC, 256 kbps (Premium)",
	"249": "Opus, ~50 kbps", "250": "Opus, ~70 kbps", "251": "Opus, ~130 kbps", "774": "Opus, ~256 kbps (Premium)",
}

type detailRow struct {
	label, value string
	heading      bool
}

func (a *app) streamAddress() string {
	if a.playing.videoID == a.current.VideoID {
		if a.playing.file {
			return ""
		}
		return a.playing.url
	}
	trace, _ := a.traces.get(a.current.VideoID)
	return trace.URL
}

func (a *app) playbackDetails() []detailRow {
	var rows []detailRow
	add := func(label, value string) {
		if value != "" {
			rows = append(rows, detailRow{label: label, value: value})
		}
	}
	current := a.playing.videoID != "" && a.playing.videoID == a.current.VideoID
	trace, traced := a.traces.get(a.current.VideoID)
	stream := a.streamAddress()
	fromFile := current && a.playing.file
	fromAddon := current && !fromFile && a.playing.addon != ""

	add("Track", a.current.Title+" ("+a.current.VideoID+")")
	add("Codec", a.currentCodec())
	switch {
	case fromFile:
		source := a.playing.origin
		if source == "" {
			source = "File on disk"
		}
		add("Source", source)
		add("File", a.playing.url)
	case fromAddon:
		add("Source", "Add-on: "+a.playing.addon)
	case traced:
		add("Source", trace.Source)
	}

	var resolution []detailRow
	resolveAdd := func(label, value string) {
		if value != "" {
			resolution = append(resolution, detailRow{label: label, value: value})
		}
	}
	if current {
		for _, step := range a.playing.stages {
			resolveAdd(step.stage, step.result)
		}
	}
	if fromAddon {
		resolveAdd("Add-on format", a.playing.addonFormat)
		resolveAdd("Add-on quality", a.playing.addonQuality)
	}
	if traced && !fromFile && !fromAddon {
		if trace.Signed {
			resolveAdd("Account", "Signed in, cookies sent to yt-dlp")
		} else {
			resolveAdd("Account", "Anonymous")
		}
		resolveAdd("Player request failed", trace.DirectError)
		if trace.Run.Args != nil {
			resolveAdd("yt-dlp", strings.Join(trace.Run.Args, " "))
			resolveAdd("JS runtime", trace.Run.JSRuntime)
		}
	}
	if current && a.playing.resolvedIn > 0 {
		resolveAdd("Resolved in", a.playing.resolvedIn.Round(time.Millisecond).String())
	} else if traced && !fromFile && !fromAddon && trace.Elapsed > 0 {
		resolveAdd("Resolved in", trace.Elapsed.Round(time.Millisecond).String())
	}
	if len(resolution) > 0 {
		rows = append(rows, detailRow{label: "Resolution", heading: true})
		rows = append(rows, resolution...)
	}

	if streamMeta := streamRows(stream); len(streamMeta) > 0 {
		rows = append(rows, detailRow{label: "Stream", heading: true})
		rows = append(rows, streamMeta...)
	}

	var playback []detailRow
	playAdd := func(label, value string) {
		if value != "" {
			playback = append(playback, detailRow{label: label, value: value})
		}
	}
	playAdd("Audio from account", map[bool]string{true: "On", false: "Off"}[a.settings.AccountAudio])
	playAdd("Loudness normalization", map[bool]string{true: "On", false: "Off"}[a.settings.NormalizeLoudness])
	if a.loudnessOK {
		playAdd("Loudness", fmt.Sprintf("%.1f dB", a.loudness))
	}
	playAdd("Loudness preset", a.settings.LoudnessPreset.Valid().Label())
	playAdd("Equaliser", map[bool]string{true: "On", false: "Off"}[a.settings.EQOn])
	playAdd("Speed", strconv.FormatFloat(a.player.Speed(), 'f', -1, 64)+"×")
	playAdd("Volume", strconv.Itoa(int(a.player.Volume()*100+0.5))+"%")
	if a.settings.Crossfade {
		playAdd("Crossfade", fmt.Sprintf("On (%d s)", settings.ClampCrossfade(a.settings.CrossfadeSeconds)))
	} else {
		playAdd("Crossfade", "Off")
	}
	playAdd("Output", player.OutputFormat())
	if len(playback) > 0 {
		rows = append(rows, detailRow{label: "Playback", heading: true})
		rows = append(rows, playback...)
	}
	return rows
}

func streamRows(stream string) []detailRow {
	parsed, err := url.Parse(stream)
	if err != nil || parsed.Host == "" {
		return nil
	}
	q := parsed.Query()
	var rows []detailRow
	rows = append(rows, detailRow{label: "Host", value: parsed.Host})
	if itag := q.Get("itag"); itag != "" {
		format := audioFormats[itag]
		if format == "" {
			format = "unknown"
		}
		rows = append(rows, detailRow{label: "Format", value: "itag " + itag + ": " + format})
	}
	if mime := q.Get("mime"); mime != "" {
		rows = append(rows, detailRow{label: "Container", value: mime})
	}
	size, _ := strconv.ParseFloat(q.Get("clen"), 64)
	seconds, _ := strconv.ParseFloat(q.Get("dur"), 64)
	if size > 0 {
		rows = append(rows, detailRow{label: "Size", value: fmt.Sprintf("%.2f MB", size/1e6)})
	}
	if size > 0 && seconds > 0 {
		rows = append(rows, detailRow{label: "Average bitrate", value: fmt.Sprintf("%.0f kbps", size*8/seconds/1000)})
	}
	return rows
}

func (a *app) nerdDialog(c *ui.Context) {
	d := a.nerd
	if d == nil {
		return
	}
	if !d.open {
		a.nerd = nil
		return
	}
	sc := m3.Of(c).Scheme
	rows := a.playbackDetails()
	m3.Dialog(c, &d.open, 560, func() {
		m3.EmphasizedText(c, m3.HeadlineSmall, "Playback details")
		ui.Column(c).Padding(12, 16).Gap(8).Radius(m3.Large).Background(sc.SurfaceContainerHighest).Children(func() {
			for i, row := range rows {
				ui.Column(c.Key("nerd-" + strconv.Itoa(i))).Gap(0).Children(func() {
					if row.heading {
						m3.EmphasizedText(c, m3.TitleSmall, row.label).TextColor(sc.OnSurfaceVariant)
						return
					}
					m3.Text(c, m3.LabelSmall, row.label).TextColor(sc.OnSurfaceVariant)
					m3.Text(c, m3.BodyMedium, row.value).TextColor(sc.OnSurface)
				})
			}
		})
		ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if stream := a.streamAddress(); stream != "" && m3.Button(c, m3.ButtonSpec{Label: "Copy URL", Kind: m3.TextOnly, Key: "copy-nerd-url"}).Clicked() {
				c.WriteClipboard(stream)
			}
			if m3.Button(c, m3.ButtonSpec{Label: "Copy", Kind: m3.TextOnly, Key: "copy-nerd"}).Clicked() {
				var out strings.Builder
				for _, row := range rows {
					if row.heading {
						fmt.Fprintf(&out, "%s:\n", row.label)
						continue
					}
					fmt.Fprintf(&out, "%s: %s\n", row.label, row.value)
				}
				c.WriteClipboard(out.String())
			}
			if m3.Button(c, m3.ButtonSpec{Label: "Close", Key: "close-nerd"}).Clicked() {
				a.nerd = nil
			}
		})
	})
}
