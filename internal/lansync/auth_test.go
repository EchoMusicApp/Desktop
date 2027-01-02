package lansync

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testSyncKey(t *testing.T) string {
	t.Helper()
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b[:])
}

type stubHandler struct {
	state      PeerState
	lastBundle SyncBundle
	unpairedID string
}

func (s *stubHandler) GetState() PeerState                    { return s.state }
func (s *stubHandler) ApplyControl(ControlCommand) PeerState  { return s.state }
func (s *stubHandler) ApplyHandoff(HandoffPayload) PeerState  { return s.state }
func (s *stubHandler) MergeEpisodes(e []EpisodeDTO) []EpisodeDTO { return e }
func (s *stubHandler) OnPeersChanged([]Peer)                  {}
func (s *stubHandler) OnPairStart(PairStartPayload)           {}
func (s *stubHandler) OnPairVerify(req PairVerifyRequest) PairVerifyResponse {
	return PairVerifyResponse{OK: req.Code == "123456", PairToken: "tok-from-verify"}
}
func (s *stubHandler) OnUnpair(id string) { s.unpairedID = id }
func (s *stubHandler) BuildSyncBundle() SyncBundle {
	return SyncBundle{SenderID: "srv", SenderName: "Server"}
}
func (s *stubHandler) ApplySyncBundle(b SyncBundle) SyncBundle {
	s.lastBundle = b
	return SyncBundle{
		SenderID:   "srv",
		SenderName: "Server",
		GoogleAccount: &AccountSyncDTO{
			Cookie: "SAPISID=reply",
			Email:  "reply@example.com",
		},
	}
}

func newTestMux(m *Manager) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/state", m.requirePairToken(m.handleState))
	mux.HandleFunc("/v1/control", m.requirePairToken(m.handleControl))
	mux.HandleFunc("/v1/handoff", m.requirePairToken(m.handleHandoff))
	mux.HandleFunc("/v1/episodes/sync", m.requirePairToken(m.handleEpisodesSync))
	mux.HandleFunc("/v1/pair/start", m.handlePairStart)
	mux.HandleFunc("/v1/pair/verify", m.handlePairVerify)
	mux.HandleFunc("/v1/pair/unpair", m.requirePairToken(m.handlePairUnpair))
	mux.HandleFunc("/v1/sync", m.requirePairToken(m.handleSync))
	return mux
}

func parseTestServerPeer(id, url string) Peer {
	addr := strings.TrimPrefix(url, "http://")
	host, portStr, _ := strings.Cut(addr, ":")
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}
	return Peer{ID: id, Name: "Server", Platform: "desktop", Host: host, Port: port}
}

func TestRequirePairToken(t *testing.T) {
	m := NewManager("dev1", "Test", "desktop", nil)
	h := m.requirePairToken(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	cases := []struct {
		name     string
		stored   string
		provided string
		want     int
	}{
		{"unpaired empty stored", "", "", http.StatusUnauthorized},
		{"unpaired with header", "", "secret-token", http.StatusUnauthorized},
		{"missing header", "secret-token", "", http.StatusUnauthorized},
		{"whitespace header", "secret-token", "   ", http.StatusUnauthorized},
		{"wrong header", "secret-token", "wrong-token", http.StatusUnauthorized},
		{"prefix mismatch", "secret-token", "secret-toke", http.StatusUnauthorized},
		{"exact match", "secret-token", "secret-token", http.StatusOK},
		{"trimmed match", " secret-token ", " secret-token ", http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m.SetPairToken(tc.stored)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/v1/state", nil)
			if tc.provided != "" {
				req.Header.Set(PairTokenHeader, tc.provided)
			}
			h(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("got %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestTokenForPeerNeverLeaksToUnpairedOrPairingRoutes(t *testing.T) {
	m := NewManager("desk", "Desktop", "desktop", nil)
	m.SetPairing("paired-phone", "live-token", testSyncKey(t))

	paired := Peer{ID: "paired-phone"}
	stranger := Peer{ID: "unpaired-neighbor"}

	if got := m.tokenForPeer(paired, "/v1/state"); got != "live-token" {
		t.Fatalf("expected token for paired peer, got %q", got)
	}
	if got := m.tokenForPeer(stranger, "/v1/state"); got != "" {
		t.Fatalf("leaked token to unpaired peer: %q", got)
	}
	if got := m.tokenForPeer(paired, "/v1/pair/start"); got != "" {
		t.Fatalf("leaked token on /v1/pair/start: %q", got)
	}
	if got := m.tokenForPeer(paired, "/v1/pair/verify"); got != "" {
		t.Fatalf("leaked token on /v1/pair/verify: %q", got)
	}
}

func TestECDHKeyExchangeAndSyncKeyDerivation(t *testing.T) {
	cPriv, cPub, err := GenerateECDHKeyPair()
	if err != nil {
		t.Fatalf("client GenerateECDHKeyPair: %v", err)
	}
	sPriv, sPub, err := GenerateECDHKeyPair()
	if err != nil {
		t.Fatalf("server GenerateECDHKeyPair: %v", err)
	}
	const token = "0123456789abcdef0123456789abcdef"
	cKey, err := DeriveSyncKey(cPriv, sPub, token)
	if err != nil {
		t.Fatalf("client DeriveSyncKey: %v", err)
	}
	sKey, err := DeriveSyncKey(sPriv, cPub, token)
	if err != nil {
		t.Fatalf("server DeriveSyncKey: %v", err)
	}
	if cKey != sKey || len(cKey) != 64 {
		t.Fatalf("derived key mismatch: c=%q s=%q", cKey, sKey)
	}
	if _, err := DeriveSyncKey(cPriv, "", token); err == nil {
		t.Fatal("expected error with empty peer public key")
	}
	if _, err := DeriveSyncKey(cPriv, "not-a-key", token); err == nil {
		t.Fatal("expected error with invalid peer public key")
	}
	// A sniffer holding only pairToken cannot derive the sync key.
	env, err := encryptSyncBundle(cKey, SyncBundle{GoogleAccount: &AccountSyncDTO{Cookie: "SAPISID=secret"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decryptSyncBundle(token, env); err == nil {
		t.Fatal("pairToken alone must not decrypt sync bundle")
	}
}

func TestAllProtectedRoutesRejectUnauthorizedAndAllowPaired(t *testing.T) {
	stub := &stubHandler{state: PeerState{DeviceID: "srv", DeviceName: "Server", Platform: "desktop"}}
	m := NewManager("srv", "Server", "desktop", stub)
	mux := newTestMux(m)

	protected := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/v1/state", ""},
		{http.MethodPost, "/v1/control", `{"action":"play"}`},
		{http.MethodPost, "/v1/handoff", `{"items":[]}`},
		{http.MethodPost, "/v1/episodes/sync", `{"episodes":[]}`},
		{http.MethodPost, "/v1/pair/unpair", `{"deviceId":"peer1"}`},
		{http.MethodPost, "/v1/sync", `{"senderId":"evil"}`},
	}

	for _, r := range protected {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unpaired %s %s: got %d, want 401", r.method, r.path, rec.Code)
		}
	}

	for _, p := range []struct {
		path string
		body string
	}{
		{"/v1/pair/start", `{"deviceId":"peer1","deviceName":"Phone"}`},
		{"/v1/pair/verify", `{"deviceId":"peer1","code":"123456"}`},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, p.path, strings.NewReader(p.body))
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("pairing %s: got %d, want 200", p.path, rec.Code)
		}
	}

	const token = "0123456789abcdef0123456789abcdef"
	m.SetPairing("peer1", token, testSyncKey(t))
	for _, r := range protected {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
		req.Header.Set(PairTokenHeader, "bad-token")
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong token %s %s: got %d, want 401", r.method, r.path, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/sync", strings.NewReader(`{"senderId":"peer1","googleAccount":{"cookie":"SAPISID=plain"}}`))
	req.Header.Set(PairTokenHeader, token)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("plaintext /v1/sync: got %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/state", nil)
	req.Header.Set(PairTokenHeader, token)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method /v1/state: got %d, want 405", rec.Code)
	}
}

func TestEndToEndEncryptedSyncAndAuthenticatedRPCs(t *testing.T) {
	stub := &stubHandler{state: PeerState{DeviceID: "srv", DeviceName: "Server", Platform: "desktop"}}
	srvMgr := NewManager("srv", "Server", "desktop", stub)
	const token = "fedcba9876543210fedcba9876543210"
	syncKey := testSyncKey(t)
	srvMgr.SetPairing("cli", token, syncKey)

	ts := httptest.NewServer(newTestMux(srvMgr))
	defer ts.Close()

	peer := parseTestServerPeer("srv", ts.URL)

	cliMgr := NewManager("cli", "Client", "android", stub)
	cliMgr.SetPairing("srv", token, syncKey)

	ctx := context.Background()
	if st, err := cliMgr.FetchState(ctx, peer); err != nil || st.DeviceID != "srv" {
		t.Fatalf("FetchState failed: st=%+v err=%v", st, err)
	}
	if _, err := cliMgr.SendControl(ctx, peer, ControlCommand{Action: "toggle"}); err != nil {
		t.Fatalf("SendControl failed: %v", err)
	}
	if _, err := cliMgr.SendHandoff(ctx, peer, HandoffPayload{}); err != nil {
		t.Fatalf("SendHandoff failed: %v", err)
	}
	if _, err := cliMgr.SyncEpisodes(ctx, peer, []EpisodeDTO{{VideoID: "ep1", PositionMs: 1000}}); err != nil {
		t.Fatalf("SyncEpisodes failed: %v", err)
	}

	reply, err := cliMgr.SendSync(ctx, peer, SyncBundle{
		SenderID:   "cli",
		SenderName: "Client",
		GoogleAccount: &AccountSyncDTO{
			Cookie: "SAPISID=client",
			Email:  "client@example.com",
		},
	})
	if err != nil {
		t.Fatalf("SendSync failed: %v", err)
	}
	if stub.lastBundle.GoogleAccount == nil || stub.lastBundle.GoogleAccount.Cookie != "SAPISID=client" {
		t.Fatalf("server did not decrypt client bundle: %+v", stub.lastBundle)
	}
	if reply.GoogleAccount == nil || reply.GoogleAccount.Cookie != "SAPISID=reply" {
		t.Fatalf("client did not decrypt reply bundle: %+v", reply)
	}

	// Simulate unpair: clear local pairing, still send old token for /v1/pair/unpair.
	cliMgr.SetPairing("", "", "")
	if err := cliMgr.SendUnpairWithToken(ctx, peer, "cli", token); err != nil {
		t.Fatalf("SendUnpairWithToken failed: %v", err)
	}
	if stub.unpairedID != "cli" {
		t.Fatalf("expected unpairedID cli, got %q", stub.unpairedID)
	}

	// Wrong token fails.
	badCli := NewManager("bad", "Bad", "android", stub)
	badCli.SetPairing("srv", "wrong-token", syncKey)
	if _, err := badCli.FetchState(ctx, peer); err == nil {
		t.Fatal("expected FetchState error with wrong token")
	}
	if _, err := badCli.SendSync(ctx, peer, SyncBundle{SenderID: "bad"}); err == nil {
		t.Fatal("expected SendSync error with wrong token")
	}
}

func TestLargeLibrarySyncExceeding4MiBWireLimit(t *testing.T) {
	stub := &stubHandler{state: PeerState{DeviceID: "srv", DeviceName: "Server", Platform: "desktop"}}
	srvMgr := NewManager("srv", "Server", "desktop", stub)
	const token = "fedcba9876543210fedcba9876543210"
	syncKey := testSyncKey(t)
	srvMgr.SetPairing("cli", token, syncKey)

	ts := httptest.NewServer(newTestMux(srvMgr))
	defer ts.Close()

	peer := parseTestServerPeer("srv", ts.URL)
	cliMgr := NewManager("cli", "Client", "android", stub)
	cliMgr.SetPairing("srv", token, syncKey)

	// Build a ~3.5 MiB plaintext bundle (~4.7 MiB base64-encoded on the wire).
	bigTitle := strings.Repeat("A", 3500)
	tracks := make([]TrackDTO, 1050)
	for i := range tracks {
		tracks[i] = TrackDTO{VideoID: "v", Title: bigTitle, Artist: "Artist"}
	}
	bundle := SyncBundle{
		SenderID:       "cli",
		SenderName:     "Client",
		LocalPlaylists: []PlaylistSyncDTO{{SyncID: "local:big", Title: "Big", Tracks: tracks}},
	}
	plain, _ := json.Marshal(bundle)
	if len(plain) < 3<<20 || len(plain) > 4<<20 {
		t.Fatalf("unexpected test bundle size: %d", len(plain))
	}
	if _, err := cliMgr.SendSync(context.Background(), peer, bundle); err != nil {
		t.Fatalf("large bundle sync failed: %v", err)
	}
	if len(stub.lastBundle.LocalPlaylists) != 1 || len(stub.lastBundle.LocalPlaylists[0].Tracks) != 1050 {
		t.Fatalf("server lost tracks from large bundle")
	}
}

func TestEncryptDecryptSyncBundleEdgeCases(t *testing.T) {
	key := testSyncKey(t)
	otherKey := testSyncKey(t)
	bundle := SyncBundle{
		SenderID:   "dev1",
		SenderName: "Desktop",
		GoogleAccount: &AccountSyncDTO{
			Cookie: "SAPISID=test",
			Email:  "user@example.com",
		},
	}

	if _, err := encryptSyncBundle("", bundle); err == nil {
		t.Fatal("expected encrypt error with empty key")
	}

	env, err := encryptSyncBundle(key, bundle)
	if err != nil {
		t.Fatalf("encryptSyncBundle: %v", err)
	}
	if env.Enc != syncEncVersion || env.Nonce == "" || env.Ciphertext == "" {
		t.Fatalf("unexpected envelope: %+v", env)
	}

	got, err := decryptSyncBundle(key, env)
	if err != nil {
		t.Fatalf("decryptSyncBundle: %v", err)
	}
	if got.GoogleAccount == nil || got.GoogleAccount.Cookie != "SAPISID=test" {
		t.Fatalf("decrypted account mismatch: %+v", got.GoogleAccount)
	}

	if _, err := decryptSyncBundle(otherKey, env); err == nil {
		t.Fatal("expected decrypt failure with wrong key")
	}
	if _, err := decryptSyncBundle("", env); err == nil {
		t.Fatal("expected decrypt failure with empty key")
	}
	badVer := env
	badVer.Enc = "plaintext"
	if _, err := decryptSyncBundle(key, badVer); err == nil {
		t.Fatal("expected decrypt failure with wrong enc version")
	}
	badB64 := env
	badB64.Ciphertext = "!!!not-base64!!!"
	if _, err := decryptSyncBundle(key, badB64); err == nil {
		t.Fatal("expected decrypt failure with invalid base64")
	}
	shortNonce := env
	shortNonce.Nonce = base64.StdEncoding.EncodeToString([]byte{1, 2, 3})
	if _, err := decryptSyncBundle(key, shortNonce); err == nil {
		t.Fatal("expected decrypt failure with short nonce")
	}
	rawCT, _ := base64.StdEncoding.DecodeString(env.Ciphertext)
	rawCT[0] ^= 0xFF
	tampered := env
	tampered.Ciphertext = base64.StdEncoding.EncodeToString(rawCT)
	if _, err := decryptSyncBundle(key, tampered); err == nil {
		t.Fatal("expected decrypt failure with tampered ciphertext")
	}

	wire, _ := json.Marshal(env)
	if bytes.Contains(wire, []byte("SAPISID=test")) {
		t.Fatal("encrypted wire payload leaked raw cookie")
	}
}
