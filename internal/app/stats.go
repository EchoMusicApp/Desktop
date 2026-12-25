package app

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func (a *app) recordHistory(item youtube.MusicItem) {
	if item.VideoID == "" {
		return
	}
	a.loadHistory()
	a.setHistory(history.Append(a.history, history.Entry{
		VideoID:  item.VideoID,
		Title:    item.Title,
		Artist:   shownArtist(item),
		PlayedAt: time.Now(),
	}))
	a.saveHistory()
}

func (a *app) setHistory(entries []history.Entry) {
	a.history = entries
	a.historyVersion++
}

func (a *app) loadHistory() {
	if a.historyLoaded || a.historyLoading {
		return
	}
	a.historyLoading = true
	path := a.historyPath
	spawn(a, func() []history.Entry { return history.Read(path) }, func(entries []history.Entry) {
		pending := len(a.history) > 0
		if a.historyDiscard {
			entries, pending, a.historyDiscard = nil, true, false
		}
		a.setHistory(history.Append(entries, a.history...))
		a.historyLoaded, a.historyLoading = true, false
		if pending {
			a.saveHistory()
		}
	})
}

func (a *app) saveHistory() {
	if a.historyPath == "" || !a.historyLoaded {
		return
	}
	a.historyWriter.Save(a.historyPath, a.history)
}

func (a *app) clearHistory() {
	a.setHistory(nil)
	if !a.historyLoaded {
		a.historyDiscard = true
		a.loadHistory()
		return
	}
	a.saveHistory()
}

type statsMemo struct {
	version int
	summary history.Summary
	entries int
	last    time.Time
	days    int
	today   int
	valid   bool
}

func (a *app) statsSummary(now time.Time, days int) history.Summary {
	var last time.Time
	if n := len(a.history); n > 0 {
		last = a.history[n-1].PlayedAt
	}
	memo := &a.stats
	today := history.CalendarDay(now)
	if memo.valid && memo.version == a.historyVersion && memo.entries == len(a.history) && memo.last.Equal(last) && memo.days == days && memo.today == today {
		return memo.summary
	}
	*memo = statsMemo{
		summary: history.Summarize(a.history, now, days),
		version: a.historyVersion, entries: len(a.history), last: last, days: days, today: today, valid: true,
	}
	return memo.summary
}

var statsRanges = []int{7, 14, 30, 90}

func (a *app) statsPage(c *ui.Context) {
	summary := a.statsSummary(c.Now(), a.statsRangeDays)
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(840).Gap(20).Children(func() {
				ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
					settingLabel(c, "Overview", "From plays on this device.").Grow(1)
					labels := []string{"7 days", "14 days", "30 days", "90 days"}
					picked := 1
					for i, days := range statsRanges {
						if a.statsRangeDays == days {
							picked = i
						}
					}
					if m3.ButtonGroup(c, "stats-range", &picked, labels, nil) {
						a.statsRangeDays = statsRanges[picked]
					}
					if m3.Button(c, m3.ButtonSpec{Label: "All plays", Icon: m3.IconHistory, Kind: m3.Tonal, Size: m3.Small40, Key: "open-history"}).Clicked() {
						a.navigate(routeHistory)
					}
					if m3.Button(c, m3.ButtonSpec{Label: "Year in review", Icon: m3.IconAutoAwesome, Kind: m3.Tonal, Size: m3.Small40, Key: "open-year"}).Clicked() {
						a.navigate(routeYear)
					}
				})
				if summary.Plays == 0 && a.historyLoaded {
					a.message(c, m3.IconTrending, "No plays yet", "Songs you listen to in Echo Music are counted here, for the last "+strconv.Itoa(a.statsRangeDays)+" days.", "", nil)
					return
				}
				a.statsTotals(c, summary)
				a.playsChart(c, summary)
				a.hoursChart(c, summary)
				w, _ := c.Size()
				if w >= 780 && len(summary.TopTracks) > 0 && len(summary.TopArtists) > 0 {
					ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Stretch).Children(func() {
						ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
							a.topList(c, "Most played", summary.TopTracks, true)
						})
						ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
							a.topList(c, "Top artists", summary.TopArtists, false)
						})
					})
				} else {
					a.topList(c, "Most played", summary.TopTracks, true)
					a.topList(c, "Top artists", summary.TopArtists, false)
				}
			})
		})
	})
}

type statTile struct {
	value, label string
	icon         *ui.SVG
}

func (a *app) statsTotals(c *ui.Context, summary history.Summary) {
	avgPerDay := 0
	if a.statsRangeDays > 0 {
		avgPerDay = (summary.Plays + a.statsRangeDays/2) / a.statsRangeDays
	}
	a.statTiles(c, []statTile{
		{strconv.Itoa(summary.Plays), "Total plays", m3.IconPlay},
		{strconv.Itoa(summary.Artists), "Unique artists", m3.IconPerson},
		{strconv.Itoa(avgPerDay), "Avg per day", m3.IconTrending},
	})
	a.statTiles(c, []statTile{
		{strconv.Itoa(summary.Songs), "Different songs", m3.IconMusicNote},
		{busiestDay(summary, a.statsRangeDays), "Busiest day", m3.IconAutoAwesome},
		{change(summary.Plays, summary.Before), "vs " + strconv.Itoa(a.statsRangeDays) + " days before", m3.IconHistory},
	})
}

func busiestDay(summary history.Summary, days int) string {
	if summary.Busiest.Plays == 0 {
		return "–"
	}
	if days <= 7 {
		return summary.Busiest.Day.Format("Monday")
	}
	return summary.Busiest.Day.Format("2 Jan")
}

// change compares two counts, as +25%.
func change(now, before int) string {
	if before == 0 {
		return "New"
	}
	percent := (now - before) * 100 / before
	if percent > 0 {
		return "+" + strconv.Itoa(percent) + "%"
	}
	return strconv.Itoa(percent) + "%"
}

func (a *app) hoursChart(c *ui.Context, summary history.Summary) {
	labels, plays := make([]string, 0, 12), make([]int, 0, 12)
	for hour := 0; hour < 24; hour += 2 {
		labels = append(labels, strconv.Itoa(hour)+":00")
		plays = append(plays, summary.Hours[hour]+summary.Hours[hour+1])
	}
	a.barChart(c, "When you listen", labels, plays)
}

func (a *app) playCounts(counts []history.Count, first int, source string) {
	songs := make([]youtube.MusicItem, 0, len(counts))
	start := 0
	for i, count := range counts {
		if count.VideoID == "" {
			continue
		}
		if i == first {
			start = len(songs)
		}
		songs = append(songs, historyItem(history.Entry{VideoID: count.VideoID, Title: count.Title, Artist: count.Artist}))
	}
	if len(songs) > 0 {
		a.playFrom(songs[start], songs, start, youtube.UpNextOptions{}, source)
	}
}

func (a *app) statTiles(c *ui.Context, cards []statTile) {
	sc := m3.Of(c).Scheme
	ui.Row(c).FillWidth().Gap(14).Children(func() {
		for _, card := range cards {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(18, 20).Gap(10).Radius(m3.LargeIncreased).
				Background(sc.SurfaceContainerLow).Border(1, sc.Hairline()).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(32, 32).Radius(10).Background(sc.Primary.Alpha(0.14)).Center().Children(func() {
						ui.Icon(c, card.icon).FontSize(18).TextColor(sc.Primary)
					})
					m3.Text(c, m3.LabelMedium, card.label).TextColor(sc.OnSurfaceVariant).SingleLine()
				})
				m3.EmphasizedText(c, m3.DisplaySmall, card.value).TextColor(sc.OnSurface).FontFeatures("tnum")
			})
		}
	})
}

func (a *app) playsChart(c *ui.Context, summary history.Summary) {
	labels, plays := make([]string, len(summary.ByDay)), make([]int, len(summary.ByDay))
	for i, d := range summary.ByDay {
		labels[i], plays[i] = d.Day.Format("Jan 2"), d.Plays
	}
	a.barChart(c, "Plays per day", labels, plays)
}

func (a *app) barChart(c *ui.Context, title string, labels []string, plays []int) {
	sc := m3.Of(c).Scheme
	a.settingsCard(c, title, m3.IconTrending, func() {
		most := max(slices.Max(plays), 1)
		x := chart.NewBand(labels...).Padding(0.32, 0.2)
		y := chart.NewLinear(0, float64(most)).Nice(4)
		chart.Plot(c, chart.Axes{Left: y.Ticks(4)}, func(area ui.Element) {
			area.Height(190)
			for i, count := range plays {
				span := x.Band(i)
				height := y.Span(0, float64(count))
				bar := chart.Rect(c, span, height)
				if count > 0 {
					bar.Gradient(sc.Primary, sc.Primary.Mix(sc.Tertiary, 0.6), 180).Radius(6, 6, 2, 2)
					continue
				}
				bar.Background(sc.SurfaceContainerHighest.Alpha(0.55)).Radius(m3.Small)
			}
		}).Label(title).Gap(8)
	})
}

func (a *app) topList(c *ui.Context, title string, counts []history.Count, showArtist bool) {
	if len(counts) == 0 {
		return
	}
	sc := m3.Of(c).Scheme
	icon := m3.IconMusicNote
	if !showArtist {
		icon = m3.IconPerson
	}
	a.settingsCard(c, title, icon, func() {
		if showArtist {
			ui.Row(c).Children(func() {
				if m3.Button(c, m3.ButtonSpec{Label: "Play these songs", Icon: m3.IconPlay, Kind: m3.Tonal, Size: m3.ExtraSmall32, Key: "play-top-songs"}).Clicked() {
					a.playCounts(counts, 0, title)
				}
			})
		}
		ui.Column(c).Gap(2).Children(func() {
			for i, tc := range counts {
				row := ui.ButtonBase(c.Key("top-" + strconv.Itoa(i))).Row()
				label := "Search for " + tc.Title
				if showArtist {
					label = "Play " + tc.Title
				}
				row.Label(label).Cursor(ui.CursorPointer).Radius(m3.Medium).
					Background(m3.StateFill(ui.Transparent, sc.OnSurface, row.Hovered(), row.Pressed(), row.FocusVisible()))
				if row.Clicked() {
					if showArtist {
						a.playCounts(counts, i, title)
					} else {
						a.runSearchFrom(tc.Title)
					}
				}
				row.Gap(12).AlignItems(ui.Center).Padding(8, 6).Children(func() {
					rankBg, rankFg := sc.SurfaceContainerHigh, sc.OnSurfaceVariant
					if i < 3 {
						rankBg, rankFg = sc.PrimaryContainer.Alpha(0.75), sc.OnPrimaryContainer
					}
					ui.Box(c).Size(26, 26).Radius(m3.Full).Background(rankBg).Center().Shrink(0).Children(func() {
						m3.Text(c, m3.LabelMedium, strconv.Itoa(i+1)).TextColor(rankFg).FontWeight(600)
					})
					if showArtist {
						a.art(c, historyItem(history.Entry{VideoID: tc.VideoID}).Thumbnail, 96, 38, m3.Small)
					}
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						name := tc.Title
						if name == "" {
							name = "Unknown track"
						}
						m3.EmphasizedText(c, m3.BodyMedium, name).SingleLine().TextColor(sc.OnSurface)
						if showArtist && tc.Artist != "" {
							m3.Text(c, m3.BodySmall, tc.Artist).SingleLine().TextColor(sc.OnSurfaceVariant)
						}
					})
					ui.Box(c).Padding(4, 10).Radius(m3.Full).Background(sc.SurfaceContainerHigh).Shrink(0).Children(func() {
						m3.Text(c, m3.LabelSmall, pluralPlays(tc.Plays)).TextColor(sc.OnSurfaceVariant).SingleLine()
					})
				})
			}
		})
	})
}

func pluralPlays(n int) string {
	if n == 1 {
		return "1 play"
	}
	return strconv.Itoa(n) + " plays"
}
