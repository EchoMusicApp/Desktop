// Package extensions talks to Echo Music audio add-ons: third-party servers
// that follow the same contract as the Android app's extensions (BitChord
// style, as used by lossless-extension):
//
//	GET {base}/manifest.json   -> {"id", "name", "version"}
//	GET {base}/search?q=...    -> {"tracks": [{"id", "title", "artist", "duration", ...}]}
//	GET {base}/stream/{id}?quality=LOSSLESS -> {"url", "format", "quality", ...}
//
// It is a port of the Android app's ExtensionManager.
package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Addon is one configured add-on server.
type Addon struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

// Track is one search result from an add-on.
type Track struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Artist          string `json:"artist"`
	Duration        int    `json:"duration"` // seconds, 0 when unknown
	ArtworkURL      string `json:"artworkURL"`
	AlbumArtworkURL string `json:"albumArtworkURL"`
}

// Stream is a playable stream an add-on returned.
type Stream struct {
	URL          string `json:"url"`
	Format       string `json:"format"`
	Quality      string `json:"quality"`
	AudioQuality string `json:"audioQuality"`
	Codec        string `json:"codec"`
	DurationSec  int    `json:"duration,omitempty"`
	// Addon is the name of the add-on that served the stream.
	Addon string `json:"-"`
}

type manifest struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

type searchResponse struct {
	Tracks []Track `json:"tracks"`
}

// ErrNoMatch means no enabled add-on had a reliable match for the song.
var ErrNoMatch = errors.New("extensions: no add-on has this song")

// Request timeouts match the Android app: add-on lookups run before the
// YouTube fallback, so an unreachable host must fail fast.
const (
	connectTimeout = 8 * time.Second
	requestTimeout = 15 * time.Second
	maxBodyBytes   = 4 << 20
)

// Client queries add-ons.
type Client struct {
	HTTP *http.Client
}

// NewClient returns a client with the Android app's timeouts.
func NewClient() *Client {
	dialer := &net.Dialer{Timeout: connectTimeout}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = dialer.DialContext
	transport.ResponseHeaderTimeout = 10 * time.Second
	return &Client{HTTP: &http.Client{Transport: transport, Timeout: requestTimeout}}
}

// SanitizeURL turns what a user typed into an add-on base URL: it adds
// https:// when there is no scheme and drops a trailing slash or
// /manifest.json.
func SanitizeURL(raw string) string {
	u := strings.TrimSpace(raw)
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "https://" + u
	}
	u = strings.TrimSuffix(u, "/")
	if strings.HasSuffix(strings.ToLower(u), "/manifest.json") {
		u = u[:len(u)-len("/manifest.json")]
	}
	return strings.TrimSuffix(u, "/")
}

// ValidURL reports whether a sanitized add-on URL is usable.
func ValidURL(base string) bool {
	parsed, err := url.Parse(base)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// FetchName reads the add-on's display name from its manifest.
func (c *Client) FetchName(ctx context.Context, base string) (string, error) {
	var m manifest
	if err := c.getJSON(ctx, SanitizeURL(base)+"/manifest.json", &m); err != nil {
		return "", err
	}
	if strings.TrimSpace(m.Name) == "" {
		return "", errors.New("extensions: the manifest has no name")
	}
	return strings.TrimSpace(m.Name), nil
}

// Search asks one add-on for tracks.
func (c *Client) Search(ctx context.Context, base, query string) ([]Track, error) {
	var response searchResponse
	err := c.getJSON(ctx, strings.TrimSuffix(base, "/")+"/search?q="+url.QueryEscape(query), &response)
	return response.Tracks, err
}

// StreamFor asks one add-on for the stream of one of its tracks.
func (c *Client) StreamFor(ctx context.Context, base, trackID string) (Stream, error) {
	var stream Stream
	// The contract is /stream/:id; the id is one escaped path segment so ? # /
	// in it cannot split the URL.
	err := c.getJSON(ctx, strings.TrimSuffix(base, "/")+"/stream/"+url.PathEscape(trackID)+"?quality=LOSSLESS", &stream)
	if err == nil && strings.TrimSpace(stream.URL) == "" {
		err = errors.New("extensions: the stream response has no url")
	}
	return stream, err
}

// Resolve finds a stream for a song on the enabled add-ons. When preferredID
// names an enabled add-on only that one is asked; otherwise every enabled
// add-on is tried in order. A miss returns ErrNoMatch rather than a different
// song, so the caller can fall back to YouTube.
func (c *Client) Resolve(ctx context.Context, addons []Addon, preferredID, title, artist string, duration time.Duration) (Stream, error) {
	selected := enabled(addons, preferredID)
	if len(selected) == 0 || strings.TrimSpace(title) == "" || strings.TrimSpace(artist) == "" {
		return Stream{}, ErrNoMatch
	}
	type query struct{ text, title, artist string }
	var queries []query
	add := func(q query) {
		for _, existing := range queries {
			if existing == q {
				return
			}
		}
		queries = append(queries, q)
	}
	identities := [][2]string{{title, artist}}
	if t, a, ok := uploadIdentity(title); ok && (t != title || a != artist) {
		identities = append(identities, [2]string{t, a})
	}
	for _, id := range identities {
		wantTitle, wantArtist := id[0], id[1]
		add(query{strings.TrimSpace(cleanTitle(wantTitle) + " " + primaryArtist(wantArtist)), wantTitle, wantArtist})
		add(query{strings.TrimSpace(wantTitle + " " + wantArtist), wantTitle, wantArtist})
	}
	for _, addon := range selected {
		for _, base := range searchBases(SanitizeURL(addon.URL)) {
			var match *Track
		queries:
			for _, q := range queries {
				if err := ctx.Err(); err != nil {
					return Stream{}, err
				}
				tracks, err := c.Search(ctx, base, q.text)
				switch {
				case err != nil && hostUnreachable(err):
					log.Printf("extensions: %s unreachable: %v", base, err)
					break queries
				case err != nil:
					log.Printf("extensions: search on %s failed: %v", base, err)
					continue
				}
				if best, ok := bestMatch(tracks, q.title, q.artist, duration); ok {
					match = &best
					break
				}
			}
			if match == nil {
				continue
			}
			stream, err := c.StreamFor(ctx, base, match.ID)
			if err != nil {
				log.Printf("extensions: stream from %s failed: %v", base, err)
				continue
			}
			if stream.DurationSec <= 0 {
				stream.DurationSec = match.Duration
			}
			stream.Addon = addon.Name
			return stream, nil
		}
	}
	return Stream{}, ErrNoMatch
}

// Enabled reports whether any add-on is switched on.
func Enabled(addons []Addon) bool {
	for _, addon := range addons {
		if addon.Enabled {
			return true
		}
	}
	return false
}

func enabled(addons []Addon, preferredID string) []Addon {
	var on []Addon
	for _, addon := range addons {
		if addon.Enabled {
			if preferredID != "" && addon.ID == preferredID {
				return []Addon{addon}
			}
			on = append(on, addon)
		}
	}
	return on
}

// sourcePrefixes are BitChord's isolated sources; when one is configured and
// fails, the root and the other prefixes are tried too, as on Android.
var (
	sourcePrefixes   = map[string]bool{"a": true, "b": true, "c": true}
	baseAlternatives = []string{"", "/c", "/a"}
)

func searchBases(base string) []string {
	bases := []string{base}
	if root, ok := stripSourcePrefix(base); ok {
		for _, alternative := range baseAlternatives {
			candidate := root + alternative
			if candidate == base {
				continue
			}
			duplicate := false
			for _, b := range bases {
				duplicate = duplicate || b == candidate
			}
			if !duplicate {
				bases = append(bases, candidate)
			}
		}
	}
	return bases
}

// stripSourcePrefix removes a trailing /a, /b or /c path segment. Only the
// last segment counts, so the scheme's // is never mistaken for one.
func stripSourcePrefix(base string) (string, bool) {
	trimmed := strings.TrimSuffix(base, "/")
	slash := strings.LastIndex(trimmed, "/")
	if slash < 0 {
		return "", false
	}
	if scheme := strings.Index(trimmed, "://"); scheme >= 0 && slash <= scheme+2 {
		return "", false
	}
	if sourcePrefixes[trimmed[slash+1:]] {
		return trimmed[:slash], true
	}
	return "", false
}

func hostUnreachable(err error) bool {
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return true
	}
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

func (c *Client) getJSON(ctx context.Context, target string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBodyBytes))
	if err != nil {
		return err
	}
	if response.StatusCode/100 != 2 {
		return fmt.Errorf("extensions: %s answered %s", target, response.Status)
	}
	return json.Unmarshal(body, into)
}
