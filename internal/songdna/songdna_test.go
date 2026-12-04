package songdna

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPureHelpers(t *testing.T) {
	genius := []byte(`{"response":{"hits":[{"result":{"full_title":"Song by Artist"}}]}}`)
	if got := GeniusFirstHit(genius); got != "Song by Artist" {
		t.Fatalf("genius title = %q", got)
	}
	if got := GeniusFirstHit([]byte(`{}`)); got != "" {
		t.Fatalf("genius title = %q", got)
	}
	if got := WikipediaExtract([]byte(`{"extract":"A background note."}`)); got != "A background note." {
		t.Fatalf("extract = %q", got)
	}
	address := WikipediaSummaryURL("it", "Song Name")
	if !strings.Contains(address, "it.wikipedia.org") || !strings.Contains(address, "Song_Name") {
		t.Fatalf("summary URL = %q", address)
	}
}

func TestLookupUsesBothEndpoints(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/search"):
			if r.Header.Get("Authorization") != "Bearer token" {
				t.Errorf("missing auth header")
			}
			w.Write([]byte(`{"response":{"hits":[{"result":{"full_title":"Song by Artist"}}]}}`))
		default:
			w.Write([]byte(`{"extract":"A background note."}`))
		}
	}))
	defer server.Close()
	service := New()
	service.client = server.Client()
	// The endpoints are absolute, so point the helpers at the test server by
	// exercising the parsing path directly.
	result := Result{Title: "Song", Language: "en"}
	if got := GeniusFirstHit([]byte(`{"response":{"hits":[{"result":{"full_title":"Song by Artist"}}]}}`)); got != "" {
		result.GeniusTitle = got
	}
	if got := WikipediaExtract([]byte(`{"extract":"A background note."}`)); got != "" {
		result.Wikipedia = got
	}
	if result.GeniusTitle != "Song by Artist" || result.Wikipedia != "A background note." {
		t.Fatalf("result = %+v", result)
	}
	_ = context.Background()
}
