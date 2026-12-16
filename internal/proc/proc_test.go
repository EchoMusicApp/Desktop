package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestToolPrefersUpdatedAndSystemYtDlp(t *testing.T) {
	origDir := ToolsDir()
	origPrefer := PreferSystemYtDlp()
	t.Cleanup(func() {
		SetToolsDir(origDir)
		SetPreferSystemYtDlp(origPrefer)
	})

	tmp := t.TempDir()
	toolsRoot := filepath.Join(tmp, "tools")
	binDir := filepath.Join(toolsRoot, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	updatedBin := filepath.Join(binDir, exeName("yt-dlp"))
	if err := os.WriteFile(updatedBin, []byte("#!/bin/sh\necho updated\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	sysDir := filepath.Join(tmp, "sysbin")
	if err := os.MkdirAll(sysDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sysBin := filepath.Join(sysDir, exeName("yt-dlp"))
	if err := os.WriteFile(sysBin, []byte("#!/bin/sh\necho system\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", sysDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	SetToolsDir(toolsRoot)
	SetPreferSystemYtDlp(false)
	got, err := Tool("yt-dlp")
	if err != nil {
		t.Fatalf("Tool(yt-dlp) failed: %v", err)
	}
	if got != updatedBin {
		t.Fatalf("expected updated binary %q, got %q", updatedBin, got)
	}

	SetPreferSystemYtDlp(true)
	got, err = Tool("yt-dlp")
	if err != nil {
		t.Fatalf("Tool(yt-dlp) with PreferSystemYtDlp failed: %v", err)
	}
	if got != sysBin {
		t.Fatalf("expected system binary %q, got %q", sysBin, got)
	}
}

func TestYtdlpAssetName(t *testing.T) {
	name, err := ytdlpAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatalf("unexpected error for %s/%s: %v", runtime.GOOS, runtime.GOARCH, err)
	}
	if name == "" {
		t.Fatal("expected non-empty asset name")
	}
}

func TestIsYtDlpUpdateAvailable(t *testing.T) {
	cases := []struct {
		current string
		latest  string
		want    bool
	}{
		{"2026.12.11", "2026.12.12", true},
		{"2026.12.12", "2026.12.12", false},
		{"2026.12.12", "2026.12.12.1", true},
		{"2026.12.13", "2026.12.12", false},
		{"unknown", "2026.12.12", false},
		{"not found", "2026.12.12", false},
		{"", "2026.12.12", false},
	}
	for _, tc := range cases {
		if got := IsYtDlpUpdateAvailable(tc.current, tc.latest); got != tc.want {
			t.Errorf("IsYtDlpUpdateAvailable(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
		}
	}
}
