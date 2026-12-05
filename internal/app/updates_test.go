package app

import "testing"

func TestUpdateVersionFinalReleaseSupersedesPrerelease(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"1.2.3", "1.2.3-beta.1", true},
		{"v1.2.3+build-2", "1.2.3-rc.1+build.1", true},
		{"1.2.3", "1.2.3+build-1", false},
		{"1.2.3-rc.1", "1.2.3", false},
		{"1.2.4", "1.2.3", true},
		{"1.2.3", "1.2.4-beta", false},
	} {
		if got := isNewerVersion(tc.latest, tc.current); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}
