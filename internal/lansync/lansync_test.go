package lansync

import (
	"context"
	"net"
	"testing"
	"time"
)

type fakeHandler struct {
	state     PeerState
	episodes  []EpisodeDTO
	pairStart chan PairStartPayload
}

func (f *fakeHandler) GetState() PeerState { return f.state }
func (f *fakeHandler) ApplyControl(cmd ControlCommand) PeerState {
	switch cmd.Action {
	case "play":
		f.state.Playing = true
	case "pause":
		f.state.Playing = false
	case "seek":
		f.state.PositionMs = cmd.PositionMs
	case "volume":
		f.state.Volume = cmd.Volume
	}
	return f.state
}
func (f *fakeHandler) ApplyHandoff(payload HandoffPayload) PeerState {
	f.state.Queue = payload.Items
	f.state.Index = payload.Index
	f.state.PositionMs = payload.PositionMs
	f.state.Source = payload.Source
	f.state.Playing = payload.PlayImmediately
	f.episodes = MergeEpisodeLists(f.episodes, payload.Episodes)
	return f.state
}
func (f *fakeHandler) MergeEpisodes(episodes []EpisodeDTO) []EpisodeDTO {
	f.episodes = MergeEpisodeLists(f.episodes, episodes)
	return f.episodes
}
func (f *fakeHandler) OnPeersChanged([]Peer) {}
func (f *fakeHandler) OnPairStart(req PairStartPayload) {
	if f.pairStart != nil {
		f.pairStart <- req
	}
}
func (f *fakeHandler) OnPairVerify(PairVerifyRequest) PairVerifyResponse {
	return PairVerifyResponse{OK: true}
}
func (f *fakeHandler) OnUnpair(string)                         {}
func (f *fakeHandler) BuildSyncBundle() SyncBundle             { return SyncBundle{} }
func (f *fakeHandler) ApplySyncBundle(b SyncBundle) SyncBundle { return b }

func TestMDNSPacketRoundtrip(t *testing.T) {
	pkt := buildServiceResponse(
		ServiceType,
		"EchoMusic-abc123._echomusic._tcp.local.",
		"echomusic-abc123.local.",
		42420,
		net.IPv4(192, 168, 1, 55),
		map[string]string{
			"id":       "abc123",
			"name":     "Pixel 7a",
			"platform": "android",
			"version":  "1",
		},
	)

	msg, err := parseDNSMessage(pkt)
	if err != nil {
		t.Fatalf("parseDNSMessage failed: %v", err)
	}
	if !msg.isResponse {
		t.Fatal("expected response packet")
	}

	svc := newMDNSService("desktop-1", "MacBook", "desktop", 50000, nil)
	svc.handlePacket(nil, &net.UDPAddr{IP: net.IPv4(192, 168, 1, 55), Port: 5353}, pkt)

	peers := svc.Peers()
	if len(peers) != 1 {
		t.Fatalf("expected 1 peer, got %d", len(peers))
	}
	if peers[0].ID != "abc123" || peers[0].Name != "Pixel 7a" || peers[0].Platform != "android" || peers[0].Port != 42420 {
		t.Fatalf("unexpected peer: %+v", peers[0])
	}
}

func TestHTTPControlHandoffAndEpisodeSync(t *testing.T) {
	h := &fakeHandler{
		state: PeerState{
			DeviceID:   "desk-1",
			DeviceName: "Mac",
			Platform:   "desktop",
			Volume:     0.5,
		},
		episodes: []EpisodeDTO{{VideoID: "ep1", PositionMs: 30000, UpdatedAt: 100}},
	}
	mgr := NewManager("desk-1", "Mac", "desktop", h)
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer mgr.Stop()

	peer := Peer{ID: "desk-1", Name: "Mac", Host: "127.0.0.1", Port: mgr.Port(), LastSeen: time.Now()}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Without a pair token, control requests are rejected.
	if _, err := mgr.SendControl(ctx, peer, ControlCommand{Action: "volume", Volume: 0.85}); err == nil {
		t.Fatal("expected unauthorized error without pair token")
	}
	mgr.SetPairing("desk-1", "test-pair-token", "")

	st, err := mgr.SendControl(ctx, peer, ControlCommand{Action: "volume", Volume: 0.85})
	if err != nil || st.Volume != 0.85 {
		t.Fatalf("volume control failed: st=%+v err=%v", st, err)
	}

	st, err = mgr.SendHandoff(ctx, peer, HandoffPayload{
		Items:           []TrackDTO{{VideoID: "song1", Title: "Hello", Artist: "Adele"}},
		Index:           0,
		PositionMs:      42500,
		PlayImmediately: true,
		Episodes:        []EpisodeDTO{{VideoID: "ep1", PositionMs: 90000, UpdatedAt: 200}},
	})
	if err != nil || !st.Playing || st.PositionMs != 42500 || len(st.Queue) != 1 {
		t.Fatalf("handoff failed: st=%+v err=%v", st, err)
	}

	merged, err := mgr.SyncEpisodes(ctx, peer, []EpisodeDTO{{VideoID: "ep2", PositionMs: 12000, UpdatedAt: 150}})
	if err != nil || len(merged) != 2 {
		t.Fatalf("episode sync failed: merged=%+v err=%v", merged, err)
	}
}

func TestSelectLocalIPv4SkipsVirtualAdapters(t *testing.T) {
	ifaces := []localNetIface{
		{
			Name:  "vEthernet (WSL)",
			Flags: net.FlagUp | net.FlagMulticast,
			Addrs: []net.IP{net.IPv4(172, 24, 16, 1)},
		},
		{
			Name:  "VirtualBox Host-Only Network",
			Flags: net.FlagUp | net.FlagMulticast,
			Addrs: []net.IP{net.IPv4(192, 168, 56, 1)},
		},
		{
			Name:  "Tailscale",
			Flags: net.FlagUp | net.FlagPointToPoint,
			Addrs: []net.IP{net.IPv4(100, 100, 10, 2)},
		},
		{
			Name:  "Wi-Fi",
			Flags: net.FlagUp | net.FlagMulticast,
			Addrs: []net.IP{net.IPv4(192, 168, 1, 42)},
		},
	}
	got := selectLocalIPv4(ifaces, net.IPv4(192, 168, 1, 42))
	if got == nil || !got.Equal(net.IPv4(192, 168, 1, 42)) {
		t.Fatalf("expected Wi-Fi 192.168.1.42, got %v", got)
	}
}

func TestMDNSPrefersPacketSourceIPOverWrongTXTIP(t *testing.T) {
	pkt := buildServiceResponse(
		ServiceType,
		"EchoMusic-s25._echomusic._tcp.local.",
		"echomusic-s25.local.",
		45870,
		net.IPv4(10, 8, 0, 2),
		map[string]string{
			"id":       "s25id",
			"name":     "Galaxy S25",
			"platform": "android",
			"ip":       "10.8.0.2",
			"version":  "1",
		},
	)
	svc := newMDNSService("vivobook-1", "Vivobook", "desktop", 45871, nil)
	svc.handlePacket(nil, &net.UDPAddr{IP: net.IPv4(192, 168, 1, 77), Port: 5353}, pkt)

	peers := svc.Peers()
	if len(peers) != 1 {
		t.Fatalf("expected 1 peer, got %d", len(peers))
	}
	if peers[0].Host != "192.168.1.77" {
		t.Fatalf("expected LAN packet source IP 192.168.1.77, got %q", peers[0].Host)
	}
}

type pairRecordingHandler struct {
	fakeHandler
	started chan PairStartPayload
}

func (p *pairRecordingHandler) OnPairStart(req PairStartPayload) {
	p.started <- req
}

func TestPairStartFillsHostFromRemoteAddrAndPreservesOmittedPort(t *testing.T) {
	h := &pairRecordingHandler{started: make(chan PairStartPayload, 1)}
	mgr := NewManager("vivobook", "Vivobook", "desktop", h)
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer mgr.Stop()

	peer := Peer{ID: "vivobook", Name: "Vivobook", Host: "127.0.0.1", Port: mgr.Port()}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := mgr.SendPairStart(ctx, peer, PairStartPayload{
		DeviceID:    "s25",
		DeviceName:  "Galaxy S25",
		Platform:    "android",
		ExpiresAtMs: time.Now().Add(time.Minute).UnixMilli(),
	}); err != nil {
		t.Fatalf("SendPairStart: %v", err)
	}

	got := <-h.started
	if got.Host != "127.0.0.1" {
		t.Fatalf("expected remote loopback host 127.0.0.1, got %q", got.Host)
	}
	if got.Port != 0 {
		t.Fatalf("expected omitted port 0 to be preserved for discovery merge, got %d", got.Port)
	}
}

func TestMDNSPacketSourceDoesNotOverwriteOtherCachedPeers(t *testing.T) {
	svc := newMDNSService("vivobook-1", "Vivobook", "desktop", 45871, nil)
	pktA := buildServiceResponse(
		ServiceType,
		"EchoMusic-s25a._echomusic._tcp.local.",
		"echomusic-s25a.local.",
		45870,
		net.IPv4(192, 168, 1, 50),
		map[string]string{"id": "s25a", "name": "Galaxy A", "platform": "android", "version": "1"},
	)
	pktB := buildServiceResponse(
		ServiceType,
		"EchoMusic-s25b._echomusic._tcp.local.",
		"echomusic-s25b.local.",
		45870,
		net.IPv4(192, 168, 1, 77),
		map[string]string{"id": "s25b", "name": "Galaxy B", "platform": "android", "version": "1"},
	)
	unrelatedPkt := buildServiceResponse(
		"_googlecast._tcp.local.",
		"LivingRoom._googlecast._tcp.local.",
		"chromecast.local.",
		8009,
		net.IPv4(192, 168, 1, 250),
		map[string]string{"id": "cast1"},
	)

	svc.handlePacket(nil, &net.UDPAddr{IP: net.IPv4(192, 168, 1, 50), Port: 5353}, pktA)
	svc.handlePacket(nil, &net.UDPAddr{IP: net.IPv4(192, 168, 1, 77), Port: 5353}, pktB)
	svc.handlePacket(nil, &net.UDPAddr{IP: net.IPv4(192, 168, 1, 250), Port: 5353}, unrelatedPkt)

	byID := map[string]Peer{}
	for _, p := range svc.Peers() {
		byID[p.ID] = p
	}
	if got := byID["s25a"].Host; got != "192.168.1.50" {
		t.Fatalf("cached peer s25a host overwritten: want 192.168.1.50, got %q", got)
	}
	if got := byID["s25b"].Host; got != "192.168.1.77" {
		t.Fatalf("peer s25b host mismatch: want 192.168.1.77, got %q", got)
	}
}

func TestResolvePairStartPeerPortPriority(t *testing.T) {
	discovered := []Peer{{ID: "s25", Name: "Galaxy S25", Platform: "android", Host: "192.168.1.50", Port: 51234}}

	// 1. Omitted port must inherit the discovered non-default port instead of forcing 45870.
	fromDiscovery := ResolvePairStartPeer(PairStartPayload{DeviceID: "s25", Host: "192.168.1.50"}, discovered)
	if fromDiscovery.Port != 51234 {
		t.Fatalf("expected discovered port 51234, got %d", fromDiscovery.Port)
	}

	// 2. Explicit positive port in payload takes precedence over discovery.
	explicit := ResolvePairStartPeer(PairStartPayload{DeviceID: "s25", Host: "192.168.1.50", Port: 49999}, discovered)
	if explicit.Port != 49999 {
		t.Fatalf("expected explicit port 49999, got %d", explicit.Port)
	}

	// 3. Fallback to PreferredAndroidPort only when neither payload nor discovery supplies a port.
	fallback := ResolvePairStartPeer(PairStartPayload{DeviceID: "other", Host: "192.168.1.60"}, discovered)
	if fallback.Port != PreferredAndroidPort {
		t.Fatalf("expected default port %d, got %d", PreferredAndroidPort, fallback.Port)
	}
}

func TestMDNSConcurrentMulticastWritesAreSerialized(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket: %v", err)
	}
	defer pc.Close()
	conn := pc.(*net.UDPConn)
	dst := pc.LocalAddr().(*net.UDPAddr)
	svc := newMDNSService("vivobook-1", "Vivobook", "desktop", 45871, nil)

	done := make(chan struct{}, 2)
	go func() {
		for i := 0; i < 20; i++ {
			svc.sendQuery(conn, dst)
		}
		done <- struct{}{}
	}()
	go func() {
		for i := 0; i < 20; i++ {
			svc.sendAnnounce(conn, dst)
		}
		done <- struct{}{}
	}()
	<-done
	<-done
}
