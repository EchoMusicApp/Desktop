package wrapped

import (
	"testing"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
)

func TestBuild(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	entries := []history.Entry{
		{VideoID: "a", Title: "Song A", Artist: "Artist A", PlayedAt: now, Duration: 3 * time.Minute},
		{VideoID: "a", Title: "Song A", Artist: "Artist A", PlayedAt: now, Duration: 3 * time.Minute},
		{VideoID: "b", Title: "Song B", Artist: "Artist B", PlayedAt: now, Duration: 4 * time.Minute},
		{VideoID: "old", Title: "Old", Artist: "Old Artist", PlayedAt: now.AddDate(0, 0, -40), Duration: 5 * time.Minute},
	}
	data := Build(entries, now, 30)
	if data.UniqueSongs != 2 || data.UniqueArtists != 2 {
		t.Fatalf("counts = %+v", data)
	}
	if data.TotalMinutes != 10 {
		t.Fatalf("minutes = %d", data.TotalMinutes)
	}
	if len(data.TopSongs) != 2 || data.TopSongs[0].Title != "Song A" || data.TopSongs[0].Plays != 2 {
		t.Fatalf("top songs = %+v", data.TopSongs)
	}
	if data.Persona != "Loyal Replayer" {
		t.Fatalf("persona = %q", data.Persona)
	}
	axes := RadarAxes(data)
	if axes[0] != 0.1 || axes[1] != 0.1 || axes[3] != 0.9 {
		t.Fatalf("radar axes = %v", axes)
	}
}

func TestPersonaThresholds(t *testing.T) {
	cases := []struct {
		data Data
		want string
	}{
		{Data{UniqueArtists: 121}, "Eclectic Explorer"},
		{Data{UniqueArtists: 10, TotalMinutes: 3001}, "Devoted Listener"},
		{Data{UniqueSongs: 5}, "Loyal Replayer"},
		{Data{UniqueSongs: 100, UniqueArtists: 20}, "Curious Mixer"},
	}
	for _, test := range cases {
		if got := persona(test.data); got != test.want {
			t.Fatalf("persona = %q, want %q", got, test.want)
		}
	}
}
