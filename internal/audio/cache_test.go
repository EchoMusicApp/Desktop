package audio

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheFromDownloadToRestart(t *testing.T) {
	long := make([]byte, 2*downloadRange+3)
	for i := range long {
		long[i] = byte(i % 251)
	}
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gone":
			http.Error(w, "expired", http.StatusForbidden)
		case "/long":
			if ranged := r.Header.Get("Range"); ranged == "" || strings.HasSuffix(ranged, "-") {
				http.Error(w, "ask for a range", http.StatusTooManyRequests)
				return
			}
			http.ServeContent(w, r, "long.webm", time.Time{}, bytes.NewReader(long))
		default:
			w.Header().Set("Content-Type", "audio/mp4")
			_, _ = w.Write([]byte("audio for " + r.URL.Path))
		}
	}))
	defer media.Close()

	root := t.TempDir()
	cache, _, err := Open(root, 2)
	if err != nil {
		t.Fatal(err)
	}
	cached := func(id string) bool { _, ok := cache.Get(id); return ok }
	waitCached := func(id string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !cached(id) {
			if time.Now().After(deadline) {
				t.Fatalf("%s was never cached", id)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	cache.Add("one", media.URL+"/one")
	waitCached("one")
	cache.Add("two", media.URL+"/two")
	waitCached("two")
	path, _ := cache.Get("two")
	if !strings.HasSuffix(path, ".m4a") {
		t.Errorf("a track served as audio/mp4 was kept as %q", path)
	}
	if data, _ := os.ReadFile(path); string(data) != "audio for /two" {
		t.Errorf("cached bytes = %q", data)
	}

	cache.Get("two")
	cache.Add("three", media.URL+"/three")
	waitCached("three")
	if cached("one") || !cached("two") {
		t.Errorf("eviction kept one=%v two=%v", cached("one"), cached("two"))
	}

	cache.Add("gone", media.URL+"/gone")
	cache.Close()
	if cached("gone") {
		t.Error("a refused download was cached")
	}

	again, _, err := Open(root, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if _, ok := again.Get("three"); !ok {
		t.Error("the cache lost its files across a restart")
	}

	cache = again
	cache.Add("long", media.URL+"/long")
	waitCached("long")
	path, _ = cache.Get("long")
	if data, _ := os.ReadFile(path); !bytes.Equal(data, long) {
		t.Error("a track downloaded by ranges was not cached byte for byte")
	}
}

func TestPinnedSongsSurviveEvictionWithASmallLimit(t *testing.T) {
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mp4")
		_, _ = w.Write([]byte("audio for " + r.URL.Path))
	}))
	defer media.Close()
	cache, _, err := Open(t.TempDir(), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	cached := func(id string) bool { _, ok := cache.Get(id); return ok }
	waitCached := func(id string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !cached(id) {
			if time.Now().After(deadline) {
				t.Fatalf("%s was never cached", id)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	cache.SetKeep([]string{"a", "b", "c", "d"})
	for _, id := range []string{"a", "b", "c", "d"} {
		cache.Add(id, media.URL+"/"+id)
	}
	for _, id := range []string{"a", "b", "c", "d"} {
		waitCached(id)
	}
	for _, id := range []string{"a", "b", "c", "d"} {
		if !cache.Has(id) {
			t.Errorf("%s is not reported as cached or queued", id)
		}
	}

	// With the window narrowed to d, the cache still keeps its limit of 2:
	// d stays pinned and only one of the unpinned songs remains.
	cache.SetKeep([]string{"d"})
	if !cached("d") {
		t.Fatal("the pinned song was evicted")
	}
	remaining := 0
	for _, id := range []string{"a", "b", "c"} {
		if cached(id) {
			remaining++
		}
	}
	if remaining != 1 {
		t.Errorf("%d unpinned songs remain, want 1", remaining)
	}

	cache.Add("e", media.URL+"/e")
	waitCached("e")
	if !cached("d") || !cached("e") {
		t.Errorf("d=%v e=%v, want both cached", cached("d"), cached("e"))
	}
	for _, id := range []string{"a", "b", "c"} {
		if cached(id) {
			t.Errorf("old song %s stayed after e was cached", id)
		}
	}

	cache.Add("f", media.URL+"/f")
	waitCached("f")
	if !cached("d") || !cached("f") || cached("e") {
		t.Errorf("after f: d=%v e=%v f=%v, want d and f", cached("d"), cached("e"), cached("f"))
	}
}

func TestSetKeepCancelsAndDropsDownloadsOutsideTheWindow(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	started := make(chan struct{}, 1)
	cancelled := make(chan struct{}, 1)
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/old" {
			started <- struct{}{}
			select {
			case <-r.Context().Done():
				cancelled <- struct{}{}
			case <-time.After(5 * time.Second):
			}
			return
		}
		w.Header().Set("Content-Type", "audio/mp4")
		_, _ = w.Write([]byte("audio " + r.URL.Path))
	}))
	defer media.Close()
	cache, _, err := Open(t.TempDir(), 4)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()

	cache.Add("old", media.URL+"/old")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the first download never started")
	}
	cache.Add("old2", media.URL+"/old2")
	cache.SetKeep([]string{"new"})
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("a download outside the window was not cancelled")
	}
	cache.Add("new", media.URL+"/new")

	deadline := time.Now().Add(5 * time.Second)
	for _, ok := cache.Get("new"); !ok; _, ok = cache.Get("new") {
		if time.Now().After(deadline) {
			t.Fatal("new was never cached")
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	asked := append([]string(nil), seen...)
	mu.Unlock()
	for _, path := range asked {
		if path == "/old2" {
			t.Errorf("a queued download outside the window was still started: %v", asked)
		}
	}
	if _, ok := cache.Get("old"); ok {
		t.Error("a cancelled download was cached")
	}
}

func TestURLsShareOneResolve(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	urls := NewURLs(func(_ context.Context, videoID string) (string, time.Duration, error) {
		calls.Add(1)
		<-release
		if videoID == "bad" {
			return "", 0, context.DeadlineExceeded
		}
		return "https://media.test/" + videoID, time.Minute, nil
	})
	done := make(chan string, 2)
	for range 2 {
		go func() {
			url, _, _ := urls.Get(context.Background(), "a")
			done <- url
		}()
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	if first, second := <-done, <-done; first != "https://media.test/a" || first != second {
		t.Fatalf("got %q and %q", first, second)
	}
	if calls.Load() != 1 {
		t.Errorf("two requests resolved %d times", calls.Load())
	}
	_, _, _ = urls.Get(context.Background(), "bad")
	_, _, _ = urls.Get(context.Background(), "bad")
	if calls.Load() != 3 {
		t.Errorf("a failed resolve was remembered: %d resolves", calls.Load())
	}
}

func TestURLsCancelAbandonedResolve(t *testing.T) {
	stopped := make(chan string, 2)
	urls := NewURLs(func(ctx context.Context, videoID string) (string, time.Duration, error) {
		<-ctx.Done()
		stopped <- videoID
		return "", 0, ctx.Err()
	})
	first, cancelFirst := context.WithCancel(context.Background())
	second, cancelSecond := context.WithCancel(context.Background())
	for _, ctx := range []context.Context{first, second} {
		go func() { _, _, _ = urls.Get(ctx, "a") }()
	}
	time.Sleep(20 * time.Millisecond)
	cancelFirst()
	select {
	case <-stopped:
		t.Fatal("a resolve with a request still waiting was stopped")
	case <-time.After(50 * time.Millisecond):
	}
	cancelSecond()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("an abandoned resolve was not stopped")
	}
}
