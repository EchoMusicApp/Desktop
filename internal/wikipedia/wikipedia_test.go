package wikipedia

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLookupPicksTheSongAndItsArtist(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"query":{"pages":[
			{"index":3,"title":"List of songs recorded by Ada Vale","description":"songs","extract":"Ada Vale songs."},
			{"index":2,"title":"Ada Vale","description":"British singer","extract":"Ada Vale is a British singer.","fullurl":"https://w/ada"},
			{"index":1,"title":"Slow Tide (song)","description":"2020 single by Ada Vale","extract":"\"Slow Tide\" is a song.","fullurl":"https://w/tide"}]}}`))
	}))
	defer server.Close()
	client := Client{BaseURL: server.URL}
	about, err := client.Lookup(context.Background(), "Slow Tide (Official Video) - Remastered 2011", "Ada Vale, Kite")
	if err != nil || about.Song.URL != "https://w/tide" || about.Artist.URL != "https://w/ada" {
		t.Errorf("about = %+v, %v", about, err)
	}
	about, err = client.Lookup(context.Background(), "Slow Tide", "Somebody Else")
	if err != nil || about != (About{}) {
		t.Errorf("another artist's song matched: %+v, %v", about, err)
	}
}
