package youtube

import (
	"slices"
	"testing"
)

func TestParseVideoStreamsPicksH264UpTo720p(t *testing.T) {
	raw := []byte(`{"playabilityStatus":{"status":"OK"},"streamingData":{
		"formats":[{"mimeType":"video/mp4; codecs=\"avc1.42001E, mp4a.40.2\"","width":640,"height":360,"url":"muxed"}],
		"adaptiveFormats":[
			{"mimeType":"audio/webm; codecs=\"opus\"","url":"audio"},
			{"mimeType":"video/webm; codecs=\"vp9\"","width":1280,"height":720,"bitrate":9,"url":"vp9"},
			{"mimeType":"video/mp4; codecs=\"avc1.64002a\"","width":1920,"height":1080,"bitrate":9,"url":"1080"},
			{"mimeType":"video/mp4; codecs=\"avc1.4d401f\"","width":1280,"height":720,"bitrate":2,"url":"720"},
			{"mimeType":"video/mp4; codecs=\"avc1.4d401e\"","width":854,"height":480,"bitrate":3,"url":"480"}
		]}}`)
	got, err := parseVideoStreams(raw)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"720", "muxed"}; !slices.Equal(got, want) {
		t.Fatalf("streams = %v, want %v", got, want)
	}
}

func TestParseVideoStreamsReportsUnplayable(t *testing.T) {
	if _, err := parseVideoStreams([]byte(`{"playabilityStatus":{"status":"LOGIN_REQUIRED"}}`)); err == nil {
		t.Fatal("want an error")
	}
}
