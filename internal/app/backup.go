package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/fsutil"
	"github.com/EchoMusicApp/Echo-Music/internal/history"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/settings"
)

const (
	backupKind   = "echo-music-desktop-backup"
	maxPickedLen = 32 << 20
)

type backupFile struct {
	Kind     string          `json:"kind"`
	Version  int             `json:"version"`
	Settings json.RawMessage `json:"settings"`
	History  []history.Entry `json:"history"`
}

var backupFilter = []mygo.FileFilter{{Name: "Echo Music backup", Extensions: []string{"json"}}}

func (a *app) backupData() ([]byte, error) {
	if !a.historyLoaded {
		return nil, errors.New("your listening history is still loading, try again in a moment")
	}
	portable := a.settings.Portable()
	kept, err := json.Marshal(portable)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(backupFile{Kind: backupKind, Version: 1, Settings: kept, History: a.history}, "", "  ")
}

func (a *app) restoreBackup(data []byte) error {
	var file backupFile
	if err := json.Unmarshal(data, &file); err != nil || file.Kind != backupKind {
		return errors.New("this file is not an Echo Music backup")
	}
	if file.Version != 1 {
		return errors.New("this backup was made by a newer Echo Music")
	}
	if !a.historyLoaded {
		return errors.New("your listening history is still loading, try again in a moment")
	}
	next, err := settings.Parse(file.Settings)
	if err != nil {
		return errors.New("the settings in this backup are damaged")
	}
	next.TakeLocal(&a.settings)
	previous := a.settings
	a.settings = next
	a.applyReloadedSettings(previous)
	a.saveSettings()
	before := len(a.history)
	a.history = history.Merge(a.history, file.History)
	a.stats.valid = false
	a.saveHistory()
	a.notice = fmt.Sprintf("Backup restored, with %d new plays", max(len(a.history)-before, 0))
	a.refresh()
	return nil
}

func (a *app) saveBackup() {
	data, err := a.backupData()
	if err != nil {
		a.backupError = sentence(err)
		return
	}
	a.backupError = ""
	parent := a.desktop.window()
	name := "Echo Music backup " + time.Now().Format("2006-01-02") + ".json"
	type saved struct {
		path string
		err  error
	}
	spawn(a, func() saved {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, Title: "Save backup", DefaultPath: name, Filters: backupFilter})
		if err != nil || path == "" {
			return saved{err: err}
		}
		return saved{path, fsutil.WriteFileAtomic(path, data, 0o600)}
	}, func(s saved) {
		switch {
		case s.err != nil:
			a.backupError = "Could not save the backup: " + firstLine(s.err.Error())
		case s.path != "":
			a.notice = "Backup saved as " + filepath.Base(s.path)
		}
	})
}

type pickedFile struct {
	name string
	data []byte
	err  error
}

func (a *app) pickFile(title string, filters []mygo.FileFilter, use func(pickedFile)) {
	parent := a.desktop.window()
	spawn(a, func() pickedFile {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, Filters: filters})
		if err != nil || len(paths) == 0 {
			return pickedFile{err: err}
		}
		data, err := readPicked(paths[0])
		return pickedFile{filepath.Base(paths[0]), data, err}
	}, func(f pickedFile) {
		if f.err != nil || f.name != "" {
			use(f)
		}
	})
}

func readPicked(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxPickedLen+1))
	if err == nil && len(data) > maxPickedLen {
		err = errors.New("the file is too large")
	}
	return data, err
}

func sentence(err error) string {
	text := firstLine(err.Error())
	return strings.ToUpper(text[:1]) + text[1:] + "."
}

func (a *app) chooseBackup() {
	a.backupError = ""
	a.pickFile("Choose a backup", backupFilter, func(f pickedFile) {
		err := f.err
		if err == nil {
			err = a.restoreBackup(f.data)
		}
		if err != nil {
			a.backupError = sentence(err)
		}
	})
}

func (a *app) backupCard(c *ui.Context) {
	a.settingsCard(c, "Backup and import", m3.IconFolder, func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Wrap().Children(func() {
			settingLabel(c, "Backup", "Save your settings and listening history to a file, or bring them back from one. Restoring replaces your settings and adds missing plays. Accounts, passwords, paired phones and extension addresses are never in the file.").Grow(1).Basis(320)
			ui.Row(c).Gap(8).Children(func() {
				if m3.Button(c, m3.ButtonSpec{Label: "Restore", Kind: m3.Outlined, Size: m3.Small40, Key: "restore-backup"}).Clicked() {
					a.chooseBackup()
				}
				if m3.Button(c, m3.ButtonSpec{Label: "Save backup", Kind: m3.Tonal, Size: m3.Small40, Key: "save-backup"}).Clicked() {
					a.saveBackup()
				}
			})
		})
		if a.backupError != "" {
			m3.Text(c, m3.BodyMedium, a.backupError).TextColor(m3.Of(c).Scheme.Error).MaxLines(3)
		}
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Import a playlist", "Open an M3U or CSV file, such as a Spotify playlist exported to CSV. Echo Music finds each song on YouTube Music.").Grow(1)
			if m3.Button(c, m3.ButtonSpec{Label: "Choose file", Kind: m3.Tonal, Size: m3.Small40, Key: "import-playlist"}).Clicked() {
				a.choosePlaylistFile()
			}
		})
	})
}
