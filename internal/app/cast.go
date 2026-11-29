package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/EchoMusicApp/Echo-Music/internal/cast"
	"github.com/EchoMusicApp/Echo-Music/internal/m3"
)

type castRelay struct {
	server *http.Server
	port   int
	app    *app
}

func (r *castRelay) url(host string) string {
	ip := lanAddress(host)
	if ip == "" {
		ip = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(ip, strconv.Itoa(r.port)) + "/audio?id="
}

func lanAddress(prefer string) string {
	var fallback string
	if interfaces, err := net.Interfaces(); err == nil {
		for _, iface := range interfaces {
			addresses, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, address := range addresses {
				ipNet, ok := address.(*net.IPNet)
				if !ok || ipNet.IP.To4() == nil || ipNet.IP.IsLoopback() {
					continue
				}
				ip := ipNet.IP.String()
				if strings.HasPrefix(ip, prefer) {
					return ip
				}
				if strings.HasPrefix(ip, "192.168.") || strings.HasPrefix(ip, "10.") {
					fallback = ip
				} else if fallback == "" {
					fallback = ip
				}
			}
		}
	}
	return fallback
}

func (r *castRelay) serveHTTP(w http.ResponseWriter, request *http.Request) {
	if request.URL.Path != "/audio" {
		http.NotFound(w, request)
		return
	}
	videoID := request.URL.Query().Get("id")
	if videoID == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	url, _, err := r.app.streams.Get(request.Context(), videoID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	upstream, err := http.NewRequestWithContext(request.Context(), http.MethodGet, url, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if value := request.Header.Get("Range"); value != "" {
		upstream.Header.Set("Range", value)
	}
	upstream.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/126.0.0.0 Safari/537.36")
	response, err := http.DefaultClient.Do(upstream)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	status := response.StatusCode
	if status != http.StatusOK && status != http.StatusPartialContent {
		http.Error(w, fmt.Sprintf("upstream HTTP %d", status), http.StatusBadGateway)
		return
	}
	for _, header := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if value := response.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}
	w.WriteHeader(status)
	_, _ = io.Copy(w, response.Body)
}

func (a *app) startCastRelay() {
	if a.castRelay != nil {
		return
	}
	listener, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		a.castStatus = "Cast relay could not start: " + err.Error()
		return
	}
	relay := &castRelay{app: a, port: listener.Addr().(*net.TCPAddr).Port}
	relay.server = &http.Server{Handler: http.HandlerFunc(relay.serveHTTP), ReadHeaderTimeout: 5 * time.Second}
	a.castRelay = relay
	go func() { _ = relay.server.Serve(listener) }()
}

func (a *app) stopCastRelay() {
	if a.castRelay == nil {
		return
	}
	_ = a.castRelay.server.Close()
	a.castRelay = nil
}

// syncCast only tears Cast down. The LAN audio relay is never started
// automatically: it is created when a receiver is connected and closed as
// soon as the session ends, so no LAN listener runs while Cast is unused.
func (a *app) syncCast() {
	if !a.settings.Cast {
		if a.castClient != nil {
			a.castClient.Close()
			a.castClient = nil
		}
		a.stopCastRelay()
	}
}

func (a *app) scanCastDevices() {
	if a.castTask.busy() {
		return
	}
	a.castStatus = "Looking for Cast devices…"
	startTask(a, &a.castTask, noTimeout,
		func(ctx context.Context) ([]cast.Device, error) {
			return cast.Discover(ctx, 6*time.Second), nil
		},
		func(devices []cast.Device, err error) {
			if err != nil {
				a.castStatus = "Discovery failed: " + err.Error()
				return
			}
			a.castDevices = devices
			if len(devices) == 0 {
				a.castStatus = "No Cast devices found on this network."
			} else {
				a.castStatus = fmt.Sprintf("%d device(s) found.", len(devices))
			}
		})
}

func (a *app) connectCast(device cast.Device) {
	a.startCastRelay()
	if a.castRelay == nil {
		return
	}
	client := &cast.Client{}
	if err := client.Connect(device); err != nil {
		a.castStatus = "Could not connect to " + device.Name + ": " + err.Error()
		return
	}
	a.castClient = client
	a.castStatus = "Connected to " + device.Name
	if a.current.VideoID == "" {
		return
	}
	castURL := a.castRelay.url(device.Host) + a.current.VideoID
	mediaURL, duration, err := a.streams.Get(context.Background(), a.current.VideoID)
	if err != nil {
		duration = parseDuration(a.current.Duration)
	}
	contentType := "audio/mpeg"
	if strings.Contains(mediaURL, ".m4a") || strings.Contains(mediaURL, "audio/mp4") {
		contentType = "audio/mp4"
	}
	a.pause()
	if err := client.Load(castURL, contentType, a.current.Title, shownArtist(a.current), a.current.Thumbnail, duration); err != nil {
		a.castStatus = "Cast load failed: " + err.Error()
		return
	}
	a.castStatus = "Playing on " + device.Name
}

func (a *app) castPage(c *ui.Context) {
	sc := m3.Of(c).Scheme
	ui.Scroll(c).Grow(1).TrackScroll(a.page.scroll).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, pageGutter, a.clearance()).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(720).Gap(16).Children(func() {
				m3.Text(c, m3.TitleLarge, "Google Cast").TextColor(sc.OnSurface)
				m3.Text(c, m3.BodyMedium, "Play the current song on a Chromecast or Cast-capable TV on your network.").TextColor(sc.OnSurfaceVariant)
				if a.castStatus != "" {
					m3.Text(c, m3.BodyMedium, a.castStatus).TextColor(sc.OnSurfaceVariant)
				}
				ui.Row(c).Gap(8).Wrap().Children(func() {
					if m3.Button(c, m3.ButtonSpec{Label: "Scan devices", Kind: m3.Tonal, Size: m3.Small40, Key: "cast-scan"}).Clicked() {
						a.scanCastDevices()
					}
					if a.castClient != nil {
						if m3.Button(c, m3.ButtonSpec{Label: "Play/Pause", Kind: m3.Tonal, Size: m3.Small40, Key: "cast-toggle"}).Clicked() {
							if a.castClient.Playing() {
								_ = a.castClient.Pause()
							} else {
								_ = a.castClient.Play()
							}
						}
						if m3.Button(c, m3.ButtonSpec{Label: "Stop", Kind: m3.Outlined, Size: m3.Small40, Key: "cast-stop"}).Clicked() {
							_ = a.castClient.Stop()
						}
						if m3.Button(c, m3.ButtonSpec{Label: "Disconnect", Kind: m3.Outlined, Size: m3.Small40, Key: "cast-disconnect"}).Clicked() {
							a.castClient.Close()
							a.castClient = nil
							a.stopCastRelay()
							a.castStatus = "Disconnected"
						}
					}
				})
				for _, device := range a.castDevices {
					device := device
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Gap(2).Grow(1).Children(func() {
							m3.Text(c, m3.BodyLarge, device.Name).TextColor(sc.OnSurface)
							m3.Text(c, m3.BodySmall, device.Kind+" · "+device.Host+":"+strconv.Itoa(device.Port)).TextColor(sc.OnSurfaceVariant)
						})
						if m3.Button(c, m3.ButtonSpec{Label: "Connect", Kind: m3.Tonal, Size: m3.Small40, Key: "cast-connect-" + device.Host}).Clicked() {
							a.connectCast(device)
						}
					})
				}
			})
		})
	})
}
