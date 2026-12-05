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

	requests atomic.Int64
	mu       sync.Mutex
	ranges   []string
}

func (f *fakeRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := f.requests.Add(1)
	f.mu.Lock()
	f.ranges = append(f.ranges, r.Header.Get("Range"))
	f.mu.Unlock()
	time.Sleep(f.firstByte)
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
