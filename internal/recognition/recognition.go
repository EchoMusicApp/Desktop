// Package recognition implements Echo Find: an offline Shazam-like landmark
// index over the user's own music. A short microphone recording is decoded to
// 16 kHz mono PCM with the bundled ffmpeg, reduced to spectral landmarks and
// matched against the indexed library with a Jaccard score.
//
// There is no external service, no model and no API key. It can only identify
// songs that were previously indexed locally.
package recognition

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/proc"
)

const (
	sampleRate   = 16000
	recordSecond = 8
	frameSize    = 1024
	hopSize      = 512
	indexFile    = "recognition-index.json"
	historyFile  = "recognition-history.json"
	decodeSecond = 25
)

var (
	dshowPattern = regexp.MustCompile(`"([^"]+)"\s*\(audio`)
	audioExts    = map[string]bool{
		".mp3": true, ".m4a": true, ".aac": true, ".flac": true,
		".wav": true, ".ogg": true, ".opus": true,
	}
)

// Hit is a match returned by Recognize.
type Hit struct {
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Score  float64 `json:"score"`
	Path   string  `json:"path"`
}

// Entry is one indexed song and its landmark hashes.
type Entry struct {
	Path   string   `json:"path"`
	Title  string   `json:"title"`
	Artist string   `json:"artist"`
	Hashes []uint32 `json:"hashes"`
}

// HistoryEntry records a successful recognition.
type HistoryEntry struct {
	Title      string  `json:"title"`
	Artist     string  `json:"artist"`
	Score      float64 `json:"score"`
	Path       string  `json:"path"`
	Recognized string  `json:"recognizedAt"`
}

// Service owns the index and the recognition history.
type Service struct {
	root    string
	mu      sync.RWMutex
	index   map[string]Entry
	history []HistoryEntry
	// capture can be replaced in tests with a recorded PCM sample.
	capture func(context.Context) ([]byte, error)
}

// New opens the index in root, creating it if needed.
func New(root string) *Service {
	s := &Service{root: root, index: make(map[string]Entry)}
	s.load()
	return s
}

func (s *Service) load() {
	if s.root == "" {
		return
	}
	if data, err := os.ReadFile(filepath.Join(s.root, indexFile)); err == nil {
		var entries []Entry
		if json.Unmarshal(data, &entries) == nil {
			for _, entry := range entries {
				s.index[entry.Path] = entry
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(s.root, historyFile)); err == nil {
		_ = json.Unmarshal(data, &s.history)
	}
}

func (s *Service) saveLocked(name string, value any) error {
	if s.root == "" {
		return nil
	}
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.root, name)
	tmp := path + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Count is the number of indexed songs.
func (s *Service) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.index)
}

// History returns the most recent recognitions first.
func (s *Service) History() []HistoryEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]HistoryEntry, len(s.history))
	copy(result, s.history)
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	return result
}

// Fingerprint reduces 16 kHz mono s16le PCM to spectral landmarks. The top
// six bins of every 1024-sample frame are paired inside 0.64 second buckets.
func Fingerprint(pcm []byte) map[uint32]struct{} {
	result := make(map[uint32]struct{})
	samples := len(pcm) / 2
	if samples < frameSize*8 {
		return result
	}
	for start := 0; start+frameSize <= samples; start += hopSize {
		re := make([]float64, frameSize)
		im := make([]float64, frameSize)
		for i := 0; i < frameSize; i++ {
			re[i] = float64(int16(binary.LittleEndian.Uint16(pcm[(start+i)*2:]))) / 32768.0
		}
		fft(re, im)
		magnitudes := make([]float64, frameSize/2)
		for i := 1; i < frameSize/2; i++ {
			magnitudes[i] = re[i]*re[i] + im[i]*im[i]
		}
		top := make([]int, 0, 6)
		for i := 8; i < frameSize/2; i++ {
			insertAt := len(top)
			for j, bin := range top {
				if magnitudes[i] > magnitudes[bin] {
					insertAt = j
					break
				}
			}
			// Keep the six strongest bins seen so far. The Flutter original
			// only inserted when it found a stronger bin *already in* top,
			// so its list stayed empty; this port fixes that bug.
			if insertAt >= 6 {
				continue
			}
			top = append(top, 0)
			copy(top[insertAt+1:], top[insertAt:])
			top[insertAt] = i
			if len(top) > 6 {
				top = top[:6]
			}
		}
		bucket := uint32((start / hopSize) / 20)
		for i, a := range top {
			for _, b := range top[i+1:] {
				pair := uint32(a)<<8 | uint32(b)
				result[(pair<<8)|(bucket&0xff)] = struct{}{}
			}
		}
	}
	return result
}

func score(a, b map[uint32]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	small, large := a, b
	if len(small) > len(large) {
		small, large = large, small
	}
	shared := 0
	for hash := range small {
		if _, ok := large[hash]; ok {
			shared++
		}
	}
	return float64(shared) / float64(len(a)+len(b)-shared)
}

func isAudioFile(name string) bool {
	return audioExts[strings.ToLower(filepath.Ext(name))]
}

// parseName reads "Artist - Title" from a file name, as the Flutter scanner
// does. It returns the whole stem as the title when there is no separator.
func parseName(name string) (title, artist string) {
	stem := strings.TrimSpace(strings.TrimSuffix(name, filepath.Ext(name)))
	parts := strings.SplitN(stem, " - ", 2)
	if len(parts) == 2 {
		return strings.TrimSpace(parts[1]), strings.TrimSpace(parts[0])
	}
	return stem, ""
}

// decodeFile renders the first seconds of a file to 16 kHz mono s16le PCM.
func (s *Service) decodeFile(ctx context.Context, path string, seconds int) ([]byte, error) {
	ffmpeg, err := proc.Tool("ffmpeg")
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "echo_rec_dec_")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "sample.pcm")
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", path, "-t", fmt.Sprint(seconds),
		"-ac", "1", "-ar", fmt.Sprint(sampleRate), "-f", "s16le", out,
	}
	if output, err := proc.Command(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("decode %s: %w: %s", filepath.Base(path), err, strings.TrimSpace(string(output)))
	}
	return os.ReadFile(out)
}

// IndexLibrary scans dir recursively and fingerprints every audio file.
func (s *Service) IndexLibrary(ctx context.Context, dir string, progress func(done, total int)) (int, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && isAudioFile(d.Name()) {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	sort.Strings(paths)
	entries := make([]Entry, 0, len(paths))
	for i, path := range paths {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if pcm, err := s.decodeFile(ctx, path, decodeSecond); err == nil {
			hashes := Fingerprint(pcm)
			if len(hashes) > 0 {
				title, artist := parseName(filepath.Base(path))
				hashesList := make([]uint32, 0, len(hashes))
				for hash := range hashes {
					hashesList = append(hashesList, hash)
				}
				sort.Slice(hashesList, func(i, j int) bool { return hashesList[i] < hashesList[j] })
				entries = append(entries, Entry{Path: path, Title: title, Artist: artist, Hashes: hashesList})
			}
		} else {
			log.Printf("recognition: skip %s: %v", path, err)
		}
		if progress != nil {
			progress(i+1, len(paths))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entry := range entries {
		s.index[entry.Path] = entry
	}
	if err := s.saveLocked(indexFile, s.indexEntriesLocked()); err != nil {
		return len(s.index), err
	}
	return len(s.index), nil
}

func (s *Service) indexEntriesLocked() []Entry {
	entries := make([]Entry, 0, len(s.index))
	for _, entry := range s.index {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries
}

func (s *Service) captureAudio(ctx context.Context) ([]byte, error) {
	ffmpeg, err := proc.Tool("ffmpeg")
	if err != nil {
		return nil, err
	}
	input := "-f alsa -i default"
	switch runtime.GOOS {
	case "windows":
		device := findMicrophone(ctx, ffmpeg)
		if device == "" {
			return nil, errors.New("recognition: no microphone found; connect one and try again")
		}
		input = "-f dshow -i audio=" + device
	case "darwin":
		input = "-f avfoundation -i :0"
	}
	dir, err := os.MkdirTemp("", "echo_rec_")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "mic.pcm")
	args := append([]string{"-hide_banner", "-loglevel", "error"}, strings.Fields(input)...)
	args = append(args, "-t", fmt.Sprint(recordSecond), "-ac", "1", "-ar", fmt.Sprint(sampleRate), "-f", "s16le", out)
	if output, err := proc.Command(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("recording: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return os.ReadFile(out)
}

func findMicrophone(ctx context.Context, ffmpeg string) string {
	out, err := proc.Command(ctx, ffmpeg, "-hide_banner", "-f", "dshow", "-list_devices", "true", "-i", "dummy").CombinedOutput()
	if err != nil {
		return ""
	}
	match := dshowPattern.FindSubmatch(out)
	if len(match) < 2 {
		return ""
	}
	return string(match[1])
}

// Recognize records the microphone and matches it against the index.
func (s *Service) Recognize(ctx context.Context) (*Hit, error) {
	s.mu.RLock()
	if len(s.index) == 0 {
		s.mu.RUnlock()
		return nil, errors.New("recognition: index your music library first")
	}
	s.mu.RUnlock()
	capture := s.capture
	if capture == nil {
		capture = s.captureAudio
	}
	pcm, err := capture(ctx)
	if err != nil {
		return nil, err
	}
	return s.match(pcm)
}

func (s *Service) match(pcm []byte) (*Hit, error) {
	query := Fingerprint(pcm)
	if len(query) == 0 {
		return nil, errors.New("recognition: the recording is too short")
	}
	s.mu.RLock()
	var best *Hit
	for _, entry := range s.index {
		hashes := make(map[uint32]struct{}, len(entry.Hashes))
		for _, hash := range entry.Hashes {
			hashes[hash] = struct{}{}
		}
		value := score(query, hashes)
		if value <= 0 || (best != nil && value <= best.Score) {
			continue
		}
		best = &Hit{Title: entry.Title, Artist: entry.Artist, Score: value, Path: entry.Path}
	}
	s.mu.RUnlock()
	if best == nil {
		return nil, nil
	}
	s.mu.Lock()
	s.history = append(s.history, HistoryEntry{
		Title: best.Title, Artist: best.Artist, Score: best.Score,
		Path: best.Path, Recognized: time.Now().UTC().Format(time.RFC3339),
	})
	_ = s.saveLocked(historyFile, s.history)
	s.mu.Unlock()
	return best, nil
}

// DefaultLibraryDir is the folder indexed when the user does not pick one.
func DefaultLibraryDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		if runtime.GOOS == "windows" {
			path := filepath.Join(home, "Music")
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				return path
			}
		}
		return home
	}
	return os.TempDir()
}

// CleanName is exposed for the UI and tests.
func CleanName(name string) (title, artist string) { return parseName(name) }

// IsAudioFile reports whether a file name has a supported extension.
func IsAudioFile(name string) bool { return isAudioFile(name) }
