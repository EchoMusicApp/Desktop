package app

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/autotools"
	"github.com/EchoMusicApp/Echo-Music/internal/proc"
)

const toolsWaitLimit = 90 * time.Second

// setupMediaTools downloads ffmpeg, yt-dlp and the JS runtime once when they
// are not already on PATH, so playback works out of the box in minimal builds.
func (a *app) setupMediaTools() {
	if a.toolsReady == nil {
		a.toolsReady = make(chan struct{})
	}
	root := a.stemsCacheRoot()
	if root == "" {
		a.signalToolsReady()
		return
	}
	dir := filepath.Join(root, "Echo Music Tools")
	a.run(func() {
		defer a.signalToolsReady()
		err := autotools.Ensure(context.Background(), dir, func(text string) {
			a.update(func() { a.toolsStatus = text })
		})
		a.update(func() {
			if err != nil {
				a.notice = "Media tools setup: " + err.Error()
				a.toolsStatus = ""
				return
			}
			a.toolsStatus = ""
		})
	})
}

func (a *app) signalToolsReady() {
	if a.toolsReady == nil {
		return
	}
	select {
	case <-a.toolsReady:
	default:
		close(a.toolsReady)
	}
}

// waitForTools keeps the first playback attempt from failing while ffmpeg or
// yt-dlp are still being downloaded on a fresh install.
func (a *app) waitForTools(ctx context.Context) error {
	// Already installed (possibly by an earlier launch): no need to wait
	// for the setup goroutine to report back.
	if _, err := proc.Tool("yt-dlp"); err == nil {
		return nil
	}
	if a.toolsReady == nil {
		return nil
	}
	select {
	case <-a.toolsReady:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(toolsWaitLimit):
		return errors.New("media tools are still being prepared; try playing again in a moment")
	}
}
