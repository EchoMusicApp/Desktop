package app

import (
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/audio"
	"github.com/EchoMusicApp/Echo-Music/internal/extensions"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
	"github.com/EchoMusicApp/Echo-Music/internal/ytdlp"
)

func resolveAudio(client *youtube.Client, auth *audioAuth, traces *resolveTraces) audio.Resolver {
	return func(ctx context.Context, videoID string) (string, time.Duration, error) {
		trace := resolveTrace{VideoID: videoID, Signed: false}
		started := time.Now()
		defer func() { trace.Elapsed = time.Since(started); traces.put(trace) }()
		quality := auth.audioQuality()
		if cookie := auth.get(); cookie != "" {
			trace.Source, trace.Signed = "yt-dlp", true
			url, total, run, err := ytdlp.ResolveFormat(ctx, videoID, cookie, quality.YTDLPFormat())
			trace.Run, trace.URL = run, url
			return url, total, err
		}
		url, total, err := client.AudioStreamAt(ctx, videoID, quality.MaxKbps(), quality.OpusOnly())
		if err == nil {
			trace.Source, trace.URL = "YouTube player request", url
			return url, total, nil
		}
		trace.DirectError = err.Error()
		if ctx.Err() != nil {
			return "", 0, err
		}
		log.Printf("playback: direct resolve failed video_id=%s, trying yt-dlp: %v", videoID, err)
		trace.Source = "yt-dlp"
		var run ytdlp.Run
		url, total, run, err = ytdlp.ResolveFormat(ctx, videoID, "", quality.YTDLPFormat())
		trace.Run, trace.URL = run, url
		return url, total, err
	}
}

// audioAuth is what the background resolver reads: the account cookie and
// the chosen streaming quality.
type audioAuth struct {
	mu      sync.Mutex
	cookie  string
	quality settings.AudioQuality
}

func (s *audioAuth) get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cookie
}

func (s *audioAuth) audioQuality() settings.AudioQuality {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quality.Valid()
}

func (s *audioAuth) set(cookie string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := s.cookie != cookie
	s.cookie = cookie
	return changed
}

func (s *audioAuth) setQuality(quality settings.AudioQuality) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := s.quality.Valid() != quality.Valid()
	s.quality = quality.Valid()
	return changed
}

func (a *app) syncAudioAuth() {
	cookie := ""
	if a.settings.AccountAudio && a.account.session != nil {
		cookie = a.account.session.cookie
	}
	cookieChanged := a.audioAuth.set(cookie)
	qualityChanged := a.audioAuth.setQuality(a.settings.AudioQuality)
	if cookieChanged || qualityChanged {
		a.streams.Reset()
	}
}

type resolveStep struct {
	stage  string
	result string
}

type resolvedAudio struct {
	url          string
	codec        string // shown on the player when "Show codec on player" is on
	addon        string // add-on that served the stream, for the playback details
	addonFormat  string
	addonQuality string
	origin       string // where the stream came from, for the playback details
	stages       []resolveStep
	resolvedIn   time.Duration
	total        time.Duration
	fromCache    bool
	playErr      error
	loudness     youtube.Loudness
	loudnessOK   bool
}

func (a *app) streamAudio(item youtube.MusicItem, startAt time.Duration, changed bool) {
	cache := a.currentAudioCache()
	accountProgress := a.signedIn()
	loudnessClient := a.loudnessClient(item.VideoID)
	known, knownOK := a.loudnessMap.Get(item.VideoID)
	volume, normalize, logarithmic := a.volume, a.settings.NormalizeLoudness, a.settings.LogVolume
	speed := a.speedFor(item)
	streams := a.streams
	local := a.downloaded(item.VideoID)
	addons := a.extensionSource()
	log.Printf("playback: resolving video_id=%s", item.VideoID)
	startTask(a, &a.stream, audio.ResolveTimeout, func(ctx context.Context) (resolvedAudio, error) {
		a.player.Stop()
		if err := a.player.SetSpeed(ctx, speed); err != nil {
			return resolvedAudio{}, err
		}
		var fresh youtube.Loudness
		var freshOK bool
		if loudnessClient != nil {
			wait, cancel := context.WithTimeout(ctx, loudnessWait)
			value, err := loudnessClient.Loudness(wait, item.VideoID)
			cancel()
			if err != nil {
				log.Printf("playback: loudness unavailable video_id=%s: %v", item.VideoID, err)
			} else {
				known, knownOK = value, true
				fresh, freshOK = value, true
			}
		}
		a.player.SetVolume(playbackVolume(volume, known.LoudnessDB, knownOK && normalize, logarithmic))
		found, err := findAudio(ctx, streams, item, local, cache, addons)
		found.loudness, found.loudnessOK = fresh, freshOK
		if err != nil || ctx.Err() != nil {
			return found, err
		}
		if accountProgress && item.IsEpisode() {
			startAt = max(startAt, episodeProgressPosition(item, found.total))
		}
		found.playErr = a.player.PlayAtContext(ctx, found.url, startAt, false)
		return found, nil
	}, func(found resolvedAudio, err error) {
		if found.loudnessOK {
			a.loudnessMap.Put(item.VideoID, found.loudness)
		}
		if err != nil {
			a.failPlayback(item, "audio resolution failed", err.Error())
			a.skipUnplayable(item)
			return
		}
		a.applyLoudness()
		if found.total > 0 {
			a.total = found.total
			a.refreshLyrics()
		}
		if found.playErr != nil {
			a.failPlayback(item, "player could not open", found.playErr.Error())
			a.skipUnplayable(item)
			return
		}
		log.Printf("playback: audio started video_id=%s from_cache=%t duration=%s", item.VideoID, found.fromCache, found.total)
		a.applySpeed()
		a.audioStarted(item, found, a.player.Position(), changed, cache)
		a.syncSystemMedia()
	})
}

func (a *app) audioStarted(item youtube.MusicItem, found resolvedAudio, position time.Duration, changed bool, cache *audio.Cache) {
	a.skipped = 0
	a.aiRefills = 0
	if changed {
		a.recordHistory(item)
		a.currentPlaylistID = ""
		a.currentPlaylistTitle = ""
	}
	if item.IsEpisode() {
		a.beginEpisodeProgress(item, position, found.total)
	} else if changed {
		a.reportPlayback(item)
	}
	a.recordPlayingSource(item, found)
	if !found.fromCache {
		cache.Add(item.VideoID, cacheSource(found.url))
	}
	a.warmNext()
}

// recordPlayingSource keeps the stream the player is actually on, with the
// pipeline that chose it: the codec chip and the playback details read it.
// Recovery calls it again with the stream it resolved, so they do not keep
// naming the broken one.
func (a *app) recordPlayingSource(item youtube.MusicItem, found resolvedAudio) {
	a.playing = playingAudio{
		videoID: item.VideoID, url: found.url, file: found.fromCache, codec: found.codec,
		addon: found.addon, addonFormat: found.addonFormat, addonQuality: found.addonQuality,
		origin: found.origin, stages: found.stages, resolvedIn: found.resolvedIn,
	}
}

const preloadLead = 20 * time.Second

const probeTimeout = 15 * time.Second

type preloadedAudio struct {
	id string
	resolvedAudio
}

func (a *app) following() (int, youtube.MusicItem, bool) {
	if a.repeat == repeatTrack {
		return -1, a.current, a.current.VideoID != ""
	}
	i, ok := a.queue.nextEligible(a.settings.AutoPlay, a.repeat, a.settings.AutoSkipDisliked)
	if !ok {
		return 0, youtube.MusicItem{}, false
	}
	return i, a.queue.at(i), true
}

func (a *app) syncPreload() {
	_, next, ok := a.following()
	if ok && a.settings.ExcludeAIGenerated && isMusicTrack(next) && a.aiDisclosure(next) != youtube.AINone {
		ok = false
	}
	if held := a.player.Preloaded(); held != "" && (!ok || held != next.VideoID) {
		a.player.CancelPreload()
		a.preloaded = preloadedAudio{}
	}
	if !ok || a.preload.busy() && a.preloadFor != next.VideoID {
		a.preload.stop()
	}
	speedChangesAtNext := ok && a.speedFor(next) != a.speedFor(a.current)
	if !ok || a.starting() || a.preload.busy() || a.preloadFailed == next.VideoID || speedChangesAtNext ||
		a.player.Preloaded() == next.VideoID || a.total <= 0 || !a.player.Playing() ||
		a.total-a.player.Position() > preloadLead {
		return
	}
	cache := a.currentAudioCache()
	local := a.downloaded(next.VideoID)
	addons := a.extensionSource()
	a.preloadFor = next.VideoID
	a.fetchLoudness(next, &a.preloadLoudnessLoad)
	startTask(a, &a.preload, audio.ResolveTimeout, func(ctx context.Context) (preloadedAudio, error) {
		found, err := findAudio(ctx, a.streams, next, local, cache, addons)
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return preloadedAudio{}, err
		}
		return preloadedAudio{next.VideoID, found}, a.player.PreloadContext(ctx, next.VideoID, found.url)
	}, func(found preloadedAudio, err error) {
		if err != nil {
			log.Printf("playback: could not preload video_id=%s: %v", next.VideoID, err)
			a.preloadFailed = next.VideoID
			return
		}
		log.Printf("playback: preloaded video_id=%s from_cache=%t", next.VideoID, found.fromCache)
		a.preloaded = found
	})
}

func (a *app) followed(tag string) {
	i, next, ok := a.following()
	if !ok || next.VideoID != tag || a.preloaded.id != tag {
		a.trackEnded()
		return
	}
	found := a.preloaded
	item := next
	if i >= 0 {
		item = a.queue.moveTo(i)
	}
	startAt, changed := a.enterTrack(item, true)
	a.applyLoudness()
	if found.total > 0 {
		a.total = found.total
	}
	if item.IsEpisode() {
		if a.signedIn() {
			startAt = max(startAt, episodeProgressPosition(item, found.total))
		}
		if startAt > 0 {
			a.seek(startAt)
		}
	}
	log.Printf("playback: audio followed on video_id=%s from_cache=%t duration=%s", item.VideoID, found.fromCache, found.total)
	a.audioStarted(item, found.resolvedAudio, startAt, changed, a.currentAudioCache())
	a.afterEnter(item, changed)
	a.syncSystemMedia()
}

func (a *app) failPlayback(item youtube.MusicItem, what, raw string) {
	log.Printf("playback: %s video_id=%s: %s", what, item.VideoID, raw)
	a.rawPlayErr, a.playErr = raw, playErrorMessage(raw)
	a.syncSystemMedia()
}

const (
	maxRecoveries   = 3
	recoveryHealthy = 10 * time.Second
	recoveryBackoff = 500 * time.Millisecond
	endOfTrackLead  = 3 * time.Second
)

func (a *app) atTrackEnd() bool {
	if a.total <= 0 || a.player.Paused() {
		return false
	}
	return a.total-a.player.Position() <= endOfTrackLead
}

func (a *app) recoverStream(failure string) bool {
	item := a.current
	if item.VideoID == "" || a.recoveries >= maxRecoveries {
		return false
	}
	a.recoveries++
	attempt := a.recoveries
	at := a.player.Position()
	if attempt == 1 {
		a.recoveredFrom = at
	}
	paused, bySleep := a.player.Paused(), a.suspendedWhilePlaying
	cache := a.currentAudioCache()
	local := a.downloaded(item.VideoID)
	addons := a.extensionSource()
	log.Printf("playback: stream broke off video_id=%s at=%s attempt=%d/%d: %s", item.VideoID, at.Round(time.Second), attempt, maxRecoveries, failure)
	a.fetchLoudness(item, &a.loudnessLoad)
	startTask(a, &a.stream, audio.ResolveTimeout+time.Duration(attempt)*recoveryBackoff, func(ctx context.Context) (resolvedAudio, error) {
		if err := a.sleep(ctx, time.Duration(attempt)*recoveryBackoff); err != nil {
			return resolvedAudio{}, err
		}
		a.streams.Forget(item.VideoID)
		found, err := findAudio(ctx, a.streams, item, local, cache, addons)
		if err != nil || ctx.Err() != nil {
			return found, err
		}
		found.playErr = a.player.PlayAtContext(ctx, found.url, at, paused)
		return found, nil
	}, func(found resolvedAudio, err error) {
		if a.current.VideoID != item.VideoID {
			return
		}
		if err == nil {
			err = found.playErr
		}
		if err != nil {
			log.Printf("playback: recovery failed video_id=%s attempt=%d/%d: %v", item.VideoID, attempt, maxRecoveries, err)
			if !a.recoverStream(err.Error()) {
				a.failPlayback(item, "recovery failed", err.Error())
				a.skipUnplayable(item)
			}
			return
		}
		a.applyLoudness()
		a.applySpeed()
		a.recordPlayingSource(item, found)
		if paused && bySleep && !a.suspendedWhilePlaying {
			a.player.Resume()
		}
		a.syncSystemMedia()
	})
	return true
}

func findAudio(ctx context.Context, streams *audio.URLs, item youtube.MusicItem, local string, cache *audio.Cache, addons extensionSource) (resolvedAudio, error) {
	started := time.Now()
	found := resolvedAudio{total: parseDuration(item.Duration)}
	step := func(stage, result string) {
		found.stages = append(found.stages, resolveStep{stage: stage, result: result})
	}
	finish := func(origin string) resolvedAudio {
		found.origin = origin
		found.resolvedIn = time.Since(started)
		return found
	}
	if local != "" {
		if _, err := os.Stat(local); err != nil {
			log.Printf("playback: downloaded audio unavailable video_id=%s: %v", item.VideoID, err)
			step("Download", "unavailable: "+err.Error())
			local = ""
		} else {
			step("Download", "found")
		}
	} else {
		step("Download", "not downloaded")
	}
	path, ok := local, local != ""
	if ok {
		log.Printf("playback: playing downloaded audio video_id=%s", item.VideoID)
	} else if path, ok = cache.Get(item.VideoID); ok {
		log.Printf("playback: audio cache hit video_id=%s", item.VideoID)
		step("Song cache", "hit")
	} else {
		step("Song cache", "miss")
	}
	if ok {
		found.url, found.fromCache, found.codec = path, true, fileCodec(path)
		if found.total <= 0 {
			probe, cancel := context.WithTimeout(ctx, probeTimeout)
			defer cancel()
			found.total = audio.Probe(probe, path)
		}
		if local != "" {
			return finish("Downloaded file"), nil
		}
		return finish("Song cache"), nil
	}
	if stream, ok := addons.resolve(ctx, item); ok {
		step("Add-ons", addonPipelineResult(stream))
		found.url, found.codec, found.addon = stream.URL, addonCodec(stream), stream.Addon
		found.addonFormat, found.addonQuality = strings.ToUpper(stream.Format), addonQualityLabel(stream)
		if found.total <= 0 && stream.DurationSec > 0 {
			found.total = time.Duration(stream.DurationSec) * time.Second
		}
		if found.total <= 0 {
			if _, ytTotal, ytErr := streams.Get(ctx, item.VideoID); ytErr == nil && ytTotal > 0 {
				found.total = ytTotal
			}
		}
		return finish("Add-on"), nil
	}
	switch {
	case len(addons.addons) == 0:
		step("Add-ons", "off")
	case !addons.usable(item):
		step("Add-ons", "not used for this item")
	default:
		step("Add-ons", "no match")
	}
	url, total, err := streams.Get(ctx, item.VideoID)
	found.url, found.codec = url, streamCodec(url)
	if total > 0 {
		found.total = total
	}
	if err != nil {
		step("YouTube", "failed: "+err.Error())
	} else {
		step("YouTube", "stream resolved")
	}
	return finish("YouTube"), err
}

// addonPipelineResult names the add-on and stream the playback pipeline chose.
func addonPipelineResult(stream extensions.Stream) string {
	result := stream.Addon
	if label := addonCodec(stream); label != "" {
		result += " — " + label
	}
	return result
}

// addonQualityLabel is the add-on's quality or audio quality, for the details.
func addonQualityLabel(stream extensions.Stream) string {
	if stream.AudioQuality != "" {
		return stream.AudioQuality
	}
	return stream.Quality
}

func (a *app) warmNext() {
	_, next, ok := a.following()
	if !ok {
		return
	}
	if a.settings.ExcludeAIGenerated && isMusicTrack(next) && a.aiDisclosure(next) != youtube.AINone {
		return
	}
	if next.VideoID == "" || next.VideoID == a.current.VideoID || a.isDownloaded(next.VideoID) {
		return
	}
	cache := a.currentAudioCache()
	if addons := a.extensionSource(); addons.usable(next) {
		// Warm the add-on stream instead of YouTube's: fetching YouTube's
		// audio into the song cache would compete with the add-on download,
		// and the next song would then play that copy, not the lossless one.
		a.run(func() {
			ctx, cancel := context.WithTimeout(context.Background(), addonBudget)
			defer cancel()
			addons.prefetch(ctx, next)
		})
		return
	}
	a.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), audio.ResolveTimeout)
		defer cancel()
		url, _, err := a.streams.Get(ctx, next.VideoID)
		if err != nil {
			log.Printf("playback: could not resolve next video_id=%s: %v", next.VideoID, err)
			return
		}
		if cache.Warmable() {
			cache.Add(next.VideoID, url)
		}
	})
}

func (a *app) offerPremium() {
	s := a.account.session
	if s == nil || a.settings.AccountAudio || a.settings.PremiumOffered {
		return
	}
	hasPremium := a.hasPremium
	spawn(a, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		premium, err := hasPremium(ctx, s.cookie)
		if err != nil {
			log.Printf("account: premium check failed: %v", err)
		}
		return premium
	}, func(premium bool) {
		if !premium || a.account.session != s || a.settings.AccountAudio || a.settings.PremiumOffered {
			return
		}
		a.settings.PremiumOffered = true
		a.saveSettings()
		a.notice, a.noticePremium = "YouTube Premium found. Play audio as your account for higher bitrate?", true
	})
}
