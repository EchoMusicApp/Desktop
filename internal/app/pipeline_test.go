package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EchoMusicApp/Echo-Music/internal/audio"
	"github.com/EchoMusicApp/Echo-Music/internal/extensions"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func pipelineStages(stages []resolveStep) string {
	parts := make([]string, len(stages))
	for i, step := range stages {
		parts[i] = step.stage + ": " + step.result
	}
	return strings.Join(parts, " → ")
}

func testAudioCache(t *testing.T) *audio.Cache {
	t.Helper()
	cache, _, err := audio.Open(t.TempDir(), 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cache.Close)
	return cache
}

func TestFindAudioRecordsTheResolutionPipelineForYouTube(t *testing.T) {
	a := newTestApp(t)
	cache := testAudioCache(t)
	r := &resolved{}
	url := "https://rr1---sn.googlevideo.com/videoplayback?itag=251&mime=audio%2Fwebm"
	r.url = func(string, int) (string, error) { return url, nil }
	a.streams = audio.NewURLs(r.resolve)
	item := youtube.MusicItem{VideoID: "v1", Title: "Song", Artists: "Artist", Duration: "3:00"}

	found, err := findAudio(context.Background(), a.streams, item, "", cache, a.extensionSource())
	if err != nil {
		t.Fatal(err)
	}
	if found.origin != "YouTube" || found.codec != "OPUS • 130 kbps" || found.url != url {
		t.Errorf("found = %+v, want the YouTube stream with its codec", found)
	}
	want := "Download: not downloaded → Song cache: miss → Add-ons: off → YouTube: stream resolved"
	if got := pipelineStages(found.stages); got != want {
		t.Errorf("pipeline = %q, want %q", got, want)
	}
	if found.resolvedIn <= 0 {
		t.Error("the pipeline did not time the resolution")
	}
}

func TestFindAudioRecordsTheResolutionPipelineForADownloadedFile(t *testing.T) {
	a := newTestApp(t)
	cache := testAudioCache(t)
	local := filepath.Join(t.TempDir(), "v1.flac")
	if err := os.WriteFile(local, []byte("fLaC\x00\x00\x00\x22"), 0o644); err != nil {
		t.Fatal(err)
	}
	item := youtube.MusicItem{VideoID: "v1", Duration: "2:00"}

	found, err := findAudio(context.Background(), a.streams, item, local, cache, a.extensionSource())
	if err != nil {
		t.Fatal(err)
	}
	if found.origin != "Downloaded file" || found.codec != "FLAC" || found.url != local || !found.fromCache {
		t.Errorf("found = %+v, want the downloaded file with its codec", found)
	}
	if got, want := pipelineStages(found.stages), "Download: found"; got != want {
		t.Errorf("pipeline = %q, want %q", got, want)
	}
}

func TestFindAudioRecordsTheResolutionPipelineForAnAddon(t *testing.T) {
	server := fakeLosslessAddon(t)
	forgetLookup("addon-pipe")
	a := newTestApp(t)
	a.settings.Addons = []extensions.Addon{{ID: "l", Name: "Lossless Test", URL: server.URL, Enabled: true}}
	cache := testAudioCache(t)
	item := youtube.MusicItem{VideoID: "addon-pipe", Title: "Tum Hi Ho", Artists: "Arijit Singh", Duration: "4:22"}

	found, err := findAudio(context.Background(), a.streams, item, "", cache, a.extensionSource())
	if err != nil {
		t.Fatal(err)
	}
	if found.origin != "Add-on" || found.addon != "Lossless Test" || found.codec != "FLAC • Lossless" {
		t.Errorf("found = %+v, want the add-on's lossless stream", found)
	}
	if found.addonFormat != "FLAC" || found.addonQuality != "LOSSLESS" {
		t.Errorf("add-on format %q quality %q, want FLAC / LOSSLESS", found.addonFormat, found.addonQuality)
	}
	want := "Download: not downloaded → Song cache: miss → Add-ons: Lossless Test — FLAC • Lossless"
	if got := pipelineStages(found.stages); got != want {
		t.Errorf("pipeline = %q, want %q", got, want)
	}
}
