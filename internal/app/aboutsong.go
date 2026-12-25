package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/wikipedia"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

const aboutTimeout = 15 * time.Second

type aboutState struct {
	open  bool
	item  youtube.MusicItem
	load  task
	found wikipedia.About
	err   string
}

func (a *app) openAboutSong(item youtube.MusicItem) {
	d := &aboutState{open: true, item: item}
	a.about = d
	artist := item.Artists
	if artist == "" {
		artist = item.Artist
	}
	startTask(a, &d.load, aboutTimeout, func(ctx context.Context) (wikipedia.About, error) {
		return a.findAbout(ctx, item.Title, artist)
	}, func(found wikipedia.About, err error) {
		d.found = found
		if err != nil {
			d.err = "Could not reach Wikipedia: " + firstLine(err.Error())
		}
	})
}

func (a *app) aboutSongDialog(c *ui.Context) {
	d := a.about
	if d == nil {
		return
	}
	if !d.open {
		d.load.stop()
		a.about = nil
		return
	}
	sc := m3.Of(c).Scheme
	m3.Dialog(c, &d.open, 560, func() {
		ui.Column(c).Gap(4).Children(func() {
			m3.EmphasizedText(c, m3.HeadlineSmall, d.item.Title).MaxLines(2)
			m3.Text(c, m3.BodyMedium, shownArtist(d.item)).SingleLine().TextColor(sc.OnSurfaceVariant)
		})
		switch {
		case d.load.busy():
			ui.Row(c).Height(120).Center().Children(func() { m3.LoadingIndicator(c, 40, true) })
		case d.err != "":
			m3.Text(c, m3.BodyMedium, d.err).TextColor(sc.Error).MaxLines(4)
		case d.found == wikipedia.About{}:
			m3.Text(c, m3.BodyMedium, "Wikipedia has no article that clearly matches this song or its artist.").TextColor(sc.OnSurfaceVariant)
		default:
			a.aboutArticle(c, "The song", d.found.Song)
			a.aboutArticle(c, "The artist", d.found.Artist)
			m3.Text(c, m3.BodySmall, "Text from Wikipedia, under the CC BY-SA licence.").TextColor(sc.OnSurfaceVariant)
		}
		ui.Row(c).Justify(ui.End).Children(func() {
			if m3.Button(c, m3.ButtonSpec{Label: "Close", Kind: m3.TextOnly, Key: "close-about"}).Clicked() {
				d.open = false
			}
		})
	})
}

func (a *app) aboutArticle(c *ui.Context, heading string, article wikipedia.Article) {
	if article.Title == "" {
		return
	}
	sc := m3.Of(c).Scheme
	ui.Column(c.Key(heading)).Gap(8).Padding(16, 18).Radius(m3.Large).Background(sc.SurfaceContainerHigh).Border(1, sc.Hairline()).Children(func() {
		m3.EmphasizedText(c, m3.LabelMedium, heading).TextColor(sc.Primary)
		m3.EmphasizedText(c, m3.TitleMedium, article.Title).TextColor(sc.OnSurface)
		m3.Text(c, m3.BodyMedium, article.Text).TextColor(sc.OnSurfaceVariant).LineHeight(1.5).MaxLines(12)
		if !strings.HasPrefix(article.URL, "https://en.wikipedia.org/") {
			return
		}
		ui.Row(c).Children(func() {
			if m3.Button(c, m3.ButtonSpec{Label: "Read more", Icon: m3.IconOpenInNew, Kind: m3.Tonal, Size: m3.ExtraSmall32, Key: "read-more-" + heading}).Clicked() {
				if err := a.openURL(article.URL); err != nil {
					a.notice = "Could not open the browser: " + firstLine(err.Error())
				}
			}
		})
	})
}
