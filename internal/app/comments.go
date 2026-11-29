package app

import (
	"context"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

// openComments shows the comment sheet for the current song.
func (a *app) openComments() {
	videoID := a.current.VideoID
	if videoID == "" {
		return
	}
	a.commentsOpen = true
	a.commentsError = ""
	a.commentsPage = nil
	a.loadComments(videoID, false)
}

func (a *app) loadComments(idOrToken string, appendPage bool) {
	if a.commentsTask.busy() {
		return
	}
	startTask(a, &a.commentsTask, noTimeout,
		func(ctx context.Context) (*youtube.CommentPage, error) {
			if appendPage && a.commentsPage != nil {
				return a.client().ContinueComments(ctx, a.commentsPage.Continuation)
			}
			return a.client().GetComments(ctx, idOrToken)
		},
		func(page *youtube.CommentPage, err error) {
			if err != nil {
				a.commentsError = err.Error()
				return
			}
			if appendPage && a.commentsPage != nil {
				a.commentsPage.Comments = append(a.commentsPage.Comments, page.Comments...)
				a.commentsPage.Continuation = page.Continuation
				return
			}
			a.commentsPage = page
		})
}

func (a *app) commentsDialog(c *ui.Context) {
	if !a.commentsOpen {
		return
	}
	sc := m3.Of(c).Scheme
	m3.Dialog(c, &a.commentsOpen, 560, func() {
		ui.Column(c).Gap(12).Children(func() {
			m3.Text(c, m3.TitleMedium, "Comments").TextColor(sc.OnSurface)
			ui.Scroll(c).Height(420).Grow(1).Children(func() {
				ui.Column(c).Gap(14).Children(func() {
					if a.commentsPage == nil && a.commentsError == "" {
						m3.Text(c, m3.BodyMedium, "Loading comments…").TextColor(sc.OnSurfaceVariant)
					}
					if a.commentsError != "" {
						m3.Text(c, m3.BodyMedium, a.commentsError).TextColor(sc.Error)
					}
					if a.commentsPage != nil && len(a.commentsPage.Comments) == 0 {
						m3.Text(c, m3.BodyMedium, "No comments available.").TextColor(sc.OnSurfaceVariant)
					}
					if a.commentsPage != nil {
						for _, comment := range a.commentsPage.Comments {
							ui.Column(c).Gap(2).Children(func() {
								heading := comment.Author
								if comment.Published != "" {
									heading += " · " + comment.Published
								}
								m3.Text(c, m3.LabelMedium, heading).TextColor(sc.OnSurfaceVariant)
								m3.Text(c, m3.BodyMedium, comment.Text).TextColor(sc.OnSurface)
								if comment.Votes != "" || comment.ReplyCount > 0 {
									footer := comment.Votes + " likes"
									if comment.ReplyCount > 0 {
										footer += " · " + itoa(comment.ReplyCount) + " replies"
									}
									m3.Text(c, m3.BodySmall, footer).TextColor(sc.OnSurfaceVariant)
								}
							})
						}
					}
				})
			})
			if a.commentsPage != nil && a.commentsPage.Continuation != "" {
				if m3.Button(c, m3.ButtonSpec{
					Label: "Load more", Kind: m3.Tonal, Size: m3.Small40, Key: "comments-more",
				}).Clicked() {
					a.loadComments(a.commentsPage.Continuation, true)
				}
			}
		})
	})
}
