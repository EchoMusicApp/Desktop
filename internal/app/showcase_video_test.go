//go:build showcase

package app

// Renders the floating lyrics features frame by frame for a showcase video:
//
//	go test -tags showcase -run TestShowcaseFrames ./internal/app/
//
// Frames and captions go to $SHOWCASE_DIR. Not part of the normal tests.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/artwork"
	"github.com/EchoMusicApp/Echo-Music/internal/lansync"
	"github.com/EchoMusicApp/Echo-Music/internal/lyrics"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

const (
	showW, showH = 1280, 720
	fps          = 30
)

type coverServer struct{ png []byte }

func (s coverServer) RoundTrip(r *http.Request) (*http.Response, error) {
	h := make(http.Header)
	h.Set("Content-Type", "image/png")
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(bytes.NewReader(s.png)), Request: r}, nil
}

// showcaseCover is a made-up album cover: a sunset of warm colours.
func showcaseCover() []byte {
	const n = 600
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			t := float64(y) / n
			r := 255 - 60*t
			g := 120 + 60*math.Sin(t*math.Pi) - 70*t
			b := 90 + 120*t
			dx, dy := float64(x-n/2), float64(y-n*2/3)
			if math.Hypot(dx, dy) < 130 {
				r, g, b = 255, 214, 120
			}
			if y > n*3/4 {
				r, g, b = r*0.35, g*0.3, b*0.55
			}
			img.Set(x, y, color.RGBA{uint8(r), uint8(max(g, 0)), uint8(b), 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func showcaseLines() []lyrics.Line {
	texts := []string{
		"I've been chasing lights across the city",
		"Every window glowing like a song",
		"Hold the moment, sing it back to me",
		"We were never meant to stay this long",
		"Turn it up and let the night begin",
		"All the stars are dancing in the rain",
		"I can feel the music under my skin",
		"Take my hand and say my name again",
	}
	var lines []lyrics.Line
	at := 500 * time.Millisecond
	for _, text := range texts {
		fields := strings.Fields(text)
		line := lyrics.Line{At: at, Text: text}
		for i, f := range fields {
			if i < len(fields)-1 {
				f += " "
			}
			line.Words = append(line.Words, lyrics.Word{At: at + time.Duration(i)*330*time.Millisecond, Text: f})
		}
		lines = append(lines, line)
		at += time.Duration(len(fields))*330*time.Millisecond + 700*time.Millisecond
	}
	return lines
}

func background() *image.RGBA {
	bg := image.NewRGBA(image.Rect(0, 0, showW, showH))
	for y := range showH {
		for x := range showW {
			t := float64(y) / showH
			s := float64(x) / showW
			r := 18 + 30*s + 10*math.Sin(t*3)
			g := 20 + 18*t
			b := 40 + 50*t + 20*s
			bg.Set(x, y, color.RGBA{uint8(r), uint8(g), uint8(b), 255})
		}
	}
	return bg
}

type shooter struct {
	t        *testing.T
	dir      string
	bg       *image.RGBA
	frame    int
	captions strings.Builder
}

// shoot renders view at w x h for seconds, calling each before every
// frame with the time into the scene, and lays the frames over the
// background, centred.
func (s *shooter) shoot(caption string, view func(*ui.Context), w, h int, seconds float64, each func(*ui.Tester, float64)) {
	start := s.frame
	if only := os.Getenv("SHOWCASE_ONLY"); only != "" && !strings.Contains(caption, only) {
		s.frame += int(seconds * fps)
		return
	}
	tt := ui.NewTester(view, w, h)
	tt.Frame()
	for f := range int(seconds * fps) {
		t := float64(f) / fps
		if each != nil {
			each(tt, t)
		}
		tt.Advance(time.Second / fps)
		img := tt.Image()
		out := image.NewRGBA(s.bg.Rect)
		copy(out.Pix, s.bg.Pix)
		b := img.Bounds()
		at := image.Pt((showW-b.Dx())/2, (showH-b.Dy())/2+30)
		draw.Draw(out, b.Add(at), img, b.Min, draw.Over)
		f, err := os.Create(filepath.Join(s.dir, fmt.Sprintf("f%05d.png", s.frame)))
		if err != nil {
			s.t.Fatal(err)
		}
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, out); err != nil {
			s.t.Fatal(err)
		}
		f.Close()
		s.frame++
	}
	fmt.Fprintf(&s.captions, "%d\t%d\t%s\n", start, s.frame-1, caption)
}

func TestShowcaseFrames(t *testing.T) {
	dir := os.Getenv("SHOWCASE_DIR")
	if dir == "" {
		t.Skip("set SHOWCASE_DIR")
	}
	a := floatingTestApp(t)
	a.thumbs.Close()
	a.thumbs = artwork.New(&http.Client{Transport: coverServer{showcaseCover()}}, func() {})
	a.current.Thumbnail = "https://lh3.googleusercontent.com/showcase=w544-h544"
	a.current.Title, a.current.Artist = "City Lights", "Echo Music"
	a.total = 3 * time.Minute
	lines := showcaseLines()
	last := lines[len(lines)-1]
	loop := (last.Words[len(last.Words)-1].At + 1500*time.Millisecond).Seconds()
	songAt := func(x float64) float64 { return math.Mod(x, loop) }
	l := &a.nowPlaying.lyrics
	l.synced, l.total = lines, a.total
	// Play "on another device" so the scenes set where the song is.
	a.lan = lansync.NewManager("desktop", "Desktop", "desktop", nil)
	a.lanPeers = []lansync.Peer{{ID: "phone", Name: "Phone"}}
	a.lanActivePeerID = "phone"
	a.lanRemoteStates = map[string]lansync.PeerState{"phone": {DeviceID: "phone", Playing: true}}
	s := &a.settings
	s.FloatingLyricsStill = false

	// Load the cover and its colour, which come on other goroutines.
	warm := ui.NewTester(a.floatingLyricsView, 400, 300)
	s.FloatingLyricsLayout, s.FloatingLyricsCardLook = "card", "artwork"
	for range 40 {
		warm.Frame()
		if _, ok := a.albumColour(); ok {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	sh := &shooter{t: t, dir: dir, bg: background()}
	song := 0.0
	play := func(from float64) func(*ui.Tester, float64) {
		return func(_ *ui.Tester, at float64) { a.scrub = songAt(from + at) }
	}
	reset := func() {
		s.FloatingLyricsLayout, s.FloatingLyricsStyle, s.FloatingLyricsAnimation = "", "", ""
		s.FloatingLyricsCardLook, s.FloatingLyricsSeeThrough, s.FloatingLyricsNoHover = "", 0, false
		s.FloatingLyricsSize, s.FloatingLyricsWide = "large", false
	}
	size := func() (int, int) {
		return floatingWindowSize(s.FloatingLyricsLayout, s.FloatingLyricsSize, s.FloatingLyricsWide)
	}

	reset()
	w, h := size()
	sh.shoot("Floating lyrics - pinned above every app, with an invisible window", a.floatingLyricsView, w, h, 6, play(song))
	song += 6
	for _, style := range []string{"glow", "karaoke", "highlight", "neon", "rainbow", "sunset"} {
		s.FloatingLyricsStyle = style
		sh.shoot("Style - "+floatChosen(floatStyles, style).label, a.floatingLyricsView, w, h, 2.6, play(song))
		song += 2.6
	}
	s.FloatingLyricsStyle = "glow"
	for _, anim := range []string{"cascade", "wave", "pop", "dreamy"} {
		s.FloatingLyricsAnimation = anim
		sh.shoot("Animation - "+floatChosen(floatAnimations, anim).label, a.floatingLyricsView, w, h, 3.4, play(song))
		song += 3.4
	}
	for _, font := range []string{"serif", "condensed", "hand"} {
		s.FloatingLyricsFont, s.FloatingLyricsAnimation = font, ""
		sh.shoot("Font - "+floatChosen(floatFonts, font).label, a.floatingLyricsView, w, h, 2.4, play(song))
		song += 2.4
	}
	s.FloatingLyricsFont = ""

	// Words follow the voice: the singer's level, rising at each word.
	sc := m3.New(m3.Config{Mode: m3.Dark}, true).Scheme
	look := floatingLook("glow", sc)
	voiceAt := 0.0
	voiceView := func(c *ui.Context) {
		m3.Provide(c, m3.New(m3.Config{Mode: m3.Dark, Font: m3.Of(c).Font}, true))
		c.Root().Background(ui.Transparent)
		c.AnimationFrame()
		at := time.Duration(voiceAt * float64(time.Second))
		now := lyrics.IndexAt(lines, at)
		line, _ := lineAt(lines, now)
		into := math.Mod(voiceAt-0.5, 0.33) / 0.33
		voice := float32(math.Max(0, 1-into*1.4)) * float32(0.6+0.4*math.Sin(voiceAt*2.3))
		ui.Column(c.Key("v")).Fill().Padding(10, 18).Justify(ui.Center).Children(func() {
			ui.Column(c.Key(floatLineKey{line: now})).FillWidth().AlignItems(ui.Center).Children(func() {
				floatingVoiceWords(c, line, now, at, look, floatFont{}, 34, floatBody{scale: 1, maxLines: 3, align: ui.Center, voice: true}, voice, "")
			})
		})
	}
	sh.shoot("Words follow the singer's voice", voiceView, w, h, 6, func(_ *ui.Tester, at float64) { voiceAt = songAt(song + at) })
	song += 6

	// The music card.
	reset()
	s.FloatingLyricsLayout = "card"
	w, h = size()
	sh.shoot("Music card - in the colours of the album, colours drifting", a.floatingLyricsView, w, h, 4.5, play(song))
	song += 4.5
	sh.shoot("Hover effect - the card lifts and leans toward the pointer", a.floatingLyricsView, w, h, 5, func(tt *ui.Tester, at float64) {
		a.scrub = songAt(song + at)
		if at > 0.6 {
			tt.Move(float32(w)/2+float32(w)*0.35*float32(math.Cos(at*1.6)), float32(h)/2+float32(h)*0.3*float32(math.Sin(at*2.1)))
		}
	})
	song += 5
	for _, cardLook := range []string{"artwork", "vivid", "glass", "dark"} {
		s.FloatingLyricsCardLook = cardLook
		sh.shoot("Card look - "+floatChosen(floatCardLooks, cardLook).label, a.floatingLyricsView, w, h, 2.8, play(song))
		song += 2.8
	}
	s.FloatingLyricsCardLook = ""
	sh.shoot("Transparency - from solid to see-through", a.floatingLyricsView, w, h, 4, func(_ *ui.Tester, at float64) {
		a.scrub = songAt(song + at)
		s.FloatingLyricsSeeThrough = int(math.Min(90, at/3.2*90))
	})
	song += 4
	s.FloatingLyricsSeeThrough = 0
	sh.shoot("Progress bar - click or drag to seek", a.floatingLyricsView, w, h, 4, func(tt *ui.Tester, at float64) {
		a.scrub = songAt(song + at)
		if bar, ok := tt.Find("Song position"); ok && at > 0.8 {
			x := bar.X + bar.W*float32(math.Min(0.9, 0.1+(at-0.8)*0.3))
			if at < 0.85 {
				tt.Press(x, bar.Y+bar.H/2)
			}
			tt.Move(x, bar.Y+bar.H/2)
		}
	})
	song += 4

	// The pill, a long line sliding along, and the vinyl.
	reset()
	s.FloatingLyricsLayout = "pill"
	w, h = size()
	sh.shoot("Pill - long lines slide along as they are sung", a.floatingLyricsView, w, h, 5, play(song))
	song += 5
	s.FloatingLyricsLayout = "vinyl"
	w, h = size()
	sh.shoot("Vinyl - the cover spins like a record", a.floatingLyricsView, w, h, 5, play(song))
	song += 5

	// The settings.
	reset()
	s.FloatingLyricsLayout = "card"
	a.openFloatingLyricsSettings()
	sh.shoot("Settings - every option in Appearance, Floating lyrics", a.view, 1100, 640, 5, func(tt *ui.Tester, at float64) {
		if at < 0.5 {
			a.openFloatingLyricsSettings()
		}
		if at > 2.5 && at < 2.55 {
			_ = tt.Click("Album colours")
		}
	})

	if os.Getenv("SHOWCASE_ONLY") != "" {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "captions.tsv"), []byte(sh.captions.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d frames", sh.frame)
}
