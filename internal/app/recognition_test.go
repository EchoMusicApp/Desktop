package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/recognition"
)

func TestEchoFindPageOpensAndExplainsEmptyIndex(t *testing.T) {
	a := newTestApp(t)
	a.recognitionSvc = recognition.New(t.TempDir())
	a.router.Push("/recognition")
	tt := ui.NewTester(a.view, 900, 900)
	tt.Frame()
	if !tt.HasText("Echo Find") {
		t.Fatal("Echo Find page did not render")
	}
	if !tt.HasText("0 songs indexed") {
		t.Fatal("index count is not shown")
	}
	if err := tt.Click("Recognize song"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.recognitionStatus != "Index your music library first." {
		t.Fatalf("status = %q", a.recognitionStatus)
	}
}
