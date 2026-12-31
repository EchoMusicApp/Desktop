package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/EchoMusicApp/Echo-Music/internal/keymap"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func (a *app) transport(c *ui.Context, size float32, gap float32) {
	small := m3.IconButtonSpec{Size: m3.Small40}
	if size <= 40 {
		small = m3.IconButtonSpec{Size: m3.ExtraSmall32}
	}
	ui.Row(c).Gap(gap).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		spec := small
		spec.Icon, spec.Label, spec.Toggle, spec.Selected, spec.Key = m3.IconShuffle, "Shuffle", true, a.shuffle, "shuffle"
		a.hinted(c, func() {
			tip := "Shuffle is off"
			if a.shuffle {
				tip = "Shuffle is on"
			}
			if m3.IconButton(c, spec).Tooltip(tip).Clicked() {
				a.setShuffle(!a.shuffle)
			}
		}, keymap.Shuffle)
		spec = small
		spec.Icon, spec.Label, spec.Key = m3.IconPrevious, "Previous", "previous"
		a.hinted(c, func() {
			tip := "Previous"
			if q := &a.queue; q.index > 0 && q.index < q.len() && a.scrub <= 3 {
				tip = "Previous: " + q.at(q.index-1).Title
			}
			if m3.IconButton(c, spec).Tooltip(tip).Clicked() {
				a.previous()
			}
		}, keymap.Previous)
		loading := a.loading()
		playing := a.effectivePlaying() && !loading
		icon, label := m3.IconPlay, "Play"
		switch {
		case loading:
			label = "Loading"
		case playing:
			icon, label = m3.IconPause, "Pause"
		}
		a.hinted(c, func() {
			if m3.IconButton(c, m3.IconButtonSpec{
				Icon: icon, Label: label, Kind: m3.FilledIcon, Dimension: size, Selected: playing, Loading: loading, Key: "play-pause",
			}).Clicked() {
				a.togglePlay()
			}
		}, keymap.PlayPause)
		spec = small
		spec.Icon, spec.Label, spec.Key = m3.IconNext, "Next", "next"
		a.hinted(c, func() {
			tip := "Next"
			if _, next, ok := a.following(); ok && next.Title != "" {
				tip = "Next: " + next.Title
			}
			if m3.IconButton(c, spec).Tooltip(tip).Clicked() {
				a.advance()
			}
		}, keymap.Next)
		spec = small
		repeatIcon := m3.IconRepeat
		if a.repeat == repeatTrack {
			repeatIcon = m3.IconRepeatOne
		}
		spec.Icon, spec.Label, spec.Toggle, spec.Selected, spec.Key = repeatIcon, "Repeat", true, a.repeat != repeatOff, "repeat"
		a.hinted(c, func() {
			if m3.IconButton(c, spec).Tooltip(a.repeatLabel()).Clicked() {
				a.cycleRepeat()
			}
		}, keymap.Repeat)
	})
}

func (a *app) barScrubber(c *ui.Context) { a.scrubberWith(c, m3.LabelSmall, 4, 34, 3) }

func (a *app) scrubber(c *ui.Context) { a.scrubberWith(c, m3.LabelMedium, 10, 40, 0) }

func (a *app) volumeIcon() *ui.SVG {
	icon := m3.IconVolumeUp
	switch {
	case a.volume == 0:
		icon = m3.IconVolumeOff
	case a.volume < 45:
		icon = m3.IconVolumeDown
	}
	return icon
}

func (a *app) muteButton(c *ui.Context) ui.Element {
	button := m3.IconButton(c, m3.IconButtonSpec{Icon: a.volumeIcon(), Label: "Mute", Key: "mute", Size: m3.ExtraSmall32})
	if button.Clicked() {
		a.toggleMute()
	}
	return button
}

const wheelVolumeStep = 3

func (a *app) volumeSlider(c *ui.Context, vertical bool) ui.Element {
	a.nowPlaying.volumeDraft = a.volume
	slider := m3.Slider(c, &a.nowPlaying.volumeDraft, 0, 100, m3.SliderSpec{Label: "Volume", Key: "volume", Vertical: vertical, Thickness: 3,
		Preview: func(v float64) string { return strconv.Itoa(int(v+0.5)) + "%" }})
	slider.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || ev.DY == 0 {
			return false
		}
		step := float64(wheelVolumeStep)
		if ev.DY > 0 {
			step = -step
		}
		a.setVolume(a.volume + step)
		a.saveSettings()
		c.Invalidate()
		return true
	})
	if slider.Changed() {
		a.setVolume(a.nowPlaying.volumeDraft)
	}
	switch {
	case slider.Pressed():
		a.nowPlaying.volumeHeld = true
	case a.nowPlaying.volumeHeld:
		a.nowPlaying.volumeHeld = false
		a.saveSettings()
	case slider.Changed():
		a.saveSettings()
	}
	return slider
}

func (a *app) volumeControl(c *ui.Context, sliderWidth float32) {
	a.nowPlaying.volumePopup = false
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		a.hinted(c, func() {
			a.muteButton(c)
		}, keymap.Mute)
		if sliderWidth <= 0 {
			return
		}
		a.hinted(c, func() {
			ui.Row(c).Width(sliderWidth).Children(func() {
				a.volumeSlider(c, false)
			})
		}, keymap.VolumeUp, keymap.VolumeDown)
	})
}

func (a *app) compactVolumeControl(c *ui.Context) {
	sc := m3.Of(c).Scheme
	ui.Row(c).Shrink(0).Children(func() {
		var anchor ui.Element
		a.hinted(c, func() { anchor = a.muteButton(c) }, keymap.Mute)

		open := anchor.Hovered() || anchor.FocusVisible() || a.nowPlaying.volumePopup
		var slider ui.Element
		panel := ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
			panel.Key("volume-popup").Width(64).Padding(8).Radius(m3.Large).Margin(0).Background(sc.Raised()).Border(1, sc.Hairline())
			m3.Elevation(c, panel, 4)
			a.hinted(c, func() {
				ui.Column(c).Width(48).Height(128).Center().Children(func() {
					slider = a.volumeSlider(c, true)
				})
			}, keymap.VolumeUp, keymap.VolumeDown)
		})
		keepOpen := anchor.Hovered() || anchor.FocusVisible() || panel.Hovered() || slider.FocusVisible()
		if next := open && keepOpen; next != a.nowPlaying.volumePopup {
			a.nowPlaying.volumePopup = next
			c.Invalidate()
		}
	})
}

func speedLabel(speed float64) string {
	return strconv.FormatFloat(speed, 'f', -1, 64) + "×"
}

func (a *app) speedButton(c *ui.Context, key string) {
	speed := a.speedFor(a.current)
	anchor := m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconMore, Label: "Playback speed: " + speedLabel(speed), Key: key, Size: m3.ExtraSmall32})
	if anchor.Clicked() {
		if a.nowPlaying.speedMenu == key {
			a.nowPlaying.speedMenu = ""
		} else {
			a.nowPlaying.speedMenu = key
		}
		a.nowPlaying.speedChoices, a.nowPlaying.sleepChoices = false, false
	}
	open := a.nowPlaying.speedMenu == key
	if !open {
		return
	}
	m3.Menu(c, anchor, &open, 232, func() {
		if a.nowPlaying.speedChoices {
			a.speedChoices(c, key, speed, &open)
			return
		}
		if a.nowPlaying.sleepChoices {
			a.sleepChoices(c, key, &open)
			return
		}
		a.speedMenuRow(c, key, speed)
	})
	if !open {
		a.nowPlaying.speedMenu, a.nowPlaying.speedChoices, a.nowPlaying.sleepChoices = "", false, false
	}
}

func (a *app) speedMenuRow(c *ui.Context, key string, speed float64) {
	if a.playerMenuRow(c, key+"-choices", "Playback speed", speedLabel(speed)) {
		a.nowPlaying.speedChoices = true
	}
	if a.playerMenuRow(c, key+"-sleep", "Sleep timer", a.sleepTimer.label(c.Now())) {
		a.nowPlaying.sleepChoices = true
	}
	if a.playerMenuRow(c, key+"-copy", "Copy song link", "") {
		a.copyCurrentLink(c)
		a.nowPlaying.speedMenu = ""
	}
	if a.desktop != nil && a.desktop.openMini != nil && a.playerMenuRow(c, key+"-mini", "Open the mini player", "") {
		a.desktop.openMini()
		a.nowPlaying.speedMenu = ""
	}
	if a.playerMenuRow(c, key+"-about", "About this song", "") {
		a.openAboutSong(a.current)
		a.nowPlaying.speedMenu = ""
	}
	if a.playerMenuRow(c, key+"-details", "Playback details", "") {
		a.nerd = &nerdState{open: true}
		a.nowPlaying.speedMenu = ""
	}
}

// playerMenuRow opens another page of choices when value is not empty.
func (a *app) playerMenuRow(c *ui.Context, key, label, value string) bool {
	sc := m3.Of(c).Scheme
	row := ui.ButtonBase(c.Key(key))
	row.Height(48).PaddingX(12).Gap(12).AlignItems(ui.Center).Radius(m3.Medium).Cursor(ui.CursorPointer).
		Label(label).Role(ui.RoleMenuItem).
		Background(m3.StateFill(ui.Transparent, sc.OnSurface, row.Hovered(), row.Pressed(), row.FocusVisible()))
	row.Children(func() {
		m3.LabelLarge.Style(ui.Text(c, label), false).Grow(1).SingleLine().TextColor(sc.OnSurface)
		if value != "" {
			m3.Text(c, m3.LabelMedium, value).TextColor(sc.OnSurfaceVariant)
			ui.Icon(c, m3.IconChevronRight).FontSize(20).TextColor(sc.OnSurfaceVariant)
		}
	})
	return row.Clicked()
}

func (a *app) playerMenuBack(c *ui.Context, key, title string) bool {
	clicked := false
	ui.Row(c).Height(48).Gap(4).AlignItems(ui.Center).Children(func() {
		clicked = m3.IconButton(c, m3.IconButtonSpec{
			Icon: m3.IconChevronLeft, Label: "Back to the player menu", Size: m3.Small40, Key: key + "-back",
		}).Clicked()
		m3.EmphasizedText(c, m3.LabelLarge, title).TextColor(m3.Of(c).Scheme.OnSurface)
	})
	return clicked
}

func (a *app) playerMenuChoice(c *ui.Context, label string, checked bool) bool {
	sc := m3.Of(c).Scheme
	row := ui.ButtonBase(c.Key("choice-" + label))
	row.Height(36).PaddingX(12).Gap(12).AlignItems(ui.Center).Radius(m3.Medium).Cursor(ui.CursorPointer).Label(label).
		Role(ui.RoleMenuItemRadio).Checked(checked).
		Background(m3.StateFill(ui.Transparent, sc.OnSurface, row.Hovered(), row.Pressed(), row.FocusVisible()))
	row.Children(func() {
		if checked {
			ui.Icon(c, m3.IconCheck).FontSize(22).TextColor(sc.Primary)
		} else {
			ui.Box(c).Size(22, 22)
		}
		m3.Text(c, m3.BodyLarge, label).Grow(1).SingleLine().TextColor(sc.OnSurface)
	})
	return row.Clicked()
}

func (a *app) speedChoices(c *ui.Context, key string, speed float64, open *bool) {
	if a.playerMenuBack(c, key, "Playback speed") {
		a.nowPlaying.speedChoices = false
	}
	for _, choice := range playbackSpeeds {
		label := speedLabel(choice)
		if choice == 1 {
			label = "Normal"
		}
		if a.playerMenuChoice(c, label, choice == speed) {
			*open = false
			a.setSpeed(choice)
		}
	}
}

type bylineKey struct {
	videoID, artist, subtitle string
	byline                    *youtube.TrackByline
}

func (a *app) playerByline() []youtube.BylinePart {
	key := bylineKey{a.current.VideoID, a.current.Artist, a.current.Subtitle, a.current.Byline}
	if key != a.bylineFor || a.bylineParts == nil {
		a.bylineFor, a.bylineParts = key, a.current.PlayerByline()
	}
	return a.bylineParts
}

func (a *app) trackLine(c *ui.Context, title, subtitle m3.Role, links bool) ui.Element {
	sc := m3.Of(c).Scheme
	return ui.Column(c).Gap(1).MinWidth(0).Children(func() {
		m3.EmphasizedText(c, title, a.current.Title).SingleLine().TextColor(sc.OnSurface).ContentTransition(ui.ContentTransition{})
		line, colour := a.current.Subtitle, sc.OnSurfaceVariant
		if a.playErr != "" {
			line, colour = firstLine(a.playErr), sc.Error
		}
		if next, soon := a.comingUp(); soon && a.playErr == "" {
			m3.Text(c, subtitle, "Next: "+next.Title).SingleLine().TextColor(sc.Primary)
			return
		}
		if links && a.playErr == "" {
			parts := a.playerByline()
			subtitle.Style(ui.RichText(c.Key(a.current.VideoID)), false).MaxLines(2).TextColor(colour).Children(func() {
				for i, part := range parts {
					if !part.Target().Opens() {
						ui.Text(c.Key(i), part.Text)
						continue
					}
					link := ui.Link(c.Key(i), part.Text, "").TextColor(colour).Disabled(a.nowPlaying.closing)
					label := "Go to artist: "
					if part.Target().Kind == youtube.TargetAlbum {
						label = "Go to album: "
					}
					link.Label(label + part.Text).Tooltip(label + part.Text)
					if link.Clicked() {
						a.openPlayerLink(part)
					}
				}
			})
			return
		}
		m3.Text(c, subtitle, line).SingleLine().TextColor(colour).ContentTransition(ui.ContentTransition{})
	})
}

func (a *app) openPlayerLink(part youtube.BylinePart) {
	if a.nowPlaying.open {
		a.nowPlaying.navigateTo = part
		a.nowPlaying.navigateToSet = true
		a.nowPlaying.closing = true
		return
	}
	a.openTarget(part.Target(), detail{title: part.Text})
}

func (a *app) playerBar(c *ui.Context) {
	sc := m3.Of(c).Scheme
	w, _ := c.Size()
	wide := w > 1180
	roomy := w > 820
	compact := w < 720
	bar := ui.Row(c.Key("player")).Absolute().Left(playerMargin).Right(playerMargin).Bottom(playerMargin).
		Height(playerHeight).Padding(8, 16, 8, 10).Gap(16).AlignItems(ui.Center).
		Radius(m3.LargeIncreased).Background(sc.Raised().Mix(sc.Primary, 0.07)).
		Border(1, sc.Hairline())
	m3.Elevation(c, bar, 4)
	slide := m3.SpatialDefault.Motion()
	slide.Enter = &ui.Motion{Y: 40}
	slide.Position = true
	bar.Transition(slide)
	bar.Children(func() {
		const barMenu = "bar-song-menu"
		var menuAnchor ui.Element
		hasAnchor := false
		info := ui.ButtonBase(c.Key("player-info"))
		info.Grow(1).Basis(0).MinWidth(0).Gap(12).AlignItems(ui.Center).Radius(m3.Medium).Padding(4, 10, 4, 4).
			Cursor(ui.CursorPointer).Label("Open the player").
			Background(m3.StateFill(ui.Transparent, sc.OnSurface, info.Hovered(), info.Pressed(), info.FocusVisible()))
		info.Children(func() {
			artSize := float32(54)
			a.playerArtwork(&a.playerCover, c, a.current.Thumbnail, playerArt, artSize, 10, func() {
				if a.current.IsVideo() {
					m3.VideoBadge(c, artSize)
				}
				if info.Hovered() {
					ui.Box(c).Fill().Attach(ui.AnchorTopLeft, ui.AnchorTopLeft).Center().Background(sc.Scrim.Alpha(0.5)).Children(func() {
						ui.Icon(c, m3.IconExpandLess).FontSize(28).TextColor(ui.RGB(255, 255, 255))
					})
				}
			})
			a.trackLine(c, m3.TitleSmall, m3.BodySmall, true).Grow(1)
			menuAnchor, hasAnchor = a.menu.pointerAnchor(c, barMenu)
		})
		if info.RightClicked() {
			x, y, _ := info.PointerPosition()
			a.menu.show(barMenu, true, x, y)
		}
		if info.Shortcut(ui.Shift, ui.KeyF10) {
			a.menu.show(barMenu, false, 0, 0)
		}
		if a.menu.owns(barMenu) {
			a.songMenu(c, a.menu.anchor(info, menuAnchor, hasAnchor), barMenu, a.current, songOptions{})
		}
		if a.playErr != "" {
			if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconRefresh, Label: "Try this song again", Kind: m3.TonalIcon, Size: m3.Small40, Key: "bar-retry"}).Clicked() {
				a.retryCurrent()
			}
		} else if roomy {
			a.likeButton(c)
		}
		if info.Clicked() {
			if a.nowPlaying.open {
				a.nowPlaying.closing = true
			} else {
				a.nowPlaying.open, a.nowPlaying.closing = true, false
				a.loadPanel()
			}
		}

		mid := ui.Column(c.Key("bar-mid")).AlignItems(ui.Center).Justify(ui.Center)
		if compact {
			mid.Grow(1.2).Basis(0).MinWidth(180)
		} else {
			midGrow := float32(2)
			if !roomy {
				midGrow = 1.4
			}
			mid.Grow(midGrow).Basis(0).MinWidth(220).MaxWidth(640)
		}
		mid.Children(func() {
			ui.Row(c.Key("bar-transport")).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				a.transport(c, 38, 8)
			})
			ui.Row(c.Key("bar-scrubber-row")).Margin(-4, 0, -6).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				a.barScrubber(c)
			})
		})

		end := ui.Row(c.Key("bar-end")).Justify(ui.End).AlignItems(ui.Center).Gap(4)
		if roomy {
			end.Grow(1).Basis(0)
		} else {
			end.Shrink(0)
		}
		end.Children(func() {
			if roomy {
				a.playerPills(c, "bar")
			}
			if wide {
				a.volumeControl(c, 92)
			} else {
				a.compactVolumeControl(c)
			}
			if len(a.lanPeers) > 0 || a.lanActivePeerID != "" {
				activePeer, isLive := a.activeLANPeer()
				label := "Echo Connect"
				icon := m3.IconEchoConnect
				if isLive {
					label = "Playing on " + activePeer.Name
				}
				devBtn := m3.IconButton(c, m3.IconButtonSpec{
					Icon:     icon,
					Label:    label,
					Key:      "bar-lan-devices",
					Toggle:   true,
					Selected: isLive,
				})
				if devBtn.Clicked() {
					a.nowPlaying.barDevicesMenu = !a.nowPlaying.barDevicesMenu
				}
				open := a.nowPlaying.barDevicesMenu
				if open {
					a.renderDeviceMenu(c, devBtn, &open, "bar-devices")
					if !open {
						a.nowPlaying.barDevicesMenu = false
					}
				}
			}
			if roomy && !a.current.IsEpisode() {
				if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconLyrics, Label: "Show the lyrics", Key: "bar-lyrics"}).Clicked() {
					a.openPlayer(tabLyrics, true)
				}
			}
			upNext := m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconQueue, Label: "Up next", Key: "bar-queue"})
			if n := a.queue.remaining(); n > 0 {
				upNext.Tooltip("Up next: " + pluralSongs(n))
			}
			if upNext.Clicked() {
				a.openPlayer(tabQueue, true)
			}
			if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconFullscreen, Label: "Full screen", Key: "bar-fullscreen"}).Clicked() {
				a.openFullScreen()
			}
			a.speedButton(c, "bar-speed")
			expandIcon, expandLabel := m3.IconExpandLess, "Open the player"
			if a.nowPlaying.open {
				expandIcon, expandLabel = m3.IconExpandMore, "Close the player"
			}
			if m3.IconButton(c, m3.IconButtonSpec{Icon: expandIcon, Label: expandLabel, Key: "bar-expand"}).Clicked() {
				if a.nowPlaying.open {
					a.nowPlaying.closing = true
				} else {
					a.openPlayer(a.nowPlaying.tab, false)
				}
			}
		})
	})
}
