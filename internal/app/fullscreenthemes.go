package app

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

// versePause is a gap between lines long enough to start another verse,
// or constellation.
const versePause = 7 * time.Second

// The full screen's lyrics themes: the scrolling list of every line
// (Classic), or a theme that draws the line being sung.
var fullScreenThemes = []floatOption{{"", "Classic"}, {"messages", "Messages"}}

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

// lineEnd is when line i of lines ends: as the next starts.
func lineEnd(lines []lyrics.Line, i int) time.Duration {
	if next, ok := lineAt(lines, i+1); ok {
		return next.At
	}
	if line, ok := lineAt(lines, i); ok {
		return line.At + 4*time.Second
	}
	return 0
}
