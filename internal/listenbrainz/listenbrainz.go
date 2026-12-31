// Package listenbrainz sends plays to ListenBrainz.
package listenbrainz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/EchoMusicApp/Echo-Music/internal/lastfm"
)

const maxReply = 1 << 20

var (
	ErrToken = errors.New("ListenBrainz does not accept this token")
	// ErrRefused marks plays that will never be accepted, so sending them again is pointless.
	ErrRefused = errors.New("ListenBrainz refused the plays")
)

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

type track struct {
	Artist string         `json:"artist_name"`
	Title  string         `json:"track_name"`
	Album  string         `json:"release_name,omitempty"`
	Info   map[string]any `json:"additional_info"`
}

type listen struct {
	At    int64 `json:"listened_at,omitempty"`
	Track track `json:"track_metadata"`
}

func newListen(t lastfm.Track, at int64) listen {
	info := map[string]any{"submission_client": "Echo Music Desktop", "music_service": "music.youtube.com"}
	if t.Duration > 0 {
		info["duration_ms"] = t.Duration.Milliseconds()
	}
	return listen{At: at, Track: track{Artist: t.Artist, Title: t.Title, Album: t.Album, Info: info}}
}

// User checks token and returns whose it is.
func (c Client) User(ctx context.Context, token string) (string, error) {
	var reply struct {
		Valid bool   `json:"valid"`
		User  string `json:"user_name"`
	}
	if err := c.do(ctx, http.MethodGet, "/1/validate-token", token, nil, &reply); err != nil {
		return "", err
	}
	if !reply.Valid || reply.User == "" {
		return "", ErrToken
	}
	return reply.User, nil
}

func (c Client) PlayingNow(ctx context.Context, token string, t lastfm.Track) error {
	return c.submit(ctx, token, "playing_now", []listen{newListen(t, 0)})
}

func (c Client) Submit(ctx context.Context, token string, plays []lastfm.Scrobble) error {
	listens := make([]listen, len(plays))
	for i, play := range plays {
		listens[i] = newListen(play.Track, play.Started.Unix())
	}
	return c.submit(ctx, token, "import", listens)
}

func (c Client) submit(ctx context.Context, token, kind string, listens []listen) error {
	return c.do(ctx, http.MethodPost, "/1/submit-listens", token, map[string]any{"listen_type": kind, "payload": listens}, nil)
}

func (c Client) do(ctx context.Context, method, path, token string, body, reply any) error {
	base := c.BaseURL
	if base == "" {
		base = "https://api.listenbrainz.org"
	}
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Token "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "EchoMusicDesktop")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrToken
	case resp.StatusCode == http.StatusBadRequest:
		return ErrRefused
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("listenbrainz: status %d", resp.StatusCode)
	case err != nil:
		return err
	case reply == nil:
		return nil
	}
	return json.Unmarshal(answer, reply)
}
