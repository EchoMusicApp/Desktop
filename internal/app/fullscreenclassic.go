package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

// The Classic theme's lyrics, on a screen wide enough, sit beside the song
// as a tablet's music app shows them: the song's artwork large down the
// left, fading into the screen, its title, where it is, its controls and
// volume over the foot of it, all in plain white, and the lyrics to the
// right; behind it all, the artwork again, blurred to a wash of its
// colors.

// fullScreenSplitWidth is how wide the full screen is at the least for the
// Classic lyrics to show beside the song.
const fullScreenSplitWidth = 860

var (
	fullScreenRewind  = m3svg("M11 18V6l-8.5 6 8.5 6zm.5-6l8.5 6V6l-8.5 6z")
	fullScreenForward = m3svg("M4 18l8.5-6L4 6v12zm9-12v12l8.5-6L13 6z")
)

func m3svg(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="` + path + `"/></svg>`))
}

// fullScreenSplits reports whether the full screen, w wide, shows the
// Classic lyrics beside the song.
func (a *app) fullScreenSplits(w float32) bool {
	l := &a.nowPlaying.lyrics
	theme := a.settings.FullScreenLyricsTheme
	themed := len(l.synced) > 0 && theme != "" && floatChosen(fullScreenThemes, theme).value == theme
	return a.fullScreen.lyricsMode && !themed && w >= fullScreenSplitWidth
}

// fullScreenSide is how wide the song's side is on a full screen w wide.
func fullScreenSide(w float32) float32 { return min(max(w*0.42, 380), 820) }

// fullScreenClassicBackdrop is the blurred wash of the artwork's colors
// behind the split Classic lyrics, and the artwork itself down the left,
// fading out to its right and toward its foot.
func (a *app) fullScreenClassicBackdrop(c *ui.Context, w, h float32) {
	black := ui.RGB(0, 0, 0)
	big := max(w, h) * 1.15
	// The artwork small and blurred: its colors, not its shapes, and little
	// to draw.
	ui.Box(c.Key("fs-backdrop")).Absolute().Left((w-big)/2).Top((h-big)/2).Size(big, big).ZIndex(-2).
		PassThrough().Blur(48).Children(func() {
		a.playerArtwork(&a.fullScreen.backdrop, c, a.current.Thumbnail, 96, big, 0)
	})
	ui.Box(c.Key("fs-backdrop-shade")).Absolute().Left(0).Top(0).Size(w, h).ZIndex(-2).PassThrough().
		Background(black.Alpha(0.42))
	side := fullScreenSide(w)
	art := min(side, h*0.86)
	ui.Box(c.Key("fs-art-fade")).Absolute().Left(0).Top(0).Size(side, art).ZIndex(-1).PassThrough().Clip().
		MaskLinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: black, At: 0}, {Color: black, At: 0.72}, {Color: ui.Transparent, At: 1},
		}}).Children(func() {
		ui.Box(c.Key("fs-art-fade-down")).Size(side, art).PassThrough().
			MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: black, At: 0}, {Color: black, At: 0.5}, {Color: ui.Transparent, At: 0.98},
			}}).Children(func() {
			a.playerArtworkRect(&a.fullScreen.cover, c, a.current.Thumbnail, 1024, side, art, 0)
		})
	})
}

// fullScreenNowPlaying is the song beside the Classic lyrics, over the
// foot of its artwork: its title and artist, where it is, its controls and
// its volume, in plain white.
func (a *app) fullScreenNowPlaying(c *ui.Context) {
	w, _ := c.Size()
	white := ui.RGB(255, 255, 255)
	side := fullScreenSide(w)
	ui.Column(c.Key("fs-now-playing")).Width(side).Shrink(0).FillHeight().Justify(ui.End).
		Padding(0, 56, 40, 56).Gap(8).Label("Now playing").Children(func() {
		ui.Column(c.Key("fs-now-title")).FillWidth().Gap(2).Children(func() {
			ui.Text(c.Key("title"), a.current.Title).FontSize(22).FontWeight(700).TextColor(white).SingleLine()
			if artist := shownArtist(a.current); artist != "" {
				ui.Text(c.Key("artist"), artist).FontSize(19).TextColor(white.Alpha(0.7)).SingleLine()
			}
		})
		a.fullScreenSeek(c)
		a.fullScreenPlainTransport(c)
		a.fullScreenVolume(c)
	})
}

// fullScreenBar is a thin white bar, filled as far as *value goes from lo
// to hi: a slider, which the pointer presses and drags along, the arrow
// keys, Home and End move, and assistive technology reads as one. It
// thickens under the pointer, while held and with the keyboard on it.
func fullScreenBar(c *ui.Context, key, label string, value *float64, lo, hi float64) ui.Element {
	white := ui.RGB(255, 255, 255)
	bar := ui.SliderBase(c.Key(key), value, lo, hi).FillWidth().Height(22).Cursor(ui.CursorPointer).Label(label)
	_, _, dragging := bar.Dragged()
	wide := dragging || bar.Pressed() || bar.Hovered() || bar.FocusVisible()
	thick := bar.AnimateTo("thick", pick[float32](wide, 10, 6),
		ui.Animation{Spring: ui.SpringOptions{Duration: 180 * time.Millisecond}})
	frac := float32(0)
	if hi > lo {
		frac = float32(min(max((*value-lo)/(hi-lo), 0), 1))
	}
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		track := ui.Rect{X: r.X, Y: r.Y + (r.H-thick)/2, W: r.W, H: thick}
		p.Fill(track, white.Alpha(0.28), thick/2)
		done := track
		done.W = track.W * frac
		p.Fill(done, white.Alpha(0.88), thick/2)
	})
	return bar
}

// fullScreenSeek is where the song is: a bar to seek along, how far it has
// played under its start and how long is left under its end. While it is
// dragged it holds where it is dragged to, and seeks there as it lets go,
// if the song and the device it was dragged on still play; a click or a
// key seeks at once.
func (a *app) fullScreenSeek(c *ui.Context) {
	fs := &a.fullScreen
	fs.seekDrawn = true
	white := ui.RGB(255, 255, 255)
	known := a.total > 0
	total, pos := a.total.Seconds(), &fs.seek
	if !known {
		var zero float64
		total, pos = 1, &zero
		fs.seeking = false
	} else if !fs.seeking {
		fs.seek = min(max(a.effectivePosition().Seconds(), 0), total)
	}
	ui.Column(c.Key("fs-seek-wrap")).FillWidth().Gap(0).Margin(8, 0, 0).Children(func() {
		bar := fullScreenBar(c, "fs-seek", "Position", pos, 0, total)
		changed := bar.Changed()
		was := fs.seeking
		_, _, dragging := bar.Dragged()
		fs.seeking = known && dragging
		switch {
		case fs.seeking && !was:
			fs.seekSong, fs.seekPeer = a.current.VideoID, a.playTarget()
		case !known || fs.seeking:
		case was && (fs.seekSong != a.current.VideoID || fs.seekPeer != a.playTarget()):
			// Another song, or device, came on while it was dragged: the place
			// was in the one before.
			fs.seek = min(max(a.effectivePosition().Seconds(), 0), total)
		case was || changed:
			a.scrub = fs.seek
			a.seek(time.Duration(fs.seek * float64(time.Second)))
		}
		played := time.Duration(*pos * float64(time.Second))
		ui.Row(c.Key("fs-seek-times")).FillWidth().Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c.Key("played"), clock(played)).FontSize(13).TextColor(white.Alpha(0.6)).FontFeatures("tnum")
			ui.Text(c.Key("left"), "-"+clock(max(a.total-played, 0))).FontSize(13).TextColor(white.Alpha(0.6)).FontFeatures("tnum")
		})
	})
}

// fullScreenPlainTransport is shuffle, back, play or pause, on and repeat
// as plain white glyphs, play and pause the largest.
func (a *app) fullScreenPlainTransport(c *ui.Context) {
	white := ui.RGB(255, 255, 255)
	button := func(key string, icon *ui.SVG, label string, size float32, color ui.Color) bool {
		return m3.IconButton(c, m3.IconButtonSpec{
			Icon: icon, Label: label, Key: key, Dimension: size, IconColor: color, Container: ui.Transparent,
		}).Clicked()
	}
	ui.Row(c.Key("fs-plain-transport")).FillWidth().Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
		if button("fs-shuffle", m3.IconShuffle, "Shuffle", 40, white.Alpha(pick[float32](a.shuffle, 1, 0.55))) {
			a.setShuffle(!a.shuffle)
		}
		if button("fs-previous", fullScreenRewind, "Previous", 64, white) {
			a.previous()
		}
		loading := a.loading()
		icon, label := m3.IconPlay, "Play"
		switch {
		case loading:
			label = "Loading"
		case a.effectivePlaying():
			icon, label = m3.IconPause, "Pause"
		}
		if button("fs-play-pause", icon, label, 80, white) {
			a.togglePlay()
		}
		if button("fs-next", fullScreenForward, "Next", 64, white) {
			a.advance()
		}
		repeat := m3.IconRepeat
		if a.repeat == repeatTrack {
			repeat = m3.IconRepeatOne
		}
		if button("fs-repeat", repeat, "Repeat", 40, white.Alpha(pick[float32](a.repeat != repeatOff, 1, 0.55))) {
			a.cycleRepeat()
		}
	})
}

// fullScreenVolume is the volume: a bar between a quiet and a loud speaker.
func (a *app) fullScreenVolume(c *ui.Context) {
	white := ui.RGB(255, 255, 255)
	ui.Row(c.Key("fs-volume")).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, m3.IconVolumeDown).FontSize(18).TextColor(white.Alpha(0.6)).Shrink(0)
		ui.Row(c.Key("fs-volume-bar")).Grow(1).MinWidth(0).Children(func() {
			a.nowPlaying.volumeDraft = a.volume
			bar := fullScreenBar(c, "fs-volume-slider", "Volume", &a.nowPlaying.volumeDraft, 0, 100)
			changed := bar.Changed()
			if changed {
				a.setVolume(a.nowPlaying.volumeDraft)
			}
			_, _, dragging := bar.Dragged()
			switch {
			case dragging || bar.Pressed():
				a.nowPlaying.volumeHeld = true
			case a.nowPlaying.volumeHeld:
				a.nowPlaying.volumeHeld = false
				a.saveSettings()
			case changed: // by the keyboard
				a.saveSettings()
			}
		})
		ui.Icon(c, m3.IconVolumeUp).FontSize(18).TextColor(white.Alpha(0.6)).Shrink(0)
	})
}
