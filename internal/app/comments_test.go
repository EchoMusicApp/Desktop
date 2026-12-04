package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/youtube"
)

func TestCommentsDialogOpensForCurrentSong(t *testing.T) {
	a := newTestApp(t)
	a.current = youtube.MusicItem{VideoID: "vid", Title: "Song"}
	a.openComments()
	if !a.commentsOpen {
		t.Fatal("comments dialog did not open")
	}
	tt := ui.NewTester(a.view, 900, 800)
	tt.Frame()
	if !tt.HasText("Comments") {
		t.Fatal("comments dialog did not render")
	}
}
