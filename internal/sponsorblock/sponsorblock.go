// Package sponsorblock finds the parts of a YouTube video that are not music.
package sponsorblock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"time"
)

const (
	maxReply = 4 << 20
	// lengthTolerance is how far the reported video and the playing audio may differ before the times cannot match.
	lengthTolerance = 2 * time.Second
	shortestSkip    = time.Second
)

// Categories are the ones the Android app skips, with the name shown to the listener.
var categories = map[string]string{
	"sponsor":        "a sponsor message",
	"intro":          "the intro",
	"outro":          "the outro",
	"interaction":    "a subscribe reminder",
	"selfpromo":      "self-promotion",
	"music_offtopic": "a part without music",
}

type Segment struct {
	Start, End time.Duration
	What       string
	// Length is the length of the video the times were measured on, 0 when unknown.
	Length time.Duration
}

// Fits reports whether the segment was measured on audio as long as total.
func (s Segment) Fits(total time.Duration) bool {
	return s.Length <= 0 || total <= 0 || (s.Length-total).Abs() <= lengthTolerance
}

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// Segments asks by the first characters of the ID's hash, so the service does not learn which video plays.
func (c Client) Segments(ctx context.Context, videoID string) ([]Segment, error) {
	base := c.BaseURL
	if base == "" {
		base = "https://sponsor.ajay.app"
	}
	names := make([]string, 0, len(categories))
	for name := range categories {
		names = append(names, name)
	}
	slices.Sort(names)
	asked, err := json.Marshal(names)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(videoID))
	address := base + "/api/skipSegments/" + hex.EncodeToString(sum[:])[:4] + "?categories=" + url.QueryEscape(string(asked))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "EchoMusicDesktop")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sponsorblock: status %d", resp.StatusCode)
	}
	var videos []struct {
		VideoID  string `json:"videoID"`
		Segments []struct {
			Category   string     `json:"category"`
			ActionType string     `json:"actionType"`
			Segment    [2]float64 `json:"segment"`
			Length     float64    `json:"videoDuration"`
		} `json:"segments"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReply)).Decode(&videos); err != nil {
		return nil, fmt.Errorf("sponsorblock: %w", err)
	}
	var found []Segment
	for _, video := range videos {
		if video.VideoID != videoID {
			continue
		}
		for _, s := range video.Segments {
			segment := Segment{Start: seconds(s.Segment[0]), End: seconds(s.Segment[1]), What: categories[s.Category], Length: seconds(s.Length)}
			if segment.What == "" || s.ActionType != "" && s.ActionType != "skip" || segment.End-segment.Start < shortestSkip {
				continue
			}
			found = append(found, segment)
		}
	}
	slices.SortFunc(found, func(a, b Segment) int { return int(a.Start - b.Start) })
	return found, nil
}

func seconds(s float64) time.Duration {
	if math.IsNaN(s) || s < 0 || s > 1e6 {
		return 0
	}
	return time.Duration(s * float64(time.Second))
}
