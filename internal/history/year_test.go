package history

import (
	"slices"
	"testing"
	"time"
)

func TestInYear(t *testing.T) {
	at := func(year int, month time.Month, day, hour int) time.Time {
		return time.Date(year, month, day, hour, 0, 0, 0, time.UTC)
	}
	entries := []Entry{
		{VideoID: "old", Title: "Old", Artist: "Kite", PlayedAt: at(2025, 12, 31, 23)},
		{VideoID: "a", Title: "Low Sun", Artist: "Ada", PlayedAt: at(2026, 2, 28, 22)},
		{VideoID: "a", Title: "Low Sun", Artist: "Ada", PlayedAt: at(2026, 3, 1, 22)},
		{VideoID: "b", Title: "Slow Tide", Artist: "Ada", PlayedAt: at(2026, 3, 1, 9)},
		{VideoID: "b", Title: "Slow Tide", PlayedAt: at(2026, 5, 1, 9)},
	}
	got := InYear(entries, 2026, time.UTC)
	if got.Plays != 4 || got.Songs != 2 || got.Artists != 1 || got.Days != 3 || got.Streak != 2 {
		t.Errorf("totals = %+v", got)
	}
	if got.Months[2] != 2 || got.Hours[22] != 2 || got.Busiest.Plays != 2 || !got.Busiest.Day.Equal(at(2026, 3, 1, 0)) {
		t.Errorf("times = %+v", got)
	}
	if got.TopArtists[0].Plays != 3 || got.TopTracks[0].Plays != 2 {
		t.Errorf("tops = %+v, %+v", got.TopTracks, got.TopArtists)
	}
	if years := Years(entries, time.UTC); !slices.Equal(years, []int{2026, 2025}) {
		t.Errorf("years = %v", years)
	}
}

func TestMergeAddsOnlyNewPlays(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	mine := []Entry{{VideoID: "a", PlayedAt: now}}
	got := Merge(mine, []Entry{{VideoID: "b", PlayedAt: now.Add(-time.Hour)}, {VideoID: "a", PlayedAt: now}, {VideoID: "c"}})
	if len(got) != 2 || got[0].VideoID != "b" || got[1].VideoID != "a" {
		t.Errorf("merged = %+v; want b then a", got)
	}
}
