// Package monochrome implements the public Monochrome FLAC source used by the
// "FLAC (Monochrome)" quality option. It searches the catalogue, matches a
// track by ISRC or title and probes the FLAC STREAMINFO header for a codec
// label. Playback falls back to YouTube whenever the probe fails.
package monochrome

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultBase   = "https://tracks.monochrome.st"
	browserUA     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	searchTimeout = 15 * time.Second
	probeTimeout  = 10 * time.Second
	maxCache      = 200
)

var contentRangePattern = regexp.MustCompile(`/(\d+)\s*$`)

// Track is one result from the Monochrome search API.
type Track struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Artist   string        `json:"artist"`
	Duration time.Duration `json:"duration"`
	ISRC     string        `json:"isrc,omitempty"`
}

// StreamURL is the direct FLAC stream endpoint for a track.
func (t Track) StreamURL(base string) string {
	if base == "" {
		base = DefaultBase
	}
	return strings.TrimRight(base, "/") + "/track/" + t.ID
}

// Info is the decoded FLAC STREAMINFO summary.
type Info struct {
	SampleRate int
	Channels   int
	Bits       int
}

// ShortLabel is "FLAC · Monochrome".
func (Info) ShortLabel() string { return "FLAC · Monochrome" }

// Label is the detailed codec caption shown under the player title.
func (i Info) Label() string {
	if i.SampleRate <= 0 {
		return i.ShortLabel()
	}
	rate := strconv.Itoa(i.SampleRate/1000) + " kHz"
	if i.SampleRate%1000 != 0 {
		rate = strings.TrimRight(strconv.FormatFloat(float64(i.SampleRate)/1000, 'f', 1, 64), "0") + " kHz"
	}
	channel := strconv.Itoa(i.Channels)
	switch i.Channels {
	case 1:
		channel = "mono"
	case 2:
		channel = "stereo"
	}
	return fmt.Sprintf("%s · %d bit · %s", rate, i.Bits, channel)
}

// ProbeInfo parses the first 42 bytes of a FLAC file.
func ProbeInfo(data []byte) (Info, error) {
	if len(data) < 42 || string(data[:4]) != "fLaC" || data[4]&0x7f != 0 {
		return Info{}, errors.New("monochrome: not a FLAC STREAMINFO header")
	}
	length := int(data[5])<<16 | int(data[6])<<8 | int(data[7])
	if length < 34 {
		return Info{}, errors.New("monochrome: short STREAMINFO block")
	}
	packed := uint64(data[18])<<32 | uint64(data[19])<<24 | uint64(data[20])<<16 |
		uint64(data[21])<<8 | uint64(data[22])
	info := Info{
		SampleRate: int(packed >> 12),
		Channels:   int((packed>>9)&0x7) + 1,
		Bits:       int((packed>>4)&0x1f) + 1,
	}
	if info.SampleRate < 8000 || info.SampleRate > 768000 || info.Channels > 8 || info.Bits > 32 {
		return Info{}, errors.New("monochrome: invalid STREAMINFO")
	}
	return info, nil
}

// Service caches searches and probes for one app session.
type Service struct {
	base   string
	client *http.Client
	mu     sync.RWMutex
	search map[string][]Track
	probes map[string]Info
}

// Base is the configured API/CDN base URL.
func (s *Service) Base() string { return s.base }

func New(base string) *Service {
	if strings.TrimSpace(base) == "" {
		base = DefaultBase
	}
	return &Service{
		base:   strings.TrimRight(base, "/"),
		client: &http.Client{Timeout: searchTimeout},
		search: make(map[string][]Track),
		probes: make(map[string]Info),
	}
}

func (s *Service) request(ctx context.Context, url string, timeout time.Duration) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", browserUA)
	request.Header.Set("Referer", "https://monochrome.st/")
	request.Header.Set("Accept", "audio/flac,*/*")
	client := s.client
	if timeout != searchTimeout {
		copyClient := *client
		copyClient.Timeout = timeout
		client = &copyClient
	}
	return client.Do(request)
}

// Search queries the Monochrome catalogue.
func (s *Service) Search(ctx context.Context, query string, limit int) ([]Track, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("monochrome: search query is required")
	}
	key := strings.ToLower(query) + "|" + strconv.Itoa(limit)
	s.mu.RLock()
	tracks, cached := s.search[key]
	s.mu.RUnlock()
	if cached {
		return tracks, nil
	}
	response, err := s.request(ctx, s.base+"/search?q="+urlQuery(query), searchTimeout)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("monochrome: search HTTP %d", response.StatusCode)
	}
	var payload struct {
		Tracks []json.RawMessage `json:"tracks"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	tracks = make([]Track, 0, len(payload.Tracks))
	for _, raw := range payload.Tracks {
		var item struct {
			ID          string      `json:"id"`
			TrackID     string      `json:"trackId"`
			Title       string      `json:"title"`
			ArtistNames []string    `json:"artistNames"`
			Artists     []any       `json:"artists"`
			Duration    json.Number `json:"duration"`
			ISRC        string      `json:"isrc"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			continue
		}
		id := item.ID
		if id == "" {
			id = item.TrackID
		}
		if id == "" || strings.TrimSpace(item.Title) == "" {
			continue
		}
		artist := ""
		if len(item.ArtistNames) > 0 {
			artist = item.ArtistNames[0]
		} else if len(item.Artists) > 0 {
			switch value := item.Artists[0].(type) {
			case string:
				artist = value
			case map[string]any:
				artist, _ = value["name"].(string)
			}
		}
		seconds, _ := strconv.ParseFloat(string(item.Duration), 64)
		if seconds > 10000 { // milliseconds
			seconds /= 1000
		}
		tracks = append(tracks, Track{
			ID: id, Title: item.Title, Artist: artist,
			Duration: time.Duration(seconds * float64(time.Second)), ISRC: item.ISRC,
		})
		if limit > 0 && len(tracks) >= limit {
			break
		}
	}
	s.mu.Lock()
	if len(s.search) >= maxCache {
		for key := range s.search {
			delete(s.search, key)
			break
		}
	}
	s.search[key] = tracks
	s.mu.Unlock()
	return tracks, nil
}

func urlQuery(value string) string {
	var builder strings.Builder
	for _, r := range value {
		if r == ' ' {
			builder.WriteByte('+')
		} else if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.~", r) {
			builder.WriteRune(r)
		} else {
			fmt.Fprintf(&builder, "%%%02X", r)
		}
	}
	return builder.String()
}

func normalize(text string) string {
	return strings.Join(strings.Fields(strings.ToLower(text)), " ")
}

// FindSong matches a track by ISRC first, then by normalised title.
func (s *Service) FindSong(ctx context.Context, title, artist, isrc string) (*Track, error) {
	query := strings.TrimSpace(title)
	if artist != "" {
		query = artist + " " + title
	}
	if isrc != "" {
		query = isrc
	}
	tracks, err := s.Search(ctx, query, 5)
	if err != nil || len(tracks) == 0 {
		return nil, err
	}
	if isrc != "" {
		for i := range tracks {
			if strings.EqualFold(tracks[i].ISRC, isrc) {
				return &tracks[i], nil
			}
		}
		return nil, nil
	}
	clean := normalize(title)
	for i := range tracks {
		candidate := normalize(tracks[i].Title)
		if clean != "" && candidate != "" && (strings.Contains(candidate, clean) || strings.Contains(clean, candidate)) {
			return &tracks[i], nil
		}
	}
	return &tracks[0], nil
}

// Probe reads the FLAC STREAMINFO header and caches the result per track.
func (s *Service) Probe(ctx context.Context, track Track) (Info, error) {
	s.mu.RLock()
	info, cached := s.probes[track.ID]
	s.mu.RUnlock()
	if cached {
		return info, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, track.StreamURL(s.base), nil)
	if err != nil {
		return Info{}, err
	}
	request.Header.Set("User-Agent", browserUA)
	request.Header.Set("Referer", "https://monochrome.st/")
	request.Header.Set("Range", "bytes=0-41")
	client := *s.client
	client.Timeout = probeTimeout
	response, err := client.Do(request)
	if err != nil {
		return Info{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		return Info{}, fmt.Errorf("monochrome: probe HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 42))
	if err != nil {
		return Info{}, err
	}
	info, err = ProbeInfo(data)
	if err != nil {
		return Info{}, err
	}
	s.mu.Lock()
	s.probes[track.ID] = info
	s.mu.Unlock()
	return info, nil
}

// ContentLength reads the total stream size from a Content-Range header.
func ContentLength(header string) int64 {
	match := contentRangePattern.FindStringSubmatch(header)
	if len(match) < 2 {
		return 0
	}
	value, _ := strconv.ParseInt(match[1], 10, 64)
	return value
}
