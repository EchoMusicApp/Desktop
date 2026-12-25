package app

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

const yearsShown = 4

type yearMemo struct {
	version int
	picked  int
	years   []int
	summary history.Year
}

func (a *app) yearSummary() *yearMemo {
	memo := &a.year
	if memo.version != a.historyVersion || len(memo.years) == 0 {
		memo.version = a.historyVersion
		memo.years = history.Years(a.history, time.Local)
		memo.years = memo.years[:min(len(memo.years), yearsShown)]
		memo.summary = history.Year{}
	}
	if len(memo.years) == 0 {
		return memo
	}
	if !slices.Contains(memo.years, memo.picked) {
		memo.picked = memo.years[0]
	}
	if memo.summary.Year != memo.picked {
		memo.summary = history.InYear(a.history, memo.picked, time.Local)
	}
	return memo
}

func (a *app) yearPage(c *ui.Context) {
	memo := a.yearSummary()
	if len(memo.years) == 0 {
		ui.Column(c).Fill().Center().Children(func() {
			a.message(c, m3.IconAutoAwesome, "No plays yet", "Listen to some music in Echo Music and your year shows up here.", "", nil)
		})
		return
	}
	sc := m3.Of(c).Scheme
	y := memo.summary
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(840).Gap(20).Children(func() {
				if len(memo.years) > 1 {
					labels, picked := make([]string, len(memo.years)), 0
					for i, year := range memo.years {
						labels[i] = strconv.Itoa(year)
						if year == memo.picked {
							picked = i
						}
					}
					ui.Row(c).Justify(ui.End).Children(func() {
						if m3.ButtonGroup(c, "year", &picked, labels, nil) {
							memo.picked = memo.years[picked]
						}
					})
				}
				ui.Column(c).Padding(32, 32, 30).Gap(8).Radius(m3.ExtraLarge).Border(1, sc.Hairline()).
					LinearGradient(ui.LinearGradient{From: sc.PrimaryContainer, To: sc.TertiaryContainer, Angle: 135, Oklab: true}).Children(func() {
					m3.EmphasizedText(c, m3.DisplayLarge, strconv.Itoa(y.Year)).TextColor(sc.OnPrimaryContainer).FontFeatures("tnum")
					m3.EmphasizedText(c, m3.TitleLarge, yearLine(y)).TextColor(sc.OnPrimaryContainer)
					m3.Text(c, m3.BodyLarge, yearDetails(y)).TextColor(sc.OnPrimaryContainer).LineHeight(1.5)
				})
				a.statTiles(c, []statTile{
					{strconv.Itoa(y.Songs), "Different songs", m3.IconMusicNote},
					{strconv.Itoa(y.Days), "Days with music", m3.IconHistory},
					{strconv.Itoa(y.Streak), "Longest streak, days", m3.IconTrending},
				})
				months := make([]string, 12)
				for i := range months {
					months[i] = time.Month(i + 1).String()[:3]
				}
				a.barChart(c, "Plays per month", months, y.Months[:])
				a.topList(c, "Your songs of the year", y.TopTracks, true)
				a.topList(c, "Your artists of the year", y.TopArtists, false)
				m3.Text(c, m3.BodySmall, fmt.Sprintf("Counted on this device, from the latest %d plays Echo Music keeps.", history.MaxEntries)).TextColor(sc.OnSurfaceVariant)
			})
		})
	})
}

func yearLine(y history.Year) string {
	line := pluralPlays(y.Plays)
	if y.Artists == 1 {
		return line + " by 1 artist"
	}
	if y.Artists > 1 {
		line += " by " + strconv.Itoa(y.Artists) + " artists"
	}
	return line
}

func yearDetails(y history.Year) string {
	text := "You listened most " + partOfDay(y.Hours) + "."
	if y.Busiest.Plays > 1 {
		text += fmt.Sprintf(" Your biggest day was %s, with %s.", y.Busiest.Day.Format("2 January"), pluralPlays(y.Busiest.Plays))
	}
	return text
}

func partOfDay(hours [24]int) string {
	parts := []struct {
		name  string
		start int
	}{{"in the morning", 5}, {"in the afternoon", 12}, {"in the evening", 18}, {"late at night", 23}}
	best, most := "", -1
	for i, part := range parts {
		plays := 0
		for h := part.start; h%24 != parts[(i+1)%len(parts)].start; h++ {
			plays += hours[h%24]
		}
		if plays > most {
			best, most = part.name, plays
		}
	}
	return best
}
