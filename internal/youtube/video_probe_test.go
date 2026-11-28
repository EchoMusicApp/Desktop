package youtube

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestProbeVideoStream(t *testing.T) {
	if os.Getenv("ECHO_LIVE_YOUTUBE_TESTS") != "1" {
		t.Skip("set ECHO_LIVE_YOUTUBE_TESTS=1 to run the live YouTube probe. With Bazel, you can also pass --test_env=ECHO_LIVE_YOUTUBE_TESTS=1")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c := NewClient(Options{})
	raw, err := c.executeAs(ctx, visionOSClient, false, "player", map[string]any{
		"videoId": "kJQP7kiw5Fk", "contentCheckOk": true, "racyCheckOk": true,
	})
	if err != nil {
		t.Fatalf("executeAs err: %v", err)
	}
	var res struct {
		StreamingData struct {
			Formats []struct {
				Itag     int    `json:"itag"`
				MimeType string `json:"mimeType"`
				Bitrate  int    `json:"bitrate"`
				Width    int    `json:"width"`
				Height   int    `json:"height"`
				URL      string `json:"url"`
			} `json:"formats"`
			AdaptiveFormats []struct {
				Itag     int    `json:"itag"`
				MimeType string `json:"mimeType"`
				Bitrate  int    `json:"bitrate"`
				Width    int    `json:"width"`
				Height   int    `json:"height"`
				URL      string `json:"url"`
			} `json:"adaptiveFormats"`
		} `json:"streamingData"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("unmarshal err: %v", err)
	}
	t.Logf("Formats count: %d", len(res.StreamingData.Formats))
	for i, f := range res.StreamingData.Formats {
		t.Logf("  format %d: itag=%d mime=%s %dx%d hasURL=%v", i, f.Itag, f.MimeType, f.Width, f.Height, f.URL != "")
	}
	t.Logf("AdaptiveFormats count: %d", len(res.StreamingData.AdaptiveFormats))
	for i, f := range res.StreamingData.AdaptiveFormats {
		if f.Width > 0 {
			t.Logf("  adaptive video %d: itag=%d mime=%s %dx%d hasURL=%v", i, f.Itag, f.MimeType, f.Width, f.Height, f.URL != "")
		}
	}
}
