package app

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	sleepFade      = 3 * time.Second
	sleepFadeSteps = 30
)

var sleepMinutes = []int{5, 10, 15, 30, 45, 60, 90, 120}

type sleepTimer struct {
	at         time.Time
	endOfSong  bool
	wait, fade task
}

func (t *sleepTimer) on() bool { return t.endOfSong || !t.at.IsZero() || t.fade.busy() }

func (t *sleepTimer) label(now time.Time) string {
	switch {
	case t.fade.busy():
		return "Stopping now"
	case t.endOfSong:
		return "End of song"
	case t.at.IsZero():
		return "Off"
	}
	return strconv.Itoa(max(int((t.at.Sub(now)+time.Minute-1)/time.Minute), 1)) + " min"
}

func (a *app) cancelSleepTimer() {
	t := &a.sleepTimer
	t.wait.stop()
	if t.fade.busy() {
		t.fade.stop()
		a.applyLoudness()
	}
	t.at, t.endOfSong = time.Time{}, false
}

func (a *app) sleepAfter(minutes int) {
	a.cancelSleepTimer()
	delay := time.Duration(minutes) * time.Minute
	a.sleepTimer.at = time.Now().Add(delay)
	a.notice = fmt.Sprintf("Music stops in %d minutes", minutes)
	startTask(a, &a.sleepTimer.wait, noTimeout, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, a.sleep(ctx, delay)
	}, func(_ struct{}, err error) {
		if err == nil {
			a.fallAsleep()
		}
	})
}

func (a *app) sleepAtEndOfSong() {
	a.cancelSleepTimer()
	a.sleepTimer.endOfSong = true
	a.syncPreload()
	a.notice = "Music stops when this song ends"
}

const sleptNotice = "The sleep timer stopped the music"

func (a *app) fallAsleep() {
	a.sleepTimer.at = time.Time{}
	if _, remote := a.activeLANPeer(); remote {
		a.pause()
		a.notice = sleptNotice
		return
	}
	if a.starting() {
		a.stopAtQueueEnd()
		a.notice = sleptNotice
		return
	}
	if !a.player.Playing() {
		return
	}
	startProgress(a, &a.sleepTimer.fade, noTimeout, func(ctx context.Context, progress func(func())) (struct{}, error) {
		for step := sleepFadeSteps - 1; step >= 0; step-- {
			if err := a.sleep(ctx, sleepFade/sleepFadeSteps); err != nil {
				return struct{}{}, err
			}
			progress(func() { a.player.SetVolume(a.outputVolume() * float64(step) / sleepFadeSteps) })
		}
		return struct{}{}, nil
	}, func(_ struct{}, err error) {
		if err == nil {
			a.pauseLocal()
			a.notice = sleptNotice
		}
		a.applyLoudness()
	})
}

// sleepNow ends playback after the song when the timer asked for that.
func (a *app) sleepNow() bool {
	if !a.sleepTimer.endOfSong {
		return false
	}
	a.sleepTimer.endOfSong = false
	a.stopAtQueueEnd()
	a.notice = sleptNotice
	return true
}

func (a *app) sleepChoices(c *ui.Context, key string, open *bool) {
	if a.playerMenuBack(c, key, "Sleep timer") {
		a.nowPlaying.sleepChoices = false
	}
	t := &a.sleepTimer
	if t.on() && a.playerMenuChoice(c, "Turn off", false) {
		*open = false
		a.cancelSleepTimer()
		a.notice = "Sleep timer turned off"
	}
	for _, minutes := range sleepMinutes {
		if a.playerMenuChoice(c, strconv.Itoa(minutes)+" minutes", false) {
			*open = false
			a.sleepAfter(minutes)
		}
	}
	if a.lanActivePeerID == "" && a.playerMenuChoice(c, "End of this song", t.endOfSong) {
		*open = false
		a.sleepAtEndOfSong()
	}
}
