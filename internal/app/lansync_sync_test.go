package app

import (
	"testing"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/lansync"
)

func TestHostPairDialogShowsCodeAndRetryOnDeliveryError(t *testing.T) {
	a := newTestApp(t)
	a.hostPair = &hostPairState{
		open:      true,
		peer:      lansync.Peer{ID: "s25", Name: "Galaxy S25", Host: "192.168.1.50", Port: 45870},
		code:      "123456",
		expiresAt: time.Now().Add(45 * time.Second),
		err:       "Delivery unconfirmed",
	}

	tt := open(a, "/home")
	mustShow(t, tt, "123 456", "Delivery unconfirmed", "Retry")
}

func TestAppLANHandlerOnPairStartPreservesDiscoveredPortOverDefault(t *testing.T) {
	a := newTestApp(t)
	a.lanPeers = []lansync.Peer{
		{ID: "s25", Name: "Galaxy S25", Platform: "android", Host: "192.168.1.50", Port: 51234},
	}

	(&appLANHandler{a: a}).OnPairStart(lansync.PairStartPayload{
		DeviceID: "s25",
		Host:     "192.168.1.50",
	})

	if a.pairDialog == nil || !a.pairDialog.open {
		t.Fatal("expected pairDialog to open")
	}
	if a.pairDialog.peer.Port != 51234 {
		t.Fatalf("expected discovered port 51234, got %d", a.pairDialog.peer.Port)
	}
}

func TestHandleDesktopPairVerifyLocksOutAfterMaxAttempts(t *testing.T) {
	a := newTestApp(t)
	a.hostPair = &hostPairState{
		open:      true,
		peer:      lansync.Peer{ID: "s25", Name: "Galaxy S25", Host: "192.168.1.50", Port: 45870},
		code:      "654321",
		expiresAt: time.Now().Add(time.Minute),
	}

	for i := 1; i < maxPairVerifyAttempts; i++ {
		resp := a.handleDesktopPairVerify(lansync.PairVerifyRequest{DeviceID: "s25", Code: "000000"})
		if resp.OK {
			t.Fatalf("attempt %d: expected failure", i)
		}
		if a.hostPair == nil {
			t.Fatalf("attempt %d: session invalidated too early", i)
		}
	}

	resp := a.handleDesktopPairVerify(lansync.PairVerifyRequest{DeviceID: "s25", Code: "000000"})
	if resp.OK {
		t.Fatal("expected lockout failure")
	}
	if a.hostPair != nil {
		t.Fatal("expected pairing session to be invalidated after max failed attempts")
	}
	// Even the right code fails once locked out.
	resp = a.handleDesktopPairVerify(lansync.PairVerifyRequest{DeviceID: "s25", Code: "654321"})
	if resp.OK {
		t.Fatal("expected failure after lockout even with correct code")
	}
}

func TestLANSyncDefaultsOff(t *testing.T) {
	a := newTestApp(t)
	a.settings.LANSync = nil
	if a.lanSyncEnabled() {
		t.Fatal("expected LAN sync to default off when setting is nil")
	}
	on := true
	a.settings.LANSync = &on
	if !a.lanSyncEnabled() {
		t.Fatal("expected LAN sync enabled when explicitly true")
	}
}

func TestRandomCodeAndTokenFormat(t *testing.T) {
	code, err := randomSixDigitCode()
	if err != nil {
		t.Fatalf("randomSixDigitCode: %v", err)
	}
	if len(code) != 6 {
		t.Fatalf("expected 6-digit code, got %q", code)
	}
	for _, ch := range code {
		if ch < '0' || ch > '9' {
			t.Fatalf("non-digit in code: %q", code)
		}
	}
	token, err := randomPairToken()
	if err != nil {
		t.Fatalf("randomPairToken: %v", err)
	}
	if len(token) != 32 {
		t.Fatalf("expected 32-char hex token, got %d (%q)", len(token), token)
	}
}

func TestHandleDesktopPairVerifyRejectsExpiredAndAcceptsValid(t *testing.T) {
	a := newTestApp(t)
	a.hostPair = &hostPairState{
		open:      true,
		peer:      lansync.Peer{ID: "s25", Name: "Galaxy S25", Host: "192.168.1.50", Port: 45870},
		code:      "112233",
		expiresAt: time.Now().Add(-time.Second),
	}
	if resp := a.handleDesktopPairVerify(lansync.PairVerifyRequest{DeviceID: "s25", Code: "112233"}); resp.OK {
		t.Fatal("expected expired code to be rejected")
	}

	a.hostPair = &hostPairState{
		open:      true,
		peer:      lansync.Peer{ID: "s25", Name: "Galaxy S25", Host: "192.168.1.50", Port: 45870},
		code:      "112233",
		expiresAt: time.Now().Add(time.Minute),
	}
	resp := a.handleDesktopPairVerify(lansync.PairVerifyRequest{DeviceID: "s25", DeviceName: "Phone", Code: " 112233 "})
	if !resp.OK || len(resp.PairToken) != 32 {
		t.Fatalf("expected valid pairing response, got %+v", resp)
	}
	if a.settings.PairToken != resp.PairToken || a.settings.PairedPeerID != "s25" {
		t.Fatalf("settings not updated after pairing: %+v", a.settings)
	}
}
