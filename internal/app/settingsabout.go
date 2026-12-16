package app

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/m3"
	"github.com/EchoMusicApp/Echo-Music/internal/proc"
	"github.com/EchoMusicApp/Echo-Music/internal/report"
)

func (a *app) updatesCard(c *ui.Context) {
	a.settingsCard(c, "Updates", m3.IconRefresh, func() {
		version := currentAppVersion()
		ui.Column(c).Gap(12).Children(func() {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				settingLabel(c, "Echo Music "+version, a.updateSubtitle()).Grow(1)
				label := "Check for updates"
				if a.updates.check.busy() {
					label = "Checking…"
				}
				if m3.Button(c, m3.ButtonSpec{
					Label: label, Kind: m3.Tonal, Size: m3.Small40, Disabled: a.updates.check.busy(), Key: "check-updates",
				}).Clicked() {
					a.checkForUpdates(true)
				}
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				settingLabel(c, "Check automatically", "Check GitHub releases for a new version once a day.").Grow(1)
				on := a.autoCheckUpdatesOn()
				if m3.Switch(c, &on, "Check automatically").Changed() {
					a.setAutoCheckUpdates(on)
				}
			})
		})
	})
}

func (a *app) updateSubtitle() string {
	if a.updates.available != "" {
		return "Echo Music " + a.updates.available + " is available."
	}
	if !a.updates.lastChecked.IsZero() {
		return "Last checked " + a.updates.lastChecked.Format("Jan 2, 15:04") + "."
	}
	return "Checks version tags from GitHub releases."
}

type supportOption struct {
	key, title, subtitle, target string
	isLink                       bool
}

var supportOptions = []supportOption{
	{key: "coffee", title: "Buy Me a Coffee", subtitle: "buymeacoffee.com/iad1tya", target: "https://buymeacoffee.com/iad1tya", isLink: true},
	{key: "upi", title: "UPI / GPay", subtitle: "iad1tya@upi", target: "iad1tya@upi"},
	{key: "github", title: "GitHub Sponsors", subtitle: "github.com/sponsors/iad1tya", target: "https://github.com/sponsors/iad1tya", isLink: true},
	{key: "patreon", title: "Patreon", subtitle: "patreon.com/cw/iad1tya", target: "https://www.patreon.com/cw/iad1tya", isLink: true},
	{key: "btc", title: "Bitcoin", subtitle: "bc1qcvyr7eekha8uytmffcvgzf4h7xy7shqzke35fy", target: "bc1qcvyr7eekha8uytmffcvgzf4h7xy7shqzke35fy"},
	{key: "eth", title: "Ethereum", subtitle: "0x51bc91022E2dCef9974D5db2A0e22d57B360e700", target: "0x51bc91022E2dCef9974D5db2A0e22d57B360e700"},
	{key: "sol", title: "Solana", subtitle: "9wjca3EQnEiqzqgy7N5iqS1JGXJiknMQv6zHgL96t94S", target: "9wjca3EQnEiqzqgy7N5iqS1JGXJiknMQv6zHgL96t94S"},
}

func (a *app) supportCard(c *ui.Context) {
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "Support my work", m3.IconCoffee, func() {
		m3.Text(c, m3.BodyMedium, "Every coffee, sponsorship, or share keeps the projects going.").TextColor(sc.OnSurfaceVariant)
		ui.Column(c).Gap(2).Children(func() {
			for i, opt := range supportOptions {
				if i > 0 {
					ui.Box(c).Height(1).FillWidth().Background(sc.OutlineVariant.Alpha(0.12))
				}
				ui.Row(c).Gap(16).AlignItems(ui.Center).Padding(8, 0).Children(func() {
					settingLabel(c, opt.title, opt.subtitle).Grow(1).MinWidth(0)
					if opt.isLink {
						if m3.Button(c, m3.ButtonSpec{Label: "Visit", Kind: m3.Tonal, Size: m3.Small40, Key: "support-visit-" + opt.key}).Clicked() {
							a.openSupportURL(opt.title, opt.target)
						}
					} else {
						if m3.Button(c, m3.ButtonSpec{Label: "Copy", Kind: m3.Tonal, Size: m3.Small40, Key: "support-copy-" + opt.key}).Clicked() {
							c.WriteClipboard(opt.target)
							a.notice = "Copied " + opt.title + " address"
						}
					}
				})
			}
		})
	})
}

func (a *app) openSupportURL(name, link string) {
	spawn(a, func() error { return a.openURL(link) }, func(err error) {
		if err != nil {
			a.notice = "Could not open " + name + ": " + err.Error()
		}
	})
}

type githubContributor struct {
	Login         string `json:"login"`
	AvatarURL     string `json:"avatar_url"`
	HTMLURL       string `json:"html_url"`
	Contributions int    `json:"contributions"`
	Type          string `json:"type"`
}

func (a *app) loadContributors() {
	if a.contributorsLoaded || a.contributorsLookup.busy() {
		return
	}
	a.contributorsErr = ""
	startTask(a, &a.contributorsLookup, 10*time.Second, func(ctx context.Context) ([]githubContributor, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/EchoMusicApp/Desktop/contributors?per_page=30", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, context.DeadlineExceeded
		}
		var all []githubContributor
		if err := json.NewDecoder(resp.Body).Decode(&all); err != nil {
			return nil, err
		}
		out := make([]githubContributor, 0, len(all))
		for _, c := range all {
			if c.Type == "Bot" || strings.HasSuffix(c.Login, "[bot]") || c.Login == "" {
				continue
			}
			out = append(out, c)
		}
		return out, nil
	}, func(list []githubContributor, err error) {
		a.contributorsLoaded = true
		if err != nil {
			a.contributorsErr = "Could not load contributors right now."
			return
		}
		a.contributors = list
	})
}

func (a *app) contributorsCard(c *ui.Context) {
	a.loadContributors()
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "Contributors", m3.IconPerson, func() {
		m3.Text(c, m3.BodyMedium, "People who built and contributed to Echo Music Desktop on GitHub.").TextColor(sc.OnSurfaceVariant)
		switch {
		case a.contributorsLookup.busy():
			m3.Text(c, m3.BodySmall, "Loading contributors…").TextColor(sc.OnSurfaceVariant)
		case a.contributorsErr != "":
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				m3.Text(c, m3.BodySmall, a.contributorsErr).TextColor(sc.OnSurfaceVariant).Grow(1)
				if m3.Button(c, m3.ButtonSpec{Label: "Retry", Kind: m3.Tonal, Size: m3.Small40, Key: "contributors-retry"}).Clicked() {
					a.contributorsLoaded = false
					a.loadContributors()
				}
			})
		case len(a.contributors) == 0:
			m3.Text(c, m3.BodySmall, "No contributors found.").TextColor(sc.OnSurfaceVariant)
		default:
			ui.Row(c).Gap(10).Wrap().Children(func() {
				for _, contrib := range a.contributors {
					person := contrib
					card := ui.ButtonBase(c.Key("contrib-" + person.Login))
					card.Padding(8, 12, 8, 8).Gap(10).Radius(m3.Large).AlignItems(ui.Center).
						Cursor(ui.CursorPointer).
						Background(m3.StateFill(sc.SurfaceContainerHigh, sc.OnSurface, card.Hovered(), card.Pressed(), card.FocusVisible())).
						Border(1, sc.OutlineVariant.Alpha(0.24)).
						Label(person.Login + " on GitHub")
					card.Children(func() {
						avatarURL := person.AvatarURL
						if avatarURL != "" && !strings.Contains(avatarURL, "s=") {
							sep := "?"
							if strings.Contains(avatarURL, "?") {
								sep = "&"
							}
							avatarURL += sep + "s=80"
						}
						a.avatar(c, person.Login, avatarURL, 80, 34)
						ui.Column(c).Gap(1).Children(func() {
							m3.EmphasizedText(c, m3.LabelLarge, person.Login).TextColor(sc.OnSurface).SingleLine()
							unit := "commits"
							if person.Contributions == 1 {
								unit = "commit"
							}
							m3.Text(c, m3.LabelSmall, strconv.Itoa(person.Contributions)+" "+unit).TextColor(sc.OnSurfaceVariant).SingleLine()
						})
					})
					if card.Clicked() {
						a.openSupportURL(person.Login, person.HTMLURL)
					}
				}
			})
		}
	})
}

func (a *app) loadToolVersions() {
	if a.toolsLoaded || a.toolsLookup.busy() {
		return
	}
	version := mygo.App.Version()
	startTask(a, &a.toolsLookup, reportTimeout, func(ctx context.Context) (report.Info, error) {
		return a.collectInfo(ctx, version), nil
	}, func(info report.Info, _ error) {
		a.tools, a.toolsLoaded = info, true
		if a.ytdlpLatest == "" {
			a.checkAndAutoUpdateYtDlp()
		}
	})
}

const ytdlpUpdateTimeout = 2 * time.Minute

type ytdlpCheckResult struct {
	current   string
	latest    string
	available bool
	status    string
}

func (a *app) checkAndAutoUpdateYtDlp() {
	if a.ytdlpCheck.busy() || a.ytdlpUpdate.busy() {
		return
	}
	preferSystem := a.settings.PreferSystemYtDlp
	startTask(a, &a.ytdlpCheck, ytdlpUpdateTimeout, func(ctx context.Context) (ytdlpCheckResult, error) {
		current := report.YtDlp(ctx)
		latest, err := proc.LatestYtDlpVersion(ctx)
		if err != nil {
			return ytdlpCheckResult{current: current}, nil
		}
		if !proc.IsYtDlpUpdateAvailable(current, latest) {
			return ytdlpCheckResult{current: current, latest: latest}, nil
		}
		if preferSystem {
			return ytdlpCheckResult{current: current, latest: latest, available: true}, nil
		}
		newVer, err := proc.UpdateYtDlp(ctx)
		if err != nil {
			return ytdlpCheckResult{current: current, latest: latest, available: true}, err
		}
		log.Printf("yt-dlp auto-updated from %s to %s", current, newVer)
		return ytdlpCheckResult{
			current: newVer,
			latest:  latest,
			status:  "Updated yt-dlp to " + newVer,
		}, nil
	}, func(res ytdlpCheckResult, err error) {
		if res.current != "" {
			a.tools.YtDlp = res.current
		}
		if res.latest != "" {
			a.ytdlpLatest = res.latest
		}
		a.ytdlpUpdateAvailable = res.available
		if err != nil {
			a.ytdlpUpdateError = err.Error()
		} else if res.status != "" {
			a.ytdlpUpdateError = ""
			a.ytdlpUpdateStatus = res.status
		}
	})
}

func (a *app) toolsCard(c *ui.Context) {
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "Playback tools", m3.IconSettings, func() {
		yt, ff := "Looking up…", "Looking up…"
		if a.toolsLoaded || a.tools.YtDlp != "" {
			if a.tools.YtDlp != "" {
				yt = a.tools.YtDlp
			}
			if a.toolsLoaded {
				ff = a.tools.FFmpeg
			}
		}
		desc := "Finds the audio of each track. The full build includes it; the minimal build uses PATH and needs Node.js or Bun."
		if a.ytdlpUpdateAvailable || a.ytdlpUpdate.busy() {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				settingLabel(c, "yt-dlp "+yt, desc).Grow(1)
				label := "Update yt-dlp"
				if a.ytdlpUpdate.busy() {
					label = "Updating…"
				}
				if m3.Button(c, m3.ButtonSpec{
					Label: label, Kind: m3.Tonal, Size: m3.Small40, Disabled: a.ytdlpUpdate.busy(), Key: "update-ytdlp",
				}).Clicked() {
					a.updateYtDlp()
				}
			})
		} else {
			settingLabel(c, "yt-dlp "+yt, desc)
		}
		if a.ytdlpUpdateError != "" {
			m3.Text(c, m3.BodyMedium, a.ytdlpUpdateError).TextColor(sc.Error).MaxLines(3)
		} else if a.ytdlpUpdateStatus != "" {
			m3.Text(c, m3.BodyMedium, a.ytdlpUpdateStatus).TextColor(sc.OnSurfaceVariant).MaxLines(2)
		}
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Prefer system yt-dlp", "Use yt-dlp from PATH before the bundled or downloaded version.").Grow(1)
			on := a.settings.PreferSystemYtDlp
			if m3.Switch(c, &on, "Prefer system yt-dlp").Changed() {
				a.settings.PreferSystemYtDlp = on
				proc.SetPreferSystemYtDlp(on)
				a.saveSettings()
				a.toolsLoaded = false
				a.ytdlpLatest = ""
				a.ytdlpUpdateAvailable = false
				a.loadToolVersions()
			}
		})
		settingLabel(c, "ffmpeg "+ff, "Decodes audio for playback. The full build includes it; the minimal build uses the version on PATH.")
	})
}

func (a *app) updateYtDlp() {
	a.ytdlpUpdateError = ""
	a.ytdlpUpdateStatus = ""
	startTask(a, &a.ytdlpUpdate, ytdlpUpdateTimeout, func(ctx context.Context) (string, error) {
		return proc.UpdateYtDlp(ctx)
	}, func(version string, err error) {
		if err != nil {
			a.ytdlpUpdateError = err.Error()
			return
		}
		a.tools.YtDlp = version
		a.ytdlpUpdateAvailable = false
		a.ytdlpUpdateStatus = "Updated yt-dlp to " + version
		a.toolsLoaded = false
		a.loadToolVersions()
	})
}

const reportTimeout = 30 * time.Second

func (a *app) reportCard(c *ui.Context) {
	sc := m3.Of(c).Scheme
	a.settingsCard(c, "Support", m3.IconError, func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			settingLabel(c, "Something not working?", "Open a new issue on GitHub with the Echo Music, system, yt-dlp and ffmpeg versions filled in. Nothing about your account or listening is included.").Grow(1)
			spec := m3.ButtonSpec{Label: "Report a problem", Kind: m3.Tonal, Size: m3.Small40, Key: "report-problem"}
			if a.report.busy() {
				spec.Disabled = true
			}
			if m3.Button(c, spec).Clicked() {
				a.reportProblem()
			}
		})
		if a.reportError != "" {
			m3.Text(c, m3.BodyMedium, a.reportError).TextColor(sc.Error).MaxLines(3)
		}
	})
}

func (a *app) reportProblem() {
	a.reportError = ""
	version := mygo.App.Version()
	startTask(a, &a.report, reportTimeout, func(ctx context.Context) (string, error) {
		return a.collectInfo(ctx, version).URL(), nil
	}, func(link string, err error) {
		if err == nil {
			err = a.openURL(link)
		}
		if err != nil {
			log.Printf("report: %v", err)
			a.reportError = "Could not open the browser: " + err.Error()
		}
	})
}

func (a *app) logsCard(c *ui.Context) {
	a.settingsCard(c, "Logs", m3.IconFolder, func() {
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			body := "Echo Music keeps a log of what it does and what goes wrong, with no passwords or cookies in it."
			if a.logsDir == "" {
				body = "Echo Music could not open its log file, so nothing is being logged."
			}
			settingLabel(c, "Log files", body).Grow(1)
			if m3.Button(c, m3.ButtonSpec{Label: "Open logs folder", Kind: m3.Tonal, Size: m3.Small40, Disabled: a.logsDir == "", Key: "open-logs"}).Clicked() {
				a.openLogs()
			}
		})
	})
}

func (a *app) openLogs() {
	dir := a.logsDir
	if dir == "" {
		return
	}
	spawn(a, func() error { return a.openPath(dir) }, func(err error) {
		if err != nil {
			a.notice = "Could not open the logs folder: " + err.Error()
		}
	})
}
