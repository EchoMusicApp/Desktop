package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/audio"
	"github.com/EchoMusicApp/Echo-Music/internal/extensions"
	"github.com/EchoMusicApp/Echo-Music/internal/fsutil"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

type Settings struct {
	MCPControl         bool              `json:"mcpControl,omitempty"`
	Seed               string            `json:"seed"`
	Mode               string            `json:"mode"`
	Style              int               `json:"style"`
	Dynamic            bool              `json:"dynamic"`
	Matugen            bool              `json:"matugen,omitempty"`
	RailExpanded       bool              `json:"railExpanded"`
	Zoom               int               `json:"zoom,omitempty"`
	Volume             float64           `json:"volume"`
	LogVolume          bool              `json:"logVolume,omitempty"`
	AutoPlay           bool              `json:"autoPlay"`
	AutoSkipDisliked   bool              `json:"autoSkipDisliked,omitempty"`
	AccountAudio       bool              `json:"accountAudio,omitempty"`
	PreferSystemYtDlp  bool              `json:"preferSystemYtDlp,omitempty"`
	PremiumOffered     bool              `json:"premiumOffered,omitempty"`
	ExcludeAIGenerated bool              `json:"excludeAIGenerated,omitempty"`
	NormalizeLoudness  bool              `json:"normalizeLoudness"`
	CacheSongs         int               `json:"cacheSongs"`
	CacheDirectory     string            `json:"cacheDirectory,omitempty"`
	Recent             []string          `json:"recent,omitempty"`
	Channel            string            `json:"channel,omitempty"`
	AccountIndex       int               `json:"accountIndex,omitempty"`
	AccountEmail       string            `json:"accountEmail,omitempty"`
	SignInSource       string            `json:"signInSource,omitempty"`
	StaticLyrics       bool              `json:"staticLyrics,omitempty"`
	NotifyTrack        bool              `json:"notifyTrack"`
	GlobalShortcut     bool              `json:"globalShortcut"`
	ShowTray           bool              `json:"showTray"`
	ShowNotch          bool              `json:"showNotch"`
	TrayMark           TrayMark          `json:"trayMark"`
	DiscordPresence    bool              `json:"discordPresence,omitempty"`
	CloseToTray        *bool             `json:"closeToTray,omitempty"`
	OpenAtLogin        bool              `json:"openAtLogin"`
	WavyProgress       bool              `json:"wavyProgress"` // off draws a flat progress bar
	LastFMUser         string            `json:"lastfmUser,omitempty"`
	LastFMPaused       bool              `json:"lastfmPaused,omitempty"`
	Shortcuts          map[string]string `json:"shortcuts,omitempty"`
	EQOn               bool              `json:"eqOn"`
	EQBands            []float64         `json:"eqBands,omitempty"`
	EQMode             int               `json:"eqMode,omitempty"` // 0 simple (Bass/Mid/Treble), 1 advanced (ten bands)
	EQPresets          []EQPreset        `json:"eqPresets,omitempty"`
	Crossfade          bool              `json:"crossfade,omitempty"`
	CrossfadeSeconds   int               `json:"crossfadeSeconds,omitempty"`
	PodcastSpeed       float64           `json:"podcastSpeed,omitempty"`
	MusicSpeed         float64           `json:"musicSpeed,omitempty"`
	UsagePing          *bool             `json:"usagePing,omitempty"`
	UsagePingDetails   bool              `json:"usagePingDetails,omitempty"`
	UsagePingSent      bool              `json:"usagePingSent,omitempty"`
	CrashReports       bool              `json:"crashReports,omitempty"`
	AutoCheckUpdates   *bool             `json:"autoCheckUpdates,omitempty"`
	LANSync            *bool             `json:"lanSync,omitempty"`
	DeviceID           string            `json:"deviceId,omitempty"`
	DeviceName         string            `json:"deviceName,omitempty"`
	PairedPeerID       string            `json:"pairedPeerId,omitempty"`
	PairedPeerName     string            `json:"pairedPeerName,omitempty"`
	PairToken          string            `json:"pairToken,omitempty"`
	Addons             []Addon           `json:"addons,omitempty"`
	PreferAddons       *bool             `json:"preferExtensionAudio,omitempty"`
	PreferredAddonID   string            `json:"preferredAddonId,omitempty"`
	AudioQuality       AudioQuality      `json:"audioQuality,omitempty"`
	LoudnessPreset     LoudnessPreset    `json:"loudnessPreset,omitempty"`
	ShowCodec          bool              `json:"showCodecOnPlayer,omitempty"`
	SkipSegments       bool              `json:"skipSegments,omitempty"`
	HideVideos         bool              `json:"hideVideoSongs,omitempty"`
	PauseOnMute        bool              `json:"pauseOnMute,omitempty"`
	BlockedArtists     []BlockedArtist   `json:"blockedArtists,omitempty"`
	ListenBrainzUser   string            `json:"listenBrainzUser,omitempty"`
	ShowRemaining      bool              `json:"showRemaining,omitempty"`
	LyricsSize         int               `json:"lyricsSize,omitempty"`
	LyricsCentered     bool              `json:"lyricsCentered,omitempty"`
	CompactRows        bool              `json:"compactRows,omitempty"`
	StartPage          string            `json:"startPage,omitempty"`
	HideRecent         bool              `json:"hideRecentlyPlayed,omitempty"`
}

// BlockedArtist is an artist whose songs are hidden and never played.
type BlockedArtist struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type TrayMark string

const (
	TrayMarkWordmark TrayMark = "wordmark"
	TrayMarkOMark    TrayMark = "o"
)

func Defaults() Settings {
	return Settings{
		Seed: "#6750a4", Mode: "system", Dynamic: true, Style: int(m3.Gradient), Volume: 70, AutoPlay: true, CacheSongs: audio.DefaultLimit, NotifyTrack: runtime.GOOS != "darwin", ShowTray: runtime.GOOS != "darwin", TrayMark: TrayMarkWordmark,
		Zoom: DefaultZoom, ShowNotch: true, CrossfadeSeconds: DefaultCrossfade, WavyProgress: true,
	}
}

const (
	MinCrossfade     = 1
	MaxCrossfade     = 12
	DefaultCrossfade = 5
)

func ClampCrossfade(seconds int) int {
	if seconds == 0 {
		return DefaultCrossfade
	}
	return min(max(seconds, MinCrossfade), MaxCrossfade)
}

const (
	MinZoom     = 80
	MaxZoom     = 200
	ZoomStep    = 10
	DefaultZoom = 100
)

func ClampZoom(percent int) int {
	if percent == 0 {
		return DefaultZoom
	}
	return min(max(percent, MinZoom), MaxZoom)
}

func (s *Settings) clone() Settings {
	c := *s
	c.Recent = slices.Clone(s.Recent)
	c.Shortcuts = maps.Clone(s.Shortcuts)
	c.Addons = slices.Clone(s.Addons)
	c.EQPresets = cloneEQPresets(s.EQPresets)
	c.BlockedArtists = slices.Clone(s.BlockedArtists)
	return c
}

// Portable is what a backup may hold: no account, no pairing secret, no add-on address and no folder of this computer.
func (s *Settings) Portable() Settings {
	c, blank := s.clone(), Defaults()
	c.TakeLocal(&blank)
	return c
}

// TakeLocal copies from from everything that belongs to this computer, so restoring a backup leaves it alone.
func (s *Settings) TakeLocal(from *Settings) {
	s.MCPControl, s.OpenAtLogin = from.MCPControl, from.OpenAtLogin
	s.PremiumOffered, s.AccountAudio, s.PreferSystemYtDlp = from.PremiumOffered, from.AccountAudio, from.PreferSystemYtDlp
	s.CacheDirectory, s.Recent = from.CacheDirectory, slices.Clone(from.Recent)
	s.Channel, s.AccountIndex, s.AccountEmail, s.SignInSource = from.Channel, from.AccountIndex, from.AccountEmail, from.SignInSource
	s.LastFMUser, s.LastFMPaused, s.ListenBrainzUser = from.LastFMUser, from.LastFMPaused, from.ListenBrainzUser
	s.UsagePing, s.UsagePingDetails, s.UsagePingSent, s.CrashReports = from.UsagePing, from.UsagePingDetails, from.UsagePingSent, from.CrashReports
	s.LANSync, s.DeviceID, s.DeviceName = from.LANSync, from.DeviceID, from.DeviceName
	s.PairedPeerID, s.PairedPeerName, s.PairToken = from.PairedPeerID, from.PairedPeerName, from.PairToken
	s.Addons, s.PreferredAddonID = slices.Clone(from.Addons), from.PreferredAddonID
}

// MaxEQPresetName is the longest name a saved equaliser preset can have.
const MaxEQPresetName = 40

const (
	eqPresetBandCount = 10
	eqPresetMaxGainDB = 12
)

// EQPreset is a named equaliser curve saved by the user.
type EQPreset struct {
	Name  string    `json:"name"`
	Bands []float64 `json:"bands"`
}

func cloneEQPresets(in []EQPreset) []EQPreset {
	if in == nil {
		return nil
	}
	out := make([]EQPreset, len(in))
	for i, preset := range in {
		out[i] = EQPreset{Name: preset.Name, Bands: slices.Clone(preset.Bands)}
	}
	return out
}

// cleanEQPresets keeps usable saved curves and drops malformed entries from
// hand-edited settings files.
func cleanEQPresets(in []EQPreset) []EQPreset {
	if len(in) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []EQPreset
	for _, preset := range in {
		name := strings.TrimSpace(preset.Name)
		if name == "" || len([]rune(name)) > MaxEQPresetName || len(preset.Bands) != eqPresetBandCount {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		bands := make([]float64, eqPresetBandCount)
		for i, gain := range preset.Bands {
			if math.IsNaN(gain) || math.IsInf(gain, 0) {
				gain = 0
			}
			bands[i] = min(max(gain, -eqPresetMaxGainDB), eqPresetMaxGainDB)
		}
		out = append(out, EQPreset{Name: name, Bands: bands})
	}
	return out
}

// Addon is an audio add-on server (Settings > Extensions, as in the Android app).
type Addon = extensions.Addon

// ExtensionAudio reports whether playback asks the enabled add-ons in Addons
// before YouTube. PreferredAddonID limits it to one of them (empty is
// Automatic). PreferAddons nil means on, the Android default.
func (s *Settings) ExtensionAudio() bool {
	return s.PreferAddons == nil || *s.PreferAddons
}

func (s *Settings) Theme(font string) m3.Config {
	seed := m3.DefaultSeed
	if parsed, ok := ParseSeed(s.Seed); ok {
		seed = parsed
	}
	mode := m3.System
	switch s.Mode {
	case "light":
		mode = m3.Light
	case "dark":
		mode = m3.Dark
	}
	style := m3.Style(s.Style)
	if style < 0 || int(style) >= len(m3.Styles()) {
		style = m3.TonalSpot
	}
	return m3.Config{Seed: seed, Mode: mode, Style: style, Font: font}
}

func (s *Settings) SetMode(mode m3.Mode) {
	s.Mode = strings.ToLower(mode.String())
}

func ParseSeed(text string) (ui.Color, bool) {
	digits, ok := strings.CutPrefix(text, "#")
	if !ok || len(digits) != 6 {
		return ui.Color{}, false
	}
	rgb, err := strconv.ParseUint(digits, 16, 32)
	if err != nil {
		return ui.Color{}, false
	}
	return ui.RGB(uint8(rgb>>16), uint8(rgb>>8), uint8(rgb)), true
}

func SeedHex(c ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func (s *Settings) Remember(query string) {
	query = strings.TrimSpace(query)
	if query == "" {
		return
	}
	s.Recent = slices.DeleteFunc(s.Recent, func(q string) bool { return strings.EqualFold(q, query) })
	s.Recent = append([]string{query}, s.Recent...)
	if len(s.Recent) > maxRecent {
		s.Recent = s.Recent[:maxRecent]
	}
}

const maxRecent = 8

// The steps of the lyrics text size around the normal one.
const (
	MinLyricsSize = -2
	MaxLyricsSize = 4
)

func (s *Settings) Forget(query string) {
	s.Recent = slices.DeleteFunc(s.Recent, func(q string) bool { return q == query })
}

func Load(path string) Settings {
	if path == "" {
		return Defaults()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("reading settings: %v", err)
		}
		return Defaults()
	}
	s, err := Parse(data)
	if err != nil {
		log.Printf("settings in %s are not readable, starting from the defaults: %v", path, err)
		return Defaults()
	}
	return s
}

func Parse(data []byte) (Settings, error) {
	defaults := Defaults()
	read := defaults
	if err := json.Unmarshal(data, &read); err != nil {
		return defaults, err
	}
	if len(read.Recent) > maxRecent {
		read.Recent = read.Recent[:maxRecent]
	}
	if read.Volume < 0 || read.Volume > 100 {
		read.Volume = defaults.Volume
	}
	read.CacheSongs = audio.ValidLimit(read.CacheSongs)
	read.LyricsSize = min(max(read.LyricsSize, MinLyricsSize), MaxLyricsSize)
	if _, ok := ParseSeed(read.Seed); !ok {
		read.Seed = defaults.Seed
	}
	if read.Mode == "" {
		read.Mode = defaults.Mode
	}
	if read.TrayMark != TrayMarkWordmark && read.TrayMark != TrayMarkOMark {
		read.TrayMark = defaults.TrayMark
	}
	read.Zoom = ClampZoom(read.Zoom)
	macOSPresentsPlaybackItself := runtime.GOOS == "darwin"
	if macOSPresentsPlaybackItself {
		read.NotifyTrack, read.ShowTray = false, false
	}
	read.CrossfadeSeconds = ClampCrossfade(read.CrossfadeSeconds)
	read.EQPresets = cleanEQPresets(read.EQPresets)
	return read, nil
}

func (s *Settings) save(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, data, 0o600)
}

const writeDelay = 400 * time.Millisecond

type Writer struct {
	Path string

	mu      sync.Mutex
	next    *Settings
	running bool
	done    chan struct{}
	flush   chan struct{}
}

func (w *Writer) Save(s *Settings) {
	if w.Path == "" {
		return
	}
	c := s.clone()
	w.mu.Lock()
	w.next = &c
	if w.running {
		w.mu.Unlock()
		return
	}
	w.running = true
	w.done = make(chan struct{})
	w.flush = make(chan struct{}, 1)
	done := w.done
	w.mu.Unlock()
	go w.drain(done)
}

func (w *Writer) drain(done chan struct{}) {
	defer close(done)
	for {
		w.mu.Lock()
		if w.next == nil {
			w.running = false
			w.mu.Unlock()
			return
		}
		flush := w.flush
		w.mu.Unlock()
		select {
		case <-time.After(writeDelay):
		case <-flush:
		}

		w.mu.Lock()
		s := w.next
		w.next = nil
		w.mu.Unlock()
		if err := s.save(w.Path); err != nil {
			log.Printf("saving settings: %v", err)
		}
	}
}

func (w *Writer) Pending() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.running
}

func (w *Writer) Wait() {
	w.mu.Lock()
	if !w.running {
		w.mu.Unlock()
		return
	}
	done := w.done
	select {
	case w.flush <- struct{}{}:
	default:
	}
	w.mu.Unlock()
	<-done
}

func ParseColors(data []byte) (*m3.Colors, error) {
	var file struct {
		Light, Dark map[string]string
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	if len(file.Light) == 0 && len(file.Dark) == 0 {
		return nil, errors.New("no colours: expected \"light\" or \"dark\" objects")
	}
	read := func(appearance string, in map[string]string) (map[string]ui.Color, error) {
		out := make(map[string]ui.Color, len(in))
		var scratch m3.Scheme
		for role, text := range in {
			if scratch.Role(role) == nil {
				return nil, fmt.Errorf("%s: %q is not a colour role", appearance, role)
			}
			colour, ok := ParseSeed(text)
			if !ok {
				return nil, fmt.Errorf("%s.%s: %q is not #rrggbb", appearance, role, text)
			}
			out[role] = colour
		}
		return out, nil
	}
	light, err := read("light", file.Light)
	if err != nil {
		return nil, err
	}
	dark, err := read("dark", file.Dark)
	if err != nil {
		return nil, err
	}
	return &m3.Colors{Light: light, Dark: dark}, nil
}

// AudioQuality is the streaming quality, the Android app's AudioQuality.
type AudioQuality string

const (
	QualityAuto     AudioQuality = "auto"
	QualityLow      AudioQuality = "low"
	QualityMedium   AudioQuality = "medium"
	QualityHigh     AudioQuality = "high"
	QualityLossless AudioQuality = "lossless"
	QualityOpus     AudioQuality = "opus"
)

// AudioQualities lists the choices in the Android app's order.
func AudioQualities() []AudioQuality {
	return []AudioQuality{QualityAuto, QualityLow, QualityMedium, QualityHigh, QualityLossless, QualityOpus}
}

// Valid returns q, or Auto for a value this version does not know.
func (q AudioQuality) Valid() AudioQuality {
	if slices.Contains(AudioQualities(), q) {
		return q
	}
	return QualityAuto
}

// Label and Detail are the texts the Android app shows for each choice.
func (q AudioQuality) Label() string {
	return map[AudioQuality]string{
		QualityAuto: "Auto", QualityLow: "Low", QualityMedium: "Medium",
		QualityHigh: "High", QualityLossless: "Lossless", QualityOpus: "Opus",
	}[q.Valid()]
}

func (q AudioQuality) Detail() string {
	return map[AudioQuality]string{
		QualityAuto:     "Best available",
		QualityLow:      "~64 kbps · data saver · 29 MB/hr",
		QualityMedium:   "Standard · ~160 kbps · 77 MB/hr",
		QualityHigh:     "Add-on high bitrate, YouTube fallback · 144 MB/hr",
		QualityLossless: "Add-ons bit-exact FLAC/ALAC, YouTube fallback · 300+ MB/hr",
		QualityOpus:     "Opus only · ~160 kbps · 77 MB/hr",
	}[q.Valid()]
}

// MaxKbps caps the YouTube stream; 0 means no cap.
func (q AudioQuality) MaxKbps() int {
	switch q.Valid() {
	case QualityLow:
		return 64
	case QualityMedium, QualityOpus:
		return 160
	}
	return 0
}

// OpusOnly asks YouTube for an Opus stream.
func (q AudioQuality) OpusOnly() bool { return q.Valid() == QualityOpus }

// PermitsAddons is true for the qualities that use add-ons even when
// "Prefer extension audio" is off, as on Android.
func (q AudioQuality) PermitsAddons() bool {
	switch q.Valid() {
	case QualityAuto, QualityHigh, QualityLossless:
		return true
	}
	return false
}

// YTDLPFormat is the yt-dlp format selector for this quality.
func (q AudioQuality) YTDLPFormat() string {
	switch q.Valid() {
	case QualityLow:
		return "bestaudio[abr<=64]/worstaudio"
	case QualityMedium:
		return "bestaudio[abr<=160]/bestaudio"
	case QualityOpus:
		return "bestaudio[acodec=opus][abr<=160]/bestaudio[acodec=opus]/bestaudio"
	}
	return "bestaudio"
}

// LoudnessPreset shifts playback level, the Android app's AudioLoudnessPreset.
type LoudnessPreset string

const (
	LoudnessQuiet      LoudnessPreset = "quiet"
	LoudnessNormal     LoudnessPreset = "normal"
	LoudnessLoud       LoudnessPreset = "loud"
	LoudnessAggressive LoudnessPreset = "aggressive"
)

func LoudnessPresets() []LoudnessPreset {
	return []LoudnessPreset{LoudnessQuiet, LoudnessNormal, LoudnessLoud, LoudnessAggressive}
}

func (p LoudnessPreset) Valid() LoudnessPreset {
	if slices.Contains(LoudnessPresets(), p) {
		return p
	}
	return LoudnessNormal
}

func (p LoudnessPreset) Label() string {
	return map[LoudnessPreset]string{
		LoudnessQuiet: "Quiet", LoudnessNormal: "Normal", LoudnessLoud: "Loud", LoudnessAggressive: "Aggressive",
	}[p.Valid()]
}

// GainDB is the Android gain offset (-600, 0, 300, 700 mB) in dB.
func (p LoudnessPreset) GainDB() float64 {
	return map[LoudnessPreset]float64{
		LoudnessQuiet: -6, LoudnessNormal: 0, LoudnessLoud: 3, LoudnessAggressive: 7,
	}[p.Valid()]
}
