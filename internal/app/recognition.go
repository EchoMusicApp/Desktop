package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/recognition"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

// initRecognition opens the offline landmark index beside the other caches.
func (a *app) initRecognition(root string) {
	if root == "" {
		return
	}
	a.recognitionSvc = recognition.New(root + "/Echo Music Recognition Cache")
}

// indexRecognitionLibrary fingerprints the local music folder in the
// background, reporting progress without blocking the UI.
func (a *app) indexRecognitionLibrary() {
	if a.recognitionSvc == nil || a.recognitionTask.busy() {
		return
	}
	a.recognitionStatus = "Indexing your music library…"
	startProgress(a, &a.recognitionTask, noTimeout,
		func(ctx context.Context, progress func(func())) (int, error) {
			if err := a.waitForTools(ctx); err != nil {
				return 0, err
			}
			return a.recognitionSvc.IndexLibrary(ctx, recognition.DefaultLibraryDir(),
				func(done, total int) {
					progress(func() {
						a.recognitionProgress = fmt.Sprintf("%d / %d", done, total)
					})
				})
		},
		func(count int, err error) {
			a.recognitionProgress = ""
			if err != nil {
				a.recognitionStatus = "Indexing failed: " + err.Error()
				return
			}
			a.recognitionStatus = fmt.Sprintf("Indexed %d songs. You can now identify music playing around you.", count)
		})
}

// recognizeSong records a short microphone sample and matches it against the
// local index. Nothing is uploaded and no account is required.
func (a *app) recognizeSong() {
	if a.recognitionSvc == nil || a.recognitionTask.busy() {
		return
	}
	if a.recognitionSvc.Count() == 0 {
		a.recognitionStatus = "Index your music library first."
		return
	}
	a.recognitionStatus = "Listening…"
	a.recognitionHit = nil
	startTask(a, &a.recognitionTask, noTimeout,
		func(ctx context.Context) (*recognition.Hit, error) {
			if err := a.waitForTools(ctx); err != nil {
				return nil, err
			}
			return a.recognitionSvc.Recognize(ctx)
		},
		func(hit *recognition.Hit, err error) {
			if err != nil {
				a.recognitionStatus = "Recognition failed: " + err.Error()
				return
			}
			if hit == nil {
				a.recognitionStatus = "No match in your indexed library."
				return
			}
			a.recognitionStatus = fmt.Sprintf("Match %.1f%%", hit.Score*100)
			a.recognitionHit = hit
		})
}

// playRecognitionHit resolves the identified song through YouTube Music and
// plays it in Echo. This is the only networked step in Echo Find.
func (a *app) playRecognitionHit(hit *recognition.Hit) {
	if hit == nil {
		return
	}
	query := strings.TrimSpace(hit.Title + " " + hit.Artist)
	a.run(func() {
		result, err := a.client().Search(context.Background(), query, youtube.SearchOptions{Params: youtube.SearchSongsParams})
		if err != nil || result == nil || len(result.Items) == 0 {
			a.update(func() { a.recognitionStatus = "Could not find this song on YouTube Music." })
			return
		}
		item := result.Items[0]
		a.update(func() {
			a.play(item, []youtube.MusicItem{item})
		})
	})
}

func (a *app) recognitionPage(c *ui.Context) {
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(720).Gap(20).Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					m3.Text(c, m3.TitleLarge, "Echo Find").TextColor(m3.Of(c).Scheme.OnSurface)
					m3.Text(c, m3.BodyMedium, "Offline recognition over the music on this device. Record a few seconds and find the matching song in your indexed library.").TextColor(m3.Of(c).Scheme.OnSurfaceVariant)
				})
				busy := a.recognitionTask.busy()
				ui.Row(c).Gap(12).Wrap().Children(func() {
					if m3.Button(c, m3.ButtonSpec{
						Label: "Index music library", Kind: m3.Tonal, Size: m3.Small40, Key: "rec-index", Disabled: busy,
					}).Clicked() {
						a.indexRecognitionLibrary()
					}
					if m3.Button(c, m3.ButtonSpec{
						Label: "Recognize song", Kind: m3.Filled, Size: m3.Small40, Key: "rec-listen", Disabled: busy,
					}).Clicked() {
						a.recognizeSong()
					}
				})
				m3.Text(c, m3.BodySmall, "Indexed folder: "+recognition.DefaultLibraryDir()).TextColor(m3.Of(c).Scheme.OnSurfaceVariant)
				if a.recognitionStatus != "" {
					m3.Text(c, m3.BodyMedium, a.recognitionStatus).TextColor(m3.Of(c).Scheme.OnSurfaceVariant)
				}
				if a.recognitionProgress != "" {
					m3.Text(c, m3.BodyMedium, a.recognitionProgress).TextColor(m3.Of(c).Scheme.OnSurfaceVariant)
				}
				if a.recognitionSvc != nil {
					m3.Text(c, m3.BodyMedium, fmt.Sprintf("%d songs indexed", a.recognitionSvc.Count())).TextColor(m3.Of(c).Scheme.OnSurfaceVariant)
				}
				if hit := a.recognitionHit; hit != nil {
					a.recognitionCard(c, hit)
				}
				if a.recognitionSvc != nil {
					history := a.recognitionSvc.History()
					if len(history) > 0 {
						ui.Column(c).Gap(6).Children(func() {
							m3.Text(c, m3.TitleSmall, "Recent matches").TextColor(m3.Of(c).Scheme.OnSurface)
							for _, entry := range history {
								label := entry.Title
								if entry.Artist != "" {
									label += " — " + entry.Artist
								}
								m3.Text(c, m3.BodyMedium, label).TextColor(m3.Of(c).Scheme.OnSurfaceVariant)
							}
						})
					}
				}
			})
		})
	})
}

func (a *app) recognitionCard(c *ui.Context, hit *recognition.Hit) {
	ui.Column(c).Gap(6).Children(func() {
		label := hit.Title
		if hit.Artist != "" {
			label += " — " + hit.Artist
		}
		m3.Text(c, m3.BodyLarge, label).TextColor(m3.Of(c).Scheme.OnSurface)
		if m3.Button(c, m3.ButtonSpec{
			Label: "Play in Echo", Kind: m3.Tonal, Size: m3.Small40, Key: "rec-play",
		}).Clicked() {
			a.playRecognitionHit(hit)
		}
	})
}
