package settings

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPortableLeavesSecretsAndTheAccountOut(t *testing.T) {
	s := Defaults()
	s.Channel, s.AccountEmail, s.PairToken, s.DeviceID, s.LastFMUser, s.ListenBrainzUser = "private-1", "private-2", "private-3", "private-4", "private-5", "private-6"
	s.CacheDirectory, s.Recent, s.PairedPeerID, s.PairedPeerName = "private-7", []string{"private-8"}, "private-9", "private-10"
	s.Addons = []Addon{{ID: "x", URL: "https://private-11"}}
	s.Seed, s.HideVideos = "#1b6ef3", true
	portable := s.Portable()
	data, err := json.Marshal(portable)
	if err != nil || strings.Contains(string(data), "private-") {
		t.Errorf("the backup holds private values: %s, %v", data, err)
	}
	if portable.Seed != s.Seed || !portable.HideVideos {
		t.Error("the backup lost ordinary settings")
	}
	portable.TakeLocal(&s)
	if portable.PairToken != s.PairToken || len(portable.Addons) != 1 || s.AccountEmail != portable.AccountEmail {
		t.Error("restoring lost what belongs to this computer")
	}
}
