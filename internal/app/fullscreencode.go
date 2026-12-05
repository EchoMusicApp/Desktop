package app

import (
	"hash/fnv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
)

// The Code theme writes the song out as short lines of code in a
// monospace font: each line of the song cut into rows of two or three
// words, the words joined by dots as a name in code is, a row now and then
// calling its last word, as "till.the(road)", and the song's line ending
// on a semicolon or not. The row being sung is typed out letter by letter
// as it is sung, under a red block cursor, where the finished row will be;
// the two rows before it sit above, the older faded and out of focus.

const (
	codeShown     = 2                      // the rows above the one being sung
	codeMostWords = 3                      // a row's most words
	codeBlink     = 530 * time.Millisecond // the cursor's blink, on and off
	codeLetter    = 75 * time.Millisecond  // the longest a letter takes to type
	codeCharWidth = 0.62                   // a monospace letter's width, in its font size
)

// codeFamily is the Code theme's monospace font, the app font where the
// computer has none.
var codeFamily = floatingFont("mono").family

var (
	codeCursor = ui.RGB(255, 59, 48)
	codeName   = ui.RGB(146, 166, 236) // the words, pale blue
)

// A codeShape is how a row ends: plain, as "runs.dry"; with a semicolon,
// as "the.sky;"; or calling its last word, as "call.me(up)".
type codeShape uint8

const (
	codePlain codeShape = iota
	codeSemicolon
	codeCall
)

// A codeRow is a row of code: some of the words of a line of the song,
// part of them, the shape it ends in, and when it ends, as the next row
// starts.
type codeRow struct {
	line, part int
	words      []starWord
	shape      codeShape
	end        time.Duration
}

// codeSplit cuts n words into rows of at most codeMostWords, as even as
// they go, the longer first: 4 into 2 and 2, 5 into 3 and 2.
func codeSplit(n int) []int {
	if n <= 0 {
		return nil
	}
	rows := (n + codeMostWords - 1) / codeMostWords
	sizes := make([]int, rows)
	for i := range sizes {
		sizes[i] = n / rows
		if i < n%rows {
			sizes[i]++
		}
	}
	return sizes
}

// codeRows are the song's lines as rows of code, the same every time: a
// row inside a line calls its last word or not, and a line's last row
// ends on a semicolon or not.
func codeRows(lines []lyrics.Line) []codeRow {
	var rows []codeRow
	for i, line := range lines {
		end := codeEnd(lines, i)
		words := codeWords(line, end)
		h := fnv.New32a()
		h.Write([]byte(line.Text))
		seed := h.Sum32()
		from := 0
		sizes := codeSplit(len(words))
		for part, n := range sizes {
			r := codeRow{line: i, part: part, words: words[from : from+n], end: end}
			from += n
			pick := (seed >> (part * 3)) % 3
			switch {
			case part == len(sizes)-1 && pick != 0:
				r.shape = codeSemicolon
			case part < len(sizes)-1 && n > 1 && pick == 1:
				r.shape = codeCall
			}
			if len(rows) > 0 && rows[len(rows)-1].line == i {
				rows[len(rows)-1].end = r.words[0].at
			}
			rows = append(rows, r)
		}
	}
	return rows
}

// codeWord is a word as a name in code: without the commas, stops and
// marks at its ends, its apostrophes kept.
func codeWord(w string) string {
	return strings.TrimFunc(w, func(r rune) bool {
		return r != '\'' && r != '’' && (unicode.IsPunct(r) || unicode.IsSymbol(r))
	})
}

// codeWords are the words of a line, as code, and when each is sung.
func codeWords(line lyrics.Line, end time.Duration) []starWord {
	var words []starWord
	for _, w := range lineWords(line, end) {
		if w.text = codeWord(w.text); w.text != "" {
			words = append(words, w)
		}
	}
	return words
}

// codeText is a whole row as code.
func codeText(words []starWord, shape codeShape) string {
	var b strings.Builder
	for i, w := range words {
		switch {
		case i == 0:
		case shape == codeCall && i == len(words)-1:
			b.WriteString("(")
		default:
			b.WriteString(".")
		}
		b.WriteString(w.text)
	}
	switch shape {
	case codeCall:
		b.WriteString(")")
	case codeSemicolon:
		b.WriteString(";")
	}
	return b.String()
}

// codeTyping is how a row is typed by the song's time at: the words typed
// whole, the letters typed of the next, and whether the row is done. Each
// word is typed as it is sung, quickly, its letters over most of the time
// until the next word, and no slower than codeLetter each.
func codeTyping(words []starWord, at, end time.Duration) (whole, letters int, done bool) {
	for i, w := range words {
		if at < w.at {
			return i, 0, false
		}
		next := end
		if i+1 < len(words) {
			next = words[i+1].at
		}
		n := utf8.RuneCountInString(w.text)
		takes := min(max(next-w.at, 0)*7/10, time.Duration(n)*codeLetter)
		if takes > 0 && at-w.at < takes {
			typed := int(int64(n) * int64(at-w.at) / int64(takes))
			return i, min(max(typed, 1), n), false
		}
	}
	return len(words), 0, true
}

// codeTyped is what is typed of the row so far: the words typed whole
// joined by dots, and the one being typed after a space, as it is before
// it is joined on.
func codeTyped(words []starWord, whole, letters int) string {
	var parts []string
	for _, w := range words[:whole] {
		parts = append(parts, w.text)
	}
	typed := strings.Join(parts, ".")
	if letters > 0 && whole < len(words) {
		if whole > 0 {
			typed += " "
		}
		typed += string([]rune(words[whole].text)[:letters])
	}
	return typed
}

// codeSpans are a finished row's spans: the names, the dots and brackets
// a little dimmer, and the word called bright and bold.
func codeSpans(words []starWord, shape codeShape, name, mark, called ui.Color) []ui.Span {
	var spans []ui.Span
	for i, w := range words {
		last := i == len(words)-1
		switch {
		case i == 0:
		case shape == codeCall && last:
			spans = append(spans, ui.Span{Text: "(", Color: mark})
		default:
			spans = append(spans, ui.Span{Text: ".", Color: mark})
		}
		if shape == codeCall && last {
			spans = append(spans, ui.Span{Text: w.text, Color: called, Weight: 800})
			continue
		}
		spans = append(spans, ui.Span{Text: w.text, Color: name})
	}
	switch shape {
	case codeCall:
		spans = append(spans, ui.Span{Text: ")", Color: mark})
	case codeSemicolon:
		spans = append(spans, ui.Span{Text: ";", Color: mark})
	}
	return spans
}

// codeKey keys a row of the Code theme, or the empty prompt at a pause.
type codeKey struct {
	line, part int
	prompt     bool
}

// A codeCache holds the rows of code made of the lyrics keyed by key, for
// them not to be cut again every frame.
type codeCache struct {
	key  string
	rows []codeRow
}

// codeRowsFor are the rows of code of the lyrics l, cut once for each
// lyrics stored and kept while they play.
func (a *app) codeRowsFor(l *lyricsState) []codeRow {
	key := lyricsKey(l)
	cache := a.fullScreen.code
	if cache == nil || cache.key != key {
		cache = &codeCache{key: key, rows: codeRows(l.synced)}
		a.fullScreen.code = cache
	}
	return cache.rows
}

// codeNow is the row being sung at the song's time at, the line being
// sung index: the last of its rows to start, or -1 before its first starts
// or when it has no words.
func codeNow(rows []codeRow, index int, at time.Duration) int {
	cur := -1
	for i, r := range rows {
		if r.line > index {
			break
		}
		if r.line == index && r.words[0].at <= at {
			cur = i
		}
	}
	return cur
}

// codeLyrics draws the Code theme in its room: size is the font size of
// its rows, pinned whether it is in the floating lyrics' window, over any
// other, rather than full screen, where the song's name is written over
// it as a comment.
func (a *app) codeLyrics(c *ui.Context, size float32, pinned bool) {
	l := &a.nowPlaying.lyrics
	white := ui.RGB(255, 255, 255)
	at := a.effectivePosition()
	if a.effectivePlaying() {
		c.AnimationFrame()
	} else {
		c.After(codeBlink) // the cursor blinks on
	}
	index := lyrics.IndexAt(l.synced, at)
	rows := a.codeRowsFor(l)
	cur := codeNow(rows, index, at)
	// Pale blue, as code in a dark editor, the row being typed brighter.
	name, typing := codeName, codeName.Mix(white, 0.3)
	shadow := pick(pinned, floatShadow, ui.Transparent)

	page := ui.Column(c.Key("fs-code")).Grow(1).FillWidth().MinHeight(0).AlignItems(ui.Center).
		Padding(pick[float32](pinned, 6, 0), 24).Label("Code lyrics")
	room := page.LayoutBounds()
	if room.W <= 0 {
		c.AnimationFrame() // its size is known from the next frame
	}
	width := max(room.W-48, 120)
	page.Children(func() {
		if !pinned {
			title := "// " + a.current.Title
			if artist := shownArtist(a.current); artist != "" {
				title += " · " + artist
			}
			ui.Text(c.Key("code-title"), title).Font(codeFamily).FontSize(15).TextColor(white.Alpha(0.38)).
				SingleLine().Shrink(0).Margin(18, 0, 0)
		}
		stack := ui.Column(c.Key("code-stack")).Grow(1).MinHeight(0).FillWidth().Justify(ui.Center).
			AlignItems(ui.Center).Gap(size * 0.55).Clip()
		stack.Children(func() {
			move := &ui.Animation{Spring: ui.SpringOptions{Duration: 460 * time.Millisecond, Bounce: 0.1}}
			row := func(key codeKey, depth int, content func() ui.Element) {
				r := ui.Row(c.Key(key)).Justify(ui.Center).FillWidth().Shrink(0).PassThrough().
					Transition(ui.ElementTransition{
						Animation: move, Enter: &ui.Motion{Y: size * 0.8, Blur: 4},
						Exit: &ui.Motion{Y: -size * 0.6, Blur: 8}, ExitDuration: 420 * time.Millisecond,
					})
				soft := ui.Animation{Spring: ui.SpringOptions{Duration: 460 * time.Millisecond}}
				d := r.AnimateTo("depth", float32(depth), soft)
				// Each row as large as the next, the older ones fading and the
				// oldest out of focus.
				r.Opacity(1 - 0.26*min(d, 1) - 0.4*min(max(d-1, 0), 1)).Blur(max(d-1, 0) * 2.6)
				r.Children(func() {
					shown := content()
					if pinned {
						// The row's code, as far as it shows, takes the mouse in the
						// floating lyrics' window, and nothing else of the room.
						a.floatHit(rectAcross(shown.LayoutBounds(), stack.LayoutBounds()))
					}
				})
			}
			// The rows before, oldest first, up to the one being sung or, at a
			// pause, up to the line being sung.
			last := cur - 1
			if cur < 0 {
				last = -1
				for i, r := range rows {
					if r.line < index {
						last = i
					}
				}
			}
			for i := max(last-codeShown+1, 0); i <= last; i++ {
				r := rows[i]
				font := codeFit(size, codeText(r.words, r.shape), width)
				row(codeKey{line: r.line, part: r.part}, last-i+1, func() ui.Element {
					return ui.RichText(c.Key("text"), codeSpans(r.words, r.shape, name, name.Alpha(0.7), white)...).
						Font(codeFamily).FontSize(font).FontWeight(600).SingleLine().Shrink(0).
						TextShadow(0, 1, 5, shadow).PassThrough()
				})
			}
			if cur < 0 {
				// Before the first line, at a pause and between a line's start
				// and its first word, the cursor waits.
				row(codeKey{line: index, prompt: true}, 0, func() ui.Element { return a.codeCursor(c, size, false) })
				return
			}
			r := rows[cur]
			whole, letters, done := codeTyping(r.words, at, r.end)
			final := codeText(r.words, r.shape)
			font := codeFit(size, final, width)
			row(codeKey{line: r.line, part: r.part}, 0, func() ui.Element {
				// The finished row and its cursor, unseen, size the box the row
				// is typed into from its left, for it to end where it is
				// centered. What is typed, and its cursor, is what shows.
				var typed ui.Element
				ui.Box(c.Key("typing")).Shrink(0).PassThrough().Children(func() {
					ui.Row(c.Key("size")).AlignItems(ui.Center).Opacity(0).Children(func() {
						ui.Text(c.Key("text"), final).Font(codeFamily).FontSize(font).FontWeight(600).SingleLine().Shrink(0)
						a.codeCursor(c, font, true)
					})
					typed = ui.Row(c.Key("typed")).Absolute().Left(0).Top(0).Bottom(0).AlignItems(ui.Center)
					typed.Children(func() {
						if done {
							ui.RichText(c.Key("text"), codeSpans(r.words, r.shape, typing, typing.Alpha(0.7), white)...).
								Font(codeFamily).FontSize(font).FontWeight(600).SingleLine().Shrink(0).TextShadow(0, 1, 5, shadow)
						} else if text := codeTyped(r.words, whole, letters); text != "" {
							ui.Text(c.Key("text"), text).Font(codeFamily).FontSize(font).FontWeight(600).TextColor(typing).
								SingleLine().Shrink(0).TextShadow(0, 1, 5, shadow)
						}
						a.codeCursor(c, font, !done)
					})
				})
				return typed
			})
		})
	})
}

// codeCursor is the red block the row is typed under: solid while it
// types, blinking while it waits.
func (a *app) codeCursor(c *ui.Context, font float32, typing bool) ui.Element {
	on := typing || c.Now().UnixMilli()/codeBlink.Milliseconds()%2 == 0
	return ui.Box(c.Key("cursor")).Size(font*0.55, font*1.05).Shrink(0).Margin(0, 0, 0, font*0.08).
		Background(codeCursor.Alpha(pick[float32](on, 1, 0))).PassThrough()
}

// codeEnd is when line i of lines ends: as the next starts.
func codeEnd(lines []lyrics.Line, i int) time.Duration {
	if next, ok := lineAt(lines, i+1); ok {
		return next.At
	}
	if line, ok := lineAt(lines, i); ok {
		return line.At + 4*time.Second
	}
	return 0
}

// codeFit is the font size up to size at which text, in the monospace
// font, fits width.
func codeFit(size float32, text string, width float32) float32 {
	n := float32(utf8.RuneCountInString(text) + 2) // and the cursor
	return max(min(size, width/(n*codeCharWidth)), 9)
}

// drawCodeBackdrop is the Code theme's background: deep navy, lit cool
// blue from the left and warm red from the right edge, darker at the top
// and bottom.
func drawCodeBackdrop(p *ui.Painter, r ui.Rect) {
	p.Fill(r, ui.RGB(8, 11, 24), 0)
	big := max(r.W, r.H)
	glow := func(center ui.Point, radius, alpha float32, color ui.Color) {
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: center, Radius: big * radius, Oklab: true,
			Stops: []ui.GradientStop{{Color: color.Alpha(alpha), At: 0}, {Color: color.Alpha(alpha * 0.35), At: 0.5}, {Color: ui.Transparent, At: 1}},
		}, 0)
	}
	glow(ui.Point{X: 0.22, Y: 0.55}, 0.75, 0.42, ui.RGB(36, 86, 168))
	glow(ui.Point{X: 1.02, Y: 0.5}, 0.5, 0.5, ui.RGB(214, 70, 58))
	dark := ui.RGB(4, 5, 12)
	p.FillGradient(r, ui.LinearGradient{From: dark.Alpha(0.55), To: ui.Transparent, Angle: 180, End: 0.35}, 0)
	p.FillGradient(r, ui.LinearGradient{From: ui.Transparent, To: dark.Alpha(0.6), Angle: 180, Start: 0.65, End: 1}, 0)
}
