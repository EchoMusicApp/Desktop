package app

import (
	"hash/fnv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
)

// threadMessage is a line of the song as a message of the Messages theme:
// the line it is, the verse it is in, and whether it is sent (on the
// right) or received.
type threadMessage struct {
	line, verse int
	sent        bool
}

const threadShown = 7 // the most messages of a verse in sight

// The Messages theme's colors: a phone's chat bubbles.
var (
	sentBubble     = ui.RGB(10, 132, 255)
	receivedBubble = ui.RGB(38, 38, 41)
)

// messageThread makes each verse of the song a conversation, the two
// sides taking turns: the verse opens with a message coming in, and each
// turn is one to three lines, the same for the same words, a question
// ending it. A line with no words, or a long gap, ends a verse.
func messageThread(lines []lyrics.Line) []threadMessage {
	var thread []threadMessage
	verse, fresh, sent, left := -1, true, false, 0
	var lastSung time.Duration
	for i, line := range lines {
		text := strings.TrimSpace(line.Text)
		if text == "" {
			fresh = true
			continue
		}
		switch {
		case fresh || (len(thread) > 0 && line.At-lastSung > skyPause):
			verse, fresh, sent, left = verse+1, false, false, turnLength(text)
		case left == 0:
			sent, left = !sent, turnLength(text)
		}
		left--
		if strings.HasSuffix(text, "?") {
			left = 0 // a question is answered
		}
		lastSung = sungBy(lines, i)
		thread = append(thread, threadMessage{line: i, verse: verse, sent: sent})
	}
	return thread
}

// turnLength is how many lines a turn starting with text is: one or two
// mostly, now and then three.
func turnLength(text string) int {
	h := fnv.New32a()
	h.Write([]byte(text))
	return [...]int{1, 1, 2, 2, 3}[h.Sum32()%5]
}

// threadAt is the message being sung at at, the last sent so far, or -1
// between verses and before the first.
func threadAt(lines []lyrics.Line, thread []threadMessage, at time.Duration) int {
	if line, ok := lineAt(lines, lyrics.IndexAt(lines, at)); !ok || strings.TrimSpace(line.Text) == "" {
		return -1
	}
	cur := -1
	for cur+1 < len(thread) && lines[thread[cur+1].line].At <= at {
		cur++
	}
	return cur
}

// messagesLyrics draws each verse of the song as a text conversation in
// the middle of the screen, under the time: its first line a message that
// comes in, the rest sent back, each sent as it is sung, its words typing
// in one by one. A new message pushes the thread up; at the end of the
// verse the thread fades, for the next verse's.
func (a *app) messagesLyrics(c *ui.Context) {
	w, _ := c.Size()
	a.messagesPage(c, messagesRoom{size: min(max(w*0.0155, 16), 26), width: min(max(w*0.4, 360), 640), side: 24})
}

// messagesRoom is how the Messages theme is laid out: its text size, the
// thread's width, the room above and beside it, and whether the thread
// keeps to the bottom, as a chat does in a small window, rather than the
// middle.
type messagesRoom struct {
	size, width, top, side float32
	bottom                 bool
	// shadow darkens the edges of the words outside the bubbles, for them
	// to read over any window, with nothing behind them.
	shadow bool
}

// messagesPage is the song's name over the verse being sung as a
// conversation.
func (a *app) messagesPage(c *ui.Context, o messagesRoom) {
	l := &a.nowPlaying.lyrics
	at := a.effectivePosition()
	if a.effectivePlaying() {
		c.AnimationFrame()
	}
	thread := messageThread(l.synced)
	cur := threadAt(l.synced, thread, at)
	page := ui.Column(c.Key("fs-messages")).Grow(1).FillWidth().MinHeight(0).Padding(o.top, o.side, 8).
		AlignItems(ui.Center).Label("Messages lyrics")
	var head, room ui.Element
	var parts []ui.Element
	page.Children(func() {
		head = a.messagesHeader(c, o.size, o.shadow)
		room = ui.Column(c.Key("fs-thread-room")).Grow(1).MinHeight(0).FillWidth().Justify(pick(o.bottom, ui.End, ui.Center)).
			AlignItems(ui.Center).Clip()
		roomH := room.LayoutBounds().H
		room.Children(func() { parts = a.messagesThread(c, l.synced, thread, cur, at, o.size, o.width, o.shadow, roomH) })
	})
	if o.shadow {
		// Over any window, in the floating lyrics: the song's name, the time
		// and the bubbles, as far as they show, take the mouse there, and
		// not the room beside a short bubble.
		a.floatHit(head.LayoutBounds())
		for _, part := range parts {
			a.floatHit(rectAcross(part.LayoutBounds(), room.LayoutBounds()))
		}
	}
}

// messagesHeader names the song at the top of the conversation, as a
// chat names who it is with: its title, and its artist under it.
func (a *app) messagesHeader(c *ui.Context, size float32, shadow bool) ui.Element {
	white := ui.RGB(255, 255, 255)
	edge := pick(shadow, floatShadow, ui.Transparent)
	return ui.Column(c.Key("fs-thread-head")).AlignItems(ui.Center).Gap(2).Shrink(0).MaxWidth(720).Children(func() {
		ui.Text(c.Key("title"), a.current.Title).FontSize(size*0.95).FontWeight(700).TextColor(white).
			TextShadow(0, 1, 4, edge).SingleLine().TextAlign(ui.Center)
		if artist := shownArtist(a.current); artist != "" {
			ui.Text(c.Key("artist"), artist).FontSize(size*0.68).FontWeight(500).TextColor(white.Alpha(0.6)).
				TextShadow(0, 1, 4, edge).SingleLine().TextAlign(ui.Center)
		}
	})
}

// messagesThread is the verse being sung as a conversation, up to the
// message being sung, cur, under the time: what shows of it, the time and
// each bubble. Taller than room, as long messages
// make it, it rises by as much: the newest bubble shows, and the oldest go
// off the top.
func (a *app) messagesThread(c *ui.Context, lines []lyrics.Line, thread []threadMessage, cur int, at time.Duration, size, width float32, shadow bool, room float32) []ui.Element {
	white := ui.RGB(255, 255, 255)
	if cur < 0 {
		return nil
	}
	var parts []ui.Element
	verse := thread[cur].verse
	first := cur
	for first > 0 && thread[first-1].verse == verse && cur-first+1 < threadShown {
		first--
	}
	move := &ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.12}}
	talk := ui.Column(c.Key(threadKey{verse: verse})).Width(width).Shrink(0).Gap(size * 0.22)
	if h := talk.LayoutBounds().H; room > 0 && h > room {
		talk.Margin(room-h, 0, 0)
	}
	talk.
		Transition(ui.ElementTransition{
			Animation: move, Enter: &ui.Motion{Y: 12}, Exit: &ui.Motion{Y: -12, Scale: 0.97, Blur: 10},
			ExitDuration: 500 * time.Millisecond,
		}).Children(func() {
		stamp := "Today " + c.Now().Format("3:04")
		parts = append(parts, ui.Text(c.Key("stamp"), stamp).FontSize(size*0.58).FontWeight(600).TextColor(white.Alpha(0.55)).
			TextShadow(0, 1, 4, pick(shadow, floatShadow, ui.Transparent)).AlignSelf(ui.Center).Margin(0, 0, size*0.35))
		for i := first; i <= cur; i++ {
			m := thread[i]
			line := lines[m.line]
			end := line.At + 4*time.Second
			if next, ok := lineAt(lines, m.line+1); ok {
				end = next.At
			}
			last := i == cur || thread[i+1].sent != m.sent
			turn := i > first && thread[i-1].sent != m.sent
			parts = append(parts, messageBubble(c, i, lineWords(line, end), at, size, width*0.8, m.sent, last, turn, move))
		}
	})
	return parts
}

// threadKey keys a verse's thread, or a message of it.
type threadKey struct{ verse, message int }

// messageBubble is message i: on the right in blue when sent, on the
// left in grey when received, with a tail when it is the last of its
// side's in a row. It comes in a little large and settles; its words come
// in as they are sung, each popping up from small, the bubble wide enough
// from the first for all of them. A new message swooshes up from below,
// large and blurred as if moving fast, sharpening as it settles.
func messageBubble(c *ui.Context, i int, words []starWord, at time.Duration, size, maxW float32, sent, last, turn bool, move *ui.Animation) ui.Element {
	var bubble ui.Element
	white := ui.RGB(255, 255, 255)
	bg := pick(sent, sentBubble, receivedBubble)
	row := ui.Row(c.Key(threadKey{-1, i})).FillWidth().Shrink(0).Justify(pick(sent, ui.End, ui.Start)).
		TransformOrigin(pick[float32](sent, 1, 0), 1).
		Transition(ui.ElementTransition{
			Animation: move,
			Enter:     &ui.Motion{Y: size * 1.1, Scale: 1.16, Blur: 7, Opacity: 0.55},
			Exit:      &ui.Motion{Y: -10, Blur: 4},
		})
	if turn {
		row.Margin(size*0.35, 0, 0)
	}
	row.Children(func() {
		pad := size * 0.62
		r := size * 0.95
		b := ui.Row(c.Key("bubble")).MaxWidth(maxW).Shrink(1).Wrap().Gap(size*0.27).Padding(size*0.36, pad, size*0.4).
			AlignItems(ui.End).Background(bg)
		if last {
			corner := size * 0.6
			if sent {
				b.Radius(r, r, corner, r)
			} else {
				b.Radius(r, r, r, corner)
			}
			b.Draw(func(p *ui.Painter, box ui.Rect) { drawBubbleTail(p, box, size, sent, bg) })
		} else {
			b.Radius(r)
		}
		bubble = b
		b.Children(func() {
			pop := ui.Animation{Spring: ui.SpringOptions{Duration: 380 * time.Millisecond, Bounce: 0.45}}
			for j, w := range words {
				t := ui.Text(c.Key(j), w.text).FontSize(size).FontWeight(500).TextColor(white).
					LineHeight(1.25).Shrink(0).TransformOrigin(0, 1)
				in := t.AnimateTo("in", pick[float32](w.at <= at, 1, 0), pop)
				grow := 0.5 + 0.5*in
				t.Opacity(min(max(in, 0), 1)).Scale(grow, grow).Translate(0, (1-in)*size*0.35)
			}
		})
	})
	return bubble
}

// drawBubbleTail draws the tail curling out of the bottom corner of the
// bubble box on its side: the right when sent, the left when received.
func drawBubbleTail(p *ui.Painter, box ui.Rect, size float32, sent bool, color ui.Color) {
	k := size / 20
	// Drawn for the right; the left mirrors it.
	x := func(dx float32) float32 {
		if sent {
			return box.X + box.W + dx*k
		}
		return box.X - dx*k
	}
	bottom := box.Y + box.H
	var tail ui.Path
	tail.MoveTo(x(0), bottom-15*k).
		QuadTo(x(0), bottom-1*k, x(7), bottom+1.5*k).
		QuadTo(x(-3), bottom+2.5*k, x(-11), bottom-0.5*k).
		LineTo(x(-11), bottom-15*k).Close()
	p.FillPath(&tail, color)
}
