// Package playlistfile reads the songs named in M3U and CSV playlists.
package playlistfile

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// MaxSongs keeps an import within what one YouTube Music playlist and a patient listener can take.
const MaxSongs = 500

type Song struct {
	Title, Artist string
	VideoID       string
}

func (s Song) Query() string { return strings.TrimSpace(s.Title + " " + s.Artist) }

var (
	ErrNoSongs   = errors.New("no songs found in this file")
	ErrNoColumns = errors.New("this CSV needs a column named Title or Track Name")
)

var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// Parse reads data as M3U when it looks like one, and as CSV otherwise. more is how many songs were left out.
func Parse(name string, data []byte) (songs []Song, more int, err error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".m3u") || strings.HasSuffix(lower, ".m3u8") || bytes.HasPrefix(data, []byte("#EXTM3U")) {
		songs = parseM3U(string(data))
	} else if songs, err = parseCSV(data); err != nil {
		return nil, 0, err
	}
	if len(songs) == 0 {
		return nil, 0, ErrNoSongs
	}
	if len(songs) > MaxSongs {
		more = len(songs) - MaxSongs
		songs = songs[:MaxSongs]
	}
	return songs, more, nil
}

func parseM3U(text string) []Song {
	var songs []Song
	var named *Song
	flush := func() {
		if named != nil {
			songs = append(songs, *named)
			named = nil
		}
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if info, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			flush()
			_, label, _ := strings.Cut(info, ",")
			if label = strings.TrimSpace(label); label == "" {
				continue
			}
			song := Song{Title: label}
			if artist, title, ok := strings.Cut(label, " - "); ok {
				song.Artist, song.Title = strings.ReplaceAll(strings.TrimSpace(artist), ";", ", "), strings.TrimSpace(title)
			}
			named = &song
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id := videoFrom(line)
		switch {
		case named != nil:
			named.VideoID = id
			flush()
		case id != "":
			songs = append(songs, Song{VideoID: id})
		default:
			if title := fileTitle(line); title != "" {
				songs = append(songs, Song{Title: title})
			}
		}
	}
	flush()
	return songs
}

func fileTitle(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		path = path[i+1:]
	}
	if i := strings.LastIndex(path, "."); i > 0 {
		path = path[:i]
	}
	return strings.TrimSpace(path)
}

func parseCSV(data []byte) ([]Song, error) {
	header, _, _ := bytes.Cut(data, []byte("\n"))
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord, reader.LazyQuotes = -1, true
	for _, comma := range []rune{';', '\t'} {
		if bytes.Count(header, []byte(string(comma))) > bytes.Count(header, []byte(string(reader.Comma))) {
			reader.Comma = comma
		}
	}
	names, err := reader.Read()
	if err != nil {
		return nil, ErrNoSongs
	}
	for i := range names {
		names[i] = strings.ToLower(strings.TrimSpace(names[i]))
	}
	column := func(wanted ...string) int {
		for _, name := range wanted {
			if i := slices.Index(names, name); i >= 0 {
				return i
			}
		}
		return -1
	}
	title := column("track name", "title", "song title", "song", "track", "name")
	artist := column("artist name(s)", "artist name", "artists", "artist")
	id := column("video id", "videoid", "youtube id", "mediaid", "url", "link")
	if title < 0 && id < 0 {
		return nil, ErrNoColumns
	}
	at := func(record []string, i int) string {
		if i < 0 || i >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[i])
	}
	var songs []Song
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return songs, nil
		}
		if err != nil {
			return nil, err
		}
		song := Song{Title: at(record, title), Artist: strings.ReplaceAll(at(record, artist), ";", ","), VideoID: videoFrom(at(record, id))}
		if song.Title != "" || song.VideoID != "" {
			songs = append(songs, song)
		}
	}
}

func videoFrom(text string) string {
	if videoID.MatchString(text) {
		return text
	}
	u, err := url.Parse(text)
	if err != nil {
		return ""
	}
	id := ""
	switch host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."); host {
	case "youtube.com", "m.youtube.com", "music.youtube.com":
		id = u.Query().Get("v")
	case "youtu.be":
		id = strings.Trim(u.Path, "/")
	}
	if !videoID.MatchString(id) {
		return ""
	}
	return id
}
