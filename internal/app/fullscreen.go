package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

type fullScreenState struct {
	open         bool
	lyricsMode   bool
	cover        coverState
	backdrop     coverState // the Classic lyrics' blurred artwork
	lyricsScroll ui.ScrollState
	followed     int
	center       bool
	artColor     ui.Color
	artColorFor  string
	artColorOK   bool
	// themeMenu is whether the menu of lyrics themes is open; sky is the
	// playing song's constellations.
	themeMenu bool
	sky       *starSky
	pinnedSky *starSky // the floating lyrics' smaller constellations
	// fish and pinnedFish are the song's page for the Fisheye theme, full
	// screen and in the floating lyrics.
	fish, pinnedFish *fishPage
	// split is whether the Classic lyrics show beside the song, its controls
	// with it, rather than at the bottom.
	split bool
	// controls is whether the playback controls show: only while the
	// pointer is near them, at the bottom of the screen, or the keyboard is
	// on them; focusIn is whether it was in them last frame.
	controls, focusIn bool
	// seek is the Classic seek bar's place while it is dragged, seeking
	// whether it is, and seekSong and seekPeer the song and device it was
	// dragged on, which must still be playing for it to seek on release.
	seek               float64
	seeking            bool
	seekSong, seekPeer string
	// seekDrawn is whether the Classic seek bar was drawn this frame: one
	// gone from sight ends its drag, seeking nowhere.
	seekDrawn bool
	// code is the Code theme's rows of the song, made once for its lyrics.
	code *codeCache
}

// loadFullScreenLyrics keeps the full-screen lyrics view on the track that
// is playing. loadPanel only covers the side panel, mini player and notch,
// so without this the view kept waiting on the previous track's lyrics
// after a track change.
func (a *app) loadFullScreenLyrics(changed bool) {
	if !a.fullScreen.open || !a.fullScreen.lyricsMode {
		return
	}
	if changed {
		a.fullScreen.followed = -1
		a.fullScreen.center = true
	}
	a.loadLyrics()
}

// fullScreenControlsZone is how near the bottom of the full screen, in
// DIPs, the pointer brings up the playback controls.
const fullScreenControlsZone = 190

func (a *app) openFullScreen() {
	a.fullScreen.open = true
	a.fullScreen.followed = -1
	a.fullScreen.center = true
	a.loadLyrics()
	if a.desktop != nil && a.desktop.win != nil && !a.desktop.win.IsFullScreen() {
		a.desktop.win.SetFullScreen(true)
	}
}

func (a *app) closeFullScreen() {
	a.fullScreen.open = false
	a.fullScreen.seeking = false // a drag on the Classic bar ends, seeking nowhere
	a.endScrubBy("full-screen")
	if a.nowPlaying.volumeHeld { // a volume dragged as it closes is kept
		a.nowPlaying.volumeHeld = false
		a.saveSettings()
	}
	if a.desktop != nil && a.desktop.win != nil && a.desktop.win.IsFullScreen() {
		a.desktop.win.SetFullScreen(false)
	}
}

func (a *app) fullScreenArtSeed(fallback ui.Color) ui.Color {
	fs := &a.fullScreen
	art := a.current.Thumbnail
	if art != "" && art != fs.artColorFor {
		if colour, has, ready := a.thumbs.Colour(art); ready {
			fs.artColorFor = art
			fs.artColorOK = has
			if has {
				fs.artColor = colour
			}
		}
	}
	if fs.artColorOK && fs.artColorFor == art {
		return fs.artColor
	}
	if a.theme.dynamicOK {
		return a.theme.dynamic
	}
	return fallback
}

func (a *app) fullScreenView(c *ui.Context) {
	base := a.resolveTheme(c)
	seed := a.fullScreenArtSeed(base.Seed)
	fsTheme := m3.New(m3.Config{Seed: seed, Mode: m3.Dark, Style: m3.Vibrant, Font: base.Font}, true)
	m3.Provide(c, fsTheme)
	sc := fsTheme.Scheme
	if fs := &a.fullScreen; !fs.seekDrawn {
		fs.seeking = false
	} else {
		fs.seekDrawn = false
	}

	if c.Shortcut(0, ui.KeyEscape) {
		a.closeFullScreen()
		return
	}

	// The Constellation theme's lyrics are stars in a night sky.
	starry := a.fullScreen.lyricsMode && a.settings.FullScreenLyricsTheme == "constellation"
	// The Code theme's, code in a dark editor lit blue and red.
	coded := a.fullScreen.lyricsMode && a.settings.FullScreenLyricsTheme == "code"
	var voice float32
	if starry {
		voice = a.fullScreenVoice()
	}
	// The split Classic lyrics' background is their artwork, blurred.
	fw, fh := c.Size()
	classic := a.fullScreenSplits(fw)
	root := ui.Column(c.Key("fullscreen-player")).Absolute().Fill().
		Background(pick(starry, ui.RGB(3, 3, 6), ui.RGB(10, 10, 14))).Label("Full screen player")
	root.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		switch {
		case classic:
			return
		case coded: // still: drawn again only as the page changes
			drawCodeBackdrop(p, r)
			return
		}
		p.AnimationFrameRate(30)
		if starry {
			drawNightSky(p, r, sc.Primary, voice)
			return
		}
		t := float64(p.Now().UnixNano()) / 1e9
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{
				X: float32(0.28 + 0.16*math.Sin(t*0.26)),
				Y: float32(0.30 + 0.12*math.Cos(t*0.21)),
			},
			Radius: max(r.W, r.H) * 0.65,
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: sc.Primary.Alpha(0.32), At: 0},
				{Color: sc.Primary.Alpha(0.12), At: 0.45},
				{Color: ui.Transparent, At: 1},
			},
		}, 0)
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{
				X: float32(0.72 + 0.16*math.Cos(t*0.22)),
				Y: float32(0.68 + 0.12*math.Sin(t*0.25)),
			},
			Radius: max(r.W, r.H) * 0.60,
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: sc.Tertiary.Alpha(0.26), At: 0},
				{Color: sc.Tertiary.Alpha(0.10), At: 0.48},
				{Color: ui.Transparent, At: 1},
			},
		}, 0)
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{
				X: float32(0.50 + 0.18*math.Sin(t*0.19+1.1)),
				Y: float32(0.45 + 0.14*math.Cos(t*0.24+0.7)),
			},
			Radius: max(r.W, r.H) * 0.55,
			Oklab:  true,
			Stops: []ui.GradientStop{
				{Color: sc.Secondary.Alpha(0.20), At: 0},
				{Color: ui.Transparent, At: 1},
			},
		}, 0)
	})

	root.Children(func() {
		if classic {
			a.fullScreenClassicBackdrop(c, fw, fh)
		}
		ui.Row(c.Key("fs-topbar")).FillWidth().Padding(20, 28, 8).Justify(ui.SpaceBetween).AlignItems(ui.Center).Shrink(0).Children(func() {
			if m3.IconButton(c, m3.IconButtonSpec{
				Icon: m3.IconFullscreenExit, Label: "Exit full screen", Kind: m3.TonalIcon, Size: m3.Small40, Key: "fs-exit",
				Container: ui.RGB(255, 255, 255).Alpha(0.10),
			}).Clicked() {
				a.closeFullScreen()
			}
			picked := 0
			if a.fullScreen.lyricsMode {
				picked = 1
			}
			ui.Row(c.Key("fs-modes")).Gap(12).AlignItems(ui.Center).Children(func() {
				if a.fullScreen.lyricsMode {
					a.fullScreenThemePicker(c)
				}
				if m3.ButtonGroup(c, "fs-mode", &picked, []string{"Music art", "Lyrics"}, nil) {
					a.fullScreen.lyricsMode = picked == 1
					if a.fullScreen.lyricsMode {
						a.fullScreen.followed = -1
						a.fullScreen.center = true
						a.loadLyrics()
					}
				}
			})
		})

		fs := &a.fullScreen
		fs.split = false // the split Classic lyrics, drawn now, say so
		if fs.lyricsMode {
			a.fullScreenLyrics(c)
		} else {
			a.fullScreenArt(c)
		}
		// The controls come up only while the pointer is near the bottom,
		// while the song is being seeked, or for the keyboard: a stop just
		// before them in the Tab order brings them up, and they stay while
		// the focus is in them. Otherwise they are not there. Beside the
		// split Classic lyrics the song has its own.
		_, py, over := root.PointerPosition()
		_, h := c.Size()
		stop := ui.Box(c.Key("fs-controls-stop")).Absolute().Left(0).Bottom(0).Size(1, 1).Focusable().
			Role(ui.RoleButton).Label("Show playback controls").PassThrough()
		keyed := stop.Focused() || fs.focusIn
		fs.controls = !fs.split && (over && py > h-fullScreenControlsZone || a.scrubbing || keyed)
		// Tab from the stop goes into the controls: they stay for it to come.
		fs.focusIn = stop.Focused()
		if fs.controls {
			fs.focusIn = a.fullScreenControls(c).FocusWithin() || fs.focusIn
		} else {
			// Gone, as beside the split Classic lyrics: a drag on their bar
			// ends, seeking nowhere.
			a.endScrubBy("full-screen")
		}
	})
}

// fullScreenControls are the full screen's playback controls, over the
// bottom of the music art or the lyrics in every theme: where the song
// is, to seek, and play, pause and skip. They rise and fade in as they
// come, and sink and fade as they go, over a shade for them to read on.
func (a *app) fullScreenControls(c *ui.Context) ui.Element {
	return ui.Column(c.Key("fs-controls")).Absolute().Left(0).Right(0).Bottom(0).AlignItems(ui.Center).
		Padding(56, 28, 22).Label("Playback controls").
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{Angle: 180, Oklab: true, Stops: []ui.GradientStop{
				{Color: ui.Transparent, At: 0}, {Color: ui.RGB(0, 0, 0).Alpha(0.55), At: 1},
			}}, 0)
		}).
		Transition(ui.ElementTransition{
			Duration: 220 * time.Millisecond, Ease: ui.EaseOut,
			Enter: &ui.Motion{Y: 28}, Exit: &ui.Motion{Y: 28}, ExitDuration: 260 * time.Millisecond,
		}).Children(func() {
		ui.Column(c.Key("fs-controls-body")).FillWidth().MaxWidth(640).Gap(6).Children(func() {
			a.scrubber(c, "full-screen")
			a.transport(c, 56, 12)
		})
	})
}

// fullScreenArt is the full screen's music art mode: the song's artwork,
// its title and artist.
func (a *app) fullScreenArt(c *ui.Context) {
	w, h := c.Size()
	ui.Column(c.Key("fs-art-wrap")).Grow(1).MinHeight(0).FillWidth().Center().Padding(0, pageGutter, 40).Gap(22).Children(func() {
		artRadius := float32(24)
		if a.current.IsWide() {
			artRadius = 20
		}
		artBox := ui.Box(c.Key("fs-art-hover")).Radius(artRadius).Clip().Cursor(ui.CursorPointer)
		px, py, hovered := artBox.PointerPosition()
		bounds := artBox.Bounds()
		targetScale, targetShine := float32(1.0), float32(0)
		targetRX, targetRY := float32(0), float32(0)
		shineX, shineY := float32(0.5), float32(0.5)
		if hovered && bounds.W > 0 && bounds.H > 0 {
			targetScale, targetShine = 1.05, 1
			nx := min(max(px/bounds.W, 0), 1)
			ny := min(max(py/bounds.H, 0), 1)
			shineX, shineY = nx, ny
			targetRY = (nx - 0.5) * 14
			targetRX = (0.5 - ny) * 14
		}
		scale := m3.Animate(artBox, "fs-hover-scale", targetScale, m3.SpatialDefault)
		shine := m3.Animate(artBox, "fs-hover-shine", targetShine, m3.EffectsDefault)
		rx := m3.Animate(artBox, "fs-hover-rx", targetRX, m3.SpatialFast)
		ry := m3.Animate(artBox, "fs-hover-ry", targetRY, m3.SpatialFast)
		sx := m3.Animate(artBox, "fs-shine-x", shineX, m3.SpatialFast)
		sy := m3.Animate(artBox, "fs-shine-y", shineY, m3.SpatialFast)
		artBox.Perspective(900).TransformOrigin(0.5, 0.5).RotateX(rx).RotateY(ry).Scale(scale, scale)
		m3.Elevation(c, artBox, 4)

		artBox.Children(func() {
			if a.current.IsWide() {
				wideW := min(max(w*0.52, 320), 720)
				wideH := wideW * 9 / 16
				if wideH > h*0.58 {
					wideH = max(h*0.58, 180)
					wideW = wideH * 16 / 9
				}
				a.playerArtworkRect(&a.fullScreen.cover, c, a.current.Thumbnail, 1024, wideW, wideH, artRadius)
			} else {
				artSize := min(min(w*0.42, h*0.54), 460)
				artSize = max(artSize, 200)
				a.playerArtwork(&a.fullScreen.cover, c, a.current.Thumbnail, 1024, artSize, artRadius)
			}
			if shine > 0.01 {
				ui.Box(c.Key("fs-art-shine")).Absolute().Fill().Radius(artRadius).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
					p.Clip(r, artRadius, func() {
						p.FillRadialGradient(r, ui.RadialGradient{
							Center: ui.Point{X: sx, Y: sy},
							Radius: max(r.W, r.H) * 0.72,
							Oklab:  true,
							Stops: []ui.GradientStop{
								{Color: ui.RGB(255, 255, 255).Alpha(0.32 * shine), At: 0},
								{Color: ui.RGB(255, 255, 255).Alpha(0.10 * shine), At: 0.42},
								{Color: ui.Transparent, At: 1},
							},
						}, artRadius)
						p.FillGradient(r, ui.LinearGradient{
							Angle: 130,
							Oklab: true,
							Stops: []ui.GradientStop{
								{Color: ui.RGB(255, 255, 255).Alpha(0.16 * shine), At: 0},
								{Color: ui.Transparent, At: 0.55},
							},
						}, artRadius)
						p.Stroke(r, ui.RGB(255, 255, 255).Alpha(0.35*shine), artRadius, 1.5)
					})
				})
			}
		})

		ui.Column(c).AlignItems(ui.Center).Gap(4).MaxWidth(640).Children(func() {
			m3.EmphasizedText(c, m3.HeadlineSmall, a.current.Title).TextColor(ui.RGB(255, 255, 255)).TextAlign(ui.Center).MaxLines(2)
			m3.Text(c, m3.BodyLarge, shownArtist(a.current)).TextColor(ui.RGB(255, 255, 255).Alpha(0.72)).TextAlign(ui.Center).SingleLine()
		})
	})
}

func (a *app) fullScreenLyrics(c *ui.Context) {
	l := &a.nowPlaying.lyrics
	fs := &a.fullScreen
	fs.split = false
	white := ui.RGB(255, 255, 255)
	if l.load.busy() || l.videoID != a.current.VideoID && l.err == "" {
		ui.Column(c).Grow(1).Center().Children(func() {
			m3.LoadingIndicatorIn(c, 40, white).Label("Loading lyrics")
		})
		return
	}
	if len(l.synced) > 0 && a.settings.FullScreenLyricsTheme == "constellation" {
		a.constellationLyrics(c, false)
		return
	}
	if len(l.synced) > 0 && a.settings.FullScreenLyricsTheme == "messages" {
		a.messagesLyrics(c)
		return
	}
	if len(l.synced) > 0 && a.settings.FullScreenLyricsTheme == "fisheye" {
		a.fisheyeLyrics(c, false)
		return
	}
	if len(l.synced) > 0 && a.settings.FullScreenLyricsTheme == "code" {
		w, _ := c.Size()
		a.codeLyrics(c, min(max(w*0.025, 22), 42), false)
		return
	}
	// Classic: the song and its controls on the left, the lyrics on the
	// right, on a screen wide enough for both.
	if w, _ := c.Size(); a.fullScreenSplits(w) {
		fs.split = true
		ui.Row(c.Key("fs-classic")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			a.fullScreenNowPlaying(c)
			ui.Column(c.Key("fs-classic-lyrics")).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
				a.fullScreenLyricsList(c, true)
			})
		})
		return
	}
	a.fullScreenLyricsList(c, false)
}

// fullScreenLyricsList is the Classic theme's lyrics: the line being sung
// bold and bright, the others faint and, further from it, out of focus.
// Beside the song, split, they keep to the left of their side.
func (a *app) fullScreenLyricsList(c *ui.Context, split bool) {
	l := &a.nowPlaying.lyrics
	fs := &a.fullScreen
	white := ui.RGB(255, 255, 255)
	if len(l.synced) > 0 {
		// Where the song is on the device playing it: this one, or the one
		// Echo Connect controls.
		at := a.effectivePosition()
		if a.effectivePlaying() {
			c.AnimationFrame()
		}
		now := lyrics.IndexAt(l.synced, at)
		if fs.followed != now {
			fs.followed, fs.center = now, true
		}
		scroll := &fs.lyricsScroll
		if now <= 0 && fs.center {
			fs.center = false
			scroll.Y = 0
		}
		viewport := ui.Rect{}
		view := ui.Scroll(c.Key("fs-lyrics")).TrackScroll(scroll).Grow(1).FillWidth()
		viewport = view.LayoutBounds()
		pad := max(viewport.H/2-48, 80)
		// Beside the song, the line being sung is near the top, as a tablet's
		// music app has it.
		top, mark := pad, viewport.H/2
		if split {
			top, mark = max(viewport.H*0.28-40, 60), viewport.H*0.28
		}
		view.Padding(top, pick[float32](split, 40, 64), pad).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(pick[float32](split, 760, 920)).AlignSelf(pick(split, ui.Start, ui.Center)).Gap(pick[float32](split, 6, 12)).Children(func() {
				for i, line := range l.synced {
					text := line.Text
					if text == "" {
						text = "♪"
					}
					distance := i - now
					if distance < 0 {
						distance = -distance
					}
					opacity, scale := lyricLook(distance)
					if split {
						// As one line among the others, faint but for the one sung.
						opacity, scale = pick[float32](distance == 0, 1, 0.42), 1
					}
					targetGlow := float32(0)
					if i == now {
						targetGlow = 1
					}
					row := ui.ButtonBase(c.Key(i)).FillWidth().Padding(10, 16).Radius(m3.Large).
						Justify(ui.Start).Cursor(ui.CursorPointer).Label(text)
					row.Background(m3.StateFill(ui.Transparent, white, row.Hovered(), row.Pressed(), row.FocusVisible()))
					glow := float32(0)
					if distance <= 3 {
						opacity = m3.Animate(row, "fs-lyric-op", opacity, lyricFadeSpring)
						scale = m3.Animate(row, "fs-lyric-scale", scale, lyricLineSpring)
						glow = m3.Animate(row, "fs-lyric-glow", targetGlow, lyricFadeSpring)
					}
					row.Opacity(opacity).TransformOrigin(0, 0.5).Scale(scale, scale)
					if split {
						row.Blur(min(max(float32(distance)-1, 0)*1.8, 6)) // further lines out of focus
					}
					row.Children(func() {
						if len(line.Words) > 0 {
							m3.EmphasizedRichText(c, m3.DisplayMedium, lyricWords(line, at, white, white.Alpha(0.6*glow))...).
								FontSize(pick[float32](split, 36, 44)).FontWeight(800).LineHeight(1.24).TextAlign(ui.Start)
						} else {
							txt := m3.EmphasizedText(c, m3.DisplayMedium, text).
								FontSize(pick[float32](split, 36, 44)).FontWeight(800).LineHeight(1.24).TextAlign(ui.Start).TextColor(white)
							if glow > 0.02 {
								txt.TextShadow(0, 0, 20*glow, white.Alpha(0.45*glow))
							}
						}
					})
					if row.Clicked() {
						a.seek(line.At)
					}
					if i == now && fs.center && viewport.H > 0 {
						bounds := row.LayoutBounds()
						if bounds.H > 0 {
							off := (bounds.Y + bounds.H/2) - (viewport.Y + mark)
							if max(off, -off) > centeredWithinDIPs {
								scroll.ScrollTo(0, scroll.Y+off, lyricScroll)
							}
							fs.center = false
						}
					}
				}
			})
		})
		return
	}
	if l.text != "" {
		ui.Scroll(c.Key("fs-lyrics-plain")).TrackScroll(&fs.lyricsScroll).Grow(1).FillWidth().
			Padding(40, 64, 40).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(920).AlignSelf(ui.Center).Children(func() {
				m3.EmphasizedText(c, m3.HeadlineLarge, l.text).
					FontSize(32).FontWeight(700).TextColor(white.Alpha(0.92)).LineHeight(1.42).TextAlign(ui.Start)
			})
		})
		return
	}
	ui.Column(c).Grow(1).Center().Children(func() {
		msg := l.err
		if msg == "" {
			msg = "No lyrics available"
		}
		m3.Text(c, m3.TitleMedium, msg).TextColor(white.Alpha(0.65)).TextAlign(ui.Center)
	})
}
