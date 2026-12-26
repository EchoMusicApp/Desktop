package cookies

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type testBinaryCookie struct {
	domain  string
	name    string
	path    string
	value   string
	expires float64
}

func binaryCookiesFile(cookies []testBinaryCookie) []byte {
	type page struct {
		records [][]byte
	}
	pages := []page{{}}
	const perPage = 8
	for _, c := range cookies {
		record := make([]byte, 64)
		binary.LittleEndian.PutUint32(record[8:12], 0x211)
		urlOffset := len(record)
		record = append(record, c.domain...)
		record = append(record, 0)
		nameOffset := len(record)
		record = append(record, c.name...)
		record = append(record, 0)
		pathOffset := len(record)
		record = append(record, c.path...)
		record = append(record, 0)
		valueOffset := len(record)
		record = append(record, c.value...)
		record = append(record, 0)
		binary.LittleEndian.PutUint32(record[0:4], uint32(len(record)))
		binary.LittleEndian.PutUint32(record[16:20], uint32(urlOffset))
		binary.LittleEndian.PutUint32(record[20:24], uint32(nameOffset))
		binary.LittleEndian.PutUint32(record[24:28], uint32(pathOffset))
		binary.LittleEndian.PutUint32(record[28:32], uint32(valueOffset))
		binary.LittleEndian.PutUint64(record[40:48], math.Float64bits(c.expires))
		if len(pages[len(pages)-1].records) == perPage {
			pages = append(pages, page{})
		}
		pages[len(pages)-1].records = append(pages[len(pages)-1].records, record)
	}
	encoded := make([][]byte, 0, len(pages))
	for _, p := range pages {
		headerLen := 8 + 4*len(p.records)
		pageSize := headerLen
		for _, r := range p.records {
			pageSize += len(r)
		}
		buf := make([]byte, pageSize)
		binary.LittleEndian.PutUint32(buf[0:4], 0x100)
		binary.LittleEndian.PutUint32(buf[4:8], uint32(len(p.records)))
		offset := headerLen
		for i, r := range p.records {
			binary.LittleEndian.PutUint32(buf[8+4*i:12+4*i], uint32(offset))
			copy(buf[offset:], r)
			offset += len(r)
		}
		encoded = append(encoded, buf)
	}
	out := []byte("cook")
	out = binary.BigEndian.AppendUint32(out, uint32(len(encoded)))
	for _, p := range encoded {
		out = binary.BigEndian.AppendUint32(out, uint32(len(p)))
	}
	for _, p := range encoded {
		out = append(out, p...)
	}
	return out
}

func testMacExpiry(secondsFromNow int) float64 {
	return float64(time.Now().Unix() + int64(secondsFromNow) - macAbsoluteEpochUnix)
}

func TestParseBinaryCookiesReadsYouTubeSession(t *testing.T) {
	data := binaryCookiesFile([]testBinaryCookie{
		{domain: ".example.com", name: "SAPISID", path: "/", value: "wrong-site", expires: testMacExpiry(3600)},
		{domain: ".youtube.com", name: "SAPISID", path: "/", value: "sapisid", expires: testMacExpiry(3600)},
		{domain: ".youtube.com", name: "SID", path: "/", value: "session", expires: 0},
		{domain: ".youtube.com", name: "OLD", path: "/", value: "expired", expires: testMacExpiry(-3600)},
		{domain: "music.youtube.com", name: "LOGIN_INFO", path: "/", value: "login", expires: testMacExpiry(3600)},
		{domain: ".google.com", name: "SID", path: "/", value: "google-only", expires: testMacExpiry(3600)},
	})
	all, err := parseBinaryCookies(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 6 {
		t.Fatalf("parsed %d cookies, want 6", len(all))
	}
	store := filepath.Join(t.TempDir(), "store.binarycookies")
	if err := os.WriteFile(store, data, 0o600); err != nil {
		t.Fatal(err)
	}
	header, err := searchStoreHeader(store)
	if err != nil {
		t.Fatal(err)
	}
	if want := "SAPISID=sapisid; SID=session; LOGIN_INFO=login"; header != want {
		t.Errorf("header = %q, want %q", header, want)
	}
}

func TestParseBinaryCookiesRejectsMalformedData(t *testing.T) {
	for _, data := range [][]byte{
		{},
		[]byte("not a cookie store"),
		[]byte("cook\x00\x00\x00\x02\x00\x00\x00\x01"),
		append([]byte("cook\x00\x00\x00\x01\x00\x00\x00\x04"), []byte{0, 0, 0, 0}...),
	} {
		if _, err := parseBinaryCookies(data); err == nil {
			t.Errorf("parseBinaryCookies(%q) succeeded", data)
		}
	}
}

func TestSearchIsAListedImportSourceWhenItsCookieStoreExists(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Search is a macOS browser")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	store := filepath.Join(home, searchCookiesRelativePath)
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		t.Fatal(err)
	}
	data := binaryCookiesFile([]testBinaryCookie{
		{domain: ".youtube.com", name: "SAPISID", path: "/", value: "search-sapisid", expires: testMacExpiry(3600)},
		{domain: ".youtube.com", name: "SID", path: "/", value: "search-sid", expires: 0},
	})
	if err := os.WriteFile(store, data, 0o600); err != nil {
		t.Fatal(err)
	}
	source, ok := Find(Sources(), "Search")
	if !ok {
		t.Fatal("Sources() did not list Search")
	}
	got, err := source.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := "SAPISID=search-sapisid; SID=search-sid"; got != want {
		t.Errorf("Search source read %q, want %q", got, want)
	}
}

func TestSearchSourceWithoutASessionExplainsWhatToDo(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Search is a macOS browser")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	store := filepath.Join(home, searchCookiesRelativePath)
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, binaryCookiesFile([]testBinaryCookie{
		{domain: ".youtube.com", name: "PREF", path: "/", value: "x", expires: 0},
	}), 0o600); err != nil {
		t.Fatal(err)
	}
	source, ok := Find(Sources(), "Search")
	if !ok {
		t.Fatal("Sources() did not list Search")
	}
	if _, err := source.Read(context.Background()); err == nil || !strings.Contains(err.Error(), "Search has no YouTube session") {
		t.Errorf("err = %v, want the Search missing-session hint", err)
	}
}

func TestSearchIsRecognisedAsTheDefaultBrowser(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Search is a macOS browser")
	}
	t.Setenv("HOME", t.TempDir())
	if got := browserKind(searchBundleID); got != "search" {
		t.Errorf("browserKind(%q) = %q, want search", searchBundleID, got)
	}
	found := false
	for _, c := range darwinCandidates(browserTable()) {
		if c.kind != "search" {
			continue
		}
		found = true
		if c.family != searchFamily || c.desktopID != searchBundleID {
			t.Errorf("Search candidate = %+v, want searchFamily with desktopID %s", c, searchBundleID)
		}
		if !strings.HasSuffix(c.path, filepath.Join("Search.app", "Contents", "MacOS", "Search")) {
			t.Errorf("Search candidate path = %s", c.path)
		}
	}
	if !found {
		t.Fatal("darwinCandidates has no Search candidate")
	}
	first := preferring(browserCandidates(), searchBundleID, browserKind(searchBundleID))[0]
	if first.kind != "search" {
		t.Errorf("default Search browser ordered %s first, want search", first.kind)
	}
}

func TestSignInWindowOpensSearchAndReadsItsSession(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	argsFile := filepath.Join(t.TempDir(), "open-args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$MEIRO_SEARCH_OPEN_ARGS\"\n"
	if err := os.WriteFile(filepath.Join(bin, "open"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEIRO_SEARCH_OPEN_ARGS", argsFile)
	store := filepath.Join(t.TempDir(), "search.binarycookies")
	options := WindowOptions{
		Executable:  "/Applications/Search.app/Contents/MacOS/Search",
		family:      searchFamily,
		searchStore: store,
		Poll:        10 * time.Millisecond,
		Settle:      30 * time.Millisecond,
	}
	go func() {
		time.Sleep(60 * time.Millisecond)
		data := binaryCookiesFile([]testBinaryCookie{
			{domain: ".youtube.com", name: "SAPISID", path: "/", value: "opened-in-search", expires: testMacExpiry(3600)},
			{domain: ".youtube.com", name: "SID", path: "/", value: "sid", expires: 0},
		})
		_ = os.WriteFile(store, data, 0o600)
	}()
	got, err := SignInWindow(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	if want := "SAPISID=opened-in-search; SID=sid"; got != want {
		t.Errorf("header = %q, want %q", got, want)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(args)), "\n")
	if len(lines) != 3 || lines[0] != "-a" || lines[1] != "Search" || lines[2] != signInURL {
		t.Errorf("open args = %q, want -a Search %s", lines, signInURL)
	}
	if _, err := os.Stat(store); err != nil {
		t.Errorf("the Search cookie store was removed: %v", err)
	}
}

func TestSignInWindowInSearchStopsWhenCancelled(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(bin, "open"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	options := WindowOptions{
		Executable:  "/Applications/Search.app/Contents/MacOS/Search",
		family:      searchFamily,
		searchStore: filepath.Join(t.TempDir(), "missing.binarycookies"),
		Poll:        10 * time.Millisecond,
		Settle:      time.Hour,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := SignInWindow(ctx, options); err == nil {
		t.Fatal("a cancelled Search sign-in succeeded")
	}
}
