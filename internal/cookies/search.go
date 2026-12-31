package cookies

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Search is a WebKit browser for macOS. Unlike the Chromium and Firefox
// sign-in windows, it cannot be started with a throwaway profile and remote
// debugging: the sign-in has to happen in the user's own Search browser and
// the session is then read from Search's binarycookies store.
const searchBundleID = "com.officecommun.search"

const searchCookiesRelativePath = "Library/HTTPStorages/com.officecommun.search.binarycookies"

const macAbsoluteEpochUnix = 978307200 // 2001-01-01T00:00:00Z

var errBadBinaryCookies = errors.New("the cookie file is not in the binarycookies format")

func searchCookiePath() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, searchCookiesRelativePath)
}

func searchSource() (Source, bool) {
	store := searchCookiePath()
	if store == "" {
		return Source{}, false
	}
	if _, err := os.Stat(store); err != nil {
		return Source{}, false
	}
	return Source{"Search", func(ctx context.Context) (string, error) {
		return firstSession(ctx, "Search", []string{store}, func(context.Context, string) (string, error) {
			return searchStoreHeader(store)
		})
	}}, true
}

type binaryCookie struct {
	domain  string
	name    string
	value   string
	expires time.Time
	session bool
}

func searchStoreHeader(store string) (string, error) {
	data, err := os.ReadFile(store)
	if err != nil {
		return "", err
	}
	all, err := parseBinaryCookies(data)
	if err != nil {
		return "", err
	}
	now := time.Now()
	converted := make([]devtoolsCookie, 0, len(all))
	for _, c := range all {
		expires := 0.0
		if !c.session {
			expires = float64(c.expires.Unix())
		}
		converted = append(converted, devtoolsCookie{Name: c.name, Value: c.value, Domain: c.domain, Expires: expires})
	}
	return youtubeHeader(converted, now), nil
}

func parseBinaryCookies(data []byte) ([]binaryCookie, error) {
	if len(data) < 8 || string(data[:4]) != "cook" {
		return nil, errBadBinaryCookies
	}
	pages := int(binary.BigEndian.Uint32(data[4:8]))
	if pages < 0 || pages > (len(data)-8)/4 {
		return nil, errBadBinaryCookies
	}
	offset := 8 + 4*pages
	out := make([]binaryCookie, 0)
	for p := range pages {
		size := int(binary.BigEndian.Uint32(data[8+4*p : 12+4*p]))
		if size < 8 || size > len(data)-offset {
			return nil, errBadBinaryCookies
		}
		page := data[offset : offset+size]
		offset += size
		count := int(binary.LittleEndian.Uint32(page[4:8]))
		if count < 0 || count > (size-8)/4 {
			return nil, errBadBinaryCookies
		}
		for i := range count {
			at := int(binary.LittleEndian.Uint32(page[8+4*i : 12+4*i]))
			if at < 0 || size-at < 64 {
				return nil, errBadBinaryCookies
			}
			record := page[at:]
			recordSize := int(binary.LittleEndian.Uint32(record[0:4]))
			if recordSize < 64 || recordSize > len(record) {
				return nil, errBadBinaryCookies
			}
			record = record[:recordSize]
			urlOffset := int(binary.LittleEndian.Uint32(record[16:20]))
			nameOffset := int(binary.LittleEndian.Uint32(record[20:24]))
			valueOffset := int(binary.LittleEndian.Uint32(record[28:32]))
			expiresAt := math.Float64frombits(binary.LittleEndian.Uint64(record[40:48]))
			domain, okDomain := binaryCookieString(record, urlOffset)
			name, okName := binaryCookieString(record, nameOffset)
			value, okValue := binaryCookieString(record, valueOffset)
			if !okDomain || !okName || !okValue {
				return nil, errBadBinaryCookies
			}
			c := binaryCookie{domain: domain, name: name, value: value, session: true}
			if expiresAt > 0 && !math.IsNaN(expiresAt) && !math.IsInf(expiresAt, 0) && expiresAt < 1e12 {
				c.expires = time.Unix(macAbsoluteEpochUnix+int64(expiresAt), 0)
				c.session = false
			}
			out = append(out, c)
		}
	}
	return out, nil
}

func binaryCookieString(record []byte, offset int) (string, bool) {
	if offset < 0 || offset >= len(record) {
		return "", false
	}
	end := bytes.IndexByte(record[offset:], 0)
	if end < 0 {
		return "", false
	}
	return string(record[offset : offset+end]), true
}

func searchWindowSignIn(ctx context.Context, options WindowOptions) (string, error) {
	store := options.searchStore
	if store == "" {
		store = searchCookiePath()
	}
	if store == "" {
		return "", errors.New("Search's cookie file was not found")
	}
	ctx, cancel := context.WithTimeout(ctx, SignInTimeout)
	defer cancel()
	url := options.URL
	if url == "" {
		url = signInURL
	}
	if err := openSearch(ctx, url); err != nil {
		return "", err
	}
	read := func(context.Context) (string, error) {
		header, err := searchStoreHeader(store)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, errBadBinaryCookies) {
			// The file may be missing yet or caught part-way through a
			// rewrite by Search; try again on the next poll.
			return "", nil
		}
		if err != nil {
			return "", err
		}
		return header, nil
	}
	return waitSignIn(ctx, read, options, nil)
}

func openSearch(ctx context.Context, url string) error {
	cmd := hostCommand(ctx, "open", "-a", "Search", url)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if message := strings.TrimSpace(string(out)); message != "" {
		return fmt.Errorf("open the sign-in page in Search: %w: %s", err, message)
	}
	return fmt.Errorf("open the sign-in page in Search: %w", err)
}
