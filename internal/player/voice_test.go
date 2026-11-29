package player

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"
	"time"
)

// song is four seconds of a bass and kick in the middle, a guitar off to
// the left, and from 1 s to 2 s and 3 s to 4 s a voice, a 400 Hz note
// with overtones, in the middle.
func song() []byte {
	var b bytes.Buffer
	for i := range 4 * sampleRate {
		t := float64(i) / sampleRate
		center := 0.3 * math.Sin(2*math.Pi*55*t)
		if beat := math.Mod(t, 0.5); beat < 0.08 {
			center += 0.5 * math.Sin(2*math.Pi*60*beat)
		}
		guitar := 0.25 * math.Sin(2*math.Pi*660*t)
		if (t >= 1 && t < 2) || t >= 3 {
			center += 0.25*math.Sin(2*math.Pi*400*t) + 0.1*math.Sin(2*math.Pi*800*t)
		}
		left, right := int16((center+guitar)*32767/1.6), int16(center*32767/1.6)
		_ = binary.Write(&b, binary.LittleEndian, [2]int16{left, right})
	}
	return b.Bytes()
}

// oddReader reads a few bytes at a time, splitting frames between reads.
type oddReader struct{ r io.Reader }

func (o oddReader) Read(p []byte) (int, error) { return o.r.Read(p[:min(len(p), 1001)]) }

func TestTheVoiceMeterHearsTheSingerNotTheBand(t *testing.T) {
	audio := song()
	m := newVoiceMeter(oddReader{bytes.NewReader(audio)})
	out, err := io.ReadAll(m)
	if err != nil || !bytes.Equal(out, audio) {
		t.Fatal("the meter changed the audio")
	}
	at := func(d time.Duration) float32 {
		level, ok := m.at(int64(d.Seconds()*sampleRate) * bytesPerFrame)
		if !ok {
			t.Fatalf("no level at %v", d)
		}
		return level
	}
	for _, d := range []time.Duration{1500 * time.Millisecond, 3500 * time.Millisecond} {
		if level := at(d); level < 0.6 {
			t.Errorf("singing at %v, the voice is %.2f", d, level)
		}
	}
	for _, d := range []time.Duration{700 * time.Millisecond, 2700 * time.Millisecond} {
		if level := at(d); level > 0.35 {
			t.Errorf("only the band at %v, the voice is %.2f", d, level)
		}
	}
	if _, ok := newVoiceMeter(nil).at(0); ok {
		t.Fatal("a meter that heard nothing has a level")
	}
}
