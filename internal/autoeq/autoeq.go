// Package autoeq loads the public AutoEq profile index, searches it locally
// and converts a parametric EQ text file into the ten bands used by Echo's
// equaliser. No account or API key is involved.
package autoeq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	indexURL    = "https://raw.githubusercontent.com/jaakkopasanen/AutoEq/master/results/INDEX.md"
	rawBase     = "https://raw.githubusercontent.com/jaakkopasanen/AutoEq/master/results/"
	cacheName   = "autoeq-index.json"
	cacheTTL    = 7 * 24 * time.Hour
	bandCount   = 10
	maxGainDB   = 12.0
	httpTimeout = 25 * time.Second
)

// EQFrequencies are the ten bands of the desktop equaliser.
var EQFrequencies = []float64{31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000}

var (
	indexLine = regexp.MustCompile(`^- \[(.*?)\]\(\./(.+)\) by (.*?)(?: on (.*))?$`)
	gainLine  = regexp.MustCompile(`(?i)Gain\s*([-+]?\d+(?:\.\d+)?)\s*dB`)
	fcLine    = regexp.MustCompile(`(?i)Fc\s*(\d+(?:\.\d+)?)\s*Hz`)
)

// Profile is one AutoEq measurement in the index.
type Profile struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Author string `json:"author"`
	Target string `json:"target,omitempty"`
	Source string `json:"source,omitempty"`
	RawURL string `json:"rawUrl"`
}

type cache struct {
	UpdatedAt time.Time `json:"updatedAt"`
	Profiles  []Profile `json:"profiles"`
}

// Preset is a named set of ten gains in dB.
type Preset struct {
	Name  string    `json:"name"`
	Gains []float64 `json:"gains"`
}

// Presets are the musically tuned Axion curves from the Android app.
func Presets() []Preset {
	return []Preset{
		{"Flat", []float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}},
		{"Bass Boost", []float64{6, 5, 4, 2, 0, 0, 0, 0, 0, 0}},
		{"Vocal", []float64{-2, -1, 0, 2, 4, 5, 4, 2, 0, -1}},
		{"Electronic", []float64{4, 3, 0, -1, 0, 2, 3, 3, 2, 1}},
		{"Acoustic", []float64{-1, 0, 1, 2, 2, 1, 1, 2, 2, 1}},
	}
}

// ParseIndex turns AutoEq's markdown INDEX.md into profiles.
func ParseIndex(markdown string) []Profile {
	profiles := make([]Profile, 0, 512)
	for _, line := range strings.Split(markdown, "\n") {
		line = strings.TrimSpace(line)
		match := indexLine.FindStringSubmatch(line)
		if match == nil || match[1] == "" || match[2] == "" {
			continue
		}
		name, path, author, target := match[1], match[2], match[3], match[4]
		source := path
		if slash := strings.IndexByte(path, '/'); slash >= 0 {
			source = path[:slash]
		}
		source = strings.ReplaceAll(source, "%20", " ")
		// AutoEq names the file "<profile> ParametricEQ.txt", not simply
		// ParametricEQ.txt. Using the bare name caused HTTP 404 on apply.
		fileName := url.PathEscape(name) + "%20ParametricEQ.txt"
		profiles = append(profiles, Profile{
			Name: name, Path: path, Author: author, Target: target,
			Source: source, RawURL: rawBase + path + "/" + fileName,
		})
	}
	return profiles
}

// ParseProfile converts a parametric EQ text file into ten clamped gains.
func ParseProfile(text string) []float64 {
	gains := make([]float64, bandCount)
	for _, line := range strings.Split(text, "\n") {
		gainMatch := gainLine.FindStringSubmatch(line)
		frequencyMatch := fcLine.FindStringSubmatch(line)
		if gainMatch == nil || frequencyMatch == nil {
			continue
		}
		gain, err := strconv.ParseFloat(gainMatch[1], 64)
		if err != nil {
			continue
		}
		frequency, err := strconv.ParseFloat(frequencyMatch[1], 64)
		if err != nil {
			continue
		}
		best, distance := 0, math.Abs(EQFrequencies[0]-frequency)
		for i := 1; i < bandCount; i++ {
			if d := math.Abs(EQFrequencies[i] - frequency); d < distance {
				best, distance = i, d
			}
		}
		gain = math.Max(-maxGainDB, math.Min(maxGainDB, gain))
		gains[best] = gain
	}
	return gains
}

// Service caches the index on disk for a week and searches it locally.
type Service struct {
	root     string
	client   *http.Client
	mu       sync.RWMutex
	profiles []Profile
}

func New(root string) *Service {
	return &Service{root: root, client: &http.Client{Timeout: httpTimeout}}
}

func (s *Service) cachePath() string { return filepath.Join(s.root, cacheName) }

// Load reads a fresh cache or downloads the index. Older caches are replaced.
func (s *Service) Load(ctx context.Context, force bool) ([]Profile, error) {
	s.mu.RLock()
	loaded := len(s.profiles) > 0
	s.mu.RUnlock()
	if loaded && !force {
		return s.Search("", 0), nil
	}
	if !force {
		if data, err := os.ReadFile(s.cachePath()); err == nil {
			var cached cache
			if json.Unmarshal(data, &cached) == nil && time.Since(cached.UpdatedAt) < cacheTTL && len(cached.Profiles) > 0 {
				s.mu.Lock()
				s.profiles = cached.Profiles
				s.mu.Unlock()
				return s.Search("", 0), nil
			}
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, indexURL, nil)
	if err != nil {
		return nil, err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("autoeq: index HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	profiles := ParseIndex(string(body))
	if len(profiles) == 0 {
		return nil, errors.New("autoeq: index contains no profiles")
	}
	s.mu.Lock()
	s.profiles = profiles
	s.mu.Unlock()
	if s.root != "" {
		_ = os.MkdirAll(s.root, 0o755)
		data, _ := json.Marshal(cache{UpdatedAt: time.Now(), Profiles: profiles})
		tmp := s.cachePath() + ".part"
		if os.WriteFile(tmp, data, 0o644) == nil {
			_ = os.Rename(tmp, s.cachePath())
		}
	}
	return s.Search("", 0), nil
}

// Search matches name, author and source case-insensitively. An empty query
// returns the whole index. A non-positive limit means no limit.
func (s *Service) Search(query string, limit int) []Profile {
	query = strings.ToLower(strings.TrimSpace(query))
	s.mu.RLock()
	result := make([]Profile, 0, len(s.profiles))
	for _, profile := range s.profiles {
		if query != "" && !strings.Contains(strings.ToLower(profile.Name), query) &&
			!strings.Contains(strings.ToLower(profile.Author), query) &&
			!strings.Contains(strings.ToLower(profile.Source), query) {
			continue
		}
		result = append(result, profile)
	}
	s.mu.RUnlock()
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

// FetchGains downloads and converts a profile. An all-zero result is an error.
func (s *Service) FetchGains(ctx context.Context, profile Profile) ([]float64, error) {
	if profile.Path == "" {
		return nil, errors.New("autoeq: profile has no path")
	}
	urls := []string{profile.RawURL, rawBase + profile.Path + "/ParametricEQ.txt"}
	for _, address := range urls {
		if address == "" {
			continue
		}
		body, status, err := s.fetchText(ctx, address)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			continue
		}
		return gainsFromText(body)
	}
	// Older measurements name the file differently; ask GitHub which file
	// actually exists in the profile directory instead of guessing more names.
	api := "https://api.github.com/repos/jaakkopasanen/AutoEq/contents/results/" + profile.Path
	body, status, err := s.fetchText(ctx, api)
	if err != nil || status != http.StatusOK {
		return nil, fmt.Errorf("autoeq: profile HTTP %d", status)
	}
	var files []struct {
		Name        string `json:"name"`
		DownloadURL string `json:"download_url"`
	}
	if err := json.Unmarshal([]byte(body), &files); err != nil {
		return nil, err
	}
	for _, file := range files {
		if !strings.Contains(file.Name, "ParametricEQ") || !strings.HasSuffix(file.Name, ".txt") {
			continue
		}
		text, status, err := s.fetchText(ctx, file.DownloadURL)
		if err == nil && status == http.StatusOK {
			return gainsFromText(text)
		}
	}
	return nil, errors.New("autoeq: no parametric EQ file for this profile")
}

func gainsFromText(text string) ([]float64, error) {
	gains := ParseProfile(text)
	nonZero := false
	for _, gain := range gains {
		if gain != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		return nil, errors.New("autoeq: profile has no gains")
	}
	return gains, nil
}

func (s *Service) fetchText(ctx context.Context, address string) (string, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", 0, err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return "", 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return "", response.StatusCode, nil
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return string(data), response.StatusCode, err
}
