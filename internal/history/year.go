package history

import (
	"slices"
	"time"
)

// Year is one calendar year of listening.
type Year struct {
	Year       int
	Plays      int
	Songs      int
	Artists    int
	Days       int
	Streak     int
	Months     [12]int
	Hours      [24]int
	Busiest    Day
	TopTracks  []Count
	TopArtists []Count
}

// Years lists the years with plays, the latest first.
func Years(entries []Entry, zone *time.Location) []int {
	var years []int
	for _, e := range entries {
		if y := e.PlayedAt.In(zone).Year(); !slices.Contains(years, y) {
			years = append(years, y)
		}
	}
	slices.Sort(years)
	slices.Reverse(years)
	return years
}

func InYear(entries []Entry, year int, zone *time.Location) Year {
	result := Year{Year: year}
	tracks, artists := make(map[string]*Count), make(map[string]*Count)
	days := make(map[int]*Day)
	count := func(counts map[string]*Count, key string, c Count) {
		if counts[key] == nil {
			counts[key] = &c
		}
		counts[key].Plays++
	}
	for _, e := range entries {
		at := e.PlayedAt.In(zone)
		if at.Year() != year {
			continue
		}
		result.Plays++
		result.Months[at.Month()-1]++
		result.Hours[at.Hour()]++
		key := e.VideoID
		if key == "" {
			key = e.Title
		}
		count(tracks, key, Count{VideoID: e.VideoID, Title: e.Title, Artist: e.Artist})
		if e.Artist != "" {
			count(artists, e.Artist, Count{Title: e.Artist})
		}
		day := CalendarDay(at)
		if days[day] == nil {
			days[day] = &Day{Day: startOfDay(at)}
		}
		days[day].Plays++
	}
	result.Songs, result.Artists, result.Days = len(tracks), len(artists), len(days)
	result.TopTracks, result.TopArtists = top(tracks, 5), top(artists, 5)
	for number, day := range days {
		if day.Plays > result.Busiest.Plays || day.Plays == result.Busiest.Plays && day.Day.Before(result.Busiest.Day) {
			result.Busiest = *day
		}
		if days[number-1] != nil {
			continue
		}
		run := 1
		for days[number+run] != nil {
			run++
		}
		result.Streak = max(result.Streak, run)
	}
	return result
}

// Merge adds the plays of other that entries does not have yet, in the order they were played.
func Merge(entries, other []Entry) []Entry {
	type play struct {
		id string
		at int64
	}
	seen := make(map[play]bool, len(entries))
	for _, e := range entries {
		seen[play{e.VideoID, e.PlayedAt.UnixNano()}] = true
	}
	merged := slices.Clone(entries)
	for _, e := range other {
		if key := (play{e.VideoID, e.PlayedAt.UnixNano()}); e.VideoID != "" && !e.PlayedAt.IsZero() && !seen[key] {
			seen[key] = true
			merged = append(merged, e)
		}
	}
	slices.SortStableFunc(merged, func(a, b Entry) int { return a.PlayedAt.Compare(b.PlayedAt) })
	return Append(merged)
}
