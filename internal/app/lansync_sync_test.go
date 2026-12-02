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
