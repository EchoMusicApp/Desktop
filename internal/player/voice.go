package player

import (
	"encoding/binary"
	"io"
	"math"
	"sync"
)

// A voiceMeter listens to the audio on its way to the speakers, without
// changing it, for how loudly the singer sings. Voices sit between about
// 250 Hz and 3.5 kHz, under the cymbals and over the bass and kick, and
// are mixed to the middle: the meter takes that band of what both
// channels share, less that band of what they do not, which the
// instruments spread to the sides carry. It measures the result above
// what the band leaves in it without a voice, and against how loud the
// voice has been of late, so that a quiet song moves as much as a loud
// one, and keeps the last seconds of it by where they are in
// the stream, so that the voice heard now can be told from the audio
// still in the output's buffer.
type voiceMeter struct {
	r io.Reader

	// Only the reading goroutine touches these.
	carry  [bytesPerFrame]byte
	ncarry int
	frames int64   // whole frames through
	mid    band    // what both channels share
	side   band    // and what they do not
	n      int     // frames in the window being summed
	peak   float64 // the loudest the voice band has been of late
	floor  float64 // and what it never goes under: the band without a voice
	level  float64 // the voice, smoothed

	mu      sync.Mutex
	windows [meterWindows]meterWindow
	head    int // where the next window goes
	count   int
}

// A band keeps a signal's voice band, by two one-pole low-pass filters,
// and sums its energy over a window.
type band struct{ under, over, sum float64 }

func (b *band) add(x float64) {
	b.under += voiceLow * (x - b.under)
	b.over += voiceHigh * (x - b.over)
	v := b.over - b.under
	b.sum += v * v
}

// rms is the band's level over the n frames summed, which it forgets.
func (b *band) rms(n int) float64 {
	r := math.Sqrt(b.sum / float64(n))
	b.sum = 0
	return r
}

type meterWindow struct {
	end   int64 // bytes through the stream at the window's end
	level float32
}

const (
	meterWindowFrames = 512  // about 11 ms
	meterWindows      = 1024 // about 11 s, more than an output buffers
	sideWeight        = 0.8  // how much of the sides' band to take away
	quietVoice        = 0.004
)

var (
	voiceLow  = 1 - math.Exp(-2*math.Pi*250/sampleRate)
	voiceHigh = 1 - math.Exp(-2*math.Pi*3500/sampleRate)
	// peakFade lets the loudest voice of late fade over about four seconds,
	// and floorRise the band without a voice rise to it over five.
	peakFade  = math.Exp(-float64(meterWindowFrames) / sampleRate / 4)
	floorRise = 1 - math.Exp(-float64(meterWindowFrames)/sampleRate/5)
)

func newVoiceMeter(r io.Reader) *voiceMeter { return &voiceMeter{r: r} }

func (m *voiceMeter) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	m.listen(p[:n])
	return n, err
}

func (m *voiceMeter) listen(b []byte) {
	for len(b) > 0 {
		if m.ncarry > 0 || len(b) < bytesPerFrame {
			k := copy(m.carry[m.ncarry:], b)
			m.ncarry += k
			b = b[k:]
			if m.ncarry < bytesPerFrame {
				return
			}
			m.frame(m.carry[:])
			m.ncarry = 0
			continue
		}
		m.frame(b[:bytesPerFrame])
		b = b[bytesPerFrame:]
	}
}

func (m *voiceMeter) frame(f []byte) {
	left := float64(int16(binary.LittleEndian.Uint16(f[0:2]))) / 32768
	right := float64(int16(binary.LittleEndian.Uint16(f[2:4]))) / 32768
	m.mid.add((left + right) / 2)
	m.side.add((left - right) / 2)
	m.frames++
	if m.n++; m.n < meterWindowFrames {
		return
	}
	voice := max(m.mid.rms(m.n)-sideWeight*m.side.rms(m.n), 0)
	m.n = 0
	m.peak = max(voice, m.peak*peakFade)
	switch {
	case m.floor == 0 || voice < m.floor:
		m.floor += 0.3 * (voice - m.floor) // gone under at once, as words stop
	default:
		m.floor += floorRise * (voice - m.floor) // and back up over seconds
	}
	loud := 0.0
	if room := m.peak - m.floor; voice > quietVoice && room > quietVoice {
		loud = min(max((voice-m.floor)/room, 0), 1)
	}
	if loud > m.level {
		m.level += 0.6 * (loud - m.level) // a word comes in at once
	} else {
		m.level += 0.15 * (loud - m.level) // and dies away
	}

	m.mu.Lock()
	m.windows[m.head] = meterWindow{end: m.frames * bytesPerFrame, level: float32(m.level)}
	m.head = (m.head + 1) % meterWindows
	m.count = min(m.count+1, meterWindows)
	m.mu.Unlock()
}

// at is how loudly the singer sings played bytes into the stream; ok is
// false before the meter has heard that far.
func (m *voiceMeter) at(played int64) (level float32, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.count {
		if w := m.windows[(m.head-1-i+meterWindows)%meterWindows]; w.end <= played {
			return w.level, true
		}
	}
	return 0, false
}
