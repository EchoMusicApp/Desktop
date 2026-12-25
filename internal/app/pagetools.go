package app

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

const (
	recentShown  = 6
	historyShown = 500
)

func historyItem(e history.Entry) youtube.MusicItem {
	return youtube.MusicItem{
		VideoID: e.VideoID, Title: e.Title, Artist: e.Artist, Subtitle: e.Artist, Kind: youtube.KindTrack,
		Thumbnail: "https://i.ytimg.com/vi/" + url.PathEscape(e.VideoID) + "/mqdefault.jpg",
	}
}

// recentSongs lists the songs played last, the latest first and each once.
func recentSongs(entries []history.Entry, limit int) []youtube.MusicItem {
	seen := map[string]bool{}
	var songs []youtube.MusicItem
	for _, e := range slices.Backward(entries) {
		if len(songs) == limit {
			break
		}
		if e.VideoID == "" || e.Title == "" || seen[e.VideoID] {
			continue
		}
		seen[e.VideoID] = true
		songs = append(songs, historyItem(e))
	}
	return songs
}

type libraryView struct {
	kind   youtube.TargetKind
	sorted bool
	filter string
}

var libraryKinds = []struct {
	kind  youtube.TargetKind
	label string
}{
	{youtube.TargetPlaylist, "Playlists"}, {youtube.TargetAlbum, "Albums"}, {youtube.TargetArtist, "Artists"},
	{youtube.TargetTrack, "Songs"}, {youtube.TargetPodcast, "Podcasts"},
}

func (v libraryView) on() bool { return v != libraryView{} }

// apply keeps what the view asks for, and leaves the loaded page as it is.
func (v libraryView) apply(sections []youtube.MusicSection) []youtube.MusicSection {
	if !v.on() {
		return sections
	}
	needle := strings.ToLower(strings.TrimSpace(v.filter))
	kept := make([]youtube.MusicSection, 0, len(sections))
	for _, section := range sections {
		var items []youtube.MusicItem
		for _, item := range section.Items {
			if (v.kind == youtube.TargetNone || item.Target().Kind == v.kind) && matchesSearch(item, needle) {
				items = append(items, item)
			}
		}
		if len(items) == 0 {
			continue
		}
		if v.sorted {
			slices.SortStableFunc(items, func(a, b youtube.MusicItem) int {
				return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
			})
		}
		section.Items = items
		kept = append(kept, section)
	}
	return kept
}

// pageTools adds the row of controls some pages have above their content.
func (a *app) pageTools(r *route, s *pageState) {
	if s.loading || s.err != "" {
		return
	}
	add := func(at row) { a.page.rows = slices.Insert(a.page.rows, 0, at) }
	switch r.id {
	case routeHome:
		if a.page.rowsKey.recent != "" && len(a.page.rows) > 0 && a.page.rows[0].kind != rowEmpty {
			// The plays load after the page; the list would hold its place and hide them above the top.
			if a.page.scroll != nil && a.page.scroll.Y <= 1 {
				a.list.ScrollTo(0, ui.Start)
			}
			add(row{kind: rowRecent, items: recentSongs(a.history, recentShown), track: noTrack})
		}
	case routeLibrary:
		if len(s.sections) == 0 {
			return
		}
		if n := len(a.page.rows); n == 1 && a.page.rows[0].kind == rowEmpty && a.library.on() {
			a.page.rows[0].title, a.page.rows[0].body = "Nothing matches", "Choose another filter, or clear the search."
		}
		add(row{kind: rowTools, track: noTrack})
	case routeDownloads:
		if len(a.page.playable) > 0 || a.page.rowsKey.jobs > 0 {
			add(row{kind: rowTools, track: noTrack})
		}
	}
}

func (a *app) downloadJobs() int {
	jobs := len(a.downloads.queue)
	if a.downloads.job.busy() {
		jobs++
	}
	return jobs
}

func (a *app) recentKey() string {
	if len(a.history) == 0 || a.settings.HideRecent {
		return ""
	}
	last := a.history[len(a.history)-1]
	return last.VideoID + last.PlayedAt.String() + strconv.Itoa(a.historyVersion)
}

func (a *app) toolsRow(c *ui.Context) {
	if r, _ := a.route(); r.id == routeDownloads {
		a.downloadTools(c)
		return
	}
	a.libraryTools(c)
}

func (a *app) libraryTools(c *ui.Context) {
	v := &a.library
	has := map[youtube.TargetKind]bool{}
	for _, section := range a.pageState().sections {
		for _, item := range section.Items {
			has[item.Target().Kind] = true
		}
	}
	ui.Row(c).Padding(4, pageGutter, 8).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if m3.Chip(c, "Everything", v.kind == youtube.TargetNone, "library-all").Clicked() {
			v.kind = youtube.TargetNone
		}
		for _, k := range libraryKinds {
			if has[k.kind] && m3.Chip(c, k.label, v.kind == k.kind, "library-"+k.label).Clicked() {
				v.kind = k.kind
			}
		}
		ui.Spacer(c)
		ui.Row(c).Width(240).MinWidth(0).Shrink(1).Children(func() {
			m3.SearchBar(c, m3.SearchSpec{Value: &v.filter, Placeholder: "Search your library", Key: "library-search", Focus: &a.libraryField, Height: 40, MaxWidth: 240, Container: searchTint(c)})
		})
		label := "Sort A to Z"
		if v.sorted {
			label = "Back to the newest first"
		}
		if m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconArrowDown, Label: label, Toggle: true, Selected: v.sorted, Size: m3.Small40, Key: "library-sort"}).Clicked() {
			v.sorted = !v.sorted
		}
	})
}

func (a *app) downloadTools(c *ui.Context) {
	sc := m3.Of(c).Scheme
	d := &a.downloads
	jobs := a.downloadJobs()
	ui.Column(c).Padding(4, pageGutter, 8).Gap(12).Children(func() {
		if len(a.page.playable) > 0 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if m3.Button(c, m3.ButtonSpec{Label: "Play", Icon: m3.IconPlay, Size: m3.Small40, Key: "downloads-play"}).Clicked() {
					a.playAll()
				}
				if m3.Button(c, m3.ButtonSpec{Label: "Shuffle", Icon: m3.IconShuffle, Kind: m3.Tonal, Size: m3.Small40, Key: "downloads-shuffle"}).Clicked() {
					a.shufflePage()
				}
				m3.Text(c, m3.BodyMedium, songTotals(a.page.playable)).TextColor(sc.OnSurfaceVariant).Padding(0, 8)
			})
		}
		if jobs == 0 {
			return
		}
		ui.Row(c).Padding(10, 8, 10, 16).Gap(14).AlignItems(ui.Center).Radius(m3.Large).Background(sc.SurfaceContainerLow).Border(1, sc.Hairline()).Children(func() {
			m3.LoadingIndicatorIn(c, 24, sc.Primary)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				m3.EmphasizedText(c, m3.BodyLarge, "Downloading "+d.active.item.Title).SingleLine().TextColor(sc.OnSurface)
				if len(d.queue) > 0 {
					m3.Text(c, m3.BodySmall, pluralSongs(len(d.queue))+" waiting").TextColor(sc.OnSurfaceVariant)
				}
			})
			if m3.Button(c, m3.ButtonSpec{Label: "Stop", Kind: m3.TextOnly, Size: m3.Small40, Key: "downloads-stop"}).Clicked() {
				a.stopDownloads()
			}
		})
	})
}

// stopDownloads drops what is still to come and keeps every finished song.
func (a *app) stopDownloads() {
	d := &a.downloads
	d.queue = nil
	d.job.stop()
	d.active = pendingSong{}
	a.nextDownload()
	a.notice = "Stopped the downloads"
}

func (a *app) recentRow(c *ui.Context, songs []youtube.MusicItem) {
	sc := m3.Of(c).Scheme
	ui.Row(c).Padding(8, pageGutter, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		m3.EmphasizedText(c, m3.HeadlineSmall, "Recently played").SingleLine().Grow(1).MinWidth(0).TextColor(sc.OnSurface)
		if m3.Button(c, m3.ButtonSpec{Label: "Your stats", Icon: m3.IconTrending, Kind: m3.TextOnly, Size: m3.ExtraSmall32, Key: "recent-stats"}).Clicked() {
			a.navigate(routeStats)
		}
		if m3.Button(c, m3.ButtonSpec{Label: "See all", Kind: m3.Tonal, Size: m3.ExtraSmall32, Key: "recent-all"}).Clicked() {
			a.navigate(routeHistory)
		}
	})
	const gap = 12
	width := a.listWidthLastFrame
	if width <= 0 {
		width = 1000
	}
	columns := min(max(int(width/300), 1), 3)
	tile := (gridInner(width) - gap*float32(columns-1)) / float32(columns)
	ui.Column(c).Padding(0, pageGutter, 4).Gap(gap).Children(func() {
		for start := 0; start < len(songs); start += columns {
			ui.Row(c.Key(start)).Gap(gap).Children(func() {
				for i, song := range songs[start:min(start+columns, len(songs))] {
					a.recentTile(c, song, songs, start+i, tile)
				}
			})
		}
	})
}

func (a *app) recentTile(c *ui.Context, song youtube.MusicItem, songs []youtube.MusicItem, position int, width float32) {
	sc := m3.Of(c).Scheme
	key := itemKey("recent", song)
	playing := song.VideoID == a.current.VideoID
	tile := ui.ButtonBase(c.Key(key))
	fill := sc.OnSurface.Alpha(0.06)
	if playing {
		fill = sc.Primary.Alpha(0.16)
	}
	tile.Width(width).Height(60).Padding(0, 14, 0, 0).Gap(12).AlignItems(ui.Center).Radius(m3.Medium).Clip().Cursor(ui.CursorPointer).
		Label("Play " + song.Title).Background(m3.StateFill(fill, sc.OnSurface, tile.Hovered(), tile.Pressed(), tile.FocusVisible()))
	var menuAnchor ui.Element
	hasAnchor := false
	tile.Children(func() {
		a.art(c, song.Thumbnail, 128, 60, 0)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ink := sc.OnSurface
			if playing {
				ink = sc.Primary
			}
			m3.EmphasizedText(c, m3.BodyMedium, song.Title).SingleLine().TextColor(ink)
			m3.Text(c, m3.BodySmall, song.Artist).SingleLine().TextColor(sc.OnSurfaceVariant)
		})
		switch {
		case playing:
			m3.Equalizer(c, 16, a.player.Playing(), sc.Primary)
		case tile.Hovered():
			ui.Icon(c, m3.IconPlay).FontSize(24).TextColor(sc.Primary)
		}
		menuAnchor, hasAnchor = a.menu.pointerAnchor(c, key)
	})
	if tile.RightClicked() {
		x, y, _ := tile.PointerPosition()
		a.menu.show(key, true, x, y)
	}
	if tile.Shortcut(ui.Shift, ui.KeyF10) {
		a.menu.show(key, false, 0, 0)
	}
	if a.menu.owns(key) {
		a.songMenu(c, a.menu.anchor(tile, menuAnchor, hasAnchor), key, song, songOptions{})
	}
	if tile.Clicked() {
		if playing {
			a.togglePlay()
			return
		}
		a.playFrom(song, songs, position, youtube.UpNextOptions{}, "Recently played")
	}
}

type historyMemo struct {
	key  string
	rows []historyRow
	all  []youtube.MusicItem
}

type historyRow struct {
	day  string
	at   string
	song int
}

func dayLabel(day, now time.Time) string {
	switch history.CalendarDay(now) - history.CalendarDay(day) {
	case 0:
		return "Today"
	case 1:
		return "Yesterday"
	}
	if day.Year() == now.Year() {
		return day.Format("Monday, 2 January")
	}
	return day.Format("2 January 2006")
}

// historyRows lists the latest plays under the day they happened.
func historyRows(entries []history.Entry, now time.Time) (rows []historyRow, songs []youtube.MusicItem) {
	last := -1
	for _, e := range slices.Backward(entries[max(len(entries)-historyShown, 0):]) {
		if e.VideoID == "" || e.Title == "" {
			continue
		}
		at := e.PlayedAt.In(now.Location())
		if day := history.CalendarDay(at); day != last {
			last = day
			rows = append(rows, historyRow{day: dayLabel(at, now)})
		}
		rows = append(rows, historyRow{at: at.Format("15:04"), song: len(songs)})
		songs = append(songs, historyItem(e))
	}
	return rows, songs
}

func (a *app) historyPage(c *ui.Context) {
	memo := &a.played
	key := c.Now().Format("2006-01-02 ") + strconv.Itoa(a.historyVersion)
	if len(a.history) > 0 {
		key += a.history[len(a.history)-1].PlayedAt.String()
	}
	if memo.key != key {
		memo.key = key
		memo.rows, memo.all = historyRows(a.history, c.Now())
	}
	if len(memo.rows) == 0 {
		ui.Column(c).Fill().Center().Children(func() {
			a.message(c, m3.IconHistory, "No plays yet", "Songs you listen to show up here, with the time you played them.", "Browse Home", func() { a.navigate(routeHome) })
		})
		return
	}
	sc := m3.Of(c).Scheme
	a.list.Key = func(i int) any { return i }
	a.list.Header = nil
	a.list.Label = func(i int) string {
		if i >= len(memo.rows) {
			return ""
		}
		if r := memo.rows[i]; r.day == "" {
			return memo.all[r.song].Title
		}
		return memo.rows[i].day
	}
	ui.List(c, a.list, len(memo.rows), func(i int) {
		r := memo.rows[i]
		if r.day != "" {
			m3.EmphasizedText(c, m3.TitleMedium, r.day).Padding(18, pageGutter, 8).TextColor(sc.OnSurface)
			return
		}
		a.songRow(c, memo.all[r.song], memo.all, songOptions{playedAt: r.at, list: "history", position: i, track: r.song, inset: true, directQueue: true, source: "Recently played"})
	}).Grow(1).Padding(0, 0, a.clearance()).TrackScroll(a.page.scroll)
}

const topButtonAfter = 900

// topButton brings a long page back to its start.
func (a *app) topButton(c *ui.Context) {
	if a.page.scroll == nil || a.page.scroll.Y < topButtonAfter {
		return
	}
	sc := m3.Of(c).Scheme
	ui.Box(c).Absolute().Right(pageGutter).Bottom(a.clearance() - 4).Transition(m3.Fade(m3.EffectsFast)).Children(func() {
		b := m3.IconButton(c, m3.IconButtonSpec{Icon: m3.IconArrowUp, Label: "Back to the top", Container: sc.Raised(), Key: "back-to-top"})
		if b.Clicked() {
			a.list.ScrollTo(0, ui.Start)
			a.page.scroll.Y = 0
		}
	})
}

// shelfFades hints that a row of cards goes on past its edge.
func shelfFades(c *ui.Context, st *m3.CarouselState) {
	surface := m3.Of(c).Scheme.Surface
	if st.CanPage(-1) {
		ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(40).PassThrough().Gradient(surface, surface.Alpha(0), 90)
	}
	if st.CanPage(1) {
		ui.Box(c).Absolute().Right(0).Top(0).Bottom(0).Width(40).PassThrough().Gradient(surface.Alpha(0), surface, 90)
	}
}

// playingFrom reports whether a card is the song that plays, or the album or playlist it plays from.
func (a *app) playingFrom(item youtube.MusicItem) bool {
	if a.current.VideoID == "" {
		return false
	}
	if item.IsTrack() {
		return item.VideoID == a.current.VideoID
	}
	return item.Target().Opens() && item.Title != "" && item.Title == a.queue.source
}

// longTitle returns text for a tooltip when a title is likely cut off.
func longTitle(title string, fits int) string {
	if len([]rune(title)) > fits {
		return title
	}
	return ""
}

func (a *app) enqueueAll(songs []youtube.MusicItem, title string, playNext bool) {
	songs = a.visibleItems(songs)
	if len(songs) == 0 {
		return
	}
	if a.current.VideoID == "" || a.queue.len() == 0 {
		a.playFrom(songs[0], songs, 0, youtube.UpNextOptions{}, title)
		return
	}
	before := a.queue.snapshot()
	for i := range songs {
		if playNext {
			a.queue.insert(songs[len(songs)-1-i], true, a.settings.AutoPlay)
		} else {
			a.queue.insert(songs[i], false, a.settings.AutoPlay)
		}
	}
	a.learnCredits(songs...)
	a.queueChanged()
	a.say("Added "+pluralSongs(len(songs))+" from "+title+" to the queue", "Undo", a.undoQueue(before))
}

// menuHeader names what a menu is about.
func (a *app) menuHeader(c *ui.Context, item youtube.MusicItem) {
	sc := m3.Of(c).Scheme
	ui.Row(c).Height(46).PaddingX(8).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		a.art(c, item.Thumbnail, 96, 36, artRadius(item, m3.Small))
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			m3.EmphasizedText(c, m3.LabelLarge, item.Title).SingleLine().TextColor(sc.OnSurface)
			if item.Subtitle != "" {
				m3.Text(c, m3.BodySmall, item.Subtitle).SingleLine().TextColor(sc.OnSurfaceVariant)
			}
		})
	})
	m3.MenuDivider(c)
}

// albumOf finds the album a song links to.
func albumOf(item youtube.MusicItem) (youtube.Target, string) {
	for _, part := range item.PlayerByline() {
		if target := part.Target(); target.Kind == youtube.TargetAlbum {
			return target, part.Text
		}
	}
	return youtube.Target{}, ""
}

// sharedLink reads a YouTube or YouTube Music link, so one can be pasted into the search box.
func sharedLink(text string) (youtube.Target, bool) {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil {
		return youtube.Target{}, false
	}
	path := strings.Trim(u.Path, "/")
	head, id, _ := strings.Cut(path, "/")
	host := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(u.Host), "www."), "m."), "music.")
	switch {
	case host == "youtu.be":
		id = path
	case host != "youtube.com":
		return youtube.Target{}, false
	case head == "watch":
		id = u.Query().Get("v")
	case head == "playlist":
		if list := u.Query().Get("list"); list != "" {
			return youtube.Target{Kind: youtube.TargetPlaylist, ID: "VL" + strings.TrimPrefix(list, "VL")}, true
		}
		return youtube.Target{}, false
	case head == "browse" || head == "channel":
		target := youtube.MusicItem{BrowseID: id}.Target()
		return target, target.Opens()
	case head != "shorts" && head != "live":
		return youtube.Target{}, false
	}
	if !videoID(id) {
		return youtube.Target{}, false
	}
	return youtube.Target{Kind: youtube.TargetTrack, ID: id}, true
}

func videoID(id string) bool {
	return len(id) == 11 && !strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	})
}

func (a *app) openLink(target youtube.Target) {
	a.search.query = ""
	a.cancelSuggestions()
	if target.Kind != youtube.TargetTrack {
		a.nowPlaying.closing = a.nowPlaying.open
		a.openTarget(target, detail{})
		return
	}
	client := a.client()
	a.notice = "Opening the link"
	startTask(a, &a.linkLoad, searchTimeout, func(ctx context.Context) (*youtube.BrowseResult, error) {
		return client.GetUpNext(ctx, youtube.UpNextOptions{VideoID: target.ID})
	}, func(result *youtube.BrowseResult, err error) {
		if err != nil {
			a.notice = "Could not open this link: " + firstLine(err.Error())
			return
		}
		i := slices.IndexFunc(result.Items, func(item youtube.MusicItem) bool { return item.VideoID == target.ID })
		if i < 0 {
			a.notice = "Could not find a song at this link"
			return
		}
		a.play(result.Items[i], nil)
	})
}
