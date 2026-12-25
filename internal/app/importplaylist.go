package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/playlistfile"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

const importWorkers = 4

type importState struct {
	open    bool
	name    string
	songs   []playlistfile.Song
	more    int
	done    int
	found   []youtube.MusicItem
	missing []string
	load    task
	saving  bool
	err     string
}

func (a *app) choosePlaylistFile() {
	filters := []mygo.FileFilter{{Name: "Playlists", Extensions: []string{"m3u", "m3u8", "csv"}}}
	a.pickFile("Choose a playlist file", filters, func(f pickedFile) {
		if f.err != nil {
			a.importing = &importState{open: true, name: "Playlist", err: sentence(f.err)}
			return
		}
		a.importPlaylist(f.name, f.data)
	})
}

func (a *app) importPlaylist(file string, data []byte) {
	if a.importing != nil {
		a.importing.load.stop()
	}
	d := &importState{open: true, name: strings.TrimSuffix(file, filepath.Ext(file))}
	a.importing = d
	songs, more, err := playlistfile.Parse(file, data)
	if err != nil {
		d.err = sentence(err)
		return
	}
	d.songs, d.more = songs, more
	client := a.client()
	startProgress(a, &d.load, noTimeout, func(ctx context.Context, progress func(func())) ([]youtube.MusicItem, error) {
		return findSongs(ctx, client, songs, func() { progress(func() { d.done++ }) })
	}, func(items []youtube.MusicItem, err error) {
		seen := make(map[string]bool)
		for i, item := range items {
			switch {
			case item.VideoID == "":
				d.missing = append(d.missing, songs[i].Query())
			case !seen[item.VideoID]:
				seen[item.VideoID] = true
				d.found = append(d.found, item)
			}
		}
		if len(d.found) == 0 && err != nil {
			d.err = "Could not search YouTube Music: " + firstLine(err.Error())
		}
	})
}

// findSongs keeps the order of songs; one it cannot find has no VideoID. The error is the last one met.
func findSongs(ctx context.Context, client *youtube.Client, songs []playlistfile.Song, step func()) ([]youtube.MusicItem, error) {
	items := make([]youtube.MusicItem, len(songs))
	next := make(chan int)
	var last error
	var mu sync.Mutex
	var workers sync.WaitGroup
	for range importWorkers {
		workers.Go(func() {
			for i := range next {
				item, err := findSong(ctx, client, songs[i])
				if err != nil {
					mu.Lock()
					last = err
					mu.Unlock()
				}
				items[i] = item
				step()
			}
		})
	}
	for i := range songs {
		if ctx.Err() != nil {
			break
		}
		next <- i
	}
	close(next)
	workers.Wait()
	return items, errors.Join(ctx.Err(), last)
}

func findSong(ctx context.Context, client *youtube.Client, song playlistfile.Song) (youtube.MusicItem, error) {
	ctx, cancel := context.WithTimeout(ctx, moreTimeout)
	defer cancel()
	if song.VideoID != "" {
		result, err := client.GetUpNext(ctx, youtube.UpNextOptions{VideoID: song.VideoID})
		if err == nil {
			for _, item := range result.Items {
				if item.VideoID == song.VideoID {
					return item, nil
				}
			}
		}
		if song.Title == "" {
			return youtube.MusicItem{}, err
		}
	}
	song.Title = remastered.ReplaceAllString(song.Title, "")
	for _, params := range []string{youtube.SearchSongsParams, ""} {
		result, err := client.Search(ctx, song.Query(), youtube.SearchOptions{Params: params})
		if err != nil {
			return youtube.MusicItem{}, err
		}
		close := slices.DeleteFunc(slices.Clone(result.Items), func(item youtube.MusicItem) bool { return !isSong(item, song) })
		if best := pickStrictTrackMatch(youtube.MusicItem{Title: song.Title, Artist: song.Artist}, close); best != nil {
			return *best, nil
		}
	}
	return youtube.MusicItem{}, nil
}

var (
	remastered  = regexp.MustCompile(`(?i)\s+-\s+[^-]*\bremaster.*$`)
	artistSplit = regexp.MustCompile(`(?i)\s*(?:[,;&]|\bfeat\.?|\bft\.?)\s*`)
)

func isSong(item youtube.MusicItem, song playlistfile.Song) bool {
	title := stripParenSuffix(song.Title)
	if !item.IsTrack() || title == "" || !strings.Contains(normalizeMatchText(item.Title), title) {
		return false
	}
	credits := normalizeMatchText(item.Artist + " " + item.Artists + " " + item.Title)
	return song.Artist == "" || slices.ContainsFunc(artistSplit.Split(song.Artist, -1), func(name string) bool {
		name = normalizeMatchText(name)
		return name != "" && strings.Contains(credits, name)
	})
}

func (a *app) saveImport() {
	d := a.importing
	if d == nil || d.saving || len(d.found) == 0 {
		return
	}
	client, name, ids := a.client(), d.name, make([]string, len(d.found))
	for i, item := range d.found {
		ids[i] = item.VideoID
	}
	d.saving, d.err = true, ""
	type created struct {
		id  string
		err error
	}
	spawn(a, func() created {
		ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
		defer cancel()
		id, err := client.CreatePlaylist(ctx, name, ids...)
		return created{id, err}
	}, func(r created) {
		d.saving = false
		if r.err != nil {
			d.err = writeFailure(r.err)
			if a.importing != d {
				a.notice = "Could not save “" + name + "”: " + d.err
			}
			return
		}
		a.showPlaylist(r.id, name)
		a.notice = fmt.Sprintf("Saved “%s” with %d songs", name, len(ids))
		if a.importing == d {
			a.importing = nil
		}
	})
}

func (a *app) importDialog(c *ui.Context) {
	d := a.importing
	if d == nil {
		return
	}
	if !d.open {
		d.load.stop()
		a.importing = nil
		return
	}
	sc := m3.Of(c).Scheme
	m3.Dialog(c, &d.open, 520, func() {
		m3.EmphasizedText(c, m3.HeadlineSmall, "Import “"+d.name+"”").MaxLines(2)
		busy := d.load.busy()
		switch {
		case busy:
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				m3.LoadingIndicator(c, 40, false)
				m3.Text(c, m3.BodyMedium, fmt.Sprintf("Finding song %d of %d on YouTube Music.", min(d.done+1, len(d.songs)), len(d.songs))).TextColor(sc.OnSurfaceVariant)
			})
		case len(d.songs) > 0 && d.err == "":
			m3.Text(c, m3.BodyMedium, fmt.Sprintf("Found %d of %d songs. Echo Music picks the closest match, so check the ones you care about.", len(d.found), len(d.songs))).TextColor(sc.OnSurfaceVariant)
		}
		if d.more > 0 {
			m3.Text(c, m3.BodyMedium, fmt.Sprintf("The file has %d more songs. An import takes the first %d.", d.more, playlistfile.MaxSongs)).TextColor(sc.OnSurfaceVariant)
		}
		if len(d.missing) > 0 {
			ui.Column(c).Gap(4).Padding(14, 16).Radius(m3.Medium).Border(1, sc.Hairline()).Children(func() {
				m3.EmphasizedText(c, m3.LabelLarge, "Not found")
				m3.Text(c, m3.BodySmall, strings.Join(d.missing, "\n")).TextColor(sc.OnSurfaceVariant).MaxLines(6)
			})
		}
		if d.err != "" {
			m3.Text(c, m3.BodyMedium, d.err).TextColor(sc.Error).MaxLines(4)
		}
		ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if d.saving {
				m3.LoadingIndicator(c, 40, false)
			}
			if m3.Button(c, m3.ButtonSpec{Label: "Close", Kind: m3.TextOnly, Key: "close-import"}).Clicked() {
				d.open = false
			}
			if a.signedIn() && m3.Button(c, m3.ButtonSpec{Label: "Save as playlist", Kind: m3.Tonal, Disabled: busy || d.saving || len(d.found) == 0, Key: "save-import"}).Clicked() {
				a.saveImport()
			}
			if m3.Button(c, m3.ButtonSpec{Label: "Play", Icon: m3.IconPlay, Disabled: busy || len(d.found) == 0, Key: "play-import"}).Clicked() {
				d.open = false
				a.playFrom(d.found[0], d.found, 0, youtube.UpNextOptions{}, d.name)
			}
		})
	})
}
