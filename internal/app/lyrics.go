package app

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

type lyricsFollow struct {
	followed      int
	centerPending bool
	settled       bool
	// paused stops the lines from moving while someone reads ahead.
	paused bool
}

func (f *lyricsFollow) reset(scroll *ui.ScrollState) {
	f.followed, f.paused = -1, false
	f.centerPending, f.settled = false, false
	if scroll != nil {
		scroll.Y = 0
	}
}

type lyricsState struct {
	load    task
	videoID string
	total   time.Duration
	text    string
	synced  []lyrics.Line
	footer  string
	err     string
	offset  time.Duration
	lyricsFollow
	mini    lyricsFollow
	explain bool
}

type loadedLyrics struct {
	text, footer string
	synced       []lyrics.Line
}

func (a *app) loadLyrics() {
	l := &a.nowPlaying.lyrics
	id := a.current.VideoID
	sameTrack := l.videoID == id
	lookupIsFinal := l.total > 0 || a.total <= 0
	if id == "" || (sameTrack && lookupIsFinal) {
		return
	}
	if again := l.videoID == id; !again {
		l.text, l.footer, l.err, l.synced, l.offset = "", "", "", nil, 0
		l.lyricsFollow.reset(&a.nowPlaying.lyricsScroll)
		l.mini.reset(&a.nowPlaying.miniLyricsScroll)
	}
	client, total := a.client(), a.total
	item := a.current
	if item.Artist == "" {
		item = a.withKnownCredits(item)
	}
	l.videoID, l.total = id, total
	startTask(a, &l.load, panelTimeout, func(ctx context.Context) (loadedLyrics, error) {
		return findLyrics(ctx, a.lyricsSource, client, item, total)
	}, func(found loadedLyrics, err error) {
		l.text, l.footer, l.synced = found.text, found.footer, found.synced
		switch {
		case l.text != "" || len(l.synced) > 0:
		case err != nil:
			l.err, l.videoID = "Couldn't load lyrics. Try again in a moment.", ""
		default:
			l.err = "No lyrics for this song."
		}
	})
}

func (a *app) refreshLyrics() {
	l := &a.nowPlaying.lyrics
	lookedUpWithoutLength := l.videoID == a.current.VideoID && l.total <= 0
	lengthNowKnown := a.total > 0
	if !lookedUpWithoutLength || !lengthNowKnown {
		return
	}
	a.loadLyrics()
}

// prefetchNextLyrics warms the engine's cache for the track that will play
// next, so its lyrics open from the cache instead of the network.
func (a *app) prefetchNextLyrics() {
	if a.lyricsSource == nil {
		return
	}
	index, ok := a.queue.next(a.settings.AutoPlay, a.repeat)
	if !ok {
		return
	}
	item := a.queue.at(index)
	if item.VideoID == "" || item.VideoID == a.current.VideoID || item.IsEpisode() {
		return
	}
	a.prefetchLyrics(item)
}

func (a *app) prefetchLyrics(item youtube.MusicItem) {
	if a.lyricsSource == nil || item.VideoID == "" || item.IsEpisode() {
		return
	}
	if item.Artist == "" {
		item = a.withKnownCredits(item)
	}
	startTask(a, &a.lyricsPrefetch, panelTimeout, func(ctx context.Context) (lyrics.Result, error) {
		return a.lyricsSource(ctx, lyrics.Query{Title: item.Title, Artist: item.Artist, Album: item.Album, Duration: parseDuration(item.Duration)})
	}, func(lyrics.Result, error) {})
}

func findLyrics(ctx context.Context, lookup lyrics.Source, client *youtube.Client, item youtube.MusicItem, total time.Duration) (loadedLyrics, error) {
	var found, plain loadedLyrics
	var lookupErr error
	if total <= 0 {
		total = parseDuration(item.Duration)
	}
	if lookup != nil {
		queryTitle := item.Title
		if item.IsWide() {
			if cleaned := cleanLyricsTitle(item.Title); cleaned != "" {
				queryTitle = cleaned
			}
		}
		got, err := lookup(ctx, lyrics.Query{Title: queryTitle, Artist: item.Artist, Album: item.Album, Duration: total})
		if (err != nil || (len(got.Synced) == 0 && got.Plain == "")) && queryTitle != item.Title {
			if fallback, fbErr := lookup(ctx, lyrics.Query{Title: item.Title, Artist: item.Artist, Album: item.Album, Duration: total}); fbErr == nil && (len(fallback.Synced) > 0 || fallback.Plain != "") {
				got, err = fallback, nil
			}
		}
		source := "Source: " + cmp.Or(got.Source, "Better Lyrics")
		switch {
		case err != nil:
			log.Printf("lyrics: lookup failed: %v", err)
			lookupErr = err
		case len(got.Synced) > 0:
			found.synced, found.footer = got.Synced, source
			if got.Plain != "" {
				plain = loadedLyrics{text: strings.TrimSpace(got.Plain), footer: source}
			}
		case got.Plain != "":
			plain = loadedLyrics{text: strings.TrimSpace(got.Plain), footer: source}
		}
	}
	if ctx.Err() != nil {
		return found, ctx.Err()
	}
	if len(found.synced) == 0 {
		footer := "Source: YouTube Music"
		tab, err := client.GetLyrics(ctx, item.VideoID)
		switch {
		case err == nil:
			footer = cmp.Or(tab.Footer, footer)
			text := strings.TrimSpace(tab.Description)
			var synced []lyrics.Line
			for _, line := range tab.Timed {
				synced = append(synced, lyrics.Line{At: line.Start, Text: line.Text})
			}
			switch {
			case len(synced) > 0:
				found.synced, found.footer = synced, footer
				plain = loadedLyrics{text: text, footer: footer}
			case text != "" && plain.text == "":
				plain = loadedLyrics{text: text, footer: footer}
				found.footer = footer
			case plain.text == "":
				found.footer = footer
			}
		case ctx.Err() != nil:
			return found, ctx.Err()
		case plain.text == "":
			found.footer = footer
		}
	}
	found.text = plain.text
	defer func() {
		log.Printf("lyrics: video_id=%s title=%q artist=%q album=%q total=%s -> %s, synced_lines=%d plain_chars=%d",
			item.VideoID, item.Title, item.Artist, item.Album, total, found.footer, len(found.synced), len(found.text))
	}()
	if found.text == "" && len(found.synced) > 0 {
		found.text = lyrics.Text(found.synced)
	}
	if found.text == "" && len(found.synced) == 0 {
		return found, lookupErr
	}
	return found, nil
}

func (a *app) lyricsView(c *ui.Context, compact bool) {
	sc := m3.Of(c).Scheme
	l := &a.nowPlaying.lyrics
	switch {
	case l.load.busy():
		ui.Column(c).Grow(1).Center().Children(func() { m3.LoadingIndicator(c, 56, true) })
	case l.err != "":
		a.message(c, m3.IconLyrics, l.err, "", "Try again", func() {
			l.videoID, l.err = "", ""
			a.loadLyrics()
		})
	default:
		timed := len(l.synced) > 0
		synced := timed && !a.settings.StaticLyrics
		if timed || !compact {
			a.lyricsModes(c, timed, synced, compact)
		}
		if synced {
			a.syncedLyrics(c, compact)
			return
		}
		ui.Scroll(c).Grow(1).Padding(24, 32, 40).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(lyricMeasure).AlignSelf(ui.Center).Children(func() {
				align, _ := a.lyricSide()
				m3.Text(c, m3.HeadlineSmall, l.text).FontSize(m3.HeadlineSmall.Size * a.lyricScale()).TextAlign(align).
					LineHeight(1.6).FontWeight(700).TextColor(sc.OnSurface).Selectable()
				if l.footer != "" && !timed {
					m3.Text(c, m3.BodySmall, l.footer).TextColor(sc.OnSurfaceVariant).Margin(16, 0, 0)
				}
			})
		})
	}
}

func (a *app) lyricsModes(c *ui.Context, timed, synced, compact bool) {
	sc := m3.Of(c).Scheme
	l := &a.nowPlaying.lyrics
	ui.Row(c).Padding(0, 16, 4).Gap(18).AlignItems(ui.Center).Children(func() {
		if !timed {
			m3.Text(c, m3.BodySmall, "These lyrics do not follow the song.").SingleLine().Shrink(1).MinWidth(0).TextColor(sc.OnSurfaceVariant)
		} else {
			ui.Icon(c, m3.IconSchedule).FontSize(18).TextColor(sc.OnSurfaceVariant)
		}
		on := synced
		if timed && m3.CompactSwitch(c, &on, "Synced lyrics").Tooltip("Synced lyrics").Changed() {
			a.settings.StaticLyrics = !on
			if !a.settings.StaticLyrics {
				l.followed, l.settled = -1, false
				l.mini.followed, l.mini.settled = -1, false
			}
			a.saveSettings()
		}
		if synced {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				if m3.IconButton(c, m3.IconButtonSpec{
					Icon: m3.IconRemove, Label: "Delay lyrics by 0.5s", Key: "lyrics-offset-minus",
				}).Clicked() {
					l.offset -= 500 * time.Millisecond
					l.followed, l.mini.followed = -1, -1
				}
				label := "0.0s"
				if l.offset != 0 {
					label = fmt.Sprintf("%+.1fs", l.offset.Seconds())
				}
				if ui.ButtonBase(c.Key("lyrics-offset-reset")).Padding(2, 6).Radius(m3.Full).
					Tooltip("Reset lyrics sync offset").Label("Reset lyrics sync offset").
					Children(func() {
						m3.Text(c, m3.LabelSmall, label).TextColor(sc.OnSurfaceVariant)
					}).Clicked() && l.offset != 0 {
					l.offset = 0
					l.followed, l.mini.followed = -1, -1
				}
				if m3.IconButton(c, m3.IconButtonSpec{
					Icon: m3.IconAdd, Label: "Advance lyrics by 0.5s", Key: "lyrics-offset-plus",
				}).Clicked() {
					l.offset += 500 * time.Millisecond
					l.followed, l.mini.followed = -1, -1
				}
			})
		}
		ui.Box(c).Grow(1)
		if !compact {
			a.lyricsOptions(c)
		}
		if l.footer != "" && timed {
			if m3.IconButton(c, m3.IconButtonSpec{
				Icon: m3.IconHelp, Label: "Where these lyrics come from", Key: "lyrics-source",
			}).Clicked() {
				l.explain = true
			}
		}
	})
}

func (a *app) lyricsSourceDialog(c *ui.Context) {
	l := &a.nowPlaying.lyrics
	if !l.explain {
		return
	}
	sc := m3.Of(c).Scheme
	m3.Dialog(c, &l.explain, 460, func() {
		m3.EmphasizedText(c, m3.HeadlineSmall, "Where these lyrics come from")
		if source := strings.TrimPrefix(l.footer, "Source: "); source != "" {
			m3.Text(c, m3.BodyLarge, source).TextColor(sc.OnSurface)
		}
		m3.Text(c, m3.BodyMedium, "Echo Music prefers word-synced lyrics from Better Lyrics, Unison, LyricsPlus, KuGou and LRCLIB, then falls back to YouTube Music.").
			TextColor(sc.OnSurfaceVariant)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if m3.Button(c, m3.ButtonSpec{Label: "Close", Key: "close-lyrics-source"}).Clicked() {
				l.explain = false
			}
		})
	})
}

var (
	lyricLineSpring = m3.Spring{Stiffness: 420, Damping: 0.86}
	lyricFadeSpring = m3.Spring{Stiffness: 600, Damping: 1.0}
	lyricScroll     = ui.Animation{Spring: ui.SpringOptions{Duration: 620 * time.Millisecond, Bounce: 0}}
)

const lyricMeasure = 620

const lyricFade = 64

func (a *app) syncedLyrics(c *ui.Context, compact bool) {
	sc := m3.Of(c).Scheme
	l := &a.nowPlaying.lyrics
	follow, scroll := &l.lyricsFollow, &a.nowPlaying.lyricsScroll
	if compact {
		follow, scroll = &l.mini, &a.nowPlaying.miniLyricsScroll
	}
	at := max(a.playbackPosition()+l.offset, 0)
	if a.effectivePlaying() {
		c.AnimationFrame()
	}
	now := lyrics.IndexAt(l.synced, at)
	if follow.followed != now {
		follow.followed, follow.centerPending = now, !follow.paused
	}
	if now <= 0 && follow.centerPending {
		follow.centerPending, follow.settled = false, false
		scroll.Y = 0
	}
	viewport := ui.Rect{}
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		view := ui.Scroll(c.Key("lyrics")).TrackScroll(scroll).Grow(1).HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputScroll {
				follow.paused, follow.centerPending = true, false
			}
			return false
		})
		viewport = view.LayoutBounds()
		pad := max(viewport.H/2-48, 40)
		if compact {
			pad = max(viewport.H/2-28, 24)
		}
		view.Padding(pad, 16, pad).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(lyricMeasure).AlignSelf(ui.Center).Children(func() {
				for i, line := range l.synced {
					a.lyricLine(c, line, at, i, now, follow, scroll, viewport, sc, compact)
				}
			})
		})
		fade := float32(lyricFade)
		if compact && viewport.H > 0 {
			fade = min(fade, max(viewport.H/5, 16))
		}
		surface := panelSurface(sc)
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(fade).PassThrough().
			Gradient(surface, ui.Transparent, 180)
		ui.Box(c).Absolute().Bottom(0).Left(0).Right(0).Height(fade).PassThrough().
			Gradient(ui.Transparent, surface, 180)
		if follow.paused {
			ui.Row(c).Absolute().Left(0).Right(0).Bottom(14).Justify(ui.Center).Children(func() {
				if m3.Button(c, m3.ButtonSpec{Label: "Follow the song", Icon: m3.IconLyrics, Size: m3.ExtraSmall32, Key: "lyrics-follow"}).Clicked() {
					follow.paused, follow.centerPending = false, true
				}
			})
		}
	})
}

// lyricsOptions holds the text size, the side the lines sit on, and copying.
func (a *app) lyricsOptions(c *ui.Context) {
	open := &a.nowPlaying.lyricsMenu
	anchor := m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconMore, Label: "Lyrics options", Key: "lyrics-options"})
	if anchor.Clicked() {
		*open = !*open
	}
	if !*open {
		return
	}
	s := &a.settings
	m3.Menu(c, anchor, open, 232, func() {
		if s.LyricsSize < settings.MaxLyricsSize && m3.MenuItem(c, "Larger text", m3.IconAdd).Clicked() {
			s.LyricsSize++
			a.saveSettings()
		}
		if s.LyricsSize > settings.MinLyricsSize && m3.MenuItem(c, "Smaller text", m3.IconRemove).Clicked() {
			s.LyricsSize--
			a.saveSettings()
		}
		label := "Centre the lines"
		if s.LyricsCentered {
			label = "Lines on the left"
		}
		if m3.MenuItem(c, label, m3.IconMenu).Clicked() {
			s.LyricsCentered = !s.LyricsCentered
			a.saveSettings()
		}
		if m3.MenuItem(c, "Copy the lyrics", m3.IconCopy).Clicked() {
			c.WriteClipboard(a.nowPlaying.lyrics.text)
			a.notice, *open = "Lyrics copied", false
		}
	})
}

const centeredWithinDIPs = 0.5

const (
	nearUnsungOpacity = 0.38
	opacityFalloff    = 0.10
	farUnsungOpacity  = 0.18
	nearUnsungSize    = 0.95
	sizeFalloff       = 0.03
	farUnsungSize     = 0.88
)

func lyricLook(distance int) (opacity, size float32) {
	if distance == 0 {
		return 1, 1.02
	}
	k := float32(distance - 1)
	op := max(nearUnsungOpacity-opacityFalloff*k, farUnsungOpacity)
	sz := max(nearUnsungSize-sizeFalloff*k, farUnsungSize)
	return op, sz
}

const unsungWord = 0.35

func lyricWords(line lyrics.Line, at time.Duration, lit ui.Color, glow ...ui.Color) []ui.Span {
	sung := lyrics.IndexWordAt(line.Words, at)
	spans := make([]ui.Span, len(line.Words))
	glowColor := lit.Alpha(0.65)
	if len(glow) > 0 {
		glowColor = glow[0]
	}
	for i, word := range line.Words {
		color := lit.Alpha(unsungWord)
		var shadow ui.TextShadow
		if i <= sung {
			color = lit
			if glowColor.A > 0 {
				if i == sung {
					shadow = ui.NewTextShadow(0, 0, 14, glowColor)
				} else {
					shadow = ui.NewTextShadow(0, 0, 6, glowColor.Alpha(0.25))
				}
			}
		}
		spans[i] = ui.Span{Text: word.Text, Color: color, Shadow: shadow}
	}
	return spans
}

func (a *app) lyricLine(c *ui.Context, line lyrics.Line, at time.Duration, i, now int, follow *lyricsFollow, scroll *ui.ScrollState, viewport ui.Rect, sc m3.Scheme, compact bool) {
	distance := i - now
	if distance < 0 {
		distance = -distance
	}
	opacity, size := lyricLook(distance)
	text := line.Text
	if text == "" {
		text = "♪"
	}
	lit := sc.OnSurface
	if i == now && sc.Dark {
		lit = ui.RGB(255, 255, 255)
	}

	targetGlow := float32(0)
	if i == now && sc.Dark {
		targetGlow = 1
	}

	align, origin := a.lyricSide()
	row := ui.ButtonBase(c.Key(i)).FillWidth().Radius(m3.Large).Justify(align).
		Cursor(ui.CursorPointer).Label(text)
	if compact {
		row.Padding(6, 12)
	} else {
		row.Padding(10, 16)
	}
	row.Background(m3.StateFill(ui.Transparent, lit, row.Hovered(), row.Pressed(), row.FocusVisible()))

	glow := float32(0)
	if distance <= 2 {
		opacity = m3.Animate(row, "opacity", opacity, lyricFadeSpring)
		size = m3.Animate(row, "size", size, lyricLineSpring)
		glow = m3.Animate(row, "glow", targetGlow, lyricFadeSpring)
	}

	row.Opacity(opacity).TransformOrigin(origin, 0.5).Scale(size, size)

	glowColor := sc.Primary.Alpha(0.65 * glow)
	glowBlur := float32(14 * glow)

	style := m3.HeadlineMedium
	if compact {
		style = m3.TitleMedium
	}
	textSize := style.Size * a.lyricScale()
	row.Children(func() {
		if len(line.Words) > 0 {
			m3.EmphasizedRichText(c, style, lyricWords(line, at, lit, glowColor)...).FontSize(textSize).TextAlign(align).FontWeight(800).LineHeight(1.3)
			return
		}
		txt := m3.EmphasizedText(c, style, text).FontSize(textSize).TextAlign(align).FontWeight(800).TextColor(lit).LineHeight(1.3)
		if glow > 0.02 {
			txt.TextShadow(0, 0, glowBlur, glowColor)
		}
	})
	if row.Clicked() {
		follow.paused = false
		a.seek(line.At)
	}
	if i == now && follow.centerPending {
		bounds := row.LayoutBounds()
		if bounds.H > 0 && viewport.H > 0 {
			off := (bounds.Y + bounds.H/2) - (viewport.Y + viewport.H/2)
			switch {
			case !follow.settled:
				if max(off, -off) > centeredWithinDIPs {
					scroll.Y += off
				} else {
					follow.settled, follow.centerPending = true, false
				}
			default:
				follow.centerPending = false
				scroll.ScrollTo(0, scroll.Y+off, lyricScroll)
			}
		}
	}
}

var videoTitleNoiseRe = regexp.MustCompile(`(?i)\s*[\(\[](?:official\s+)?(?:music\s+|lyrical\s+|lyric\s+|full\s+|4k\s+|hd\s+)?(?:video|audio|mv|visualizer|teaser)[\)\]]|\s*\|.*$`)

func cleanLyricsTitle(title string) string {
	cleaned := videoTitleNoiseRe.ReplaceAllString(title, "")
	return strings.TrimSpace(cleaned)
}
