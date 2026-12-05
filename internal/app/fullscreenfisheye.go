package app

import (
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

// The Fisheye theme shows the words of the line being sung stacked one
// over the next, large, as seen through a round fisheye lens, as a
// security camera sees: the word being sung blown up in the middle, the
// word before it above and the next two below bent into curves and
// squeezed smaller toward the lens's rim. Four words show at a time, and
// the lens rolls down to each word as it is sung; a new line starts
// afresh.

const (
	fishZoom   = 1.65 // how much larger the middle of the lens shows the page
	fishBefore = 1    // the words shown before the one being sung
	fishAfter  = 2    // and after it
	fishRim    = 0.985
)

func abs32(v float32) float32 { return max(v, -v) }

// fishLens is how a lens of radius R shows a point r from the middle of the
// flat page: how far from its middle, the middle magnified fishZoom times
// and the rest squeezed toward the rim, which nothing reaches; and how much
// larger it shows things there along the radius and around it.
func fishLens(r, R float32) (shown, radial, round float32) {
	m := float64(fishZoom) * math.Pi / 2
	u := float64(r) * m / float64(R)
	shown = R * 2 / math.Pi * float32(math.Atan(u))
	radial = fishZoom / float32(1+u*u)
	round = fishZoom
	if r > 1e-3 {
		round = shown / r
	}
	return
}

// A fishWord is a word of the song on the flat page, centered on its row:
// its middle's height, how much smaller than the page's size a word too
// long for the lens is drawn, and where each of its letters ends, from
// its left, at that size.
type fishWord struct {
	text  string
	at    time.Duration
	line  int
	y     float32
	scale float32
	edges []float32
}

// A fishPage is the whole song laid out flat at a font size, a word to a
// row, made once for each song and size.
type fishPage struct {
	key   string
	words []fishWord
	first []int // each line's first word, or the next line's for one without words
}

// fishPageFor is the playing song's page at size, its words no wider than
// width.
func (a *app) fishPageFor(c *ui.Context, lines []lyrics.Line, size, width float32, pinned bool) *fishPage {
	l, fs := &a.nowPlaying.lyrics, &a.fullScreen
	key := lyricsKey(l) + "|" + time.Duration(size*1000).String() + "|" + time.Duration(width*1000).String()
	cache := &fs.fish
	if pinned {
		cache = &fs.pinnedFish
	}
	if *cache != nil && (*cache).key == key {
		return *cache
	}
	measure := func(s string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: size, Weight: 800})
		return w
	}
	page := &fishPage{key: key, first: make([]int, len(lines))}
	y := float32(0)
	for i, line := range lines {
		page.first[i] = len(page.words)
		for _, w := range lineWords(line, codeEnd(lines, i)) {
			runes := []rune(w.text)
			edges := make([]float32, len(runes)+1)
			for k := 1; k <= len(runes); k++ {
				edges[k] = measure(string(runes[:k]))
			}
			scale := min(1, width/max(edges[len(runes)], 1))
			for k := range edges {
				edges[k] *= scale
			}
			y += size * scale * 0.55
			page.words = append(page.words, fishWord{text: w.text, at: w.at, line: i, y: y, scale: scale, edges: edges})
			y += size * scale * 0.55
		}
		y += size * 0.8 // a gap between lines
	}
	*cache = page
	return page
}

// fishKey keys a letter of the Fisheye theme.
type fishKey struct{ word, letter int }

// fisheyeLyrics draws the Fisheye theme in its room, over the full
// screen's background or, pinned, over any window, its letters reading by
// their shadows.
func (a *app) fisheyeLyrics(c *ui.Context, pinned bool) {
	l := &a.nowPlaying.lyrics
	sc := m3.Of(c).Scheme
	white := ui.RGB(255, 255, 255)
	at := a.effectivePosition()
	index := lyrics.IndexAt(l.synced, at)
	if a.effectivePlaying() {
		// Drawn again when the next word or line comes, not every frame: the
		// lens's own springs draw it as it moves.
		a.fishWake(c, l.synced, index, at)
	}
	room := ui.Box(c.Key("fs-fisheye")).Grow(1).FillWidth().MinHeight(0).Clip().Label("Fisheye lyrics")
	b := room.LayoutBounds()
	if b.W <= 0 || b.H <= 0 || len(l.synced) == 0 {
		c.AnimationFrame() // its size is known from the next frame
		return
	}
	line, ok := lineAt(l.synced, index)
	if !ok || strings.TrimSpace(line.Text) == "" {
		return // before the first line and between verses, nothing
	}
	room.Label(line.Text) // what a screen reader reads: the line being sung
	R := min(b.W, b.H) * pick[float32](pinned, 0.49, 0.47)
	size := R * 0.27
	page := a.fishPageFor(c, l.synced, size, R*1.2, pinned)

	// The lens is on the word being sung, or the line's first before it is.
	first := page.first[index]
	last := first
	for last+1 < len(page.words) && page.words[last+1].line == index {
		last++
	}
	if first >= len(page.words) || page.words[first].line != index {
		return
	}
	cur := -1
	for k := first; k <= last; k++ {
		if page.words[k].at <= at {
			cur = k
		}
	}
	focus := max(cur, first)
	follow := ui.Animation{Spring: ui.SpringOptions{Duration: 560 * time.Millisecond, Bounce: 0.14}}
	cy := room.AnimateTo("y", page.words[focus].y, follow)
	ox, oy := b.W/2, b.H/2
	if cur >= 0 && !pinned {
		// One soft glow behind the word being sung, rather than one round
		// each of its letters.
		glow := sc.Tertiary
		g := page.words[cur]
		gy := (g.y - cy) * fishZoom
		wide := min(g.edges[len(g.edges)-1]*fishZoom*0.75, R*1.1)
		room.Draw(func(p *ui.Painter, r ui.Rect) {
			// Square, so the glow has faded out before its edges.
			area := ui.Rect{X: r.X + ox - wide, Y: r.Y + oy + gy - wide, W: wide * 2, H: wide * 2}
			p.FillRadialGradient(area, ui.RadialGradient{
				Center: ui.Point{X: 0.5, Y: 0.5}, Radius: wide, Oklab: true,
				Stops: []ui.GradientStop{{Color: glow.Alpha(0.28), At: 0}, {Color: glow.Alpha(0.1), At: 0.5}, {Color: ui.Transparent, At: 1}},
			}, 0)
		})
	}

	room.Children(func() {
		for k := max(focus-fishBefore, first); k <= min(focus+fishAfter, last); k++ {
			w := page.words[k]
			// The word sung before bright, the one being sung brightest, those
			// to come faint.
			tone := float32(0.42)
			switch {
			case k == cur:
				tone = 1
			case k < cur:
				tone = 0.85
			}
			font := size * w.scale
			lh := font * 1.3
			left := -w.edges[len(w.edges)-1] / 2
			// A word whose letters join or stack, as Arabic's or Hindi's do,
			// is bent as one: drawn letter by letter they would come apart.
			pieces := []rune(w.text)
			whole := needsShaping(w.text)
			if whole {
				pieces = pieces[:1]
			}
			var shown ui.Rect // where the word shows, in the window
			for i := range pieces {
				text, from, to := string(pieces[i]), w.edges[i], w.edges[i+1]
				if whole {
					text, from, to = w.text, 0, w.edges[len(w.edges)-1]
				}
				fx := left + (from+to)/2
				fy := w.y - cy
				r := float32(math.Hypot(float64(fx), float64(fy)))
				d, radial, round := fishLens(r, R)
				if d > R*fishRim {
					continue
				}
				// Faint toward the rim, as a lens darkens at its edge.
				alpha := tone * min(max((fishRim-d/R)/0.3, 0), 1)
				turn := float32(math.Atan2(float64(fy), float64(fx)) * 180 / math.Pi)
				lw := to - from + font*0.3
				t := ui.Text(c.Key(fishKey{k, i}), text).FontSize(font).FontWeight(800).LineHeight(1.3).
					SingleLine().TextAlign(ui.Center).Absolute().Left(ox+fx*round-lw/2).Top(oy+fy*round-lh/2).
					Width(lw).Height(lh).TextColor(white.Alpha(alpha)).PassThrough().TransformOrigin(0.5, 0.5).
					Transform(ui.Rotation(-turn).Then(ui.Scaling(radial, round)).Then(ui.Rotation(turn))).
					Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Enter: &ui.Motion{Scale: 0.85}, Exit: &ui.Motion{Scale: 0.9}})
				if pinned {
					t.TextShadow(0, 1, 3, floatShadow.Alpha(0.85*alpha))
					// The letter as the lens shows it: enlarged, and squeezed
					// along the way to the middle.
					box := lensBox(ui.Point{X: b.X + ox + fx*round, Y: b.Y + oy + fy*round}, lw, lh, turn, radial, round)
					shown = rectAround(shown, rectAcross(box, b))
				}
			}
			// The words take the mouse in the floating lyrics' window, and
			// nothing else of the lens.
			a.floatHit(shown)
		}
	})
}

// lensBox is the box around a w by h box centered at mid, turned by
// -turn degrees, scaled radial by round, and turned back, as a letter
// through the lens is drawn.
func lensBox(mid ui.Point, w, h, turn, radial, round float32) ui.Rect {
	sin, cos := math.Sincos(float64(turn) * math.Pi / 180)
	s, k := float32(sin), float32(cos)
	lo, hi := ui.Point{X: mid.X, Y: mid.Y}, ui.Point{X: mid.X, Y: mid.Y}
	for _, corner := range [][2]float32{{-w / 2, -h / 2}, {w / 2, -h / 2}, {-w / 2, h / 2}, {w / 2, h / 2}} {
		x, y := corner[0], corner[1]
		// Turned by -turn, scaled, turned back by turn.
		x, y = x*k+y*s, -x*s+y*k
		x, y = x*radial, y*round
		x, y = x*k-y*s, x*s+y*k
		lo.X, lo.Y = min(lo.X, mid.X+x), min(lo.Y, mid.Y+y)
		hi.X, hi.Y = max(hi.X, mid.X+x), max(hi.Y, mid.Y+y)
	}
	return ui.Rect{X: lo.X, Y: lo.Y, W: hi.X - lo.X, H: hi.Y - lo.Y}
}

// needsShaping reports whether word is written in letters that join or
// stack, and change their shapes as they do, or are written from right to
// left, so that it reads only drawn whole: with marks over or under its
// letters, or in Hebrew, Arabic, Syriac, the scripts of India, Thai, Lao,
// Tibetan, Myanmar, Khmer or Mongolian.
func needsShaping(word string) bool {
	for _, r := range word {
		switch {
		case unicode.In(r, unicode.M), // marks over or under letters
			r >= 0x0590 && r <= 0x05FF, // Hebrew, right to left
			r >= 0xFB1D && r <= 0xFB4F, // Hebrew's joined forms
			r >= 0x0600 && r <= 0x08FF, // Arabic, Syriac, Thaana, N'Ko and the rest
			r >= 0x0900 && r <= 0x0DFF, // the scripts of India and Sri Lanka
			r >= 0x0E00 && r <= 0x0FFF, // Thai, Lao and Tibetan
			r >= 0x1000 && r <= 0x109F, // Myanmar
			r >= 0x1780 && r <= 0x18AF, // Khmer and Mongolian
			r >= 0xFB50 && r <= 0xFDFF, // Arabic's joined forms
			r >= 0xFE70 && r <= 0xFEFF:
			return true
		}
	}
	return false
}

// fishWake asks for the Fisheye theme to be drawn again when the next word
// of the line being sung, index, is sung after at, or the next line starts.
func (a *app) fishWake(c *ui.Context, lines []lyrics.Line, index int, at time.Duration) {
	next := codeEnd(lines, index)
	if line, ok := lineAt(lines, index); ok {
		for _, w := range lineWords(line, next) {
			if w.at > at {
				next = w.at
				break
			}
		}
	} else if first, ok := lineAt(lines, 0); ok && index < 0 {
		next = first.At
	}
	c.After(min(max(next-at, 16*time.Millisecond), time.Second))
}
