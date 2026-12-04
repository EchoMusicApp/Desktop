package monochrome

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func flacHeader(sampleRate uint64, channels, bits uint64) []byte {
	header := make([]byte, 42)
	copy(header, "fLaC")
	header[4] = 0
	header[5], header[6], header[7] = 0, 0, 34
	packed := sampleRate<<12 | (channels-1)<<9 | (bits-1)<<4
	for shift, index := range []int{22, 21, 20, 19, 18} {
		header[index] = byte(packed >> (8 * shift))
	}
	return header
}

func TestProbeInfo(t *testing.T) {
	info, err := ProbeInfo(flacHeader(48000, 2, 24))
	if err != nil {
		t.Fatal(err)
	}
	if info.SampleRate != 48000 || info.Channels != 2 || info.Bits != 24 {
		t.Fatalf("info = %+v", info)
	}
	if got := info.Label(); got != "48 kHz · 24 bit · stereo" {
		t.Fatalf("label = %q", got)
	}
	if info.ShortLabel() != "FLAC · Monochrome" {
		t.Fatalf("short label = %q", info.ShortLabel())
	}
	if _, err := ProbeInfo(make([]byte, 42)); err == nil {
		t.Fatal("non-FLAC header accepted")
	}
}

func TestFindAndProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"tracks":[{"id":"t1","title":"Song (Official Video)","artistNames":["Artist"],"duration":332693,"isrc":"DEF123"}]}`))
		case "/track/t1":
			if r.Header.Get("Range") != "bytes=0-41" {
				t.Errorf("range = %q", r.Header.Get("Range"))
			}
			w.WriteHeader(http.StatusPartialContent)
			w.Write(flacHeader(44100, 1, 16))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	s := New(server.URL)
	track, err := s.FindSong(context.Background(), "Song", "Artist", "")
	if err != nil || track == nil || track.ID != "t1" {
		t.Fatalf("track = %+v, err = %v", track, err)
	}
	if track.Artist != "Artist" || track.Duration <= 0 {
		t.Fatalf("parsed track = %+v", track)
	}
	info, err := s.Probe(context.Background(), *track)
	if err != nil || info.SampleRate != 44100 {
		t.Fatalf("probe = %+v, err = %v", info, err)
	}
	if got := ContentLength("bytes 0-41/12345"); got != 12345 {
		t.Fatalf("content length = %d", got)
	}
}

func TestContentLength(t *testing.T) {
	if got := ContentLength("bytes 0-0/999"); got != 999 {
		t.Fatalf("content length = %d", got)
	}
	if got := ContentLength(""); got != 0 {
		t.Fatalf("content length = %d", got)
	}
}
