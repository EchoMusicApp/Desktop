// Package songdna looks up background information about a song from public
// endpoints: a Genius title (with an optional user token) and a Wikipedia
// summary in the chosen language. It is a port of the Flutter SongDnaService.
package songdna

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	geniusSearch = "https://api.genius.com/search"
	httpTimeout  = 10 * time.Second
)

// Result is the assembled information about one song.
type Result struct {
	Title       string `json:"title"`
	GeniusTitle string `json:"geniusTitle,omitempty"`
	Wikipedia   string `json:"wikipedia,omitempty"`
	Language    string `json:"language,omitempty"`
}

// GeniusFirstHit extracts the full title of the first Genius hit.
func GeniusFirstHit(raw []byte) string {
	var response struct {
		Response struct {
			Hits []struct {
				Result struct {
					FullTitle string `json:"full_title"`
				} `json:"result"`
			} `json:"hits"`
		} `json:"response"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || len(response.Response.Hits) == 0 {
		return ""
	}
	return response.Response.Hits[0].Result.FullTitle
}

// WikipediaExtract returns the plain-language extract of a summary response.
func WikipediaExtract(raw []byte) string {
	var response struct {
		Extract string `json:"extract"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return ""
	}
	return response.Extract
}

// WikipediaSummaryURL builds the REST summary endpoint for a title.
func WikipediaSummaryURL(language, title string) string {
	if strings.TrimSpace(language) == "" {
		language = "en"
	}
	return fmt.Sprintf("https://%s.wikipedia.org/api/rest_v1/page/summary/%s",
		url.PathEscape(language), url.PathEscape(strings.ReplaceAll(strings.TrimSpace(title), " ", "_")))
}

// Service caches lookups for one session.
type Service struct {
	client *http.Client
	mu     sync.RWMutex
	cache  map[string]Result
}

func New() *Service {
	return &Service{client: &http.Client{Timeout: httpTimeout}, cache: make(map[string]Result)}
}

func (s *Service) get(ctx context.Context, address string, headers map[string]string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("songdna: HTTP %d", response.StatusCode)
	}
	return io.ReadAll(io.LimitReader(response.Body, 1<<20))
}

// Lookup fetches the Genius title (if a token is set) and the Wikipedia
// summary for a song. Missing values are simply left empty.
func (s *Service) Lookup(ctx context.Context, title, artist, token, language string) (Result, error) {
	key := strings.ToLower(strings.TrimSpace(title + "|" + artist + "|" + language + "|" + token))
	s.mu.RLock()
	cached, ok := s.cache[key]
	s.mu.RUnlock()
	if ok {
		return cached, nil
	}
	result := Result{Title: title, Language: language}
	query := title
	if artist != "" {
		query = title + " " + artist
	}
	if strings.TrimSpace(token) != "" {
		address := geniusSearch + "?q=" + url.QueryEscape(query)
		if body, err := s.get(ctx, address, map[string]string{"Authorization": "Bearer " + token}); err == nil {
			result.GeniusTitle = GeniusFirstHit(body)
		}
	}
	if subject := strings.TrimSpace(result.GeniusTitle); subject != "" {
		if body, err := s.get(ctx, WikipediaSummaryURL(language, subject), nil); err == nil {
			result.Wikipedia = WikipediaExtract(body)
		}
	}
	if result.Wikipedia == "" && strings.TrimSpace(title) != "" {
		if body, err := s.get(ctx, WikipediaSummaryURL(language, query), nil); err == nil {
			result.Wikipedia = WikipediaExtract(body)
		}
	}
	if result.GeniusTitle == "" && result.Wikipedia == "" {
		return result, errors.New("songdna: no background information found")
	}
	s.mu.Lock()
	s.cache[key] = result
	s.mu.Unlock()
	return result, nil
}
