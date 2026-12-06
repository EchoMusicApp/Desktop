package addonstream

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeRelay serves data like an add-on relay: Range support, a delay before
// each answer, and optional failures.
type fakeRelay struct {
	data      []byte
	firstByte time.Duration
	// failEvery makes every n-th request fail: half with 503, half by
	// dropping the connection part-way.
	failEvery int64
	// bytesPerSec limits throughput; 0 is unlimited.
	bytesPerSec int
	// hangFirst makes the first request go silent, without closing, after
	// a third of its body; hangRequest does the same for the n-th request.
	hangFirst   bool
	hangRequest int64
	// slowStart delays the answer to the given request numbers, as the
	// relay does when its upstream is slow to start a range; slowAll delays
	// every request.
	slowStart map[int64]time.Duration
	slowAll   time.Duration

	requests atomic.Int64
	mu       sync.Mutex
	ranges   []string
}

func (f *fakeRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := f.requests.Add(1)
	f.mu.Lock()
	f.ranges = append(f.ranges, r.Header.Get("Range"))
	f.mu.Unlock()
	time.Sleep(f.firstByte + f.slowAll + f.slowStart[n])
	size := int64(len(f.data))
	start, end, ranged, ok := parseRange(r.Header.Get("Range"), size)
	if !ok {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	if f.failEvery > 0 && n%f.failEvery == 0 && n%(2*f.failEvery) == 0 {
		http.Error(w, "upstream busy", http.StatusServiceUnavailable)
		return
	}
	hangAfter := int64(-1)
	if f.hangFirst && n == 1 || f.hangRequest > 0 && n == f.hangRequest {
		hangAfter = (end - start + 1) / 3
	}
	dropAfter := int64(-1)
	if f.failEvery > 0 && n%f.failEvery == 0 {
		dropAfter = (end - start + 1) / 3
	}
	w.Header().Set("Content-Type", "audio/flac")
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	if ranged {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		w.WriteHeader(http.StatusPartialContent)
	}
	sent := int64(0)
	for pos := start; pos <= end; {
		chunk := min(int64(32<<10), end-pos+1)
		if hangAfter >= 0 && sent >= hangAfter {
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			<-r.Context().Done() // silent until the client hangs up
			return
		}
		if dropAfter >= 0 && sent >= dropAfter {
			// Drop the connection mid-body.
			if hj, ok := w.(http.Hijacker); ok {
				conn, _, _ := hj.Hijack()
				conn.Close()
			}
			return
		}
		if _, err := w.Write(f.data[pos : pos+chunk]); err != nil {
			return
		}
		pos += chunk
		sent += chunk
		if f.bytesPerSec > 0 {
			time.Sleep(time.Duration(float64(chunk) / float64(f.bytesPerSec) * float64(time.Second)))
		}
	}
}

func testData(size int) []byte {
	data := make([]byte, size)
	rand.New(rand.NewSource(int64(size))).Read(data)
	return data
}

func newTestProxy(t *testing.T) *Proxy {
	t.Helper()
	p, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func get(t *testing.T, url, rangeHeader string) ([]byte, *http.Response) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading %s: %v", rangeHeader, err)
	}
	return body, resp
}

func TestServesTheWholeFileIntactThroughDropsAnd503s(t *testing.T) {
	relay := &fakeRelay{data: testData(3<<20 + 12345), firstByte: 20 * time.Millisecond, failEvery: 2}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, err := p.Open("song1", server.URL+"/play/x", "")
	if err != nil {
		t.Fatal(err)
	}
	body, resp := get(t, local, "")
	if resp.StatusCode != http.StatusOK || !bytes.Equal(body, relay.data) {
		t.Fatalf("status %d, %d bytes; want the file intact (%d bytes) despite failing requests", resp.StatusCode, len(body), len(relay.data))
	}
	if got := resp.Header.Get("Content-Type"); got != "audio/flac" {
		t.Errorf("Content-Type = %q, want the add-on's", got)
	}
	if p.Failed("song1") {
		t.Error("recoverable errors marked the song as failed")
	}
}

func TestRangesAndEndProbesAnswerWithoutWaitingForTheDownload(t *testing.T) {
	// Slow relay: the whole file would take ~8 s.
	relay := &fakeRelay{data: testData(4 << 20), firstByte: 100 * time.Millisecond, bytesPerSec: 512 << 10}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, _ := p.Open("song2", server.URL, "audio/flac")

	size := len(relay.data)
	started := time.Now()
	// ffmpeg's three end-of-file probes when starting part-way.
	for _, back := range []int{1024, 7168, 3072} {
		from := size - back
		body, resp := get(t, local, fmt.Sprintf("bytes=%d-", from))
		if resp.StatusCode != http.StatusPartialContent || !bytes.Equal(body, relay.data[from:]) {
			t.Fatalf("end probe at %d: status %d, %d bytes", from, resp.StatusCode, len(body))
		}
		if cr := resp.Header.Get("Content-Range"); cr != fmt.Sprintf("bytes %d-%d/%d", from, size-1, size) {
			t.Errorf("Content-Range = %q", cr)
		}
	}
	// A seek into the middle.
	mid := size / 2
	body, _ := get(t, local, fmt.Sprintf("bytes=%d-%d", mid, mid+99_999))
	if !bytes.Equal(body, relay.data[mid:mid+100_000]) {
		t.Fatal("the seek target's bytes differ")
	}
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Errorf("probes and a seek took %v; they waited for the download", elapsed)
	}
}

func TestReopeningReusesTheDownloadAndAFailedAddonIsReported(t *testing.T) {
	relay := &fakeRelay{data: testData(1 << 20)}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	first, _ := p.Open("song3", server.URL+"/a", "")
	get(t, first, "")
	before := relay.requests.Load()
	second, _ := p.Open("song3", server.URL+"/b", "")
	if first != second {
		t.Errorf("reopening gave a new address %q, want %q", second, first)
	}
	if body, _ := get(t, second, "bytes=0-"); !bytes.Equal(body, relay.data) {
		t.Fatal("reopened song differs")
	}
	if relay.requests.Load() != before {
		t.Error("reopening a downloaded song asked the add-on again")
	}

	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "track not available", http.StatusNotFound)
	}))
	defer dead.Close()
	f := newFile(p, "gone", dead.URL, "", t.TempDir()+"/x", mustTemp(t))
	f.fail(errors.New("HTTP 404"))
	if !p.Failed("gone") {
		t.Error("a song the add-on gave up on was not reported as failed")
	}
}

func mustTemp(t *testing.T) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "song")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestOnlyThreeSongsStayDownloaded(t *testing.T) {
	relay := &fakeRelay{data: testData(200 << 10)}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	for i := range 5 {
		local, _ := p.Open("s"+strconv.Itoa(i), server.URL, "")
		get(t, local, "")
	}
	p.mu.Lock()
	n := len(p.files)
	_, oldest := p.files["s0"]
	p.mu.Unlock()
	if n != keepFiles || oldest {
		t.Errorf("%d songs kept (oldest kept: %v), want the %d most recent", n, oldest, keepFiles)
	}
}

func TestRejectsOtherPathsAndBadRanges(t *testing.T) {
	relay := &fakeRelay{data: testData(100 << 10)}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, _ := p.Open("song", server.URL, "")
	base := local[:strings.LastIndex(local, "/")]
	if _, resp := get(t, strings.Replace(base, p.token, "wrong", 1)+"/song", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("a wrong token got HTTP %d", resp.StatusCode)
	}
	if _, resp := get(t, local, "bytes=999999999-"); resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("a range past the end got HTTP %d", resp.StatusCode)
	}
	if body, _ := get(t, local, "bytes=-100"); !bytes.Equal(body, relay.data[len(relay.data)-100:]) {
		t.Error("a suffix range was wrong")
	}
}

func TestParseRange(t *testing.T) {
	cases := []struct {
		h          string
		start, end int64
		ranged, ok bool
	}{
		{"", 0, 999, false, true},
		{"bytes=0-", 0, 999, true, true},
		{"bytes=10-19", 10, 19, true, true},
		{"bytes=990-5000", 990, 999, true, true},
		{"bytes=-10", 990, 999, true, true},
		{"bytes=1000-", 0, 0, true, false},
		{"bytes=5-2", 0, 0, true, false},
	}
	for _, c := range cases {
		s, e, r, ok := parseRange(c.h, 1000)
		if ok != c.ok || ok && (s != c.start || e != c.end || r != c.ranged) {
			t.Errorf("parseRange(%q) = %d-%d %v %v", c.h, s, e, r, ok)
		}
	}
}

func (f *fakeRelay) rangesSeen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.ranges...)
}

func headOf(p *Proxy, key string) int64 {
	p.mu.Lock()
	f := p.files[key]
	p.mu.Unlock()
	return f.downloaded()
}

// readSome plays the start of a song: it reads n bytes, then hangs up, as
// ffmpeg does when the song is skipped.
func readSome(t *testing.T, local string, n int) {
	t.Helper()
	resp, err := http.Get(local)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(resp.Body, make([]byte, n)); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func TestASkippedSongStopsDownloading(t *testing.T) {
	relay := &fakeRelay{data: testData(8 << 20), bytesPerSec: 1 << 20}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	first, _ := p.Open("first", server.URL+"/1", "")
	readSome(t, first, 100<<10)
	p.Open("second", server.URL+"/2", "") // the user skips
	time.Sleep(200 * time.Millisecond)
	parked := headOf(p, "first")
	time.Sleep(600 * time.Millisecond)
	if moved := headOf(p, "first") - parked; moved > 0 {
		t.Errorf("the skipped song kept downloading (%d more bytes), slowing the new one", moved)
	}
	if headOf(p, "second") == 0 {
		t.Error("the new song is not downloading")
	}
	// Going back resumes it, keeping what was there.
	again, _ := p.Open("first", server.URL+"/1", "")
	body, _ := get(t, again, "bytes=0-199999")
	if !bytes.Equal(body, relay.data[:200_000]) {
		t.Error("the resumed song's bytes differ")
	}
}

func TestABackgroundCopyNeitherKeepsNorRestartsADownload(t *testing.T) {
	relay := &fakeRelay{data: testData(8 << 20), bytesPerSec: 1 << 20}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	first, _ := p.Open("first", server.URL+"/1", "")
	// The song cache starts copying the playing song in the background.
	copyDone := make(chan struct{})
	go func() {
		defer close(copyDone)
		resp, err := http.Get(BackgroundCopy(first))
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	readSome(t, first, 100<<10)
	p.Open("second", server.URL+"/2", "")
	time.Sleep(200 * time.Millisecond)
	parked := headOf(p, "first")
	time.Sleep(600 * time.Millisecond)
	if moved := headOf(p, "first") - parked; moved > 0 {
		t.Errorf("a background copy kept the skipped song downloading (%d more bytes)", moved)
	}
	p.Close()
	<-copyDone
}

func TestTheEndWaitsForTheStartUnlessAskedFor(t *testing.T) {
	size := 8 << 20
	relay := &fakeRelay{data: testData(size), bytesPerSec: 1 << 20}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, _ := p.Open("song", server.URL, "")
	readSome(t, local, 64<<10)
	time.Sleep(500 * time.Millisecond)
	for _, r := range relay.rangesSeen() {
		var from int
		fmt.Sscanf(r, "bytes=%d-", &from)
		if from >= size/2 {
			t.Fatalf("requested %q while the start was still coming in", r)
		}
	}
	// ffmpeg starting part-way asks for the end: it comes next.
	started := time.Now()
	body, _ := get(t, local, fmt.Sprintf("bytes=%d-", size-4096))
	if !bytes.Equal(body, relay.data[size-4096:]) {
		t.Fatal("the end's bytes differ")
	}
	if elapsed := time.Since(started); elapsed > 2500*time.Millisecond {
		t.Errorf("the end took %v", elapsed)
	}
}

func TestASilentConnectionIsDroppedAndTheSongCarriesOn(t *testing.T) {
	old := silenceTimeout
	silenceTimeout = 300 * time.Millisecond
	defer func() { silenceTimeout = old }()
	relay := &fakeRelay{data: testData(2 << 20), hangFirst: true}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, _ := p.Open("song", server.URL, "")
	started := time.Now()
	body, _ := get(t, local, "")
	if !bytes.Equal(body, relay.data) {
		t.Fatalf("got %d bytes, want the whole file after the stuck connection", len(body))
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Errorf("the song waited %v on a silent connection", elapsed)
	}
	if relay.requests.Load() < 2 {
		t.Error("the stuck connection was never replaced")
	}
}

func TestSmallPiecesTwoAtATime(t *testing.T) {
	relay := &fakeRelay{data: testData(5 << 20)}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, _ := p.Open("song", server.URL, "")
	if body, _ := get(t, local, ""); !bytes.Equal(body, relay.data) {
		t.Fatal("the file differs")
	}
	ranges := relay.rangesSeen()
	if ranges[0] != fmt.Sprintf("bytes=0-%d", firstPiece-1) {
		t.Errorf("first request %q, want a small first piece", ranges[0])
	}
	for _, r := range ranges {
		var from, to int
		if n, _ := fmt.Sscanf(r, "bytes=%d-%d", &from, &to); n != 2 || to-from+1 > pieceSize {
			t.Errorf("request %q is not a bounded piece of at most %d bytes", r, pieceSize)
		}
	}
}

func TestOneStalledPieceDoesNotStopTheSong(t *testing.T) {
	old := silenceTimeout
	silenceTimeout = 400 * time.Millisecond
	defer func() { silenceTimeout = old }()
	// The second request goes silent; the rest answer normally.
	relay := &fakeRelay{data: testData(4 << 20), hangRequest: 2}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, _ := p.Open("song", server.URL, "")
	started := time.Now()
	if body, _ := get(t, local, ""); !bytes.Equal(body, relay.data) {
		t.Fatal("the file differs after a stalled piece")
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Errorf("a stalled piece held the song for %v", elapsed)
	}
}

func TestPrefetchFetchesOnlyTheStartOfTheNextSong(t *testing.T) {
	relay := &fakeRelay{data: testData(6 << 20)}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	now, _ := p.Open("now", server.URL+"/now", "")
	readSome(t, now, 64<<10)
	p.Prefetch("next", server.URL+"/next", "")
	deadline := time.Now().Add(5 * time.Second)
	for headOf(p, "next") < prefetchBytes && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	got := headOf(p, "next")
	if got < prefetchBytes || got > prefetchBytes+pieceSize {
		t.Fatalf("prefetched %d bytes of the next song, want about %d", got, prefetchBytes)
	}
	if p.current() != "now" {
		t.Errorf("prefetching changed the playing song to %q", p.current())
	}
	// Playing it starts from what is there and fetches the rest.
	started := time.Now()
	next, _ := p.Open("next", server.URL+"/next", "")
	if body, _ := get(t, next, "bytes=0-99999"); !bytes.Equal(body, relay.data[:100_000]) {
		t.Fatal("the prefetched start differs")
	}
	if elapsed := time.Since(started); elapsed > 200*time.Millisecond {
		t.Errorf("the prefetched song took %v to start", elapsed)
	}
	if body, _ := get(t, next, ""); !bytes.Equal(body, relay.data) {
		t.Fatal("the rest of the next song differs")
	}
}

func TestASlowPieceIsRacedNotAbandoned(t *testing.T) {
	old := silenceTimeout
	silenceTimeout = 600 * time.Millisecond // hedge after 400 ms, give up after 1.5 s
	defer func() { silenceTimeout = old }()
	// The second request (the second piece) takes 3 s to start, far beyond
	// the hedge: a racing request should fetch it in the meantime.
	relay := &fakeRelay{data: testData(5 << 20), slowStart: map[int64]time.Duration{2: 3 * time.Second}}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, _ := p.Open("song", server.URL, "")
	started := time.Now()
	if body, _ := get(t, local, ""); !bytes.Equal(body, relay.data) {
		t.Fatal("the file differs")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Errorf("a slow-starting piece held the song for %v; the racing request should have fetched it", elapsed)
	}
}

func TestASlowButWorkingAddonIsNotCancelledIntoAStall(t *testing.T) {
	old := silenceTimeout
	silenceTimeout = 600 * time.Millisecond // hedge after 400 ms, give up after 1.5 s
	defer func() { silenceTimeout = old }()
	// Every request takes 1 s to start: slower than the hedge, within the
	// first-byte allowance. Cancelling at the hedge would never finish.
	relay := &fakeRelay{data: testData(5 << 20), slowAll: time.Second}
	server := httptest.NewServer(relay)
	defer server.Close()
	p := newTestProxy(t)
	local, _ := p.Open("song", server.URL, "")
	if body, _ := get(t, local, ""); !bytes.Equal(body, relay.data) {
		t.Fatal("the file differs")
	}
	if p.Failed("song") {
		t.Error("a slow but working add-on was marked failed")
	}
}
