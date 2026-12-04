package recognition

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func tonePCM(seconds int, frequency float64) []byte {
	samples := sampleRate * seconds
	pcm := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		value := int16(0.5 * 32767 * math.Sin(2*math.Pi*frequency*float64(i)/sampleRate))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(value))
	}
	return pcm
}

func hashesOf(pcm []byte) []uint32 {
	set := Fingerprint(pcm)
	result := make([]uint32, 0, len(set))
	for hash := range set {
		result = append(result, hash)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func TestFFTPeak(t *testing.T) {
	re := make([]float64, frameSize)
	im := make([]float64, frameSize)
	for i := range re {
		re[i] = math.Sin(2 * math.Pi * 440 * float64(i) / sampleRate)
	}
	fft(re, im)
	best, bestValue := 0, 0.0
	for i := 1; i < frameSize/2; i++ {
		value := re[i]*re[i] + im[i]*im[i]
		if value > bestValue {
			best, bestValue = i, value
		}
	}
	if best < 26 || best > 30 {
		t.Fatalf("440 Hz peak at bin %d, want ~28", best)
	}
}

func TestFingerprintDeterministic(t *testing.T) {
	pcm := tonePCM(2, 440)
	if got := len(Fingerprint(pcm)); got == 0 {
		t.Fatal("tone produced no landmarks")
	}
	a := hashesOf(pcm)
	b := hashesOf(tonePCM(2, 440))
	if len(a) != len(b) {
		t.Fatalf("fingerprint sizes differ: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("landmark %d differs: %d vs %d", i, a[i], b[i])
		}
	}
	other := Fingerprint(tonePCM(2, 1760))
	if len(other) == 0 {
		t.Fatal("second tone produced no landmarks")
	}
	t.Logf("a=%d b=%d score=%f", len(Fingerprint(pcm)), len(other), score(Fingerprint(pcm), other))
	if score(Fingerprint(pcm), other) >= 1 {
		t.Fatal("different tones scored as identical")
	}
}

func TestServiceMatchesAndRecordsHistory(t *testing.T) {
	s := New(t.TempDir())
	pcm := tonePCM(2, 523.25)
	s.mu.Lock()
	s.index["song.mp3"] = Entry{Path: "song.mp3", Title: "Song", Artist: "Artist", Hashes: hashesOf(pcm)}
	s.mu.Unlock()
	hit, err := s.match(pcm)
	if err != nil {
		t.Fatal(err)
	}
	if hit == nil || hit.Title != "Song" || hit.Artist != "Artist" {
		t.Fatalf("unexpected hit: %+v", hit)
	}
	if hit.Score < 0.99 {
		t.Fatalf("score too low: %f", hit.Score)
	}
	history := s.History()
	if len(history) != 1 || history[0].Path != "song.mp3" {
		t.Fatalf("history = %+v", history)
	}
	if _, err := os.Stat(filepath.Join(s.root, historyFile)); err != nil {
		t.Fatalf("history not persisted: %v", err)
	}
}

func TestServicePersistsIndex(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	s.mu.Lock()
	s.index["a.flac"] = Entry{Path: "a.flac", Title: "A", Hashes: []uint32{1, 2, 3}}
	s.mu.Unlock()
	if err := s.saveLocked(indexFile, s.indexEntriesLocked()); err != nil {
		t.Fatal(err)
	}
	reloaded := New(root)
	if reloaded.Count() != 1 {
		t.Fatalf("reloaded index has %d entries", reloaded.Count())
	}
}

func TestParseNameAndExtensions(t *testing.T) {
	title, artist := parseName("Daft Punk - Around The World.mp3")
	if title != "Around The World" || artist != "Daft Punk" {
		t.Fatalf("parsed %q / %q", title, artist)
	}
	title, artist = parseName("Untitled.flac")
	if title != "Untitled" || artist != "" {
		t.Fatalf("parsed %q / %q", title, artist)
	}
	if !isAudioFile("song.FLAC") || isAudioFile("cover.jpg") {
		t.Fatal("audio extension detection is wrong")
	}
}

func TestFingerprintTooShort(t *testing.T) {
	if got := len(Fingerprint(make([]byte, frameSize))); got != 0 {
		t.Fatalf("short PCM produced %d landmarks", got)
	}
}

