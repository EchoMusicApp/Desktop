// Package wrapped turns the local listening history into the nine summaries
// shown by the Spotify-style Wrapped stories. It is a direct port of the
// Flutter app's aggregation, using the desktop's local history store.
package wrapped

import (
	"sort"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
)

// PlayStat is one ranked song or artist.
type PlayStat struct {
	Title   string
	Artist  string
	VideoID string
	Plays   int
	Minutes int
}

// Data is everything the nine slides need.
type Data struct {
	Year          int
	TotalMinutes  int
	UniqueSongs   int
	UniqueArtists int
	TopSongs      []PlayStat
	TopArtists    []PlayStat
	Persona       string
}

// Build aggregates listening history. A negative days value means all time.
func Build(entries []history.Entry, now time.Time, days int) Data {
	if days > 0 {
		entries = within(entries, now, days)
	}
	songs := make(map[string]*PlayStat)
	artists := make(map[string]*PlayStat)
	var total time.Duration
	for _, entry := range entries {
		key := entry.VideoID
		if key == "" {
			key = entry.Title
		}
		stat := songs[key]
		if stat == nil {
			stat = &PlayStat{Title: entry.Title, Artist: entry.Artist, VideoID: entry.VideoID}
			songs[key] = stat
		}
		stat.Plays++
		stat.Minutes += int(entry.Duration.Minutes())
		total += entry.Duration
		if entry.Artist != "" {
			artist := artists[entry.Artist]
			if artist == nil {
				artist = &PlayStat{Title: entry.Artist}
				artists[entry.Artist] = artist
			}
			artist.Plays++
		}
	}
	data := Data{
		Year:          now.Year(),
		TotalMinutes:  int(total.Minutes()),
		UniqueSongs:   len(songs),
		UniqueArtists: len(artists),
		TopSongs:      top(songs),
		TopArtists:    top(artists),
	}
	data.Persona = persona(data)
	return data
}

func within(entries []history.Entry, now time.Time, days int) []history.Entry {
	cutoff := now.AddDate(0, 0, -days)
	result := make([]history.Entry, 0, len(entries))
	for _, entry := range entries {
		if !entry.PlayedAt.Before(cutoff) {
			result = append(result, entry)
		}
	}
	return result
}

func top(source map[string]*PlayStat) []PlayStat {
	stats := make([]PlayStat, 0, len(source))
	for _, stat := range source {
		stats = append(stats, *stat)
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].Plays != stats[j].Plays {
			return stats[i].Plays > stats[j].Plays
		}
		return stats[i].Title < stats[j].Title
	})
	if len(stats) > 5 {
		stats = stats[:5]
	}
	return stats
}

func persona(data Data) string {
	switch {
	case data.UniqueArtists > 120:
		return "Eclectic Explorer"
	case data.TotalMinutes > 3000:
		return "Devoted Listener"
	case data.UniqueSongs < 30:
		return "Loyal Replayer"
	default:
		return "Curious Mixer"
	}
}

// RadarAxes are the five normalised values drawn on the persona slide.
func RadarAxes(data Data) [5]float64 {
	clamp := func(value float64) float64 {
		if value < 0.1 {
			return 0.1
		}
		if value > 1 {
			return 1
		}
		return value
	}
	topRatio := 0.2
	if len(data.TopSongs) > 0 {
		topRatio = 0.9
	}
	return [5]float64{
		clamp(float64(data.UniqueArtists) / 150),
		clamp(float64(data.TotalMinutes) / 5000),
		clamp(float64(data.UniqueSongs) / 300),
		topRatio,
		0.7,
	}
}
