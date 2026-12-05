package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSanitizeURL(t *testing.T) {
	cases := map[string]string{
		"lossless.example.workers.dev":       "https://lossless.example.workers.dev",
		" https://host/addon/manifest.json ": "https://host/addon",
		"http://localhost:8787/":             "http://localhost:8787",
		"https://host/a/MANIFEST.JSON":       "https://host/a",
	}
	for in, want := range cases {
		if got := SanitizeURL(in); got != want {
			t.Errorf("SanitizeURL(%q) = %q, want %q", in, got, want)
		}
	}
	if ValidURL(SanitizeURL("   ")) {
		t.Error("an empty URL counted as valid")
	}
}

func TestSearchBasesTryTheOtherBitChordSources(t *testing.T) {
	got := searchBases("https://host/b")
	want := []string{"https://host/b", "https://host", "https://host/c", "https://host/a"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("searchBases = %v, want %v", got, want)
	}
	if got := searchBases("https://a"); len(got) != 1 {
		t.Errorf("a host named a was treated as a source prefix: %v", got)
	}
}

// fakeAddon serves the add-on contract and records which paths were asked.
func fakeAddon(t *testing.T, tracks []Track) (*httptest.Server, *[]string) {
	t.Helper()
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		switch {
		case r.URL.Path == "/manifest.json":
			json.NewEncoder(w).Encode(map[string]string{"id": "fake", "name": "Fake Lossless", "version": "1"})
		case r.URL.Path == "/search":
			json.NewEncoder(w).Encode(map[string]any{"tracks": tracks})
		case strings.HasPrefix(r.URL.Path, "/stream/"):
			if r.URL.Query().Get("quality") != "LOSSLESS" {
				http.Error(w, "quality missing", http.StatusBadRequest)
				return
			}
			id := strings.TrimPrefix(r.URL.Path, "/stream/")
			json.NewEncoder(w).Encode(map[string]string{"url": "https://cdn.example/" + id + ".flac", "format": "flac", "quality": "LOSSLESS"})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server, &asked
}

func TestResolveReturnsTheMatchingStream(t *testing.T) {
	server, _ := fakeAddon(t, []Track{
		{ID: "other", Title: "Kesariya", Artist: "Somebody Else"},
		{ID: "id/with?odd#chars", Title: "Kesariya", Artist: "Arijit Singh", Duration: 268},
	})
	client := NewClient()
	if name, err := client.FetchName(context.Background(), server.URL+"/manifest.json"); err != nil || name != "Fake Lossless" {
		t.Fatalf("FetchName = %q, %v", name, err)
	}
	addons := []Addon{{ID: "fake", Name: "Fake Lossless", URL: server.URL, Enabled: true}}
	stream, err := client.Resolve(context.Background(), addons, "", "Kesariya (From \"Brahmastra\")", "Arijit Singh", 268*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if stream.URL != "https://cdn.example/id/with?odd#chars.flac" || stream.Addon != "Fake Lossless" {
		t.Errorf("stream = %+v", stream)
	}
}

func TestResolveFallsBackWhenNothingMatches(t *testing.T) {
	server, asked := fakeAddon(t, []Track{{ID: "x", Title: "Different Song", Artist: "Arijit Singh"}})
	addons := []Addon{{ID: "fake", URL: server.URL, Enabled: true}}
	_, err := NewClient().Resolve(context.Background(), addons, "", "Kesariya", "Arijit Singh", 0)
	if !errors.Is(err, ErrNoMatch) {
		t.Fatalf("err = %v, want ErrNoMatch so YouTube is used", err)
	}
	for _, path := range *asked {
		if strings.HasPrefix(path, "/stream/") {
			t.Error("a stream was requested without a match")
		}
	}
}

func TestResolveSkipsDisabledAndHonoursThePreferredAddon(t *testing.T) {
	first, firstAsked := fakeAddon(t, []Track{{ID: "a", Title: "Song", Artist: "Artist"}})
	second, secondAsked := fakeAddon(t, []Track{{ID: "b", Title: "Song", Artist: "Artist"}})
	addons := []Addon{
		{ID: "one", Name: "One", URL: first.URL, Enabled: true},
		{ID: "two", Name: "Two", URL: second.URL, Enabled: true},
		{ID: "off", Name: "Off", URL: "https://unused.invalid", Enabled: false},
	}
	stream, err := NewClient().Resolve(context.Background(), addons, "two", "Song", "Artist", 0)
	if err != nil || stream.Addon != "Two" {
		t.Fatalf("stream = %+v, %v; want the preferred add-on", stream, err)
	}
	if len(*firstAsked) != 0 {
		t.Error("an add-on other than the preferred one was asked")
	}
	if len(*secondAsked) == 0 {
		t.Error("the preferred add-on was not asked")
	}
	addons[1].Enabled = false
	stream, err = NewClient().Resolve(context.Background(), addons, "two", "Song", "Artist", 0)
	if err != nil || stream.Addon != "One" {
		t.Errorf("with the preferred add-on off, stream = %+v, %v; want Automatic", stream, err)
	}
}

func TestResolveGivesUpQuicklyOnAnUnreachableHost(t *testing.T) {
	addons := []Addon{{ID: "dead", URL: "http://127.0.0.1:1", Enabled: true}}
	started := time.Now()
	_, err := NewClient().Resolve(context.Background(), addons, "", "Song", "Artist", 0)
	if !errors.Is(err, ErrNoMatch) {
		t.Fatalf("err = %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Errorf("an unreachable add-on held playback for %v", elapsed)
	}
}

func TestEnabled(t *testing.T) {
	if Enabled(nil) || Enabled([]Addon{{Enabled: false}}) || !Enabled([]Addon{{}, {Enabled: true}}) {
		t.Error("Enabled reports the wrong state")
	}
}
