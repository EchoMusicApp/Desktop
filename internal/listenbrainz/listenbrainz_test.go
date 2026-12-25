package listenbrainz

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/lastfm"
)

func TestClient(t *testing.T) {
	sent := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		switch {
		case r.Header.Get("Authorization") != "Token good":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/1/validate-token":
			_, _ = w.Write([]byte(`{"valid":true,"user_name":"ada"}`))
		case strings.Contains(sent, "bad song"):
			w.WriteHeader(http.StatusBadRequest)
		default:
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}
	}))
	defer server.Close()
	client, ctx := Client{BaseURL: server.URL}, context.Background()
	if user, err := client.User(ctx, "good"); err != nil || user != "ada" {
		t.Errorf("User = %q, %v", user, err)
	}
	if _, err := client.User(ctx, "wrong"); !errors.Is(err, ErrToken) {
		t.Errorf("a wrong token gave %v", err)
	}
	play := lastfm.Scrobble{Track: lastfm.Track{Artist: "Ada", Title: "Low Sun", Duration: time.Minute}, Started: time.Unix(1700000000, 0)}
	if err := client.Submit(ctx, "good", []lastfm.Scrobble{play}); err != nil ||
		!strings.Contains(sent, `"listened_at":1700000000`) || !strings.Contains(sent, `"duration_ms":60000`) {
		t.Errorf("Submit sent %s, %v", sent, err)
	}
	if err := client.PlayingNow(ctx, "good", play.Track); err != nil || strings.Contains(sent, "listened_at") {
		t.Errorf("PlayingNow sent %s, %v", sent, err)
	}
	play.Title = "bad song"
	if err := client.Submit(ctx, "good", []lastfm.Scrobble{play}); !errors.Is(err, ErrRefused) {
		t.Errorf("a refused play gave %v", err)
	}
}
