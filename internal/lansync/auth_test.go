package lansync

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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

	// Unpaired: every protected route returns 401.
	for _, r := range protected {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unpaired %s %s: got %d, want 401", r.method, r.path, rec.Code)
		}
	}

	// Pairing routes remain reachable without a token.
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

	// Paired: wrong token still returns 401.
	const token = "0123456789abcdef0123456789abcdef"
	m.SetPairToken(token)
	for _, r := range protected {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
		req.Header.Set(PairTokenHeader, "bad-token")
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong token %s %s: got %d, want 401", r.method, r.path, rec.Code)
		}
	}

	// Paired: plaintext JSON to /v1/sync is rejected with 400 even with valid token.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/sync", strings.NewReader(`{"senderId":"peer1","googleAccount":{"cookie":"SAPISID=plain"}}`))
	req.Header.Set(PairTokenHeader, token)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("plaintext /v1/sync: got %d, want 400", rec.Code)
	}

	// Wrong HTTP method returns 405 with valid token.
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
	srvMgr.SetPairToken(token)

	ts := httptest.NewServer(newTestMux(srvMgr))
	defer ts.Close()

	// Parse host:port from httptest server.
	addr := strings.TrimPrefix(ts.URL, "http://")
	host, portStr, _ := strings.Cut(addr, ":")
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}
	peer := Peer{ID: "srv", Name: "Server", Platform: "desktop", Host: host, Port: port}

	cliMgr := NewManager("cli", "Client", "android", stub)
	cliMgr.SetPairToken(token)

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

	if err := cliMgr.SendUnpair(ctx, peer, "cli"); err != nil {
		t.Fatalf("SendUnpair failed: %v", err)
	}
	if stub.unpairedID != "cli" {
		t.Fatalf("expected unpairedID cli, got %q", stub.unpairedID)
	}

	// Client with wrong token cannot call any endpoint.
	badCli := NewManager("bad", "Bad", "android", stub)
	badCli.SetPairToken("wrong-token")
	if _, err := badCli.FetchState(ctx, peer); err == nil {
		t.Fatal("expected FetchState error with wrong token")
	}
	if _, err := badCli.SendSync(ctx, peer, SyncBundle{SenderID: "bad"}); err == nil {
		t.Fatal("expected SendSync error with wrong token")
	}
}

func TestEncryptDecryptSyncBundleEdgeCases(t *testing.T) {
	bundle := SyncBundle{
		SenderID:   "dev1",
		SenderName: "Desktop",
		GoogleAccount: &AccountSyncDTO{
			Cookie: "SAPISID=test",
			Email:  "user@example.com",
		},
	}

	if _, err := encryptSyncBundle("", bundle); err == nil {
		t.Fatal("expected encrypt error with empty token")
	}

	env, err := encryptSyncBundle("pair-token-123", bundle)
	if err != nil {
		t.Fatalf("encryptSyncBundle: %v", err)
	}
	if env.Enc != syncEncVersion || env.Nonce == "" || env.Ciphertext == "" {
		t.Fatalf("unexpected envelope: %+v", env)
	}

	got, err := decryptSyncBundle("pair-token-123", env)
	if err != nil {
		t.Fatalf("decryptSyncBundle: %v", err)
	}
	if got.GoogleAccount == nil || got.GoogleAccount.Cookie != "SAPISID=test" {
		t.Fatalf("decrypted account mismatch: %+v", got.GoogleAccount)
	}

	// Wrong token
	if _, err := decryptSyncBundle("wrong-token", env); err == nil {
		t.Fatal("expected decrypt failure with wrong token")
	}
	// Empty token
	if _, err := decryptSyncBundle("", env); err == nil {
		t.Fatal("expected decrypt failure with empty token")
	}
	// Wrong version
	badVer := env
	badVer.Enc = "plaintext"
	if _, err := decryptSyncBundle("pair-token-123", badVer); err == nil {
		t.Fatal("expected decrypt failure with wrong enc version")
	}
	// Invalid base64
	badB64 := env
	badB64.Ciphertext = "!!!not-base64!!!"
	if _, err := decryptSyncBundle("pair-token-123", badB64); err == nil {
		t.Fatal("expected decrypt failure with invalid base64")
	}
	// Wrong nonce length
	shortNonce := env
	shortNonce.Nonce = base64.StdEncoding.EncodeToString([]byte{1, 2, 3})
	if _, err := decryptSyncBundle("pair-token-123", shortNonce); err == nil {
		t.Fatal("expected decrypt failure with short nonce")
	}
	// Tampered ciphertext
	rawCT, _ := base64.StdEncoding.DecodeString(env.Ciphertext)
	rawCT[0] ^= 0xFF
	tampered := env
	tampered.Ciphertext = base64.StdEncoding.EncodeToString(rawCT)
	if _, err := decryptSyncBundle("pair-token-123", tampered); err == nil {
		t.Fatal("expected decrypt failure with tampered ciphertext")
	}

	// Verify wire JSON contains no raw cookie.
	wire, _ := json.Marshal(env)
	if bytes.Contains(wire, []byte("SAPISID=test")) {
		t.Fatal("encrypted wire payload leaked raw cookie")
	}
}
