package cookies

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChromiumProfileRootsBraveIncludesOriginOnLinux(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".config")

	roots := chromiumProfileRoots("brave", home, config, "", "linux")

	want := []string{
		filepath.Join(config, "BraveSoftware", "Brave-Browser"),
		filepath.Join(config, "BraveSoftware", "Brave-Origin"),
	}
	if len(roots) != len(want) {
		t.Fatalf("roots = %v, want %v", roots, want)
	}
	for i := range want {
		if roots[i] != want[i] {
			t.Fatalf("roots[%d] = %q, want %q", i, roots[i], want[i])
		}
	}
}

func TestChromiumProfileRootsDefaultsToConfigDir(t *testing.T) {
	home := t.TempDir()

	roots := chromiumProfileRoots("chrome", home, "", "", "linux")

	if len(roots) != 1 {
		t.Fatalf("roots = %v, want one root", roots)
	}
	want := filepath.Join(home, ".config", "google-chrome")
	if roots[0] != want {
		t.Fatalf("root = %q, want %q", roots[0], want)
	}
}

func TestChromiumProfileRootsUnknownBrowser(t *testing.T) {
	if roots := chromiumProfileRoots("unknown", t.TempDir(), t.TempDir(), "", "linux"); roots != nil {
		t.Fatalf("roots = %v, want none", roots)
	}
}

// A Brave Origin profile must be found even when the Brave Browser directory exists but holds no
// profile, which is what Omarchy leaves behind.
func TestBraveOriginProfileIsDiscovered(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".config")
	stub := filepath.Join(config, "BraveSoftware", "Brave-Browser")
	if err := os.MkdirAll(stub, 0o755); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(config, "BraveSoftware", "Brave-Origin", "Default")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "Cookies"), []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}

	var profiles []string
	for _, root := range chromiumProfileRoots("brave", home, config, "", "linux") {
		profiles = append(profiles, chromiumProfiles(root)...)
	}

	if len(profiles) != 1 || profiles[0] != profile {
		t.Fatalf("profiles = %v, want [%s]", profiles, profile)
	}
}

func TestBraveOriginProfileBecomesASelector(t *testing.T) {
	profile := filepath.Join("/home/user", ".config", "BraveSoftware", "Brave-Origin", "Default")

	selectors := profileSelectors("brave", []string{profile}, true)

	if len(selectors) != 2 {
		t.Fatalf("selectors = %v, want the profile and the bare browser", selectors)
	}
	if selectors[0] != "brave:"+profile {
		t.Fatalf("selectors[0] = %q, want %q", selectors[0], "brave:"+profile)
	}
	if selectors[1] != "brave" {
		t.Fatalf("selectors[1] = %q, want the bare browser", selectors[1])
	}
}
