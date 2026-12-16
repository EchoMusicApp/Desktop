package app

import "testing"

func TestPlayingHoldsTheMachineAwakeOnce(t *testing.T) {
	acquires, releases := 0, 0
	a := &app{keepRunning: func(string) func() {
		acquires++
		return func() { releases++ }
	}}

	a.holdAwakeForPlayback()
	a.holdAwakeForPlayback()
	if acquires != 1 {
		t.Fatalf("acquires = %d, want one request while playing", acquires)
	}

	a.releaseAwakeForPlayback()
	a.releaseAwakeForPlayback()
	if releases != 1 {
		t.Fatalf("releases = %d, want one release after playback stops", releases)
	}
	if a.awakePlaying != nil {
		t.Fatal("awakePlaying still set after release")
	}
}

func TestPlaybackAwakeSurvivesAMissingKeepRunning(t *testing.T) {
	a := &app{}
	a.holdAwakeForPlayback()
	a.releaseAwakeForPlayback()
	if a.awakePlaying != nil {
		t.Fatal("awakePlaying set without a keep-running function")
	}
}
