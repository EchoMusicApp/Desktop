package app

import (
	"testing"

	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func TestAudioQualitySelectsFLAC(t *testing.T) {
	a := newTestApp(t)
	a.initMonochrome()
	a.settings.AudioQuality = "flac"
	a.applyAudioQuality()
	if !a.audioSource.flacEnabled() {
		t.Fatal("FLAC quality did not reach the audio resolver")
	}
	if a.audioLabel() == "" {
		t.Fatal("audio label is empty")
	}
	a.settings.AudioQuality = "high"
	a.applyAudioQuality()
	if a.audioSource.flacEnabled() {
		t.Fatal("switching back to high quality kept FLAC enabled")
	}
}

func TestAudioSourceRemembersItem(t *testing.T) {
	var state audioSourceState
	state.remember(youtube.MusicItem{VideoID: "v1", Title: "Song", Artist: "Artist"})
	item, ok := state.lookup("v1")
	if !ok || item.Title != "Song" {
		t.Fatalf("item = %+v, ok = %t", item, ok)
	}
}
