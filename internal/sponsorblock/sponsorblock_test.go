package sponsorblock

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSegmentsKeepsOnlyTheAskedVideo(t *testing.T) {
	asked := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.String()
		_, _ = w.Write([]byte(`[
			{"videoID":"other","segments":[{"category":"intro","actionType":"skip","segment":[0,9]}]},
			{"videoID":"song","segments":[
				{"category":"outro","actionType":"skip","segment":[180,200],"videoDuration":200},
				{"category":"music_offtopic","actionType":"skip","segment":[0,12.5],"videoDuration":200},
				{"category":"intro","actionType":"mute","segment":[20,30]},
				{"category":"intro","actionType":"skip","segment":[40,40.2]},
				{"category":"chapter","actionType":"skip","segment":[50,60]}]}]`))
	}))
	defer server.Close()
	got, err := Client{BaseURL: server.URL}.Segments(context.Background(), "song")
	if err != nil || len(got) != 2 {
		t.Fatalf("segments = %v, %v; want the opening and the outro", got, err)
	}
	if got[0].End != 12500*time.Millisecond || got[0].What != "a part without music" || got[1].Start != 180*time.Second {
		t.Errorf("segments = %+v", got)
	}
	if strings.Contains(asked, "song") {
		t.Errorf("the request %q names the video", asked)
	}
	if !got[0].Fits(201*time.Second) || got[0].Fits(230*time.Second) || !got[0].Fits(0) {
		t.Error("a segment must fit only audio of the same length")
	}
}

func TestSegmentsTreatsUnknownVideosAsEmpty(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	if got, err := (Client{BaseURL: server.URL}).Segments(context.Background(), "song"); err != nil || len(got) != 0 {
		t.Errorf("segments = %v, %v; want none", got, err)
	}
}
