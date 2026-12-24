package app

import (
	"context"
	"log"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
	"github.com/EchoMusicApp/Echo-Music/internal/ytdlp"
)

// A music video's picture plays without its sound beside the audio player,
// which stays in charge: the picture follows its position, pauses and speed.

const (
	// videoDrift is how far the picture may stray from the sound before it
	// is moved back, and videoSettle how long a move gets to take effect.
	videoDrift  = 700 * time.Millisecond
	videoSettle = 4 * time.Second
	// videoLoadLimit is how long a stream gets to show its first picture.
	videoLoadLimit = 20 * time.Second
	videoFormat    = "bestvideo[ext=mp4][vcodec^=avc1][height<=720]/best[ext=mp4][height<=720]"
)

type videoResolver func(ctx context.Context, videoID string) ([]string, error)

type videoState struct {
	id      string
	streams []string // still to try, the one playing first
	player  *ui.VideoPlayer
	load    task
	opened  time.Time
	moved   time.Time
	rate    float64
	shown   bool // by the frame being built
}

func resolveVideo(client *youtube.Client) videoResolver {
	return func(ctx context.Context, videoID string) ([]string, error) {
		streams, err := client.VideoStreams(ctx, videoID)
		if err == nil || ctx.Err() != nil {
			return streams, err
		}
		log.Printf("video: direct resolve failed video_id=%s, trying yt-dlp: %v", videoID, err)
		url, _, _, err := ytdlp.ResolveFormat(ctx, videoID, "", videoFormat)
		if err != nil {
			return nil, err
		}
		return []string{url}, nil
	}
}

func (v *videoState) closePlayer() {
	if v.player != nil {
		v.player.Close()
		v.player = nil
	}
}

func (v *videoState) reset() {
	v.load.stop()
	v.closePlayer()
	v.id, v.streams = "", nil
}

// wantsVideo reports whether the current track has a picture to show here.
// An add-on's audio may be another edit of the song, which the picture would
// not match, and a paired device playing leaves nothing to follow.
func (a *app) wantsVideo() bool {
	if a.videoSource == nil || !a.current.IsVideo() || a.playErr != "" {
		return false
	}
	if _, remote := a.activeLANPeer(); remote {
		return false
	}
	return a.playing.videoID != a.current.VideoID || a.playing.addon == ""
}

// currentVideo is the player of the current track's picture, nil until its
// stream is found. Call it while building the view.
func (a *app) currentVideo() *ui.VideoPlayer {
	v := &a.video
	if !a.wantsVideo() {
		v.reset()
		return nil
	}
	v.shown = true
	if v.id != a.current.VideoID {
		a.loadVideo(a.current.VideoID)
	}
	if v.player != nil {
		failed := v.player.Err()
		if failed == nil && !v.player.Ready() && time.Since(v.opened) > videoLoadLimit {
			failed = context.DeadlineExceeded
		}
		if failed != nil {
			log.Printf("video: stream did not play video_id=%s: %v", v.id, failed)
			v.closePlayer()
			v.streams = v.streams[1:]
			a.openVideo()
		}
	}
	if v.player != nil {
		a.followAudio()
	}
	return v.player
}

func (a *app) loadVideo(videoID string) {
	v := &a.video
	v.reset()
	v.id = videoID
	source := a.videoSource
	startTask(a, &v.load, time.Minute, func(ctx context.Context) ([]string, error) {
		return source(ctx, videoID)
	}, func(streams []string, err error) {
		if err != nil {
			// The cover stays; the track is not tried again while it plays.
			log.Printf("video: no stream video_id=%s: %v", videoID, err)
			return
		}
		v.streams = streams
		a.openVideo()
	})
}

func (a *app) openVideo() {
	v := &a.video
	for len(v.streams) > 0 {
		player, err := video.OpenURL(v.streams[0])
		if err != nil {
			log.Printf("video: cannot open video_id=%s: %v", v.id, err)
			v.streams = v.streams[1:]
			continue
		}
		// Silenced by volume, not SetMuted: a muted video stands still
		// when the desktop asks for less motion.
		player.SetVolume(0)
		player.Pause()
		v.player, v.opened, v.moved, v.rate = player, time.Now(), time.Time{}, 1
		return
	}
}

// followAudio keeps the picture with the sound. It changes the player only
// when something differs, as each change asks for another frame.
func (a *app) followAudio() {
	v := &a.video
	ours := !a.starting() && a.playing.videoID == v.id
	play := ours && a.player.Playing() && !a.player.Buffering()
	if !v.player.Ready() {
		// Let it load; it is moved into place once it has a picture.
		play = ours && a.player.Playing()
	}
	if speed := a.speedFor(a.current); speed != v.rate {
		v.rate = speed
		v.player.SetRate(speed)
	}
	if ours && v.player.Ready() {
		at := a.player.Position()
		length := v.player.Duration()
		inside := length <= 0 || at < length-videoDrift
		if inside && needsVideoSeek(v.player.Position(), at, time.Since(v.moved)) {
			v.player.Seek(at)
			v.moved = time.Now()
		}
		if !inside {
			play = false
		}
	}
	if play != v.player.Playing() {
		if play {
			v.player.Play()
		} else {
			v.player.Pause()
		}
	}
}

func needsVideoSeek(picture, sound, sinceMove time.Duration) bool {
	return sinceMove >= videoSettle && (picture-sound).Abs() > videoDrift
}

// videoFrameDone pauses a picture the frame just built did not show.
func (a *app) videoFrameDone() {
	v := &a.video
	if !v.shown && v.player != nil && v.player.Playing() {
		v.player.Pause()
	}
	if v.id != "" && v.id != a.current.VideoID {
		v.reset()
	}
	v.shown = false
}
