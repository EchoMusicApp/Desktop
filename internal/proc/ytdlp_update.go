package proc

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	ytdlpReleaseBase = "https://github.com/yt-dlp/yt-dlp/releases/latest/download/"
	ytdlpLatestURL   = "https://github.com/yt-dlp/yt-dlp/releases/latest"
)

// LatestYtDlpVersion checks GitHub Releases for the latest yt-dlp tag
// without hitting the rate-limited GitHub REST API.
func LatestYtDlpVersion(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, ytdlpLatestURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("check latest yt-dlp: %w", err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", fmt.Errorf("check latest yt-dlp: unexpected HTTP %d", resp.StatusCode)
	}
	if _, tag, ok := strings.Cut(loc, "/releases/tag/"); ok {
		tag = strings.TrimSpace(strings.TrimSuffix(tag, "/"))
		if tag != "" {
			return tag, nil
		}
	}
	return "", fmt.Errorf("check latest yt-dlp: unexpected redirect %q", loc)
}

// IsYtDlpUpdateAvailable reports whether latest is newer than current.
func IsYtDlpUpdateAvailable(current, latest string) bool {
	current = strings.TrimSpace(current)
	latest = strings.TrimSpace(latest)
	if latest == "" || current == "" || current == "unknown" || current == "not found" {
		return false
	}
	curParts := strings.Split(current, ".")
	latParts := strings.Split(latest, ".")
	n := max(len(curParts), len(latParts))
	for i := range n {
		var c, l int
		if i < len(curParts) {
			fmt.Sscanf(curParts[i], "%d", &c)
		}
		if i < len(latParts) {
			fmt.Sscanf(latParts[i], "%d", &l)
		}
		if l != c {
			return l > c
		}
	}
	return false
}

func ytdlpAssetName(goos, goarch string) (string, error) {
	switch goos {
	case "darwin":
		return "yt-dlp_macos", nil
	case "windows":
		return "yt-dlp.exe", nil
	case "linux":
		switch goarch {
		case "arm64":
			return "yt-dlp_linux_aarch64", nil
		case "amd64":
			return "yt-dlp_linux", nil
		}
	}
	return "", fmt.Errorf("yt-dlp self-update is not supported on %s/%s", goos, goarch)
}

// UpdateYtDlp downloads the latest official yt-dlp release binary into
// <ToolsDir>/bin/ and verifies it runs, returning the installed version.
func UpdateYtDlp(ctx context.Context) (string, error) {
	dir := ToolsDir()
	if dir == "" {
		return "", fmt.Errorf("tools directory is not configured")
	}
	asset, err := ytdlpAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", fmt.Errorf("create tools bin dir: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ytdlpReleaseBase+asset, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download yt-dlp: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download yt-dlp: unexpected HTTP %d", resp.StatusCode)
	}

	tmp, err := os.CreateTemp(binDir, "yt-dlp-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("write yt-dlp: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close yt-dlp: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return "", fmt.Errorf("chmod yt-dlp: %w", err)
	}

	dest := filepath.Join(binDir, exeName("yt-dlp"))
	if err := os.Rename(tmpPath, dest); err != nil {
		return "", fmt.Errorf("install yt-dlp: %w", err)
	}
	cleanup = false

	out, err := Command(ctx, dest, "--version").Output()
	if err != nil {
		return "", fmt.Errorf("verify yt-dlp: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
