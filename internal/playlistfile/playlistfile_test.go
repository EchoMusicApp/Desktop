package playlistfile

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name, file, data string
		want             []Song
		err              error
	}{
		{"m3u", "a.m3u8", "#EXTM3U\r\n#EXTINF:215,Ada Vale;Kite - Slow Tide - Live\r\nmusic/01.mp3\r\n#EXTINF:1,Solo\r\nhttps://music.youtube.com/watch?v=abcdefghijk&list=x\r\n#EXTINF:3,Last - One",
			[]Song{{Title: "Slow Tide - Live", Artist: "Ada Vale, Kite"}, {Title: "Solo", VideoID: "abcdefghijk"}, {Title: "One", Artist: "Last"}}, nil},
		{"plain m3u", "b.m3u", `C:\Music\Low Sun.flac` + "\nhttps://youtu.be/abcdefghijk\n", []Song{{Title: "Low Sun"}, {VideoID: "abcdefghijk"}}, nil},
		{"spotify export", "c.csv", "\ufeffTrack URI,Track Name,Artist Name(s)\nspotify:x,\"Hold, on\",\"Ada; Kite\"\n,,\n", []Song{{Title: "Hold, on", Artist: "Ada, Kite"}}, nil},
		{"semicolons", "d.csv", "Title;Artist\nLow Sun;Sela\n", []Song{{Title: "Low Sun", Artist: "Sela"}}, nil},
		{"wrong columns", "e.csv", "a,b\n1,2\n", nil, ErrNoColumns},
		{"empty", "f.csv", "", nil, ErrNoSongs},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, _, err := Parse(test.file, []byte(test.data))
			if !errors.Is(err, test.err) || !slices.Equal(got, test.want) {
				t.Errorf("Parse = %+v, %v; want %+v, %v", got, err, test.want, test.err)
			}
		})
	}
}

func TestParseReportsWhatItLeavesOut(t *testing.T) {
	got, more, err := Parse("x.csv", []byte("title\n"+strings.Repeat("a\n", MaxSongs+7)))
	if err != nil || len(got) != MaxSongs || more != 7 {
		t.Errorf("Parse kept %d, left out %d, %v", len(got), more, err)
	}
}
