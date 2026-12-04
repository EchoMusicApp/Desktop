package app

import (
	"context"
	"log"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/canvas"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

// initCanvas wires the opt-in video backdrop cache beside the audio cache.
func (a *app) initCanvas(root string) {
	if root == "" {
		return
	}
	a.canvas = canvas.New(root+"/Echo Music Canvas Cache", a.canvasClient())
	a.canvas.CleanupStale()
}

func (a *app) canvasClient() *youtube.Client {
	return a.client()
}

// clearCanvas drops the looping video. The player is closed on the main
// thread so its frame decoder stops instead of competing with four stem
// players (or a stale clip from the previous song).
func (a *app) clearCanvas() {
	a.update(func() {
		if a.canvasPlayer != nil {
			a.canvasPlayer.Close()
		}
		a.canvasPlayer = nil
		a.canvasID = ""
	})
}

// loadCanvas prepares a muted looping clip from the song's official video.
// Nothing here touches the audio player or its stream resolver.
func (a *app) loadCanvas(item youtube.MusicItem) {
	if !a.settings.VideoCanvas || a.canvas == nil || item.VideoID == "" || item.IsEpisode() {
		a.clearCanvas()
		return
	}
	// Stems and the video beta are mutually exclusive: four synchronized
	// players and a frame decoder on the same UI thread make track changes
	// stutter. The canvas comes back when stem mode is switched off.
	if a.stemMixer != nil && a.stemMixer.Active() {
		a.clearCanvas()
		return
	}
	if a.canvasID == item.VideoID && a.canvasPlayer != nil {
		return
	}
	videoID := a.canvas.OfficialVideoID(context.Background(), item)
	if videoID == "" {
		a.clearCanvas()
		return
	}
	path, err := a.canvas.Ensure(context.Background(), videoID, parseDuration(item.Duration).Seconds())
	if err != nil {
		log.Printf("canvas: %s: %v", item.VideoID, err)
		a.clearCanvas()
		a.update(func() { a.notice = "Video canvas: " + err.Error() })
		return
	}
	data, err := a.canvas.Read(path)
	if err != nil {
		a.clearCanvas()
		return
	}
	decoder, err := ui.NewGIFDecoder(data)
	if err != nil {
		a.clearCanvas()
		return
	}
	player, err := ui.NewVideoPlayer(decoder)
	if err != nil {
		a.clearCanvas()
		return
	}
	player.SetLoop(true)
	a.update(func() {
		if a.canvasPlayer != nil {
			a.canvasPlayer.Close()
		}
		a.canvasPlayer = player
		a.canvasID = item.VideoID
	})
}

// canvasVisible reports whether a clip is ready for the current full-screen
// song. The clip only renders while audio is playing.
func (a *app) canvasVisible() bool {
	if !a.settings.VideoCanvas || a.canvasPlayer == nil ||
		a.canvasID != a.current.VideoID {
		return false
	}
	if a.stemMixer != nil && a.stemMixer.Active() {
		return false
	}
	return a.player.Playing()
}
