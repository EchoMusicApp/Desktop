package app

import (
	"hash/fnv"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

// The full screen's lyrics themes: the scrolling list of every line
// (Classic), or a theme that draws the line being sung.
var fullScreenThemes = []floatOption{{"", "Classic"}, {"constellation", "Constellation"}, {"messages", "Messages"}, {"fisheye", "Fisheye"}, {"code", "Code"}}

// fullScreenThemePicker is the menu of lyrics themes in the full screen's
// top bar, beside the choice of music art or lyrics.
func (a *app) fullScreenThemePicker(c *ui.Context) {
	fs, s := &a.fullScreen, &a.settings
	chosen := floatChosen(fullScreenThemes, s.FullScreenLyricsTheme)
	anchor := m3.Button(c, m3.ButtonSpec{
		Label: chosen.label, Icon: m3.IconExpandMore, IconRotation: pick[float32](fs.themeMenu, 180, 0),
		Kind: m3.Tonal, Size: m3.Small40, Key: "fs-theme",
	}).Tooltip("Lyrics theme")
	if anchor.Clicked() {
		fs.themeMenu = !fs.themeMenu
	}
	if !fs.themeMenu {
		return
	}
	sc := m3.Of(c).Scheme
	m3.Menu(c, anchor, &fs.themeMenu, 200, func() {
		for _, o := range fullScreenThemes {
			item := m3.MenuItem(c, o.label, nil)
			if o.value == chosen.value {
				item.Background(sc.SecondaryContainer)
			}
			if item.Clicked() {
				fs.themeMenu = false
				if s.FullScreenLyricsTheme != o.value {
					s.FullScreenLyricsTheme = o.value
					fs.followed, fs.center = -1, true
					a.saveSettings()
				}
			}
		}
	})
}

// starWord is a word of the line being sung, and when it is sung.
type starWord struct {
	text string
	at   time.Duration
}

// lineWords splits a line into its words and when each is sung: by the
// lyrics' timed words where they have them, joined into whole words, and
// else spread over the line by their letters, from its start to end.
func lineWords(line lyrics.Line, end time.Duration) []starWord {
	type part struct {
		text     string
		from, to time.Duration
	}
	var parts []part
	switch {
	case len(line.Words) == 0:
		parts = []part{{line.Text, line.At, end}}
	case !strings.ContainsAny(line.Text, " \t") && spaceless(line.Text):
		// A language without spaces between its words: each timed piece
		// is one.
		for i, w := range line.Words {
			parts = append(parts, part{w.Text, w.At, end})
			if i > 0 {
				parts[i-1].to = w.At
			}
		}
	default:
		var text strings.Builder
		var from time.Duration
		open := false
		flush := func() {
			if t := strings.TrimSpace(text.String()); t != "" {
				parts = append(parts, part{text: t, from: from, to: end})
			}
			text.Reset()
			open = false
		}
		for _, w := range line.Words {
			if strings.HasPrefix(w.Text, " ") {
				flush()
			}
			if !open && strings.TrimSpace(w.Text) != "" {
				from, open = w.At, true
			}
			text.WriteString(w.Text)
			if strings.HasSuffix(w.Text, " ") {
				flush()
			}
		}
		flush()
		for i := 1; i < len(parts); i++ {
			parts[i-1].to = parts[i].from
		}
	}
	var words []starWord
	for _, p := range parts {
		fields := strings.Fields(p.text)
		letters := 0
		for _, f := range fields {
			letters += utf8.RuneCountInString(f)
		}
		at, span := p.from, max(p.to-p.from, 0)
		for _, f := range fields {
			words = append(words, starWord{f, at})
			if letters > 0 {
				at += span * time.Duration(utf8.RuneCountInString(f)) / time.Duration(letters)
			}
		}
	}
	return words
}

// spaceless reports whether text is in a script written without spaces
// between its words, as Chinese, Japanese or Thai, whose timed pieces are
// its words; a word of another, as one sung in syllables, is one word.
func spaceless(text string) bool {
	for _, r := range text {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao,
			unicode.Khmer, unicode.Myanmar, unicode.Tibetan) {
			return true
		}
	}
	return false
}

// sungBy is about when line i of lines has been sung: as its last timed
// word ends, or without timed words, after about as long as its words
// take; and no later than the next line starts.
func sungBy(lines []lyrics.Line, i int) time.Duration {
	line := lines[i]
	var done time.Duration
	if n := len(line.Words); n > 0 {
		last := line.Words[n-1]
		done = last.At + time.Duration(utf8.RuneCountInString(strings.TrimSpace(last.Text)))*120*time.Millisecond + 300*time.Millisecond
	} else {
		done = line.At + time.Duration(len(strings.Fields(line.Text)))*450*time.Millisecond + 600*time.Millisecond
	}
	if next, ok := lineAt(lines, i+1); ok {
		done = min(done, next.At)
	}
	return done
}

// lyricsKey names the lyrics stored, for what the themes make of them to
// be made again for others: other lyrics of the same song too.
func lyricsKey(l *lyricsState) string {
	key := l.videoID + "|" + strconv.Itoa(l.rev) + "|" + strconv.Itoa(len(l.synced))
	if len(l.synced) > 0 {
		key += "|" + l.synced[0].Text + "|" + l.synced[len(l.synced)-1].Text
	}
	return key
}

// starRand is a small random number generator that gives the same numbers
// from the same seed, for a song to keep its constellations.
type starRand uint64

func (r *starRand) next() float32 { // from 0 to 1
	*r += 0x9E3779B97F4A7C15
	z := uint64(*r)
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	z ^= z >> 31
	return float32(z>>40) / float32(1<<24)
}

// skyStar is a word of the song as a star of its constellation, at x, y
// in sky units, about the room a word needs.
type skyStar struct {
	text    string
	at      time.Duration
	line    int
	x, y    float32
	from    int   // the star before it, which it hangs from; -1 for the first
	link    int   // another star it is joined to, closing a shape; -1 for none
	side    uint8 // where its word sits by it: skyRight, skyLeft, skyAbove or skyBelow
	section int   // the constellation it is in; a pause in the song starts another
}

const (
	skyRight uint8 = iota
	skyLeft
	skyAbove
	skyBelow
)

// starSky is the song's constellations, for lyrics key.
type starSky struct {
	key   string
	stars []skyStar
}

const (
	skyMaxStars  = 16              // a constellation's most stars, about two lines, before the next starts
	skyPinStars  = 8               // in the floating lyrics' small window, about a line
	skyPinUnit   = 70              // a sky unit's pixels there, for its words to have the room they have full screen
	skyPause     = 7 * time.Second // a gap between lines this long starts another
	skyMinZoom   = 0.55
	skyMaxZoom   = 1.35
	skyPopIn     = 220 * time.Millisecond
	skyLinkGrows = 320 * time.Millisecond
	skyFadeOut   = 600 * time.Millisecond // a star's glow going, once the next word is sung
	skyDotIn     = 250 * time.Millisecond // the next star's dot coming out
)

// skySpots are where on the screen, in fractions of it, constellations go
// in turn, each somewhere other than the one before.
var skySpots = []ui.Point{{X: 0.5, Y: 0.46}, {X: 0.36, Y: 0.38}, {X: 0.64, Y: 0.6}, {X: 0.38, Y: 0.6}, {X: 0.62, Y: 0.38}}

// skyFrame is where the constellation section, starting at star first, is
// drawn in a room of w by h: a star at x, y in sky units is at ox+x*scale,
// oy+y*scale. The whole of it is in sight from its first star, so it stays
// still as it grows, in a part of the screen of its own.
func skyFrame(stars []skyStar, first int, w, h float32) (ox, oy, scale float32) {
	return skyFrameIn(stars, first, w, h, min(w, h)*0.12, false)
}

// skyFrameIn is skyFrame with unit pixels to a sky unit at its natural
// size; pinned, in the floating lyrics' window, the constellation fills
// the room, in its middle.
func skyFrameIn(stars []skyStar, first int, w, h, unit float32, pinned bool) (ox, oy, scale float32) {
	last := first
	for last+1 < len(stars) && stars[last+1].section == stars[first].section {
		last++
	}
	lo, hi := ui.Point{X: stars[first].x, Y: stars[first].y}, ui.Point{X: stars[first].x, Y: stars[first].y}
	for i := first; i <= last; i++ {
		lo.X, lo.Y = min(lo.X, stars[i].x), min(lo.Y, stars[i].y)
		hi.X, hi.Y = max(hi.X, stars[i].x), max(hi.Y, stars[i].y)
	}
	const margin = 1.1 // sky units around them, for their words
	fillW, fillH := float32(0.62), float32(0.58)
	if pinned {
		fillW, fillH = 0.98, 0.96
	}
	zoom := min(w*fillW/((hi.X-lo.X+2*margin)*unit), h*fillH/((hi.Y-lo.Y+2*margin)*unit))
	scale = unit * min(max(zoom, skyMinZoom), skyMaxZoom)
	cw, ch := (hi.X-lo.X+2*margin)*scale, (hi.Y-lo.Y+2*margin)*scale
	spot := skySpots[stars[first].section%len(skySpots)]
	if pinned {
		spot = ui.Point{X: 0.5, Y: 0.5}
	}
	// Its middle at its spot, as far as it fits clear of the top bar and the
	// song's title below.
	fit := func(at, size, from, to float32) float32 {
		if size >= to-from {
			return (from + to) / 2
		}
		return min(max(at, from+size/2), to-size/2)
	}
	cx := fit(spot.X*w, cw, w*0.05, w*0.95)
	cy := fit(spot.Y*h, ch, h*0.06, h*0.9)
	return cx - (lo.X+hi.X)/2*scale, cy - (lo.Y+hi.Y)/2*scale, scale
}

// skyLit is how much star i shines as the one being sung, from 0 to 1, at
// the song's time at with star cur sung last: all of it while it is, its
// glow going over skyFadeOut once the word sung next after it, by time, is.
func skyLit(stars []skyStar, i, cur int, at time.Duration) float32 {
	switch {
	case i == cur:
		return 1
	case stars[i].at > at:
		return 0
	}
	then, found := time.Duration(0), false
	for j, s := range stars {
		after := s.at > stars[i].at || s.at == stars[i].at && j > i
		if j != i && after && (!found || s.at < then) {
			then, found = s.at, true
		}
	}
	if !found {
		return 0
	}
	gone := float64(at-then) / float64(skyFadeOut)
	return float32(1 - min(max(gone, 0), 1))
}

// skyTrace is the star the line goes on to from star cur, the next word of
// its constellation, and how far along it the line has drawn, from 0 to 1:
// out as the word is sung, quick at first and slowing as it nears it.
// next is -1 when cur is its constellation's last.
func skyTrace(stars []skyStar, cur int, at time.Duration) (next int, part float32) {
	if cur < 0 {
		return -1, 0
	}
	// The next star of the constellation sung after it: one timed before
	// it is sung already.
	next = -1
	for j := cur + 1; j < len(stars) && stars[j].section == stars[cur].section; j++ {
		if stars[j].at >= stars[cur].at {
			next = j
			break
		}
	}
	if next < 0 {
		return -1, 0
	}
	gap := stars[next].at - stars[cur].at
	if gap <= 0 {
		return next, 1
	}
	t := min(max(float64(at-stars[cur].at)/float64(gap), 0), 1)
	return next, float32(1 - (1-t)*(1-t))
}

// buildStarSky makes constellations of a song's words in the order they
// are sung, each word a star a little way on from the one before, where
// there is room for it, the constellation growing in a cluster rather
// than running off in a line. A line with no words, a long
// gap or a full sky starts another constellation. The same song gets the
// same constellations, of at most most stars, but for a line longer.
func buildStarSky(lines []lyrics.Line, seed uint64, most int) []skyStar {
	var stars []skyStar
	rnd := starRand(seed)
	section, start, fresh := -1, 0, true
	heading := float64(rnd.next()) * 2 * math.Pi
	var lastSung time.Duration // when the line before was sung
	for li, line := range lines {
		end := line.At + 4*time.Second
		if next, ok := lineAt(lines, li+1); ok {
			end = next.At
		}
		words := lineWords(line, end)
		if len(words) == 0 {
			fresh = true
			continue
		}
		if fresh || len(stars)-start+len(words) > most || line.At-lastSung > skyPause {
			section, start, fresh = section+1, len(stars), false
		}
		lastSung = sungBy(lines, li)
		for _, w := range words {
			s := skyStar{text: w.text, at: w.at, line: li, from: -1, link: -1, section: section}
			if len(stars) > start {
				prev := stars[len(stars)-1]
				s.from = len(stars) - 1
				var cx, cy float32
				for _, o := range stars[start:] {
					cx, cy = cx+o.x, cy+o.y
				}
				n := float32(len(stars) - start)
				cx, cy = cx/n, cy/n
				// Of a few places all around the star before, the one with
				// room for it that keeps the constellation together, a
				// little rather on the way it was going.
				best, ahead := float32(math.Inf(-1)), heading
				for try := 0; try < 16; try++ {
					turn := float64(rnd.next()) * 2 * math.Pi
					far := 0.9 + 0.7*rnd.next()
					x := prev.x + far*float32(math.Cos(turn))
					y := prev.y + far*float32(math.Sin(turn))*0.55 // wide and flat, as a line of words is
					room := float32(math.Inf(1))
					for _, o := range stars[start:] {
						room = min(room, float32(math.Hypot(float64(x-o.x), float64(y-o.y))))
					}
					spread := float32(math.Hypot(float64(x-cx), float64(y-cy)*1.8))
					score := min(room, 1.2) - 0.4*max(spread-1.4, 0) + 0.15*float32(math.Cos(turn-ahead))
					if room < 0.8 { // too close to another for both words
						score -= 2
					}
					if score > best {
						best, s.x, s.y = score, x, y
						heading = turn
					}
				}
				// Now and then a star also joins a near one, closing a shape.
				if rnd.next() < 0.3 {
					near, nearest := float32(1.9), -1
					for j := start; j < len(stars)-1; j++ {
						if d := float32(math.Hypot(float64(s.x-stars[j].x), float64(s.y-stars[j].y))); d < near {
							near, nearest = d, j
						}
					}
					s.link = nearest
				}
			}
			stars = append(stars, s)
		}
	}
	// Each word sits on the side of its star the fewest lines leave it by,
	// clear of the other stars and of the words placed before it.
	type box struct{ x0, y0, x1, y1 float32 }
	var placed []box
	label := func(i int, side uint8) box {
		const unitPx = 86 // a sky unit's pixels on a 720 high screen, for a small word's size
		s := stars[i]
		w, h, gap := wordWidth(s.text, 15)/unitPx, float32(20)/unitPx, float32(13)/unitPx
		switch side {
		case skyRight:
			return box{s.x + gap, s.y - h/2, s.x + gap + w, s.y + h/2}
		case skyLeft:
			return box{s.x - gap - w, s.y - h/2, s.x - gap, s.y + h/2}
		case skyAbove:
			return box{s.x - w/2, s.y - gap - h, s.x + w/2, s.y - gap}
		}
		return box{s.x - w/2, s.y + gap*0.6, s.x + w/2, s.y + gap*0.6 + h}
	}
	for i := range stars {
		if i == 0 || stars[i].section != stars[i-1].section {
			placed = placed[:0]
		}
		var away []float64
		toward := func(j int) {
			if j >= 0 && stars[j].section == stars[i].section {
				away = append(away, math.Atan2(float64(stars[j].y-stars[i].y), float64(stars[j].x-stars[i].x)))
			}
		}
		toward(stars[i].from)
		toward(stars[i].link)
		for j := i + 1; j < len(stars) && stars[j].section == stars[i].section; j++ {
			if stars[j].from == i || stars[j].link == i {
				toward(j)
			}
		}
		best := math.Inf(-1)
		for side, angle := range []float64{0, math.Pi, -math.Pi / 2, math.Pi / 2} {
			clear := math.Pi
			for _, a := range away {
				d := math.Abs(math.Remainder(a-angle, 2*math.Pi))
				clear = min(clear, d)
			}
			// A word over another, or over a star, is worse than any line.
			l := label(i, uint8(side))
			over := func(o box) bool { return l.x0 < o.x1 && o.x0 < l.x1 && l.y0 < o.y1 && o.y0 < l.y1 }
			for _, o := range placed {
				if over(o) {
					clear -= 2 * math.Pi
				}
			}
			for j := range stars {
				if j != i && stars[j].section == stars[i].section && over(box{stars[j].x - 0.08, stars[j].y - 0.08, stars[j].x + 0.08, stars[j].y + 0.08}) {
					clear -= 2 * math.Pi
				}
			}
			if clear > best+0.2 { // the right, unless another side is clearly freer
				best, stars[i].side = clear, uint8(side)
			}
		}
		placed = append(placed, label(i, stars[i].side))
	}
	return stars
}

// starSky is the playing song's constellations, made once for its lyrics:
// pinned, the smaller ones of the floating lyrics.
func (a *app) starSky(pinned bool) []skyStar {
	l, fs := &a.nowPlaying.lyrics, &a.fullScreen
	sky, most := &fs.sky, skyMaxStars
	if pinned {
		sky, most = &fs.pinnedSky, skyPinStars
	}
	key := lyricsKey(l)
	if *sky == nil || (*sky).key != key {
		// The same song makes the same sky, however often its lyrics are
		// looked up: the stars are placed by its words, not by the lookup.
		seed := l.videoID
		if len(l.synced) > 0 {
			seed += "|" + l.synced[0].Text + "|" + l.synced[len(l.synced)-1].Text
		}
		h := fnv.New64a()
		h.Write([]byte(seed))
		*sky = &starSky{key: key, stars: buildStarSky(l.synced, h.Sum64(), most)}
	}
	return (*sky).stars
}

// wordWidth is about how wide text is at size, with room to spare, for a
// word to keep its whole width wherever it is put.
func wordWidth(text string, size float32) float32 {
	w := size * 0.6
	for _, r := range text {
		if r >= 0x2E80 { // CJK and the like: about square
			w += size * 1.05
		} else {
			w += size * 0.66
		}
	}
	return w
}

// constellationKey names a constellation, for the old one to go as the
// next comes.
type constellationKey struct{ section int }

// constellationLyrics draws the song's words as constellations that grow
// as they are sung. The word being sung is large, its star bright in a
// ring and a halo, and a dot shows where the next word's star will be,
// the line drawing out to it as the word is sung; when it gets there the
// dot becomes the next star, and the star before dims, its glow going.
// The words before stay, small, as the shape grows. Each constellation
// stays still, in a part of the screen of its own; a pause in the song
// fades it away for the next. Pinned, in the floating lyrics' window,
// each constellation is about a line, filling the window, with nothing
// under it; full screen, the song's name is under the sky.
func (a *app) constellationLyrics(c *ui.Context, pinned bool) {
	l := &a.nowPlaying.lyrics
	sc := m3.Of(c).Scheme
	white := ui.RGB(255, 255, 255)
	at := a.effectivePosition()
	if a.effectivePlaying() {
		c.AnimationFrame()
	}
	stars := a.starSky(pinned)
	cur := skyNow(stars, at)
	// Between verses, and before the first, the sky is empty.
	if line, ok := lineAt(l.synced, lyrics.IndexAt(l.synced, at)); !ok || strings.TrimSpace(line.Text) == "" || cur < 0 {
		cur = -1
	}
	room := ui.Box(c.Key("fs-constellation")).Grow(1).FillWidth().MinHeight(0).Label("Constellation lyrics")
	b := room.LayoutBounds()
	if b.W <= 0 || b.H <= 0 {
		c.AnimationFrame() // its size is known from the next frame
		return
	}
	if cur < 0 {
		return
	}
	section := stars[cur].section
	first, last := cur, cur
	for first > 0 && stars[first-1].section == section {
		first--
	}
	for last+1 < len(stars) && stars[last+1].section == section {
		last++
	}
	// The stars sung so far, by their times, in order or not.
	sung := func(i int) bool { return i >= first && stars[i].at <= at }
	// Whole words in sight, clear of the top bar and the song's name.
	within := ui.Rect{X: b.W * 0.03, Y: b.H * 0.02, W: b.W * 0.94, H: b.H * 0.88}
	if pinned {
		within = ui.Rect{X: 2, Y: 2, W: b.W - 4, H: b.H - 4}
	}
	// The widest word of the constellation, at a size of 1: a word too
	// wide for the room at the least size it gets is drawn smaller.
	var widest float32
	for i := first; i <= last; i++ {
		widest = max(widest, wordWidth(stars[i].text, 1))
	}
	// The words' sizes at a scale: as large beside the stars as they are
	// full screen, pinned, for them to have the room around them the sky
	// was made with, the one being sung less large there, not to cover the
	// others.
	sizes := func(scale float32) (small, big float32) {
		if pinned {
			small = min(max(15*scale/86, 10.5), 18)
			big = small * 1.75
		} else {
			small = min(max(15*scale/(min(b.W, b.H)*0.12), 12.5), 22)
			big = min(max(small*2.3, 30), 60)
		}
		if fits := within.W * 0.9 / max(widest, 1e-3); big > fits {
			big, small = fits, min(small, fits)
		}
		return small, big
	}
	ox, oy, scale := skyFrame(stars, first, b.W, b.H)
	if pinned {
		ox, oy, scale = skyFrameIn(stars, first, b.W, b.H, skyPinUnit, true)
	}
	ox, oy, scale = skyFit(stars, first, within, ox, oy, scale, sizes)
	small, big := sizes(scale)
	place := func(i int) ui.Point {
		return ui.Point{X: ox + stars[i].x*scale, Y: oy + stars[i].y*scale}
	}
	// How far each star has come out, from 0 to 1, by the song's time.
	out := func(i int, over time.Duration) float32 {
		return float32(min(max(float64(at-stars[i].at)/float64(over), 0), 1))
	}
	next, traced := skyTrace(stars, cur, at)
	voice := a.fullScreenVoice()
	// The words in the album's color, the star being sung white in a halo
	// of another of its colors.
	glow, accent := sc.Primary, sc.Tertiary

	room.Children(func() {
		sky := ui.Box(c.Key(constellationKey{section})).Absolute().Left(0).Top(0).Size(b.W, b.H).PassThrough().
			Transition(ui.ElementTransition{
				Duration: 500 * time.Millisecond, Ease: ui.EaseOut,
				Enter:        &ui.Motion{},
				Exit:         &ui.Motion{Blur: 2},
				ExitDuration: 900 * time.Millisecond,
			})
		pulse := float32(0.5 + 0.5*math.Sin(float64(c.Now().UnixMilli())/1000*4))
		sky.Draw(func(p *ui.Painter, r ui.Rect) {
			pt := func(i int) ui.Point {
				q := place(i)
				return ui.Point{X: r.X + q.X, Y: r.Y + q.Y}
			}
			// The lines: those to the stars sung so far thin and faint, the
			// one into the star being sung brighter, and the one drawing on
			// to the next star brightest at its tip.
			for i := first; i <= last; i++ {
				if !sung(i) {
					continue
				}
				s, lit := stars[i], skyLit(stars, i, cur, at)
				if s.from >= 0 && sung(s.from) {
					starLine(p, pt(s.from), pt(i), 1, 1, white.Alpha(0.2+0.3*lit))
				}
				if s.link >= 0 && sung(s.link) {
					starLine(p, pt(s.link), pt(i), out(i, skyLinkGrows), 1, white.Alpha(0.16))
				}
			}
			if next >= 0 {
				come := out(cur, skyDotIn)
				from, to := pt(cur), pt(next)
				starLine(p, from, to, traced, 1.3, white.Alpha(0.75))
				tip := ui.Point{X: from.X + (to.X-from.X)*traced, Y: from.Y + (to.Y-from.Y)*traced}
				spark := 7 * come
				p.FillRadialGradient(ui.Rect{X: tip.X - spark, Y: tip.Y - spark, W: 2 * spark, H: 2 * spark}, ui.RadialGradient{
					Center: ui.Point{X: 0.5, Y: 0.5}, Radius: spark, Oklab: true,
					Stops: []ui.GradientStop{{Color: white.Alpha(0.7 * traced), At: 0}, {Color: ui.Transparent, At: 1}},
				}, 0)
				// The dot where the next word's star will be.
				dot := 9 * come
				p.FillRadialGradient(ui.Rect{X: to.X - dot, Y: to.Y - dot, W: 2 * dot, H: 2 * dot}, ui.RadialGradient{
					Center: ui.Point{X: 0.5, Y: 0.5}, Radius: dot, Oklab: true,
					Stops: []ui.GradientStop{{Color: accent.Alpha(0.45), At: 0}, {Color: ui.Transparent, At: 1}},
				}, 0)
				drawDiamond(p, to, 3.4*come, white.Alpha(0.95))
			}
			for i := first; i <= last; i++ {
				if !sung(i) {
					continue
				}
				q, come, lit := pt(i), out(i, skyPopIn), skyLit(stars, i, cur, at)
				rest := pick[float32](stars[i].line == stars[cur].line, 5.5, 4.5)
				if lit <= 0 {
					drawSparkle(p, q, rest*come, glow.Alpha(0.75))
					continue
				}
				shine := 8.5 + 1.5*pulse + 3*voice
				if i != cur {
					shine = 8.5
				}
				size := (rest + (shine-rest)*lit) * come
				halo := (22 + 6*pulse + 18*voice) * lit * come
				p.FillRadialGradient(ui.Rect{X: q.X - halo, Y: q.Y - halo, W: 2 * halo, H: 2 * halo}, ui.RadialGradient{
					Center: ui.Point{X: 0.5, Y: 0.5}, Radius: halo, Oklab: true,
					Stops: []ui.GradientStop{{Color: accent.Alpha(0.55), At: 0}, {Color: accent.Alpha(0.12), At: 0.55}, {Color: ui.Transparent, At: 1}},
				}, 0)
				// The ring closes in on the star as it comes out.
				var ring ui.Path
				ring.Circle(q.X, q.Y, size*1.75*(1+0.8*(1-come)))
				p.StrokePath(&ring, 1.2, white.Alpha(0.8*lit*come))
				drawSparkle(p, q, size, glow.Alpha(0.75))
				drawSparkle(p, q, size, white.Alpha(lit))
			}
		})
		sky.Children(func() {
			grow := ui.Animation{Spring: ui.SpringOptions{Duration: 480 * time.Millisecond, Bounce: 0.25}}
			for i := first; i <= last; i++ {
				if !sung(i) {
					continue
				}
				s := stars[i]
				t := ui.Text(c.Key(i), s.text).SingleLine().PassThrough().Absolute()
				sameLine := s.line == stars[cur].line
				size := t.AnimateTo("size", pick(i == cur, big, pick(sameLine, small*1.3, small)), grow)
				dim := pick[float32](sameLine, 0.8, 0.5)
				lit := skyLit(stars, i, cur, at)
				color := glow.Alpha(dim * out(i, skyPopIn))
				if lit > 0.5 {
					color = white.Alpha(out(i, skyPopIn))
				}
				t.FontSize(size).FontWeight(pick(i == cur, 800, 600)).TextColor(color)
				switch {
				case pinned: // over any window, in the floating lyrics
					t.TextShadow(0, 1, 5, floatShadow)
				case i == cur:
					t.TextShadow(0, 0, 22, accent.Alpha(0.55))
				}
				box := skyLabel(place(i), s, size)
				t.Left(box.X).Top(box.Y).Width(box.W)
				if pinned {
					// The star and its word take the mouse in the floating
					// lyrics' window, and nothing else of the sky.
					q := place(i)
					a.floatHit(ui.Rect{X: b.X + q.X - 12, Y: b.Y + q.Y - 12, W: 24, H: 24})
					a.floatHit(ui.Rect{X: b.X + box.X, Y: b.Y + box.Y, W: box.W, H: box.H})
				}
				switch s.side {
				case skyLeft:
					t.TextAlign(ui.End)
				case skyAbove, skyBelow:
					t.TextAlign(ui.Center)
				}
			}
		})
		if pinned {
			return
		}
		title, artist := a.current.Title, shownArtist(a.current)
		if artist != "" {
			title += "  ·  " + artist
		}
		// The song's name gives way to the playback controls when they come.
		ui.Text(c.Key("fs-star-title"), title).FontSize(14).TextColor(white.Alpha(pick[float32](a.fullScreen.controls, 0, 0.5))).SingleLine().
			Absolute().Left(0).Right(0).Bottom(28).TextAlign(ui.Center).PassThrough()
	})
}

// skyNow is the star sung last by the song's time at: the latest at or
// before it, of all of them, timed in order or not; -1 before the first.
func skyNow(stars []skyStar, at time.Duration) int {
	cur := -1
	for i, s := range stars {
		if s.at <= at && (cur < 0 || s.at >= stars[cur].at) {
			cur = i
		}
	}
	return cur
}

// skyLabel is where the word of star s, at q, sits at font size: on its
// side of the star, a little way off.
func skyLabel(q ui.Point, s skyStar, size float32) ui.Rect {
	w, h := wordWidth(s.text, size), size*1.3
	gap := 11 + size*0.12
	switch s.side {
	case skyRight:
		return ui.Rect{X: q.X + gap, Y: q.Y - h/2, W: w, H: h}
	case skyLeft:
		return ui.Rect{X: q.X - gap - w, Y: q.Y - h/2, W: w, H: h}
	case skyAbove:
		return ui.Rect{X: q.X - w/2, Y: q.Y - gap - h, W: w, H: h}
	}
	return ui.Rect{X: q.X - w/2, Y: q.Y + gap*0.6, W: w, H: h}
}

// skyFit fits the constellation section starting at star first, drawn at
// ox, oy and scale, into room with its words: each as large as it gets,
// as sizes gives them at a scale, the way they are drawn. It shrinks the
// section about its middle while it is too large, and then moves it into
// room. All of the section counts, its stars to come too, for it to stay
// still as it grows.
func skyFit(stars []skyStar, first int, room ui.Rect, ox, oy, scale float32, sizes func(float32) (small, big float32)) (float32, float32, float32) {
	last := first
	for last+1 < len(stars) && stars[last+1].section == stars[first].section {
		last++
	}
	bounds := func(ox, oy, scale float32) (lo, hi ui.Point) {
		_, big := sizes(scale)
		lo = ui.Point{X: float32(math.Inf(1)), Y: float32(math.Inf(1))}
		hi = ui.Point{X: float32(math.Inf(-1)), Y: float32(math.Inf(-1))}
		for i := first; i <= last; i++ {
			q := ui.Point{X: ox + stars[i].x*scale, Y: oy + stars[i].y*scale}
			const star = 12 // a star's halo, about
			l := skyLabel(q, stars[i], big)
			lo.X, lo.Y = min(lo.X, q.X-star, l.X), min(lo.Y, q.Y-star, l.Y)
			hi.X, hi.Y = max(hi.X, q.X+star, l.X+l.W), max(hi.Y, q.Y+star, l.Y+l.H)
		}
		return lo, hi
	}
	for range 4 {
		lo, hi := bounds(ox, oy, scale)
		k := min(room.W/(hi.X-lo.X), room.H/(hi.Y-lo.Y))
		if k >= 1 {
			break
		}
		// About the middle, a little more than it seems to need: the words
		// shrink less than the sky, if at all.
		k *= 0.97
		mx, my := (lo.X+hi.X)/2, (lo.Y+hi.Y)/2
		ox, oy, scale = mx+(ox-mx)*k, my+(oy-my)*k, scale*k
	}
	lo, hi := bounds(ox, oy, scale)
	shift := func(lo, hi, from, size float32) float32 {
		switch {
		case hi-lo > size:
			return from + size/2 - (lo+hi)/2
		case lo < from:
			return from - lo
		case hi > from+size:
			return from + size - hi
		}
		return 0
	}
	return ox + shift(lo.X, hi.X, room.X, room.W), oy + shift(lo.Y, hi.Y, room.Y, room.H), scale
}

// fullScreenVoice is how loudly the singer sings now, from 0 to 1, 0 when
// it is not known here.
func (a *app) fullScreenVoice() float32 {
	if a.player == nil || !a.player.Playing() {
		return 0
	}
	if _, remote := a.activeLANPeer(); remote {
		return 0
	}
	level, _ := a.player.Voice()
	return level
}

// starLine draws the line from one star toward another, as far as part
// of the way, from 0 to 1.
func starLine(p *ui.Painter, from, to ui.Point, part, width float32, color ui.Color) {
	if part <= 0 {
		return
	}
	tip := ui.Point{X: from.X + (to.X-from.X)*part, Y: from.Y + (to.Y-from.Y)*part}
	p.StrokePolyline([][2]float32{{from.X, from.Y}, {tip.X, tip.Y}}, width, color)
}

// drawNightSky is the Constellation theme's background: faint twinkling
// stars drifting over the dark, now and then a shooting star, the edges
// glowing in the album's color, brighter as the singer sings louder.
func drawNightSky(p *ui.Painter, r ui.Rect, glow ui.Color, voice float32) {
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: 0.5, Y: 1.05}, Radius: max(r.W, r.H) * 0.7, Oklab: true,
		Stops: []ui.GradientStop{{Color: glow.Alpha(0.14), At: 0}, {Color: ui.Transparent, At: 1}},
	}, 0)
	drawStarField(p, r, p.Now(), ui.RGB(255, 255, 255))
	drawMeteors(p, r, p.Now(), ui.RGB(255, 255, 255))
	drawEdgeGlow(p, r, glow, 0.3+0.35*voice)
}

// drawDiamond draws a small four-sided dot of radius size at pt, the mark
// of a star to come.
func drawDiamond(p *ui.Painter, pt ui.Point, size float32, color ui.Color) {
	if size <= 0.2 {
		return
	}
	var d ui.Path
	d.MoveTo(pt.X, pt.Y-size).LineTo(pt.X+size, pt.Y).LineTo(pt.X, pt.Y+size).LineTo(pt.X-size, pt.Y).Close()
	p.FillPath(&d, color)
}

// drawSparkle draws a short, plump four-pointed star of radius size at pt,
// its sides curving in between the points.
func drawSparkle(p *ui.Painter, pt ui.Point, size float32, color ui.Color) {
	if size <= 0.2 {
		return
	}
	x, y, bow := pt.X, pt.Y, size*0.16
	var star ui.Path
	star.MoveTo(x, y-size).
		QuadTo(x+bow, y-bow, x+size, y).
		QuadTo(x+bow, y+bow, x, y+size).
		QuadTo(x-bow, y+bow, x-size, y).
		QuadTo(x-bow, y-bow, x, y-size).Close()
	p.FillPath(&star, color)
}

// drawStarField sprinkles faint stars over r that twinkle slowly and drift
// across it, as the sky turns, the nearer (larger) ones faster; a star
// drifting off one edge comes back in at the other.
func drawStarField(p *ui.Painter, r ui.Rect, t time.Time, color ui.Color) {
	seed := starRand(0x5EED)
	secs := float64(t.UnixMilli()) / 1000
	wrap := func(v, span float64) float32 { return float32(v - span*math.Floor(v/span)) }
	const pad = 4 // a star leaves wholly before it comes back
	for i := 0; i < 110; i++ {
		fx, fy := float64(seed.next()), float64(seed.next())
		near := seed.next()
		size := 0.6 + 1.4*near
		phase, speed := float64(seed.next())*math.Pi*2, 0.4+1.2*float64(seed.next())
		twinkle := float32(0.5 + 0.5*math.Sin(secs*speed+phase))
		drift := 5 + 13*float64(near) // pixels a second
		x := r.X - pad + wrap(fx*float64(r.W+2*pad)-secs*drift, float64(r.W+2*pad))
		y := r.Y - pad + wrap(fy*float64(r.H+2*pad)+secs*drift*0.35, float64(r.H+2*pad))
		p.Fill(ui.Rect{X: x - size/2, Y: y - size/2, W: size, H: size}, color.Alpha(0.08+0.36*twinkle), size/2)
	}
}

const (
	meteorEvery = 1700 * time.Millisecond // a meteor may fall in each such while
	meteorOdds  = 0.6                     // and does, this often
)

// A meteor is a shooting star as it is at a moment: where its head is,
// which way it falls, how long its tail is, how thick and how bright.
type meteor struct {
	head        ui.Point
	dx, dy      float32
	tail, thick float32
	bright      float32
}

// drawMeteors draws the shooting stars falling across r at t.
func drawMeteors(p *ui.Painter, r ui.Rect, t time.Time, color ui.Color) {
	for _, m := range meteorsAt(r, time.Duration(t.UnixMilli())*time.Millisecond) {
		drawMeteor(p, m.head, m.dx, m.dy, m.tail, m.thick, color.Alpha(0.9*m.bright))
	}
}

// meteorsAt is the shooting stars falling across r at now: now and then
// one streaks down from the upper right toward the lower left, its tail
// trailing behind its bright head, and burns out. The same ones fall at the
// same moments every time.
func meteorsAt(r ui.Rect, now time.Duration) []meteor {
	var falling []meteor
	slot := int64(now / meteorEvery)
	span := max(r.W, r.H)
	// A meteor lasts at most about as long as two whiles, so one from either
	// of the two before this may still be falling.
	for k := slot - 2; k <= slot; k++ {
		rnd := starRand(uint64(k)*0x2545F4914F6CDD1D + 0xC0FFEE)
		if rnd.next() > meteorOdds {
			continue
		}
		start := time.Duration(k)*meteorEvery + time.Duration(rnd.next()*0.7*float32(meteorEvery))
		life := 700*time.Millisecond + time.Duration(rnd.next()*700)*time.Millisecond
		if now < start || now >= start+life {
			continue
		}
		f := float32(now-start) / float32(life) // from 0 to 1 over its life
		// Where it starts, high up, and which way it falls: down and to the
		// left, 25° to 45° off straight down.
		x0 := r.X + r.W*(0.25+0.85*rnd.next())
		y0 := r.Y + r.H*(-0.05+0.45*rnd.next())
		turn := float64(25+20*rnd.next()) * math.Pi / 180
		dx, dy := -float32(math.Sin(turn)), float32(math.Cos(turn))
		travel := span * (0.3 + 0.25*rnd.next())
		trail := span * (0.14 + 0.1*rnd.next())
		thick := 2 + 1.4*rnd.next()
		// It speeds up a little as it falls, its tail grows as it goes, and it
		// flares then burns out.
		gone := travel * (f*0.7 + 0.3*f*f)
		head := ui.Point{X: x0 + dx*gone, Y: y0 + dy*gone}
		tail := min(trail, gone+trail*0.15)
		bright := float32(math.Sin(math.Pi * math.Sqrt(float64(f))))
		falling = append(falling, meteor{head: head, dx: dx, dy: dy, tail: tail, thick: thick, bright: bright})
	}
	return falling
}

// drawMeteor draws one shooting star: a thin streak length long behind its
// head, going toward dx, dy, tapering and fading to its end, and a small
// glow round its head.
func drawMeteor(p *ui.Painter, head ui.Point, dx, dy, length, thick float32, color ui.Color) {
	if length <= 1 || color.A == 0 {
		return
	}
	end := ui.Point{X: head.X - dx*length, Y: head.Y - dy*length}
	nx, ny := -dy*thick/2, dx*thick/2 // across the streak, half its width
	var streak ui.Path
	streak.MoveTo(end.X, end.Y).
		LineTo(head.X+nx, head.Y+ny).
		LineTo(head.X+dx*thick*0.6, head.Y+dy*thick*0.6).
		LineTo(head.X-nx, head.Y-ny).Close()
	// The way it goes, as the gradient's angle: clockwise from upwards.
	angle := float32(math.Atan2(float64(dx), float64(-dy)) * 180 / math.Pi)
	p.FillPathGradient(&streak, ui.LinearGradient{Angle: angle, Stops: []ui.GradientStop{
		{Color: color.Alpha(0), At: 0}, {Color: color.Alpha(0.35), At: 0.6}, {Color: color, At: 1},
	}})
	glow := thick * 6
	p.FillRadialGradient(ui.Rect{X: head.X - glow, Y: head.Y - glow, W: glow * 2, H: glow * 2}, ui.RadialGradient{
		Center: ui.Point{X: 0.5, Y: 0.5}, Radius: glow,
		Stops: []ui.GradientStop{{Color: color, At: 0}, {Color: color.Alpha(0.25), At: 0.25}, {Color: ui.Transparent, At: 1}},
	}, 0)
}

// drawEdgeGlow lights the edges of r from inside in color, as strong as
// strength.
func drawEdgeGlow(p *ui.Painter, r ui.Rect, color ui.Color, strength float32) {
	depth := min(r.W, r.H) * 0.07
	stops := []ui.GradientStop{{Color: color.Alpha(strength), At: 0}, {Color: ui.Transparent, At: 1}}
	for _, edge := range []struct {
		box   ui.Rect
		angle float32
	}{
		{ui.Rect{X: r.X, Y: r.Y, W: r.W, H: depth}, 180},
		{ui.Rect{X: r.X, Y: r.Y + r.H - depth, W: r.W, H: depth}, 0},
		{ui.Rect{X: r.X, Y: r.Y, W: depth, H: r.H}, 90},
		{ui.Rect{X: r.X + r.W - depth, Y: r.Y, W: depth, H: r.H}, 270},
	} {
		p.FillGradient(edge.box, ui.LinearGradient{Angle: edge.angle, Oklab: true, Stops: stops}, 0)
	}
}
