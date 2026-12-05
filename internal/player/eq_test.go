package player

import (
	"bytes"
	"io"
	"math"
	"testing"
	"time"
)

func TestSetEQChangesFilterWithoutChangingTheDecoder(t *testing.T) {
	p, wav := newTestPlayerWithDuration(t, 10)
	if err := p.Play(wav); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the decoder to produce audio", func() bool { return p.Position() > 0 })
	if err := p.Preload("next", wav); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	session := p.session
	process := session.cmd.Process
	next := p.next
	preloadedTarget := next.eq.target.Load()
	position := session.played()
	p.mu.Unlock()

	gains := make([]float64, EQBandCount)
	gains[4] = 6
	p.SetEQ(gains)

	p.mu.Lock()
	unchanged := p.session == session && p.session.cmd.Process == process && p.next == next
	updatedPreload := next.eq.target.Load() != preloadedTarget
	p.mu.Unlock()
	if !unchanged {
		t.Fatal("changing EQ replaced the playing or preloaded decoder")
	}
	if !updatedPreload {
		t.Fatal("changing EQ did not update the preloaded stream")
	}
	if !p.Playing() {
		t.Fatal("changing EQ stopped playback")
	}
	waitFor(t, "playback to continue past the EQ change", func() bool { return p.Position() > position+100*time.Millisecond })
	if p.Failure() != "" {
		t.Fatalf("the stream failed after changing EQ: %s", p.Failure())
	}
}

func TestEqualizerShapesTheChosenFrequency(t *testing.T) {
	flat := make([]float64, EQBandCount)
	boosted := make([]float64, EQBandCount)
	boosted[4] = 6
	base := sinePCM(500, time.Second)
	nearby := sinePCM(2000, time.Second)
	flatOutput := filteredPCM(t, base, flat)
	boostedOutput := filteredPCM(t, base, boosted)
	nearbyOutput := filteredPCM(t, nearby, boosted)
	// A +6 dB band doubles the level of its own frequency: boosts are no longer
	// offset by turning the whole signal down.
	if got, want := rmsPCM(boostedOutput), 2*rmsPCM(flatOutput); math.Abs(got-want) > want*0.08 {
		t.Errorf("boosted 500 Hz RMS = %v, want about twice flat (%v)", got, want)
	}
	if target, other := rmsPCM(boostedOutput), rmsPCM(nearbyOutput); target < other*1.8 {
		t.Errorf("boosted 500 Hz RMS = %v, 2 kHz RMS = %v, want the selected band to stand out", target, other)
	}
}

func TestBigBoostsAreSoftLimitedInsteadOfClipped(t *testing.T) {
	gains := make([]float64, EQBandCount)
	gains[1] = 12
	output := filteredPCM(t, sinePCM(62, time.Second), gains)
	pinned := 0
	for offset := 0; offset+1 < len(output); offset += bytesPerSample {
		sample := int16(uint16(output[offset]) | uint16(output[offset+1])<<8)
		if sample == math.MaxInt16 || sample == math.MinInt16 {
			pinned++
		}
	}
	if pinned > 0 {
		t.Errorf("%d samples were pinned at full scale, want the limiter to keep peaks below it", pinned)
	}
	if rms := rmsPCM(output); rms < 0.5 {
		t.Errorf("a +12 dB bass boost gave RMS %v, want it clearly louder than the 0.26 input", rms)
	}
}

func TestSoftLimitLeavesQuietSamplesAlone(t *testing.T) {
	for _, x := range []float64{0, 0.3, -0.5, eqLimitKnee, -eqLimitKnee} {
		if got := softLimit(x); got != x {
			t.Errorf("softLimit(%v) = %v, want it unchanged", x, got)
		}
	}
	previous := softLimit(eqLimitKnee)
	for x := eqLimitKnee + 0.01; x < 4; x += 0.01 {
		got := softLimit(x)
		if got < previous || got > eqLimitCeiling {
			t.Fatalf("softLimit(%v) = %v after %v, want it rising and at most %v", x, got, previous, eqLimitCeiling)
		}
		if softLimit(-x) != -got {
			t.Fatalf("softLimit is not symmetric at %v", x)
		}
		previous = got
	}
}

func TestPreampBoostsWithoutClippingAndKeepsTheBands(t *testing.T) {
	base := sinePCM(1000, time.Second)
	flat := filteredPCM(t, base, nil)
	eq := newEqualizer(nil)
	eq.SetPreamp(7)
	output := make([]byte, len(base))
	if _, err := io.ReadFull(newEQReader(bytes.NewReader(base), eq), output); err != nil {
		t.Fatal(err)
	}
	if got, want := rmsPCM(output), rmsPCM(flat)*math.Pow(10, 7.0/20); math.Abs(got-want) > want*0.12 {
		t.Errorf("+7 dB preamp RMS = %v, want about %v", got, want)
	}
	gains := make([]float64, EQBandCount)
	gains[4] = 6
	eq.Set(gains)
	if config := eq.target.Load(); config.gain != math.Pow(10, 7.0/20) || config.bands[4] == (biquad{b0: 1}) {
		t.Errorf("changing the bands lost the preamp or the bands: %+v", config)
	}
	eq.SetPreamp(0)
	if config := eq.target.Load(); config.gain != 1 || config.bands[4] == (biquad{b0: 1}) {
		t.Errorf("resetting the preamp lost the bands: %+v", config)
	}
}

func TestEQChangeBlendsAndUpdatesAnExistingReader(t *testing.T) {
	data := make([]byte, sampleRate*channelCount*bytesPerSample)
	eq := newEqualizer(nil)
	reader := newEQReader(bytes.NewReader(data), eq)
	if _, err := io.ReadFull(reader, make([]byte, len(data)/2)); err != nil {
		t.Fatal(err)
	}
	gains := make([]float64, EQBandCount)
	gains[4] = 6
	eq.Set(gains)
	reader.refreshTarget()
	if reader.remaining != eqTransitionFrames {
		t.Fatalf("transition frames = %d, want %d", reader.remaining, eqTransitionFrames)
	}
	reader.process(make([]byte, eqBlockFrames*4))
	if reader.remaining != eqTransitionFrames-eqBlockFrames {
		t.Errorf("transition frames after one block = %d", reader.remaining)
	}
}

func TestStreamArgsLeavesEQOutOfTheDecoder(t *testing.T) {
	args := streamArgs("https://example.invalid/audio", 0, true, 1)
	for _, arg := range args {
		if arg == "-af" {
			t.Fatalf("streamArgs = %v, want EQ to run outside ffmpeg", args)
		}
	}
	if got := args[len(args)-1]; got != "pipe:1" {
		t.Errorf("last argument = %q, want the output pipe", got)
	}
}

func sinePCM(frequency float64, duration time.Duration) []byte {
	frames := int(duration.Seconds() * sampleRate)
	pcm := make([]byte, frames*channelCount*bytesPerSample)
	for i := range frames {
		sample := int16(math.Sin(2*math.Pi*frequency*float64(i)/sampleRate) * 12000)
		for channel := range channelCount {
			offset := (i*channelCount + channel) * bytesPerSample
			pcm[offset], pcm[offset+1] = byte(sample), byte(sample>>8)
		}
	}
	return pcm
}

func filteredPCM(t *testing.T, input []byte, gains []float64) []byte {
	t.Helper()
	output := make([]byte, len(input))
	reader := newEQReader(bytes.NewReader(input), newEqualizer(gains))
	if _, err := io.ReadFull(reader, output); err != nil {
		t.Fatal(err)
	}
	return output
}

func rmsPCM(pcm []byte) float64 {
	start := sampleRate / 5 * channelCount * bytesPerSample
	var sum float64
	count := 0
	for offset := start; offset+1 < len(pcm); offset += bytesPerSample {
		sample := int16(uint16(pcm[offset]) | uint16(pcm[offset+1])<<8)
		value := float64(sample) / 32768
		sum += value * value
		count++
	}
	return math.Sqrt(sum / float64(count))
}
