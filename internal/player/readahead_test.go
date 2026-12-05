package player

import (
	"bytes"
	"errors"
	"io"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// gappyReader hands out its data in small pieces and pauses at set points,
// like a stream whose relay is reconnecting.
type gappyReader struct {
	data   []byte
	pause  map[int]time.Duration
	mu     sync.Mutex
	closed bool
}

func (g *gappyReader) Read(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return 0, io.ErrClosedPipe
	}
	if len(g.data) == 0 {
		return 0, io.EOF
	}
	for at, wait := range g.pause {
		if len(g.data) == at {
			delete(g.pause, at)
			g.mu.Unlock()
			time.Sleep(wait)
			g.mu.Lock()
		}
	}
	n := copy(p, g.data[:min(len(g.data), 1000)])
	g.data = g.data[n:]
	return n, nil
}

func (g *gappyReader) Close() error {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	return nil
}

func TestReadAheadKeepsOrderAcrossTheRingAndReportsEOF(t *testing.T) {
	want := make([]byte, 50_000)
	rand.New(rand.NewSource(1)).Read(want)
	r := newReadAhead(&gappyReader{data: slices.Clone(want)}, 4096) // smaller than the data: wraps many times
	var got bytes.Buffer
	buf := make([]byte, 777)
	for {
		n, err := r.Read(buf)
		got.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Fatalf("read %d bytes, data differs from the source", got.Len())
	}
}

func TestReadAheadCarriesPlaybackThroughAPause(t *testing.T) {
	data := make([]byte, 200_000)
	src := &gappyReader{data: data, pause: map[int]time.Duration{100_000: 300 * time.Millisecond}}
	r := newReadAhead(src, len(data))
	// Let it read ahead past the pause point and through the pause.
	time.Sleep(450 * time.Millisecond)
	started := time.Now()
	if _, err := io.ReadFull(r, make([]byte, 150_000)); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Errorf("reading buffered audio waited %v; the pause was not absorbed", elapsed)
	}
}

func TestReadAheadReturnsAsSoonAsDataArrives(t *testing.T) {
	pr, pw := io.Pipe()
	r := newReadAhead(pr, readAheadBytes)
	defer r.Close()
	go pw.Write([]byte("abc"))
	got := make([]byte, 100)
	n, err := r.Read(got)
	if err != nil || string(got[:n]) != "abc" {
		t.Fatalf("Read = %q, %v; want the first bytes without waiting for the buffer to fill", got[:n], err)
	}
}

func TestReadAheadSourceErrorComesAfterTheBufferedData(t *testing.T) {
	boom := errors.New("connection reset")
	r := newReadAhead(io.NopCloser(io.MultiReader(strings.NewReader("tail"), errReader{boom})), 1024)
	got, err := io.ReadAll(r)
	if string(got) != "tail" || !errors.Is(err, boom) {
		t.Fatalf("ReadAll = %q, %v; want the data, then the error", got, err)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestReadAheadCloseUnblocksAFullBufferAndAWaitingReader(t *testing.T) {
	pr, pw := io.Pipe()
	go func() {
		for {
			if _, err := pw.Write(make([]byte, 1024)); err != nil {
				return
			}
		}
	}()
	r := newReadAhead(pr, 4096)
	time.Sleep(50 * time.Millisecond) // full, the filler waits for room
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.done:
	case <-time.After(2 * time.Second):
		t.Fatal("the filler goroutine did not stop after Close")
	}
	if _, err := r.Read(make([]byte, 10)); err == nil {
		t.Error("Read after Close succeeded")
	}
	if err := r.Close(); err != nil {
		t.Errorf("a second Close = %v", err)
	}

	waiting, _ := io.Pipe()
	r2 := newReadAhead(waiting, 4096)
	result := make(chan error, 1)
	go func() { _, err := r2.Read(make([]byte, 10)); result <- err }()
	time.Sleep(20 * time.Millisecond)
	r2.Close()
	select {
	case err := <-result:
		if err == nil {
			t.Error("a waiting Read returned no error after Close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a waiting Read stayed blocked after Close")
	}
}

func TestOnlyYouTubeGetsBoundedRequests(t *testing.T) {
	cases := map[string]bool{
		"https://rr3---sn-a5mekn6z.googlevideo.com/videoplayback?itag=251": true,
		"https://lossless-extension.example.workers.dev/play/abc":          false,
		"https://cdn.example/t1.flac":                                      false,
	}
	for url, bounded := range cases {
		args := streamArgs(url, 0, true, 1)
		if got := slices.Contains(args, "-request_size"); got != bounded {
			t.Errorf("%s: -request_size present = %v, want %v", url, got, bounded)
		}
	}
	if slices.Contains(streamArgs("https://rr3---sn-a5mekn6z.googlevideo.com/videoplayback", 0, false, 1), "-request_size") {
		t.Error("bounded requests were used where ffmpeg does not support them")
	}
}

func TestLocalStreamsGetMorePatienceThanRemoteOnes(t *testing.T) {
	if got := readTimeout("http://127.0.0.1:52000/token/song"); got != localReadTimeout {
		t.Errorf("loopback timeout = %v, want %v", got, localReadTimeout)
	}
	for _, remote := range []string{"https://rr1---sn.googlevideo.com/videoplayback", "https://addon.example.workers.dev/play/x"} {
		if got := readTimeout(remote); got != httpReadTimeout {
			t.Errorf("%s timeout = %v, want %v", remote, got, httpReadTimeout)
		}
	}
}
