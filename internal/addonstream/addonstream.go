// Package addonstream plays add-on audio the way ExoPlayer does on Android:
// it downloads the file itself and serves the player from what it has.
//
// Add-on streams (such as lossless-extension on Cloudflare Workers) are
// slow to answer each new request, 1-3 s while the relay reaches its
// upstream, and often stall for longer after their first chunk. ffmpeg
// reading such a URL directly made many requests (end-of-file probes and a
// binary search for every seek) and gave up on every stall, which was heard
// as slow starts, buffering and skipped songs.
//
// A Proxy runs a loopback HTTP server. For each song it downloads the file
// in pieces, like a download manager: a small first piece for a quick
// start, then 1 MB pieces, two at a time, the piece the player needs next
// first. A piece that stalls or fails is retried on its own while the other
// keeps going, so one slow relay request no longer stops the song. ffmpeg's
// Range requests are answered from the downloaded bytes.
//
// It can also fetch the start of the next song while the current one plays,
// so the next song starts at once.
package addonstream

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	blockSize = 64 << 10
	// firstPiece is the first request's size: small, so the relay answers
	// it quickly and the song can start.
	firstPiece = 256 << 10
	// pieceSize is the size of every later request. Bounded requests keep
	// a stall from holding up more than one piece, and 2 MB keeps the
	// number of requests, each with its own slow start at the relay, low.
	pieceSize = 2 << 20
	// parallel is how many pieces are fetched at once. Each relay request
	// opens several upstream connections, so two is enough without
	// crowding the upstream.
	parallel = 2
	// prefetchBytes of the next song are fetched while the current plays,
	// once prefetchAfter of the current song is in.
	prefetchBytes = 4 << 20
	prefetchAfter = 4 << 20
	// keepFiles is how many songs stay downloaded: the playing one, the
	// next, the previous and one more.
	keepFiles = 4
	// giveUpAfter is how long the download keeps retrying without progress.
	// It is shorter than the player's three recoveries (about 15 s each), so
	// a later recovery finds the song marked failed and plays it from
	// YouTube instead of skipping it as unavailable.
	giveUpAfter = 20 * time.Second
)

// silenceTimeout drops a request that stops sending for this long part-way
// through. Before its first byte a request gets firstByteFactor times as
// long, because the relay often needs 8-20 s to reach its upstream for a
// range and does then answer; a request still waiting after hedgeFactor of
// it gets a second, racing request for the same piece. A variable for tests.
var silenceTimeout = 12 * time.Second

const (
	firstByteFactor = 2.5     // 30 s before the first byte
	hedgeFactor     = 2.0 / 3 // a racing request after 8 s
)

// errSilent ends a request that stopped sending.
var errSilent = errors.New("the add-on stopped sending; retrying")

// ErrFailed means the add-on could not deliver the file.
var ErrFailed = errors.New("addonstream: the add-on could not deliver this song")

// Proxy serves add-on audio to the player from a local download.
type Proxy struct {
	client *http.Client
	dir    string
	ln     net.Listener
	srv    *http.Server
	token  string

	silence   time.Duration // silenceTimeout when the proxy started
	firstByte time.Duration
	hedge     time.Duration

	mu      sync.Mutex
	files   map[string]*file
	order   []string // keys, oldest first
	playing string   // key of the song opened last for playing
	warm    []string // keys waiting to download in the background, in order
	warming string   // key downloading in the background now
	seq     int
	failed  map[string]time.Time
	closed  bool
}

// New starts a proxy on a loopback port, keeping its files in a new
// directory under dir.
func New(dir string, client *http.Client) (*Proxy, error) {
	if client == nil {
		client = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			ResponseHeaderTimeout: 20 * time.Second,
			MaxIdleConnsPerHost:   8,
		}}
	}
	removeStale(dir)
	root, err := os.MkdirTemp(dir, "echo-addon-")
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	token := make([]byte, 12)
	_, _ = rand.Read(token)
	p := &Proxy{
		client: client, dir: root, ln: ln, token: hex.EncodeToString(token),
		silence:   silenceTimeout,
		firstByte: time.Duration(float64(silenceTimeout) * firstByteFactor),
		hedge:     time.Duration(float64(silenceTimeout) * hedgeFactor),
		files:     make(map[string]*file), failed: make(map[string]time.Time),
	}
	p.srv = &http.Server{Handler: http.HandlerFunc(p.serve), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = p.srv.Serve(ln) }()
	return p, nil
}

// Open starts downloading remote for key (a song id) and returns the local
// address to play. Opening the same key again reuses what was downloaded,
// even when the add-on hands out a new address for the song.
func (p *Proxy) Open(key, remote, contentType string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f, err := p.fileLocked(key, remote, contentType)
	if err != nil {
		return "", err
	}
	// Only the song being played downloads: a song left behind by a skip
	// would otherwise share the add-on's bandwidth with the new one and slow
	// its start. A parked song resumes if it is played again.
	for k, other := range p.files {
		if k != key {
			other.parkIfIdle()
		}
	}
	p.playing = key
	if p.warming == key {
		p.warming = ""
	}
	p.removeWarmLocked(key)
	f.play()
	p.touch(key)
	p.evict()
	p.startWarmLocked()
	return p.addressLocked(key), nil
}

// WarmSong is a song to keep fully downloaded in the background.
type WarmSong struct {
	Key         string
	Remote      string
	ContentType string
}

// Warm sets the songs to download fully in the background, one at a time,
// in order, after the playing song has downloaded. They do not compete with
// the song being heard for the add-on's bandwidth. A song that stops being
// listed stops warming, and one that was only warming is dropped. It returns
// each listed song's local address, for copying into the song cache.
func (p *Proxy) Warm(songs []WarmSong) map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	wanted := make(map[string]struct{}, len(songs))
	for _, song := range songs {
		if song.Key != "" {
			wanted[song.Key] = struct{}{}
		}
	}
	for key, f := range p.files {
		if key == p.playing {
			continue
		}
		if _, ok := wanted[key]; ok {
			continue
		}
		f.mu.Lock()
		wasWarm := f.warm
		if wasWarm {
			f.warm = false
		}
		f.mu.Unlock()
		if !wasWarm {
			continue
		}
		if p.warming == key {
			p.warming = ""
		}
		delete(p.files, key)
		p.removeOrderLocked(key)
		f.close()
	}
	if pf := p.files[p.playing]; pf != nil {
		pf.mu.Lock()
		pf.warm = false
		pf.mu.Unlock()
	}
	p.warm = p.warm[:0]
	out := make(map[string]string, len(songs))
	seen := make(map[string]struct{}, len(songs))
	for _, song := range songs {
		if song.Key == "" || song.Key == p.playing {
			continue
		}
		if _, duplicate := seen[song.Key]; duplicate {
			continue
		}
		seen[song.Key] = struct{}{}
		f, err := p.fileLocked(song.Key, song.Remote, song.ContentType)
		if err != nil {
			continue
		}
		f.mu.Lock()
		complete := f.done || f.err != nil || f.completeLocked()
		f.warm = !complete
		f.mu.Unlock()
		p.touch(song.Key)
		out[song.Key] = p.addressLocked(song.Key)
		if !complete {
			p.warm = append(p.warm, song.Key)
		}
	}
	if p.playing != "" {
		p.touch(p.playing)
	}
	p.evict()
	for key := range out {
		if _, ok := p.files[key]; !ok {
			delete(out, key)
		}
	}
	p.startWarmLocked()
	return out
}

// startWarmLocked activates the next background song once the playing song
// has downloaded, so background copies never slow down what is being heard.
func (p *Proxy) startWarmLocked() {
	if p.closed {
		return
	}
	if p.warming != "" {
		f := p.files[p.warming]
		if f != nil {
			f.mu.Lock()
			unfinished := f.warm && !f.done && f.err == nil && !f.completeLocked()
			f.mu.Unlock()
			if unfinished {
				return
			}
		}
		p.warming = ""
	}
	if pf := p.files[p.playing]; p.playing != "" && pf != nil {
		pf.mu.Lock()
		playing := pf.active && !pf.done && pf.err == nil && !pf.completeLocked()
		pf.mu.Unlock()
		if playing {
			return
		}
	}
	for len(p.warm) > 0 {
		key := p.warm[0]
		p.warm = p.warm[1:]
		if key == p.playing {
			continue
		}
		f := p.files[key]
		if f == nil {
			continue
		}
		f.mu.Lock()
		if !f.warm || f.done || f.err != nil || f.completeLocked() {
			f.mu.Unlock()
			continue
		}
		f.limit, f.active = -1, true
		f.progress = time.Now()
		f.scheduleLocked()
		f.cond.Broadcast()
		f.mu.Unlock()
		p.warming = key
		return
	}
}

func (p *Proxy) removeWarmLocked(key string) {
	for i, k := range p.warm {
		if k == key {
			p.warm = append(p.warm[:i], p.warm[i+1:]...)
			break
		}
	}
}

func (p *Proxy) removeOrderLocked(key string) {
	for i, k := range p.order {
		if k == key {
			p.order = append(p.order[:i], p.order[i+1:]...)
			break
		}
	}
}

// Prefetch fetches the start of a song that will play soon, such as the
// next in the queue, once the playing song is well under way. Opening it
// later then starts at once.
func (p *Proxy) Prefetch(key, remote, contentType string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.files[key]; exists || key == p.playing {
		return
	}
	f, err := p.fileLocked(key, remote, contentType)
	if err != nil {
		return
	}
	playing := p.files[p.playing]
	p.touch(key)
	if p.playing != "" {
		p.touch(p.playing) // the playing song stays the newest for eviction
	}
	p.evict()
	go f.prefetchWhenReady(playing)
}

func (p *Proxy) fileLocked(key, remote, contentType string) (*file, error) {
	if p.closed {
		return nil, errors.New("addonstream: closed")
	}
	f := p.files[key]
	if f != nil && f.failed() {
		f.close()
		delete(p.files, key)
		f = nil
	}
	if f != nil {
		f.setRemote(remote)
		return f, nil
	}
	p.seq++
	path := filepath.Join(p.dir, strconv.Itoa(p.seq)+"-"+safeName(key))
	temp, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	f = newFile(p, key, remote, contentType, path, temp)
	p.files[key] = f
	return f, nil
}

func (p *Proxy) addressLocked(key string) string {
	return fmt.Sprintf("http://%s/%s/%s", p.ln.Addr(), p.token, safeName(key))
}

// Failed reports whether the add-on recently failed to deliver key, so the
// caller can play it from somewhere else.
func (p *Proxy) Failed(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	at, ok := p.failed[key]
	if ok && time.Since(at) > 10*time.Minute {
		delete(p.failed, key)
		return false
	}
	return ok
}

// Close stops the server and every download and removes the files.
func (p *Proxy) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	files := p.files
	p.files = map[string]*file{}
	p.mu.Unlock()
	_ = p.srv.Close()
	for _, f := range files {
		f.close()
	}
	_ = os.RemoveAll(p.dir)
}

// current is the key of the song being played.
func (p *Proxy) current() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing
}

func (p *Proxy) touch(key string) {
	for i, k := range p.order {
		if k == key {
			p.order = append(p.order[:i], p.order[i+1:]...)
			break
		}
	}
	p.order = append(p.order, key)
}

func (p *Proxy) evict() {
	for len(p.order) > keepFiles {
		key := p.order[0]
		p.order = p.order[1:]
		if p.warming == key {
			p.warming = ""
		}
		if f := p.files[key]; f != nil {
			delete(p.files, key)
			f.close()
		}
	}
}

func (p *Proxy) markFailed(key string) {
	p.mu.Lock()
	p.failed[key] = time.Now()
	p.mu.Unlock()
}

func (p *Proxy) serve(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(parts) != 2 || parts[0] != p.token {
		http.NotFound(w, r)
		return
	}
	p.mu.Lock()
	var f *file
	for key, candidate := range p.files {
		if safeName(key) == parts[1] {
			f = candidate
		}
	}
	p.mu.Unlock()
	if f == nil {
		http.NotFound(w, r)
		return
	}
	f.serve(w, r)
}

// removeStale deletes folders an earlier run left behind, such as after a
// crash. A folder in use by another running copy is touched as it downloads,
// so only folders untouched for a day go.
func removeStale(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, "echo-addon-*"))
	for _, m := range matches {
		if info, err := os.Stat(m); err == nil && info.IsDir() && time.Since(info.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(m)
		}
	}
}

func safeName(key string) string {
	var b strings.Builder
	for _, r := range key {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "song"
	}
	return b.String()
}

// file is one song being downloaded.
type file struct {
	proxy       *Proxy
	key         string
	path        string
	data        *os.File
	contentType string

	mu       sync.Mutex
	cond     *sync.Cond
	remote   string
	size     int64 // -1 until the add-on says
	have     []bool
	inflight map[int]bool // blocks being fetched
	want     int64        // where the player is reading
	limit    int64        // fetch no further than this; -1 for the whole file
	active   bool         // fetching is allowed (not parked)
	warm     bool         // downloads fully in the background when its turn comes
	workers  int          // pieces being fetched
	noRanges bool         // the add-on ignores Range: one stream to the end
	progress time.Time    // when a byte last arrived
	readers  int          // player requests being served
	err      error        // the download gave up
	done     bool         // closed by the proxy
	ctx      context.Context
	cancel   context.CancelFunc
}

func newFile(p *Proxy, key, remote, contentType, path string, data *os.File) *file {
	ctx, cancel := context.WithCancel(context.Background())
	f := &file{
		proxy: p, key: key, path: path, data: data, contentType: contentType,
		remote: remote, size: -1, inflight: map[int]bool{}, limit: -1,
		progress: time.Now(), ctx: ctx, cancel: cancel,
	}
	f.cond = sync.NewCond(&f.mu)
	return f
}

func (f *file) setRemote(remote string) {
	f.mu.Lock()
	if remote != "" {
		f.remote = remote
	}
	f.mu.Unlock()
}

func (f *file) failed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err != nil
}

func (f *file) close() {
	f.mu.Lock()
	if f.done {
		f.mu.Unlock()
		return
	}
	f.done = true
	f.cancel()
	f.cond.Broadcast()
	f.mu.Unlock()
	_ = f.data.Close()
	_ = os.Remove(f.path)
}

// play lets the whole song download.
func (f *file) play() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limit, f.active, f.warm = -1, true, false
	if f.err == nil {
		f.progress = time.Now()
	}
	f.scheduleLocked()
}

// parkIfIdle stops fetching new pieces of a song nothing is playing.
func (f *file) parkIfIdle() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readers == 0 {
		f.active = false
		f.cond.Broadcast()
	}
}

// prefetchWhenReady fetches the start of the song once the playing song has
// prefetchAfter in, so the two do not compete for the add-on's bandwidth.
func (f *file) prefetchWhenReady(playing *file) {
	deadline := time.Now().Add(60 * time.Second)
	for playing != nil && time.Now().Before(deadline) {
		if playing.downloaded() >= prefetchAfter || playing.finished() {
			break
		}
		select {
		case <-f.ctx.Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active || f.done {
		return // it started playing meanwhile
	}
	f.limit, f.active = prefetchBytes, true
	f.scheduleLocked()
}

func (f *file) downloaded() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for i, ok := range f.have {
		if ok {
			n += f.blockEnd(i) - int64(i)*blockSize
		}
	}
	return n
}

func (f *file) finished() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err != nil || f.done || f.completeLocked()
}

// setSizeLocked records the file size the first time the add-on reports it.
func (f *file) setSizeLocked(size int64) {
	if f.size >= 0 || size <= 0 {
		return
	}
	f.size = size
	f.have = make([]bool, int((size+blockSize-1)/blockSize))
	f.cond.Broadcast()
}

func (f *file) blockEnd(i int) int64 { return min(int64(i+1)*blockSize, f.size) }

func (f *file) completeLocked() bool {
	if f.size < 0 {
		return false
	}
	for _, ok := range f.have {
		if !ok {
			return false
		}
	}
	return true
}

// scheduleLocked starts fetching pieces until parallel are in flight: the
// piece the player needs next first, then onwards to the end (or the
// prefetch limit), then any gaps left before.
func (f *file) scheduleLocked() {
	if !f.active || f.done || f.err != nil {
		return
	}
	if f.size < 0 {
		// The first request also tells the size.
		if f.workers == 0 {
			f.startLocked(0, firstPiece-1)
		}
		return
	}
	if f.noRanges {
		if f.workers == 0 && !f.completeLocked() {
			f.startLocked(0, -1)
		}
		return
	}
	for f.workers < parallel {
		first := f.nextMissingLocked(int(f.want / blockSize))
		if first < 0 {
			first = f.nextMissingLocked(0)
		}
		if first < 0 {
			return
		}
		from := int64(first) * blockSize
		if f.limit >= 0 && from >= f.limit {
			return
		}
		size := int64(pieceSize)
		if from < firstPiece {
			size = firstPiece
		}
		to := min(from+size, f.size) - 1
		// Stop at a block that is here or on its way.
		for i := first + 1; int64(i)*blockSize <= to; i++ {
			if f.have[i] || f.inflight[i] {
				to = int64(i)*blockSize - 1
				break
			}
		}
		f.startLocked(from, to)
	}
}

// nextMissingLocked is the first block from start on that is neither here
// nor being fetched, or -1.
func (f *file) nextMissingLocked(start int) int {
	for i := max(start, 0); i < len(f.have); i++ {
		if !f.have[i] && !f.inflight[i] {
			return i
		}
	}
	return -1
}

func (f *file) startLocked(from, to int64) {
	first, last := int(from/blockSize), -1
	if to >= 0 {
		last = int(to / blockSize)
	}
	for i := first; f.size >= 0 && i < len(f.have) && (last < 0 || i <= last); i++ {
		f.inflight[i] = true
	}
	f.workers++
	go f.fetchPiece(from, to)
}

// fetchPiece fetches [from, to] (to < 0: to the end), retrying on its own.
func (f *file) fetchPiece(from, to int64) {
	defer func() {
		f.mu.Lock()
		f.workers--
		for i := int(from / blockSize); f.size >= 0 && i < len(f.have) && (to < 0 || int64(i)*blockSize <= to); i++ {
			delete(f.inflight, i)
		}
		f.scheduleLocked()
		f.cond.Broadcast()
		f.mu.Unlock()
		f.proxy.mu.Lock()
		f.proxy.startWarmLocked()
		f.proxy.mu.Unlock()
	}()
	backoff := 300 * time.Millisecond
	for f.ctx.Err() == nil {
		f.mu.Lock()
		remote := f.remote
		f.mu.Unlock()
		n, err := f.fetchHedged(remote, from, to)
		if err == nil || f.ctx.Err() != nil {
			return
		}
		f.mu.Lock()
		stalled := time.Since(f.progress) > giveUpAfter
		f.mu.Unlock()
		if stalled {
			f.fail(err)
			return
		}
		if to >= 0 && from+n > to {
			return
		}
		log.Printf("addonstream: %s bytes %d-%d: %v; retrying in %s", f.key, from+n, to, err, backoff)
		from = (from + n) / blockSize * blockSize // resume on a block boundary
		select {
		case <-f.ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 4*time.Second)
	}
}

func (f *file) fail(err error) {
	log.Printf("addonstream: giving up on %s: %v", f.key, err)
	f.mu.Lock()
	if f.err == nil {
		f.err = fmt.Errorf("%w: %v", ErrFailed, err)
	}
	f.cond.Broadcast()
	f.mu.Unlock()
	f.proxy.markFailed(f.key)
}

// fetch downloads [from, to] (to < 0: to the end) and stores it.
// fetchHedged fetches a piece and, if no byte has come after the hedge
// delay, races a second request for the same piece instead of giving up on
// the first: a slow relay request usually does answer, and cancelling it
// only throws that work away. Both write the same bytes; the first to
// finish wins and the other is cancelled.
func (f *file) fetchHedged(remote string, from, to int64) (int64, error) {
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	type result struct {
		n   int64
		err error
	}
	results := make(chan result, 2)
	var sawData atomic.Bool
	run := func() {
		n, err := f.fetch(ctx, remote, from, to, &sawData)
		results <- result{n, err}
	}
	go run()
	running := 1
	hedge := time.NewTimer(f.proxy.hedge)
	defer hedge.Stop()
	if to < 0 {
		hedge.Stop() // one stream to the end: nothing to race
	}
	var last result
	for {
		select {
		case r := <-results:
			running--
			if r.err == nil {
				return r.n, nil
			}
			last = r
			if running == 0 {
				return last.n, last.err
			}
		case <-hedge.C:
			if !sawData.Load() && running == 1 {
				log.Printf("addonstream: %s bytes %d-%d slow to start; racing a second request", f.key, from, to)
				running++
				go run()
			}
		}
	}
}

func (f *file) fetch(ctx context.Context, remote string, from, to int64, sawData *atomic.Bool) (int64, error) {
	// A relay request can go silent without closing, when its upstream
	// stalls; reading it would wait forever. A request that sends nothing
	// for silenceTimeout is dropped and the piece retried.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	silence := time.AfterFunc(f.proxy.firstByte, func() { cancel(errSilent) })
	defer silence.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, remote, nil)
	if err != nil {
		return 0, err
	}
	if to >= 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
	} else {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
	}
	resp, err := f.proxy.client.Do(req)
	if err != nil {
		if context.Cause(ctx) == errSilent {
			return 0, errSilent
		}
		return 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
		start, total := contentRange(resp.Header.Get("Content-Range"))
		if start != from {
			return 0, fmt.Errorf("the add-on answered byte %d for a request from %d", start, from)
		}
		if total > 0 {
			f.mu.Lock()
			f.setSizeLocked(total)
			f.mu.Unlock()
		}
	case http.StatusOK:
		if from != 0 {
			return 0, fmt.Errorf("the add-on ignored a range request (HTTP 200 for byte %d)", from)
		}
		f.mu.Lock()
		f.noRanges = true
		if resp.ContentLength > 0 {
			f.setSizeLocked(resp.ContentLength)
		}
		f.mu.Unlock()
		to = -1
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); strings.HasPrefix(ct, "audio/") {
		f.mu.Lock()
		if f.contentType == "" || f.contentType == "application/octet-stream" {
			f.contentType = ct
		}
		f.mu.Unlock()
	}
	buf := make([]byte, 64<<10)
	var written int64
	pos := from
	for {
		want := len(buf)
		if to >= 0 {
			want = int(min(int64(want), to-pos+1))
			if want <= 0 {
				return written, nil
			}
		}
		n, readErr := resp.Body.Read(buf[:want])
		if n > 0 {
			silence.Reset(f.proxy.silence)
			if sawData != nil {
				sawData.Store(true)
			}
			if _, err := f.data.WriteAt(buf[:n], pos); err != nil {
				return written, err
			}
			f.stored(from, pos, int64(n))
			pos += int64(n)
			written += int64(n)
		}
		if readErr == io.EOF {
			f.mu.Lock()
			short := f.size >= 0 && pos < min(f.size, to+1) || to < 0 && f.size >= 0 && pos < f.size
			f.mu.Unlock()
			if short {
				return written, io.ErrUnexpectedEOF
			}
			return written, nil
		}
		if readErr != nil {
			if context.Cause(ctx) == errSilent {
				return written, errSilent
			}
			return written, readErr
		}
	}
}

// stored records that a fetch which began at origin (always a block
// boundary) has now written [pos, pos+n). A block is here once a single
// fetch has written all of it.
func (f *file) stored(origin, pos, n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	end := pos + n
	f.progress = time.Now()
	if f.size >= 0 {
		for i := int(max(origin, pos-blockSize) / blockSize); i < len(f.have) && f.blockEnd(i) <= end; i++ {
			if int64(i)*blockSize >= origin {
				f.have[i] = true
			}
		}
	}
	f.cond.Broadcast()
}

// waitFor blocks until the byte at pos is here and returns how many bytes
// from pos are available, or an error. A playing request steers the
// download to pos and keeps it going; a background copy only waits.
func (f *file) waitFor(ctx context.Context, pos int64, playing bool) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for {
		if f.done {
			return 0, errors.New("addonstream: closed")
		}
		if f.err != nil {
			return 0, f.err
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if f.size >= 0 {
			if pos >= f.size {
				return 0, io.EOF
			}
			i := int(pos / blockSize)
			if f.have[i] {
				avail := f.blockEnd(i) - pos
				for j := i + 1; j < len(f.have) && f.have[j]; j++ {
					avail = f.blockEnd(j) - pos
				}
				return avail, nil
			}
		}
		if !playing && !f.active {
			if f.warm {
				// The song is waiting its turn to warm in the background.
				f.cond.Wait()
				continue
			}
			// A background copy waits for a download; if the song is no
			// longer being downloaded (the player moved on), stop it so it
			// does not hold the song cache's worker.
			return 0, errors.New("addonstream: the song is no longer downloading")
		}
		if playing {
			if f.want != pos || !f.active || f.limit >= 0 {
				f.want, f.active, f.limit = pos, true, -1
			}
			f.scheduleLocked()
		}
		f.cond.Wait()
	}
}

// BackgroundCopy marks a request that copies a song, such as into the song
// cache, rather than playing it: it neither keeps a skipped song downloading
// nor restarts a parked one.
func BackgroundCopy(local string) string {
	if strings.Contains(local, "?") {
		return local + "&for=copy"
	}
	return local + "?for=copy"
}

func (f *file) serve(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	playing := r.URL.Query().Get("for") != "copy"
	if playing {
		f.mu.Lock()
		f.readers++
		f.active = true
		f.scheduleLocked()
		f.mu.Unlock()
		defer func() {
			current := f.proxy.current()
			f.mu.Lock()
			f.readers--
			f.mu.Unlock()
			if current != f.key {
				f.parkIfIdle() // the player moved on while this was open
			}
		}()
	}
	stop := context.AfterFunc(ctx, func() {
		f.mu.Lock()
		f.cond.Broadcast()
		f.mu.Unlock()
	})
	defer stop()

	// The size is needed to answer a range request properly.
	f.mu.Lock()
	for f.size < 0 && f.err == nil && !f.done && ctx.Err() == nil {
		f.cond.Wait()
	}
	size, err, contentType := f.size, f.err, f.contentType
	f.mu.Unlock()
	if err != nil || size < 0 {
		http.Error(w, "the add-on could not deliver this song", http.StatusBadGateway)
		return
	}
	start, end, ranged, ok := parseRange(r.Header.Get("Range"), size)
	if !ok {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
		http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	if ranged {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	if r.Method == http.MethodHead {
		return
	}
	buf := make([]byte, 64<<10)
	for pos := start; pos <= end; {
		avail, err := f.waitFor(ctx, pos, playing)
		if err != nil {
			return // ends the response early; ffmpeg reconnects
		}
		n := min(avail, end-pos+1, int64(len(buf)))
		read, err := f.data.ReadAt(buf[:n], pos)
		if read > 0 {
			if _, werr := w.Write(buf[:read]); werr != nil {
				return
			}
			if fl, ok := w.(http.Flusher); ok && read < len(buf) {
				fl.Flush()
			}
			pos += int64(read)
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return
		}
	}
}

// parseRange reads a single "bytes=a-b", "bytes=a-" or "bytes=-n" range.
func parseRange(header string, size int64) (start, end int64, ranged, ok bool) {
	if header == "" {
		return 0, size - 1, false, size > 0
	}
	spec, found := strings.CutPrefix(strings.TrimSpace(header), "bytes=")
	if !found || strings.Contains(spec, ",") {
		return 0, size - 1, false, size > 0
	}
	a, b, _ := strings.Cut(spec, "-")
	switch {
	case a == "" && b != "":
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, true, false
		}
		start, end = max(size-n, 0), size-1
	default:
		s, err := strconv.ParseInt(a, 10, 64)
		if err != nil || s < 0 || s >= size {
			return 0, 0, true, false
		}
		start, end = s, size-1
		if b != "" {
			e, err := strconv.ParseInt(b, 10, 64)
			if err != nil || e < s {
				return 0, 0, true, false
			}
			end = min(e, size-1)
		}
	}
	return start, end, true, true
}

// contentRange reads "bytes a-b/total": the first byte and the total size
// (0 when unknown).
func contentRange(header string) (start, total int64) {
	spec, _ := strings.CutPrefix(strings.TrimSpace(header), "bytes ")
	span, size, found := strings.Cut(spec, "/")
	a, _, _ := strings.Cut(span, "-")
	start, err := strconv.ParseInt(strings.TrimSpace(a), 10, 64)
	if err != nil {
		start = -1
	}
	if found && size != "*" {
		total, _ = strconv.ParseInt(strings.TrimSpace(size), 10, 64)
	}
	return start, total
}
