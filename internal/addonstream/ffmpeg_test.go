package addonstream

import (
	"bytes"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestFFmpegPlaysThroughAFlakyAddon decodes a FLAC through the proxy from a
// relay that drops or refuses every other request, starting part-way as a
// seek or a recovery does, and checks the audio equals decoding the file
// directly.
func TestFFmpegPlaysThroughAFlakyAddon(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	song := filepath.Join(dir, "song.flac")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=180",
		"-ac", "2", "-ar", "44100", "-sample_fmt", "s16", song).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, err := os.ReadFile(song)
	if err != nil {
		t.Fatal(err)
	}
	relay := &fakeRelay{data: data, firstByte: 150 * time.Millisecond, failEvery: 2}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, err := p.Open("song", server.URL+"/play/x", "")
	if err != nil {
		t.Fatal(err)
	}
	decode := func(input string) []byte {
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
		if input != song {
			args = append(args, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "5")
		}
		args = append(args, "-ss", "95", "-i", input, "-f", "s16le", "-ac", "2", "-ar", "48000", "pipe:1")
		out, err := exec.Command(ffmpeg, args...).Output()
		if err != nil {
			t.Fatalf("ffmpeg on %s: %v", input, err)
		}
		return out
	}
	want := decode(song)
	started := time.Now()
	got := decode(local)
	if !bytes.Equal(got, want) {
		t.Fatalf("decoded %d bytes through the proxy, %d from the file; the audio differs", len(got), len(want))
	}
	t.Logf("decoded from 1:35 through a relay failing every other request in %v, %d relay requests",
		time.Since(started).Round(time.Millisecond), relay.requests.Load())
}

// TestFFmpegCarriesOnPastASilentConnection plays a FLAC whose first
// connection goes silent part-way, as a stuck relay does, and checks
// ffmpeg gets every sample without failing.
func TestFFmpegCarriesOnPastASilentConnection(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	old := silenceTimeout
	silenceTimeout = 500 * time.Millisecond
	defer func() { silenceTimeout = old }()
	dir := t.TempDir()
	song := filepath.Join(dir, "song.flac")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=330:duration=120",
		"-ac", "2", "-ar", "44100", "-sample_fmt", "s16", song).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, _ := os.ReadFile(song)
	relay := &fakeRelay{data: data, hangFirst: true, firstByte: 100 * time.Millisecond}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, _ := p.Open("song", server.URL, "")
	decode := func(input string, timeout string) []byte {
		out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin", "-rw_timeout", timeout,
			"-i", input, "-f", "s16le", "-ac", "2", "-ar", "48000", "pipe:1").Output()
		if err != nil {
			t.Fatalf("ffmpeg on %s: %v", input, err)
		}
		return out
	}
	want := decode(song, "60000000")
	if got := decode(local, "60000000"); !bytes.Equal(got, want) {
		t.Fatalf("decoded %d bytes past the silent connection, want %d", len(got), len(want))
	}
}
