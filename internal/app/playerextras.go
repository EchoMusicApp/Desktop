package app

import (
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

// say shows a notice with a button that does something about it.
func (a *app) say(text, action string, run func()) {
	a.notice, a.noticeAction = text, noticeAction{about: text, label: action, run: run}
}

type noticeAction struct {
	about, label string
	run          func()
}

// flash is the short on-screen answer to a key press, for a control that may be out of sight.
type flash struct {
	icon  *ui.SVG
	text  string
	level float64
	fresh bool
	until time.Time
}

const flashTime = 1400 * time.Millisecond

func (a *app) flashText(icon *ui.SVG, text string) {
	a.flash = flash{icon: icon, text: text, level: -1, fresh: true}
}

func (a *app) flashVolume() {
	a.flash = flash{icon: a.volumeIcon(), text: strconv.Itoa(int(math.Round(a.volume))) + "%", level: a.volume / 100, fresh: true}
}

func (a *app) flashView(c *ui.Context) {
	f := &a.flash
	if f.text == "" {
		return
	}
	if f.fresh {
		f.fresh, f.until = false, c.Now().Add(flashTime)
	}
	left := f.until.Sub(c.Now())
	if left <= 0 {
		*f = flash{}
		return
	}
	c.After(left)
	sc := m3.Of(c).Scheme
	ui.Row(c.Key("flash")).Absolute().Left(0).Right(0).Top(76).Justify(ui.Center).PassThrough().Transition(m3.Fade(m3.EffectsFast)).Children(func() {
		pill := ui.Row(c).Height(48).Padding(0, 20, 0, 16).Gap(12).AlignItems(ui.Center).Radius(m3.Full).
			Background(sc.Raised()).Border(1, sc.Hairline())
		m3.Elevation(c, pill, 4)
		pill.Children(func() {
			ui.Icon(c, f.icon).FontSize(22).TextColor(sc.Primary)
			if f.level >= 0 {
				ui.Row(c).Width(140).Height(6).Radius(m3.Full).Background(sc.OnSurface.Alpha(0.16)).Children(func() {
					ui.Box(c).Width(140 * float32(f.level)).Height(6).Radius(m3.Full).Background(sc.Primary)
				})
			}
			m3.EmphasizedText(c, m3.LabelLarge, f.text).TextColor(sc.OnSurface).FontFeatures("tnum")
		})
	})
}

func (a *app) flashShuffle() {
	text := "Shuffle off"
	if a.shuffle {
		text = "Shuffle on"
	}
	a.flashText(m3.IconShuffle, text)
}

func (a *app) repeatLabel() string {
	switch a.repeat {
	case repeatQueue:
		return "Repeat the queue"
	case repeatTrack:
		return "Repeat this song"
	}
	return "Repeat off"
}

const seekStep = 10 * time.Second

func (a *app) seekBy(step time.Duration) {
	if a.total <= 0 {
		return
	}
	at := min(max(a.playbackPosition()+step, 0), a.total)
	a.seek(at)
	a.scrub = at.Seconds()
	icon := m3.IconArrowForward
	if step < 0 {
		icon = m3.IconArrowBack
	}
	a.flashText(icon, clock(at)+" of "+clock(a.total))
}

func (a *app) stepSpeed(step int) {
	speed := a.speedFor(a.current)
	i := slices.IndexFunc(playbackSpeeds, func(s float64) bool { return s >= speed })
	next := playbackSpeeds[min(max(i+step, 0), len(playbackSpeeds)-1)]
	a.setSpeed(next)
	a.flashText(m3.IconSchedule, "Speed "+speedLabel(next))
}

func (a *app) copyCurrentLink(c *ui.Context) {
	if a.current.VideoID == "" {
		return
	}
	c.WriteClipboard(youtube.WatchURL(a.current.VideoID))
	a.notice = "Link copied"
}

func (a *app) retryCurrent() { a.start(a.current) }

func (q *queue) snapshot() queue {
	kept := *q
	kept.items, kept.shuffleKept, kept.generated = slices.Clone(q.items), slices.Clone(q.shuffleKept), maps.Clone(q.generated)
	return kept
}

// undoQueue puts the queue back, on the song that plays now.
func (a *app) undoQueue(before queue) func() {
	return func() {
		at := before.find(a.current.VideoID)
		if at < 0 {
			a.notice = "The song changed, so the queue stays as it is"
			return
		}
		a.queue = before
		a.queue.index = at
		a.queueChanged()
		a.notice = "Queue restored"
	}
}

// shuffleRest mixes the songs still to come and leaves the recommendations after them.
func (q *queue) shuffleRest() bool {
	limit := q.limit(false)
	if q.index < 0 || limit-q.index <= 2 {
		return false
	}
	rest := q.items[q.index+1 : limit]
	rand.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	q.playNext = ""
	return true
}

func (a *app) shuffleRest() {
	before := a.queue.snapshot()
	if a.queue.shuffleRest() {
		a.queueChanged()
		a.say("Mixed the songs still to come", "Undo", a.undoQueue(before))
	}
}

// playTime adds up the lengths, or returns 0 when one is unknown and the sum would be wrong.
func playTime(items []youtube.MusicItem) time.Duration {
	var sum time.Duration
	for _, item := range items {
		length := parseDuration(item.Duration)
		if length <= 0 {
			return 0
		}
		sum += length
	}
	return sum
}

func longTime(d time.Duration) string {
	minutes := int(d.Round(time.Minute) / time.Minute)
	switch {
	case d <= 0:
		return ""
	case minutes < 1:
		return "1 min"
	case minutes < 60:
		return strconv.Itoa(minutes) + " min"
	case minutes%60 == 0:
		return strconv.Itoa(minutes/60) + " hr"
	}
	return strconv.Itoa(minutes/60) + " hr " + strconv.Itoa(minutes%60) + " min"
}

func pluralSongs(n int) string {
	if n == 1 {
		return "1 song"
	}
	return strconv.Itoa(n) + " songs"
}

func songTotals(items []youtube.MusicItem) string {
	text := pluralSongs(len(items))
	if length := longTime(playTime(items)); length != "" {
		text += " · " + length
	}
	return text
}

// queueEnds tells when the queue runs out at the current speed.
func (a *app) queueEnds(now time.Time) string {
	q := &a.queue
	limit := q.limit(a.settings.AutoPlay)
	if a.total <= 0 || q.index+1 > limit || a.repeat != repeatOff {
		return ""
	}
	rest := playTime(q.items[q.index+1 : limit])
	if rest == 0 && q.index+1 < limit {
		return ""
	}
	left := rest + a.total - time.Duration(a.scrub*float64(time.Second))
	return "ends " + now.Add(time.Duration(float64(left)/a.speedFor(a.current))).Format("15:04")
}

const upNextNotice = 20 * time.Second

// comingUp names the next song while the last seconds of this one play.
func (a *app) comingUp() (youtube.MusicItem, bool) {
	left := a.total - time.Duration(a.scrub*float64(time.Second))
	if a.total < 2*upNextNotice || left > upNextNotice || a.scrubbing {
		return youtube.MusicItem{}, false
	}
	_, next, ok := a.following()
	return next, ok && next.Title != "" && next.VideoID != a.current.VideoID
}

func (a *app) segmentMarks() [][2]float64 {
	if a.skips.videoID != a.current.VideoID {
		return nil
	}
	marks := make([][2]float64, 0, len(a.skips.found))
	for _, part := range a.skips.found {
		marks = append(marks, [2]float64{part.Start.Seconds(), part.End.Seconds()})
	}
	return marks
}

// scrubberWith is the seek bar. The time on the right switches between the length and what is left.
func (a *app) scrubberWith(c *ui.Context, role m3.Role, gap, timeWidth, thickness float32) {
	sc := m3.Of(c).Scheme
	known := a.total > 0
	total := a.total.Seconds()
	position := &a.scrub
	if known {
		a.scrub = min(a.scrub, total)
	} else {
		var disabledPosition float64
		total, position = 1, &disabledPosition
	}
	seconds := func(v float64) time.Duration { return time.Duration(v * float64(time.Second)) }
	ui.Row(c).Gap(gap).AlignItems(ui.Center).FillWidth().Children(func() {
		m3.Text(c, role, clock(seconds(*position))).
			MinWidth(timeWidth).NoWrap().TextAlign(ui.End).Shrink(0).TextColor(sc.OnSurfaceVariant).FontFeatures("tnum")
		spec := m3.SliderSpec{
			Label: "Position", Key: "scrubber", Thickness: thickness, Wavy: a.settings.WavyProgress, Waving: a.effectivePlaying(), Disabled: !known,
		}
		if known {
			spec.Preview = func(v float64) string { return clock(seconds(v)) }
			spec.Marks = a.segmentMarks()
		}
		slider := m3.Slider(c, position, 0, total, spec)
		if slider.Pressed() {
			a.scrubbing = true
		}
		if a.scrubbing && !slider.Pressed() {
			a.scrubbing = false
			a.seek(seconds(a.scrub))
		} else if slider.Changed() && !slider.Pressed() {
			a.seek(seconds(a.scrub))
		}
		text, label := clock(a.total), "Show the time left"
		if a.settings.ShowRemaining && known {
			text, label = "-"+clock(a.total-seconds(a.scrub)), "Show the full length"
		}
		end := ui.ButtonBase(c.Key("scrubber-end")).MinWidth(timeWidth).Shrink(0).Cursor(ui.CursorPointer).Label(label).Tooltip(label).Disabled(!known)
		end.Children(func() {
			m3.Text(c, role, text).NoWrap().TextColor(sc.OnSurfaceVariant).FontFeatures("tnum")
		})
		if end.Clicked() {
			a.settings.ShowRemaining = !a.settings.ShowRemaining
			a.saveSettings()
		}
	})
}

// playerPill is a small button that shows a setting which is on, such as the speed.
func (a *app) playerPill(c *ui.Context, key string, icon *ui.SVG, text, label string) ui.Element {
	sc := m3.Of(c).Scheme
	pill := ui.ButtonBase(c.Key(key))
	pill.Height(28).PaddingX(10).Gap(5).AlignItems(ui.Center).Radius(m3.Full).Shrink(0).Cursor(ui.CursorPointer).Label(label).Tooltip(label).
		Background(m3.StateFill(sc.Primary.Alpha(0.14), sc.Primary, pill.Hovered(), pill.Pressed(), pill.FocusVisible()))
	pill.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(14).TextColor(sc.Primary)
		}
		m3.EmphasizedText(c, m3.LabelMedium, text).TextColor(sc.Primary).NoWrap().FontFeatures("tnum")
	})
	return pill
}

// playerPills shows the speed and the sleep timer while they change what plays.
func (a *app) playerPills(c *ui.Context, key string) {
	if speed := a.speedFor(a.current); speed != 1 {
		if a.playerPill(c, key+"-speed-pill", nil, speedLabel(speed), "Back to normal speed").Clicked() {
			a.setSpeed(1)
		}
	}
	if a.sleepTimer.on() {
		if a.playerPill(c, key+"-sleep-pill", m3.IconSchedule, a.sleepTimer.label(c.Now()), "Turn off the sleep timer").Clicked() {
			a.cancelSleepTimer()
			a.notice = "Sleep timer turned off"
		}
	}
}

// nextUp previews the next song and plays it when chosen.
func (a *app) nextUp(c *ui.Context, key string, ink ui.Color) {
	_, next, ok := a.following()
	if !ok || next.Title == "" || next.VideoID == a.current.VideoID {
		return
	}
	card := ui.ButtonBase(c.Key(key))
	card.Height(52).Padding(6, 16, 6, 6).Gap(12).AlignItems(ui.Center).Radius(m3.Medium).MinWidth(0).MaxWidth(360).Cursor(ui.CursorPointer).
		Label("Play the next song: " + next.Title).
		Background(m3.StateFill(ink.Alpha(0.07), ink, card.Hovered(), card.Pressed(), card.FocusVisible()))
	card.Children(func() {
		a.art(c, next.Thumbnail, 96, 40, m3.Small)
		ui.Column(c).MinWidth(0).Shrink(1).Children(func() {
			m3.Text(c, m3.LabelSmall, "Next").TextColor(ink.Alpha(0.65))
			m3.EmphasizedText(c, m3.BodyMedium, next.Title).SingleLine().TextColor(ink)
		})
	})
	if card.Clicked() {
		a.advance()
	}
}

func (a *app) lyricScale() float32 { return 1 + 0.15*float32(a.settings.LyricsSize) }

func (a *app) lyricSide() (ui.Align, float32) {
	if a.settings.LyricsCentered {
		return ui.Center, 0.5
	}
	return ui.Start, 0
}
