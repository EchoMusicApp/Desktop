package app

import (
	"context"
	"errors"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/addonstream"
	"github.com/EchoMusicApp/Echo-Music/internal/extensions"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

// addonBudget bounds how long playback waits on add-ons before falling back
// to YouTube, so a slow server never eats the whole resolve timeout.
const addonBudget = 30 * time.Second

// highQualityGuideURL is the Android app's 320 kbps add-on setup guide.
const highQualityGuideURL = "https://320kbps.echomusic.fun"

// addonClient is shared by playback and the settings page; tests replace it.
var addonClient = extensions.NewClient()

// addonStreams downloads add-on audio and serves it to ffmpeg locally, the
// way ExoPlayer buffers it on Android (see internal/addonstream). It starts
// on first use.
var (
	addonStreamsStarted atomic.Bool
	addonStreamsOnce    sync.Once
	addonStreamsProxy   *addonstream.Proxy
	addonStreamsErr     error
)

func addonStreams() (*addonstream.Proxy, error) {
	addonStreamsOnce.Do(func() {
		addonStreamsStarted.Store(true)
		addonStreamsProxy, addonStreamsErr = addonstream.New(os.TempDir(), nil)
	})
	return addonStreamsProxy, addonStreamsErr
}

// resetAddonStreams stops the shared proxy and forgets it. Tests use it so
// one test's downloads do not carry into the next.
func resetAddonStreams() {
	if addonStreamsStarted.Load() {
		if proxy, err := addonStreams(); err == nil {
			proxy.Close()
		}
	}
	addonStreamsOnce = sync.Once{}
	addonStreamsProxy, addonStreamsErr = nil, nil
	addonStreamsStarted.Store(false)
}

// closeAddonStreams stops the downloads and removes their files on quit.
func closeAddonStreams() {
	if !addonStreamsStarted.Load() {
		return
	}
	if proxy, err := addonStreams(); err == nil {
		proxy.Close()
	}
}

// cacheSource is the address the song cache copies a song from. An add-on
// song comes from the local stream cache, marked as a background copy so it
// never keeps a skipped song downloading.
func cacheSource(url string) string {
	if strings.HasPrefix(url, "http://127.0.0.1:") {
		return addonstream.BackgroundCopy(url)
	}
	return url
}

// addonContentType is the MIME type for an add-on's stream format.
func addonContentType(format string) string {
	switch strings.ToLower(format) {
	case "flac":
		return "audio/flac"
	case "mp3":
		return "audio/mpeg"
	case "m4a", "mp4", "aac", "alac":
		return "audio/mp4"
	case "ogg", "opus", "vorbis":
		return "audio/ogg"
	case "wav":
		return "audio/wav"
	}
	return ""
}

// addonsState is the Extensions page's form state.
type addonsState struct {
	urlInput  string
	nameInput string
	err       string
	adding    task
}

// extensionSource is what playback needs to ask add-ons for a song. It is a
// copy taken on the UI thread, because resolving runs in the background.
type extensionSource struct {
	addons    []extensions.Addon
	preferred string
}

// addonsAllowed is the Android app's rule: add-ons are asked when "Prefer
// extension audio" is on, or the audio quality is one that uses them
// (Auto, High, Lossless).
func (a *app) addonsAllowed() bool {
	return a.settings.ExtensionAudio() || a.settings.AudioQuality.PermitsAddons()
}

func (a *app) extensionSource() extensionSource {
	if !a.addonsAllowed() || !extensions.Enabled(a.settings.Addons) {
		return extensionSource{}
	}
	return extensionSource{addons: slices.Clone(a.settings.Addons), preferred: a.settings.PreferredAddonID}
}

// usable reports whether item can come from the add-ons at all.
func (e extensionSource) usable(item youtube.MusicItem) bool {
	return len(e.addons) > 0 && !item.IsEpisode() && strings.TrimSpace(item.Title) != "" && itemArtist(item) != ""
}

func itemArtist(item youtube.MusicItem) string {
	artist := item.Artists
	if artist == "" {
		artist = item.Artist
	}
	return strings.TrimSpace(strings.ReplaceAll(artist, " - Topic", ""))
}

// addonLookups remembers which add-on stream answered for a song, so playing
// it again, or the next song warmed up beforehand, skips the add-on search.
var addonLookups = struct {
	sync.Mutex
	streams map[string]addonLookup
}{streams: map[string]addonLookup{}}

type addonLookup struct {
	stream extensions.Stream
	at     time.Time
}

const addonLookupTTL = 15 * time.Minute

// lookup finds item on the add-ons, using a recent answer when there is one.
func (e extensionSource) lookup(ctx context.Context, item youtube.MusicItem) (extensions.Stream, bool) {
	key := e.preferred + "/" + item.VideoID
	addonLookups.Lock()
	cached, ok := addonLookups.streams[key]
	addonLookups.Unlock()
	if ok && time.Since(cached.at) < addonLookupTTL {
		return cached.stream, true
	}
	ctx, cancel := context.WithTimeout(ctx, addonBudget)
	defer cancel()
	stream, err := addonClient.Resolve(ctx, e.addons, e.preferred, item.Title, itemArtist(item), parseDuration(item.Duration))
	if err != nil {
		if !errors.Is(err, extensions.ErrNoMatch) {
			log.Printf("playback: add-ons failed video_id=%s: %v", item.VideoID, err)
		}
		return extensions.Stream{}, false
	}
	addonLookups.Lock()
	if len(addonLookups.streams) > 200 {
		addonLookups.streams = map[string]addonLookup{}
	}
	addonLookups.streams[key] = addonLookup{stream, time.Now()}
	addonLookups.Unlock()
	return stream, true
}

// forgetLookup drops a remembered answer that stopped working.
func forgetLookup(videoID string) {
	addonLookups.Lock()
	defer addonLookups.Unlock()
	for key := range addonLookups.streams {
		if strings.HasSuffix(key, "/"+videoID) {
			delete(addonLookups.streams, key)
		}
	}
}

// resolve asks the add-ons for item, the way the Android app does before
// YouTube, and returns a stream served by the local stream cache.
func (e extensionSource) resolve(ctx context.Context, item youtube.MusicItem) (extensions.Stream, bool) {
	if !e.usable(item) {
		return extensions.Stream{}, false
	}
	proxy, proxyErr := addonStreams()
	if proxyErr == nil && proxy.Failed(item.VideoID) {
		log.Printf("playback: add-on could not deliver video_id=%s recently, using YouTube", item.VideoID)
		forgetLookup(item.VideoID)
		return extensions.Stream{}, false
	}
	stream, ok := e.lookup(ctx, item)
	if !ok {
		log.Printf("playback: no add-on stream video_id=%s, using YouTube", item.VideoID)
		return extensions.Stream{}, false
	}
	log.Printf("playback: add-on %q stream video_id=%s format=%s quality=%s", stream.Addon, item.VideoID, stream.Format, stream.Quality)
	if proxyErr != nil {
		log.Printf("playback: add-on streams play directly: %v", proxyErr)
		return stream, true
	}
	local, err := proxy.Open(item.VideoID, stream.URL, addonContentType(stream.Format))
	if err != nil {
		log.Printf("playback: add-on stream plays directly video_id=%s: %v", item.VideoID, err)
		return stream, true
	}
	stream.URL = local
	return stream, true
}

// prefetch looks up the next song and fetches the start of its add-on
// stream while the current song plays, so it starts at once.
func (e extensionSource) prefetch(ctx context.Context, item youtube.MusicItem) {
	if !e.usable(item) {
		return
	}
	proxy, err := addonStreams()
	if err != nil || proxy.Failed(item.VideoID) {
		return
	}
	if stream, ok := e.lookup(ctx, item); ok {
		log.Printf("playback: warming add-on stream for next video_id=%s", item.VideoID)
		proxy.Prefetch(item.VideoID, stream.URL, addonContentType(stream.Format))
	}
}

func (a *app) extensionsCards(c *ui.Context) {
	a.addonPriorityCard(c)
	a.addonSourceCard(c)
	a.installedAddonsCard(c)
	a.addAddonCard(c)
}

func (a *app) addonPriorityCard(c *ui.Context) {
	a.settingsCard(c, "Playback priority", m3.IconQueue, func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Prefer extension audio", "Search your add-ons before YouTube Music. Songs no add-on has still play from YouTube. At Auto, High and Lossless quality add-ons are used even when this is off, as on Android.").Grow(1)
			on := a.settings.ExtensionAudio()
			if m3.Switch(c, &on, "Prefer extension audio").Changed() {
				a.settings.PreferAddons = &on
				a.saveSettings()
			}
		})
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "High quality (320 kbps) music", "Visit 320kbps.echomusic.fun for the setup guide.").Grow(1)
			if m3.Button(c, m3.ButtonSpec{Label: "Open guide", Icon: m3.IconOpenInNew, Kind: m3.Outlined, Size: m3.Small40, Key: "addon-guide"}).Clicked() {
				if err := a.openURL(highQualityGuideURL); err != nil {
					a.addons.err = "Could not open the browser: " + firstLine(err.Error())
				}
			}
		})
	})
}

func (a *app) addonSourceCard(c *ui.Context) {
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "Audio source", m3.IconHeadphones, func() {
		settingLabel(c, "Preferred extension", "Automatic tries every enabled add-on in order. Pick one to use only that add-on.")
		var enabled []extensions.Addon
		for _, addon := range a.settings.Addons {
			if addon.Enabled {
				enabled = append(enabled, addon)
			}
		}
		if len(enabled) == 0 {
			m3.Text(c, m3.BodyMedium, "Turn on an add-on below to choose it here.").TextColor(sc.OnSurfaceVariant)
			return
		}
		preferred := a.settings.PreferredAddonID
		if !slices.ContainsFunc(enabled, func(addon extensions.Addon) bool { return addon.ID == preferred }) {
			preferred = ""
		}
		ui.Row(c).Gap(8).Wrap().Children(func() {
			choice := func(label, id string) {
				if m3.Button(c, m3.ButtonSpec{
					Label: label, Kind: m3.Tonal, Size: m3.ExtraSmall32,
					Toggle: true, Selected: preferred == id, Key: "addon-source-" + id,
				}).Clicked() {
					a.settings.PreferredAddonID = id
					a.saveSettings()
				}
			}
			choice("Automatic", "")
			for _, addon := range enabled {
				choice(addon.Name, addon.ID)
			}
		})
	})
}

func (a *app) installedAddonsCard(c *ui.Context) {
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "Installed add-ons", m3.IconExtension, func() {
		if len(a.settings.Addons) == 0 {
			m3.Text(c, m3.BodyMedium, "No add-ons yet. Add a server below, for example your lossless-extension deployment.").TextColor(sc.OnSurfaceVariant)
			return
		}
		remove := -1
		for i := range a.settings.Addons {
			addon := &a.settings.Addons[i]
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Gap(2).MinWidth(0).Grow(1).Children(func() {
					m3.EmphasizedText(c, m3.BodyLarge, addon.Name).TextColor(sc.OnSurface).SingleLine()
					m3.Text(c, m3.BodySmall, addon.URL).TextColor(sc.OnSurfaceVariant).SingleLine()
				})
				on := addon.Enabled
				if m3.Switch(c, &on, "Use "+addon.Name).Changed() {
					addon.Enabled = on
					a.saveSettings()
				}
				if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconDelete, Label: "Remove " + addon.Name, Kind: m3.StandardIcon, Size: m3.Small40, Key: "addon-remove-" + addon.ID}).Clicked() {
					remove = i
				}
			})
		}
		if remove >= 0 {
			if a.settings.Addons[remove].ID == a.settings.PreferredAddonID {
				a.settings.PreferredAddonID = ""
			}
			a.settings.Addons = slices.Delete(a.settings.Addons, remove, remove+1)
			a.saveSettings()
		}
	})
}

func (a *app) addAddonCard(c *ui.Context) {
	s := &a.addons
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "Add new", m3.IconAdd, func() {
		settingLabel(c, "Add custom server", "Paste the add-on's address. Its name is read from its manifest.json unless you type one.")
		ui.Column(c).Gap(8).Children(func() {
			ui.TextInputBase(c.Key("addon-url"), &s.urlInput).
				FillWidth().Height(44).Padding(10, 12).Radius(m3.Medium).Background(sc.SurfaceContainerHigh).
				TextColor(sc.OnSurface).FontSize(14).Label("Add-on URL").Placeholder("https://your-addon.example.workers.dev").
				OnSubmit(a.addAddon)
			ui.TextInputBase(c.Key("addon-name"), &s.nameInput).
				FillWidth().Height(44).Padding(10, 12).Radius(m3.Medium).Background(sc.SurfaceContainerHigh).
				TextColor(sc.OnSurface).FontSize(14).Label("Name (optional)").Placeholder("Name (optional)").
				OnSubmit(a.addAddon)
		})
		if s.err != "" {
			m3.Text(c, m3.BodyMedium, s.err).TextColor(sc.Error).MaxLines(3)
		}
		ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if s.adding.busy() {
				m3.LoadingIndicator(c, 32, false)
			}
			if m3.Button(c, m3.ButtonSpec{Label: "Add add-on", Icon: m3.IconAdd, Kind: m3.Filled, Size: m3.Small40, Disabled: s.adding.busy(), Key: "addon-add"}).Clicked() {
				a.addAddon()
			}
		})
	})
}

// addAddon checks the typed address, reads the add-on's name from its
// manifest when none was typed, and saves it switched on.
func (a *app) addAddon() {
	s := &a.addons
	if s.adding.busy() {
		return
	}
	base := extensions.SanitizeURL(s.urlInput)
	if strings.TrimSpace(s.urlInput) == "" || !extensions.ValidURL(base) {
		s.err = "Enter the add-on's web address, such as https://your-addon.example.workers.dev."
		return
	}
	if slices.ContainsFunc(a.settings.Addons, func(addon extensions.Addon) bool { return addon.URL == base }) {
		s.err = "That add-on is already installed."
		return
	}
	s.err = ""
	name := strings.TrimSpace(s.nameInput)
	startTask(a, &s.adding, 20*time.Second, func(ctx context.Context) (string, error) {
		if name != "" {
			return name, nil
		}
		return addonClient.FetchName(ctx, base)
	}, func(fetched string, err error) {
		if err != nil {
			log.Printf("extensions: no manifest name for %s: %v", base, err)
			fetched = "Custom Addon"
		}
		if slices.ContainsFunc(a.settings.Addons, func(addon extensions.Addon) bool { return addon.URL == base }) {
			return
		}
		a.settings.Addons = append(a.settings.Addons, extensions.Addon{
			ID: "addon-" + strconv.FormatInt(time.Now().UnixNano(), 36), Name: fetched, URL: base, Enabled: true,
		})
		s.urlInput, s.nameInput = "", ""
		a.saveSettings()
	})
}
