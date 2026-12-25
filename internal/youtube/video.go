package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// maxVideoSide caps the picture's shorter side: the player panel is small,
// and a larger stream only costs bandwidth.
const maxVideoSide = 720

// VideoStreams returns the URLs a music video's picture can play from, best
// first. Like AudioStreamAt it asks anonymously.
func (c *Client) VideoStreams(ctx context.Context, videoID string) ([]string, error) {
	if c.cookieAuth != nil {
		return nil, errors.New("youtube: video streams are resolved anonymously")
	}
	if strings.TrimSpace(videoID) == "" {
		return nil, errors.New("youtube: video stream requires a video ID")
	}
	if c.currentVisitorData() == "" {
		if _, err := c.executeAs(ctx, musicClient, false, "visitor_id", map[string]any{}); err != nil {
			return nil, err
		}
	}
	raw, err := c.executeAs(ctx, visionOSClient, false, "player", map[string]any{
		"videoId": videoID, "contentCheckOk": true, "racyCheckOk": true,
	})
	if err != nil {
		return nil, err
	}
	found, err := parseVideoStreams(raw)
	if err != nil {
		return nil, err
	}
	var usable []string
	for _, stream := range found {
		if err = c.probe(ctx, stream); err == nil {
			usable = append(usable, stream)
		}
	}
	if len(usable) == 0 {
		return nil, err
	}
	return usable, nil
}

type videoFormat struct {
	MimeType string `json:"mimeType"`
	Bitrate  int    `json:"bitrate"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	URL      string `json:"url"`
}

// parseVideoStreams picks H.264 in MP4, which every system's media framework
// plays: the best video-only stream, then the best one with sound, which
// some frameworks open when they cannot open the first.
func parseVideoStreams(raw json.RawMessage) ([]string, error) {
	var response struct {
		PlayabilityStatus struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"playabilityStatus"`
		StreamingData struct {
			Formats         []videoFormat `json:"formats"`
			AdaptiveFormats []videoFormat `json:"adaptiveFormats"`
		} `json:"streamingData"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, err
	}
	if status := response.PlayabilityStatus; status.Status != "OK" {
		return nil, fmt.Errorf("youtube: player says %s: %s", status.Status, status.Reason)
	}
	var streams []string
	for _, formats := range [][]videoFormat{response.StreamingData.AdaptiveFormats, response.StreamingData.Formats} {
		if best := bestVideo(formats); best != "" {
			streams = append(streams, best)
		}
	}
	if len(streams) == 0 {
		return nil, errors.New("youtube: player lists no H.264 video with a direct URL")
	}
	return streams, nil
}

func bestVideo(formats []videoFormat) string {
	var best, smallest *videoFormat
	for i := range formats {
		f := &formats[i]
		if f.URL == "" || !strings.HasPrefix(f.MimeType, "video/mp4") || !strings.Contains(f.MimeType, "avc1") {
			continue
		}
		side := min(f.Width, f.Height)
		if smallest == nil || side < min(smallest.Width, smallest.Height) {
			smallest = f
		}
		if side > maxVideoSide {
			continue
		}
		if best == nil || side > min(best.Width, best.Height) || side == min(best.Width, best.Height) && f.Bitrate > best.Bitrate {
			best = f
		}
	}
	if best == nil {
		best = smallest
	}
	if best == nil {
		return ""
	}
	return best.URL
}
