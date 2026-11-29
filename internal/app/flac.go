package app

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/monochrome"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

// audioSourceState is shared with the URL resolver: it remembers the current
// tracks so a FLAC match can be found without changing audio.Resolver's
// (ctx, videoID) signature.
type audioSourceState struct {
	mu    sync.RWMutex
	flac  bool
	label string
	items map[string]youtube.MusicItem
}

func (s *audioSourceState) flacEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.flac
}

func (s *audioSourceState) setFlac(enabled bool) {
	s.mu.Lock()
	s.flac = enabled
	s.label = ""
	s.mu.Unlock()
}

func (s *audioSourceState) setLabel(label string) {
	s.mu.Lock()
	s.label = label
	s.mu.Unlock()
}

func (s *audioSourceState) Label() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.label
}

func (s *audioSourceState) remember(item youtube.MusicItem) {
	if item.VideoID == "" {
		return
	}
	s.mu.Lock()
	if s.items == nil {
		s.items = make(map[string]youtube.MusicItem)
	}
	s.items[item.VideoID] = item
	s.mu.Unlock()
}

func (s *audioSourceState) lookup(videoID string) (youtube.MusicItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[videoID]
	return item, ok
}

func (a *app) initMonochrome() {
	a.monochrome = monochrome.New("")
	a.audioSource.setFlac(a.settings.AudioQuality == "flac")
}

// applyAudioQuality is called when the setting changes. Cached URLs must be
// dropped so the new provider is used for the current song as well.
func (a *app) applyAudioQuality() {
	a.audioSource.setFlac(a.settings.AudioQuality == "flac")
	a.streams.Reset()
}

func (a *app) audioQualityRow(c *ui.Context) {
	labels := []string{"Auto", "FLAC (Monochrome)"}
	picked := 0
	if a.settings.AudioQuality == "flac" {
		picked = 1
	}
	if m3.ButtonGroup(c, "audio-quality", &picked, labels, nil) {
		if picked == 1 {
			a.settings.AudioQuality = "flac"
		} else {
			a.settings.AudioQuality = "high"
		}
		a.applyAudioQuality()
		a.saveSettings()
	}
	label := "Streaming quality. FLAC searches the public Monochrome catalogue and falls back to YouTube when unavailable."
	if info := a.audioSource.Label(); info != "" {
		label = "Current source: " + info + ". " + label
	}
	ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
		settingLabel(c, "Audio quality", label).Grow(1)
	})
}

// audioLabel is shown in the playback details dialog and the player caption.
func (a *app) audioLabel() string {
	label := a.audioSource.Label()
	if label == "" {
		if strings.EqualFold(a.settings.AudioQuality, "flac") {
			return "FLAC · Monochrome (unavailable, using YouTube)"
		}
		return "Opus · YouTube"
	}
	return label
}

// rememberAudioItem keeps metadata available for FLAC matching.
func (a *app) rememberAudioItem(item youtube.MusicItem) {
	a.audioSource.remember(item)
}
