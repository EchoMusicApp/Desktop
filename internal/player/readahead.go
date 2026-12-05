package player

import (
	"io"
	"sync"
	"time"
)

// readAheadDuration is how much decoded audio is kept ahead of the output.
// ffmpeg decodes faster than real time, so this fills up while the network
// is fast and carries playback through pauses in the stream, such as an
// add-on relay reconnecting to its upstream. ExoPlayer on Android keeps a
// buffer of the same order, which is why the same stream plays smoothly
// there.
const readAheadDuration = 30 * time.Second

var readAheadBytes = int(readAheadDuration.Seconds()) * bytesPerSecond

// readAhead reads from r on its own goroutine into a bounded buffer, so the
// producer (ffmpeg) keeps working while the consumer (the audio output) is
// busy. Read returns as soon as any data is there; it never waits for the
// buffer to fill, so starting and seeking stay as fast as before.
type readAhead struct {
	src io.ReadCloser

	mu     sync.Mutex
	cond   *sync.Cond
	buf    []byte // ring buffer
	start  int    // index of the oldest byte
	size   int    // bytes held
	err    error  // from src, reported once the buffer drains
	closed bool
	done   chan struct{}
}

func newReadAhead(src io.ReadCloser, capacity int) *readAhead {
	r := &readAhead{src: src, buf: make([]byte, max(capacity, 4096)), done: make(chan struct{})}
	r.cond = sync.NewCond(&r.mu)
	go r.fill()
	return r
}

func (r *readAhead) fill() {
	defer close(r.done)
	chunk := make([]byte, 32*1024)
	for {
		r.mu.Lock()
		for r.size == len(r.buf) && !r.closed {
			r.cond.Wait()
		}
		if r.closed {
			r.mu.Unlock()
			return
		}
		room := min(len(r.buf)-r.size, len(chunk))
		r.mu.Unlock()

		n, err := r.src.Read(chunk[:room])

		r.mu.Lock()
		if n > 0 && !r.closed {
			end := (r.start + r.size) % len(r.buf)
			first := copy(r.buf[end:], chunk[:n])
			copy(r.buf, chunk[first:n])
			r.size += n
		}
		if err != nil && r.err == nil {
			r.err = err
		}
		stop := r.err != nil || r.closed
		r.cond.Broadcast()
		r.mu.Unlock()
		if stop {
			return
		}
	}
}

func (r *readAhead) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for r.size == 0 && r.err == nil && !r.closed {
		r.cond.Wait()
	}
	if r.closed {
		return 0, io.ErrClosedPipe
	}
	if r.size == 0 {
		return 0, r.err
	}
	n := min(len(p), r.size)
	first := copy(p[:n], r.buf[r.start:min(r.start+n, len(r.buf))])
	copy(p[first:n], r.buf)
	r.start = (r.start + n) % len(r.buf)
	r.size -= n
	r.cond.Broadcast()
	return n, nil
}

// Close stops reading ahead and closes the source, which ends ffmpeg's
// output. It is safe to call more than once.
func (r *readAhead) Close() error {
	r.mu.Lock()
	already := r.closed
	r.closed = true
	r.cond.Broadcast()
	r.mu.Unlock()
	if already {
		return nil
	}
	return r.src.Close()
}
