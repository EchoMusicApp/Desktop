package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/lastfm"
	"github.com/EchoMusicApp/Echo-Music/internal/listenbrainz"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/secretfile"
)

const listenBrainzTokenURL = "https://listenbrainz.org/settings/"

type listenBrainzState struct {
	client  listenbrainz.Client
	store   secretfile.File
	outbox  *lastfm.Outbox
	token   string
	input   string
	err     string
	expired bool
	connect task
	load    task
	flush   task
}

func (a *app) openListenBrainz(token secretfile.File, outboxPath string) {
	a.listenBrainz.store = token
	a.listenBrainz.outbox = lastfm.OpenOutbox(outboxPath)
	a.listenBrainz.outbox.KeepOld = true
}

// followsListens reports whether any service wants to know what plays.
func (a *app) followsListens() bool { return a.scrobbling() || a.settings.ListenBrainzUser != "" }

func (a *app) loadListenBrainz() {
	s := &a.listenBrainz
	if a.settings.ListenBrainzUser == "" || s.token != "" || s.store.Path == "" || s.load.busy() {
		return
	}
	store := s.store
	startTask(a, &s.load, noTimeout, func(ctx context.Context) (string, error) { return store.Load(ctx) }, func(token string, err error) {
		if err != nil {
			log.Printf("listenbrainz: reading the saved token: %v", err)
			s.expired = true
			return
		}
		s.token = token
		a.flushListenBrainz()
	})
}

func (a *app) connectListenBrainz() {
	s := &a.listenBrainz
	token := strings.TrimSpace(s.input)
	if token == "" || s.connect.busy() {
		return
	}
	s.err = ""
	client, store := s.client, s.store
	startTask(a, &s.connect, scrobbleCallTimeout, func(ctx context.Context) (string, error) {
		user, err := client.User(ctx, token)
		if err != nil {
			return "", err
		}
		if store.Path == "" {
			return "", errors.New("Echo Music could not keep the token safely")
		}
		return user, store.Save(ctx, token)
	}, func(user string, err error) {
		if err != nil {
			s.err = "Could not connect: " + firstLine(err.Error())
			return
		}
		if a.settings.ListenBrainzUser != "" && a.settings.ListenBrainzUser != user {
			s.outbox.Clear()
		}
		s.token, s.input, s.expired = token, "", false
		a.settings.ListenBrainzUser = user
		a.saveSettings()
		a.notice = "Connected to ListenBrainz as " + user
		if a.scrobble.listen == nil {
			a.followCurrent()
		}
		a.flushListenBrainz()
	})
}

func (a *app) disconnectListenBrainz() {
	s := &a.listenBrainz
	s.connect.stop()
	s.load.stop()
	s.flush.stop()
	s.token, s.err, s.expired = "", "", false
	s.outbox.Clear()
	a.settings.ListenBrainzUser = ""
	a.saveSettings()
	store := s.store
	spawn(a, func() error {
		if store.Path == "" {
			return nil
		}
		return store.Delete(context.Background())
	}, func(err error) {
		if err != nil {
			log.Printf("listenbrainz: removing the saved token: %v", err)
			a.notice = "Disconnected, but Echo Music could not delete the saved ListenBrainz token"
		}
	})
}

func (a *app) listenBrainzFailed(err error) {
	if errors.Is(err, listenbrainz.ErrToken) && !a.listenBrainz.expired {
		a.listenBrainz.expired = true
		a.notice = "ListenBrainz needs you to connect again"
	}
}

func (a *app) listenBrainzPlaying(track lastfm.Track) {
	s := &a.listenBrainz
	if s.token == "" || s.expired {
		return
	}
	client, token := s.client, s.token
	spawn(a, func() error {
		ctx, cancel := context.WithTimeout(context.Background(), scrobbleCallTimeout)
		defer cancel()
		return client.PlayingNow(ctx, token, track)
	}, func(err error) {
		if err != nil {
			log.Printf("listenbrainz: now playing: %v", err)
			a.listenBrainzFailed(err)
		}
	})
}

func (a *app) listenBrainzPlayed(play lastfm.Scrobble) {
	if a.settings.ListenBrainzUser == "" {
		return
	}
	a.listenBrainz.outbox.Add(play)
	a.flushListenBrainz()
}

func (a *app) flushListenBrainz() {
	s := &a.listenBrainz
	if s.token == "" || s.expired || s.flush.busy() || s.outbox.Len() == 0 {
		return
	}
	client, token, outbox := s.client, s.token, s.outbox
	startTask(a, &s.flush, noTimeout, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, sendListens(ctx, client, token, outbox)
	}, func(_ struct{}, err error) {
		if err != nil {
			log.Printf("listenbrainz: sending plays: %v", err)
			a.listenBrainzFailed(err)
		}
	})
}

// sendListens empties outbox. What fails for a passing reason stays for the next flush.
func sendListens(ctx context.Context, client listenbrainz.Client, token string, outbox *lastfm.Outbox) error {
	limit := lastfm.MaxBatch
	for {
		batch := outbox.Batch(time.Now())
		if len(batch) == 0 {
			return nil
		}
		batch = batch[:min(len(batch), limit)]
		call, cancel := context.WithTimeout(ctx, scrobbleCallTimeout)
		err := client.Submit(call, token, batch)
		cancel()
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil:
			outbox.Done(len(batch))
			limit = lastfm.MaxBatch
		case !errors.Is(err, listenbrainz.ErrRefused):
			return err
		case len(batch) > 1:
			limit = 1
		default:
			log.Printf("listenbrainz: dropping %q by %q: %v", batch[0].Title, batch[0].Artist, err)
			outbox.Done(1)
		}
	}
}

func (a *app) listenBrainzCard(c *ui.Context) {
	s := &a.listenBrainz
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "ListenBrainz", m3.IconHeadphones, func() {
		if user := a.settings.ListenBrainzUser; user != "" && !s.expired {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				body := "Plays are sent to ListenBrainz after you have listened to them for long enough."
				if n := s.outbox.Len(); n > 0 {
					body += fmt.Sprintf(" %d waiting to be sent.", n)
				}
				settingLabel(c, "Connected as "+user, body).Grow(1)
				if m3.Button(c, m3.ButtonSpec{Label: "Disconnect", Kind: m3.Tonal, Size: m3.Small40, Key: "listenbrainz-disconnect"}).Clicked() {
					a.disconnectListenBrainz()
				}
			})
			return
		}
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			title, body := "Share what you play", "ListenBrainz is a free, open listening log. Paste the user token from your ListenBrainz settings. It is stored encrypted on this device."
			if s.expired {
				title, body = "Connect again", "ListenBrainz no longer accepts the saved token. Plays wait on this device until you paste a new one."
			}
			settingLabel(c, title, body).Grow(1)
			if m3.Button(c, m3.ButtonSpec{Label: "Get token", Kind: m3.Outlined, Size: m3.Small40, Key: "listenbrainz-get"}).Clicked() {
				if err := a.openURL(listenBrainzTokenURL); err != nil {
					s.err = "Could not open the browser: " + firstLine(err.Error())
				}
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInputBase(c.Key("listenbrainz-token"), &s.input).Password().Grow(1).MinWidth(0).Height(44).Padding(10, 12).
				Radius(m3.Medium).Background(sc.SurfaceContainerHigh).Border(1, sc.Hairline()).
				TextColor(sc.OnSurface).FontSize(14).Label("ListenBrainz user token").Placeholder("User token").OnSubmit(a.connectListenBrainz)
			busy := s.connect.busy()
			if busy {
				m3.LoadingIndicator(c, 32, false)
			}
			if m3.Button(c, m3.ButtonSpec{Label: "Connect ListenBrainz", Kind: m3.Filled, Size: m3.Small40, Disabled: busy || strings.TrimSpace(s.input) == "", Key: "listenbrainz-connect"}).Clicked() {
				a.connectListenBrainz()
			}
		})
		if s.err != "" {
			m3.Text(c, m3.BodyMedium, s.err).TextColor(sc.Error).MaxLines(3)
		}
	})
}
