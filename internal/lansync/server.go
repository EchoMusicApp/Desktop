package lansync

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/proc"
)

// TrackDTO is the wire representation of a queued song or podcast episode shared between Android and Desktop.
type TrackDTO struct {
	VideoID     string `json:"videoId"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	Album       string `json:"album,omitempty"`
	DurationSec int    `json:"durationSec,omitempty"`
	Thumbnail   string `json:"thumbnail,omitempty"`
	IsPodcast   bool   `json:"isPodcast,omitempty"`
}

// EpisodeDTO represents podcast episode listening progress synced between devices.
type EpisodeDTO struct {
	VideoID    string `json:"videoId"`
	PositionMs int64  `json:"positionMs"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Finished   bool   `json:"finished,omitempty"`
	UpdatedAt  int64  `json:"updatedAt,omitempty"`
	Title      string `json:"title,omitempty"`
	Show       string `json:"show,omitempty"`
	Thumbnail  string `json:"thumbnail,omitempty"`
}

// PeerState is returned by GET /v1/state and POST /v1/control.
type PeerState struct {
	DeviceID   string       `json:"deviceId"`
	DeviceName string       `json:"deviceName"`
	Platform   string       `json:"platform"`
	Playing    bool         `json:"playing"`
	Volume     float64      `json:"volume"`
	PositionMs int64        `json:"positionMs"`
	DurationMs int64        `json:"durationMs"`
	Shuffle    bool         `json:"shuffle"`
	Repeat     string       `json:"repeat"`
	Current    *TrackDTO    `json:"current,omitempty"`
	Queue      []TrackDTO   `json:"queue"`
	Index      int          `json:"index"`
	Source     string       `json:"source,omitempty"`
	Episodes   []EpisodeDTO `json:"episodes,omitempty"`
	UpdatedAt  int64        `json:"updatedAt"`
}

// ControlCommand is sent to POST /v1/control for Echo Connect remote control.
type ControlCommand struct {
	Action           string    `json:"action"` // play, pause, toggle, next, previous, seek, volume, play_index, queue_add, shuffle, repeat
	PositionMs       int64     `json:"positionMs,omitempty"`
	Volume           float64   `json:"volume,omitempty"`
	Index            int       `json:"index,omitempty"`
	Shuffle          *bool     `json:"shuffle,omitempty"`
	Repeat           string    `json:"repeat,omitempty"`
	ControllerPeerID string    `json:"controllerPeerId,omitempty"`
	Item             *TrackDTO `json:"item,omitempty"`
}

// HandoffPayload is sent to POST /v1/handoff to transfer playback and Up Next queue to a peer.
type HandoffPayload struct {
	Items           []TrackDTO   `json:"items"`
	Index           int          `json:"index"`
	PositionMs      int64        `json:"positionMs"`
	Source          string       `json:"source,omitempty"`
	PlayImmediately bool         `json:"playImmediately"`
	Episodes        []EpisodeDTO `json:"episodes,omitempty"`
}

// EpisodesSyncPayload is exchanged on POST /v1/episodes/sync.
type EpisodesSyncPayload struct {
	Episodes []EpisodeDTO `json:"episodes"`
}

// PairStartPayload is sent by Android when the user selects a Desktop peer to pair with.
type PairStartPayload struct {
	DeviceID    string `json:"deviceId"`
	DeviceName  string `json:"deviceName"`
	Platform    string `json:"platform"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	ExpiresAtMs int64  `json:"expiresAtMs"`
}

// PairVerifyRequest is sent to POST /v1/pair/verify with the 6-digit pairing code.
type PairVerifyRequest struct {
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	Code       string `json:"code"`
	PubKey     string `json:"pubKey,omitempty"`
}

// PairVerifyResponse is returned by POST /v1/pair/verify.
type PairVerifyResponse struct {
	OK        bool   `json:"ok"`
	PairToken string `json:"pairToken,omitempty"`
	PubKey    string `json:"pubKey,omitempty"`
	Error     string `json:"error,omitempty"`
}

// AccountSyncDTO carries the Google / YouTube Music session cookie & metadata between paired devices.
type AccountSyncDTO struct {
	Cookie        string `json:"cookie,omitempty"`
	Name          string `json:"name,omitempty"`
	Email         string `json:"email,omitempty"`
	ChannelHandle string `json:"channelHandle,omitempty"`
	UpdatedAtMs   int64  `json:"updatedAtMs,omitempty"`
}

// PlaylistSyncDTO represents a local or Spotify playlist synced between paired devices.
type PlaylistSyncDTO struct {
	SyncID      string     `json:"syncId"`
	Title       string     `json:"title"`
	Thumbnail   string     `json:"thumbnail,omitempty"`
	IsSpotify   bool       `json:"isSpotify,omitempty"`
	UpdatedAtMs int64      `json:"updatedAtMs,omitempty"`
	Tracks      []TrackDTO `json:"tracks"`
}

// SyncBundle is exchanged on POST /v1/sync between paired devices.
type SyncBundle struct {
	SenderID         string            `json:"senderId"`
	SenderName       string            `json:"senderName"`
	SentAtMs         int64             `json:"sentAtMs"`
	GoogleAccount    *AccountSyncDTO   `json:"googleAccount,omitempty"`
	LocalPlaylists   []PlaylistSyncDTO `json:"localPlaylists,omitempty"`
	SpotifyPlaylists []PlaylistSyncDTO `json:"spotifyPlaylists,omitempty"`
	Episodes         []EpisodeDTO      `json:"episodes,omitempty"`
}

// Handler bridges the LAN Sync HTTP server to the host app's main-thread state.
type Handler interface {
	GetState() PeerState
	ApplyControl(cmd ControlCommand) PeerState
	ApplyHandoff(payload HandoffPayload) PeerState
	MergeEpisodes(episodes []EpisodeDTO) []EpisodeDTO
	OnPeersChanged(peers []Peer)
	OnPairStart(req PairStartPayload)
	OnPairVerify(req PairVerifyRequest) PairVerifyResponse
	OnUnpair(deviceID string)
	BuildSyncBundle() SyncBundle
	ApplySyncBundle(bundle SyncBundle) SyncBundle
}

type Manager struct {
	deviceID   string
	deviceName string
	platform   string
	handler    Handler

	mu           sync.Mutex
	cancel       context.CancelFunc
	srv          *http.Server
	ln           net.Listener
	mdns         *mdnsService
	port         int
	client       *http.Client
	pairedPeerID string
	pairToken    string
	syncKey      string
}

const (
	PairTokenHeader  = "X-Echo-Pair"
	syncEncVersion   = "aes-256-gcm-v1"
	maxJSONBytes     = 4 << 20
	maxWireSyncBytes = 8 << 20
)

type encryptedEnvelope struct {
	Enc        string `json:"enc"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

// GenerateECDHKeyPair creates an ephemeral P-256 key pair and returns the
// private key plus the base64-encoded X9.62 uncompressed public key (65 bytes).
func GenerateECDHKeyPair() (*ecdh.PrivateKey, string, error) {
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}
	return priv, base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()), nil
}

// DeriveSyncKey computes the out-of-band AES-256 sync key (hex-encoded 32 bytes)
// from an ephemeral P-256 ECDH exchange bound to the pair token.
func DeriveSyncKey(priv *ecdh.PrivateKey, peerPubB64, pairToken string) (string, error) {
	if priv == nil || strings.TrimSpace(peerPubB64) == "" || strings.TrimSpace(pairToken) == "" {
		return "", fmt.Errorf("missing ECDH key material")
	}
	pubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(peerPubB64))
	if err != nil {
		return "", err
	}
	peerPub, err := ecdh.P256().NewPublicKey(pubBytes)
	if err != nil {
		return "", err
	}
	shared, err := priv.ECDH(peerPub)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte("echo-lansync-ecdh-v1:" + hex.EncodeToString(shared) + ":" + strings.TrimSpace(pairToken)))
	return hex.EncodeToString(sum[:]), nil
}

func (m *Manager) SetPairing(peerID, token, syncKey string) {
	m.mu.Lock()
	m.pairedPeerID = strings.TrimSpace(peerID)
	m.pairToken = strings.TrimSpace(token)
	m.syncKey = strings.TrimSpace(syncKey)
	m.mu.Unlock()
}

func (m *Manager) SetPairToken(token string) {
	m.mu.Lock()
	m.pairToken = strings.TrimSpace(token)
	m.mu.Unlock()
}

func (m *Manager) PairToken() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pairToken
}

func (m *Manager) PairedPeerID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pairedPeerID
}

func (m *Manager) SyncKey() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.syncKey
}

func (m *Manager) tokenForPeer(peer Peer, path string) string {
	if path == "/v1/pair/start" || path == "/v1/pair/verify" {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pairToken == "" || m.pairedPeerID == "" || peer.ID != m.pairedPeerID {
		return ""
	}
	return m.pairToken
}

func (m *Manager) requirePairToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expected := m.PairToken()
		provided := strings.TrimSpace(r.Header.Get(PairTokenHeader))
		if expected == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func syncKeyBytes(syncKey string) ([32]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(syncKey))
	if err != nil || len(raw) != 32 {
		return [32]byte{}, fmt.Errorf("invalid sync key")
	}
	var key [32]byte
	copy(key[:], raw)
	return key, nil
}

func encryptSyncBundle(syncKey string, bundle SyncBundle) (encryptedEnvelope, error) {
	key, err := syncKeyBytes(syncKey)
	if err != nil {
		return encryptedEnvelope{}, err
	}
	plain, err := json.Marshal(bundle)
	if err != nil {
		return encryptedEnvelope{}, err
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return encryptedEnvelope{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return encryptedEnvelope{}, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return encryptedEnvelope{}, err
	}
	ct := aead.Seal(nil, nonce, plain, []byte(syncEncVersion))
	return encryptedEnvelope{
		Enc:        syncEncVersion,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ct),
	}, nil
}

func decryptSyncBundle(syncKey string, env encryptedEnvelope) (SyncBundle, error) {
	var bundle SyncBundle
	key, err := syncKeyBytes(syncKey)
	if err != nil || env.Enc != syncEncVersion {
		return bundle, fmt.Errorf("invalid encrypted sync envelope")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return bundle, err
	}
	ct, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return bundle, err
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return bundle, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return bundle, err
	}
	if len(nonce) != aead.NonceSize() {
		return bundle, fmt.Errorf("invalid nonce length")
	}
	plain, err := aead.Open(nil, nonce, ct, []byte(syncEncVersion))
	if err != nil {
		return bundle, err
	}
	err = json.Unmarshal(plain, &bundle)
	return bundle, err
}

func NewManager(deviceID, deviceName, platform string, handler Handler) *Manager {
	if deviceID == "" {
		deviceID = randomHexID()
	}
	if strings.TrimSpace(deviceName) == "" {
		deviceName = defaultDeviceName()
	}
	if platform == "" {
		platform = "desktop"
	}
	return &Manager{
		deviceID:   deviceID,
		deviceName: deviceName,
		platform:   platform,
		handler:    handler,
		client:     &http.Client{Timeout: 5 * time.Second},
	}
}

func (m *Manager) DeviceID() string   { return m.deviceID }
func (m *Manager) DeviceName() string { return m.deviceName }

func (m *Manager) Port() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.port
}

func (m *Manager) LocalIPv4() string {
	if ip := primaryLocalIPv4(); ip != nil {
		return ip.String()
	}
	return ""
}

const (
	preferredDesktopPort = 45871
	PreferredAndroidPort = 45870
	preferredAndroidPort = PreferredAndroidPort
)

// ResolvePairStartPeer resolves the authoritative Peer for an incoming PairStart request,
// filling missing metadata/port from discovered peers before applying platform port defaults.
func ResolvePairStartPeer(req PairStartPayload, discovered []Peer) Peer {
	peer := Peer{
		ID:       req.DeviceID,
		Name:     req.DeviceName,
		Platform: req.Platform,
		Host:     req.Host,
		Port:     req.Port,
	}
	for _, p := range discovered {
		if p.ID != req.DeviceID {
			continue
		}
		if peer.Name == "" {
			peer.Name = p.Name
		}
		if peer.Platform == "" || peer.Platform == "unknown" {
			peer.Platform = p.Platform
		}
		if peer.Host == "" {
			peer.Host = p.Host
		}
		if peer.Port <= 0 {
			peer.Port = p.Port
		}
		break
	}
	if peer.Port <= 0 {
		if strings.EqualFold(peer.Platform, "desktop") {
			peer.Port = preferredDesktopPort
		} else {
			peer.Port = PreferredAndroidPort
		}
	}
	return peer
}

func (m *Manager) Start(parent context.Context) error {
	m.mu.Lock()
	if m.cancel != nil {
		m.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", preferredDesktopPort))
	if err != nil {
		ln, err = net.Listen("tcp", ":0")
	}
	if err != nil {
		cancel()
		m.mu.Unlock()
		return err
	}
	tcpAddr, _ := ln.Addr().(*net.TCPAddr)
	port := 0
	if tcpAddr != nil {
		port = tcpAddr.Port
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/state", m.requirePairToken(m.handleState))
	mux.HandleFunc("/v1/control", m.requirePairToken(m.handleControl))
	mux.HandleFunc("/v1/handoff", m.requirePairToken(m.handleHandoff))
	mux.HandleFunc("/v1/episodes/sync", m.requirePairToken(m.handleEpisodesSync))
	mux.HandleFunc("/v1/pair/start", m.handlePairStart)
	mux.HandleFunc("/v1/pair/verify", m.handlePairVerify)
	mux.HandleFunc("/v1/pair/unpair", m.requirePairToken(m.handlePairUnpair))
	mux.HandleFunc("/v1/sync", m.requirePairToken(m.handleSync))

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	mdns := newMDNSService(m.deviceID, m.deviceName, m.platform, port, func(peers []Peer) {
		if m.handler != nil {
			m.handler.OnPeersChanged(peers)
		}
	})

	m.cancel = cancel
	m.srv = srv
	m.ln = ln
	m.port = port
	m.mdns = mdns
	m.mu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()

	if err := mdns.Start(ctx); err != nil {
		// HTTP server still works even if multicast socket failed in restricted sandboxes.
		_ = err
	}
	go m.adbBridgeLoop(ctx, port)
	return nil
}

func findADBPath() string {
	if p, err := exec.LookPath("adb"); err == nil {
		return p
	}
	var candidates []string
	if runtime.GOOS == "windows" {
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			candidates = append(candidates, filepath.Join(localApp, "Android", "Sdk", "platform-tools", "adb.exe"))
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidates = append(candidates, filepath.Join(home, "AppData", "Local", "Android", "Sdk", "platform-tools", "adb.exe"))
		}
	} else {
		candidates = append(candidates, "/opt/homebrew/bin/adb", "/usr/local/bin/adb")
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidates = append(candidates, home+"/Library/Android/sdk/platform-tools/adb")
		}
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// adbBridgeLoop sets up adb reverse/forward tunnels when an Android device is attached over USB,
// allowing Echo Connect to work seamlessly even on Wi-Fi networks with AP/client isolation.
func (m *Manager) adbBridgeLoop(ctx context.Context, desktopPort int) {
	adbPath := findADBPath()
	if adbPath == "" {
		return
	}
	syncTunnels := func() {
		if desktopPort > 0 {
			cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			_ = proc.Command(cctx, adbPath, "reverse", fmt.Sprintf("tcp:%d", desktopPort), fmt.Sprintf("tcp:%d", desktopPort)).Run()
			cancel()
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_ = proc.Command(cctx, adbPath, "forward", fmt.Sprintf("tcp:%d", preferredAndroidPort), fmt.Sprintf("tcp:%d", preferredAndroidPort)).Run()
		cancel()
		for _, p := range m.Peers() {
			if p.Platform == "android" && p.Port > 0 && p.Port != preferredAndroidPort {
				cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
				_ = proc.Command(cctx, adbPath, "forward", fmt.Sprintf("tcp:%d", p.Port), fmt.Sprintf("tcp:%d", p.Port)).Run()
				cancel()
			}
		}
	}
	syncTunnels()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			syncTunnels()
		}
	}
}

func (m *Manager) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	srv := m.srv
	ln := m.ln
	mdns := m.mdns
	m.cancel = nil
	m.srv = nil
	m.ln = nil
	m.mdns = nil
	m.port = 0
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if mdns != nil {
		mdns.Stop()
	}
	if srv != nil {
		ctx, c := context.WithTimeout(context.Background(), time.Second)
		_ = srv.Shutdown(ctx)
		c()
	}
	if ln != nil {
		_ = ln.Close()
	}
}

func (m *Manager) Peers() []Peer {
	m.mu.Lock()
	mdns := m.mdns
	m.mu.Unlock()
	if mdns == nil {
		return nil
	}
	peers := mdns.Peers()
	sort.Slice(peers, func(i, j int) bool {
		return strings.ToLower(peers[i].Name) < strings.ToLower(peers[j].Name)
	})
	return peers
}

func (m *Manager) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, m.handler.GetState())
}

func (m *Manager) handleControl(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var cmd ControlCommand
	if err := decodeJSONBody(r.Body, &cmd); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, m.handler.ApplyControl(cmd))
}

func (m *Manager) handleHandoff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload HandoffPayload
	if err := decodeJSONBody(r.Body, &payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, m.handler.ApplyHandoff(payload))
}

func (m *Manager) handleEpisodesSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload EpisodesSyncPayload
	if err := decodeJSONBody(r.Body, &payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	merged := m.handler.MergeEpisodes(payload.Episodes)
	writeJSON(w, EpisodesSyncPayload{Episodes: merged})
}

func (m *Manager) handlePairStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload PairStartPayload
	if err := decodeJSONBody(r.Body, &payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if host, _, splitErr := net.SplitHostPort(r.RemoteAddr); splitErr == nil {
		if ip := net.ParseIP(host); ip != nil {
			if ip4 := ip.To4(); ip4 != nil && !ip4.IsUnspecified() {
				payload.Host = ip4.String()
			} else if ip.IsLoopback() {
				payload.Host = "127.0.0.1"
			}
		}
	}
	m.handler.OnPairStart(payload)
	writeJSON(w, map[string]any{"ok": true})
}

func (m *Manager) handlePairVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req PairVerifyRequest
	if err := decodeJSONBody(r.Body, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, m.handler.OnPairVerify(req))
}

func (m *Manager) handlePairUnpair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload struct {
		DeviceID string `json:"deviceId"`
	}
	_ = decodeJSONBody(r.Body, &payload)
	m.handler.OnUnpair(payload.DeviceID)
	writeJSON(w, map[string]any{"ok": true})
}

func (m *Manager) handleSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var env encryptedEnvelope
	if err := decodeJSONBodyLimit(r.Body, &env, maxWireSyncBytes); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	syncKey := m.SyncKey()
	bundle, err := decryptSyncBundle(syncKey, env)
	if err != nil {
		http.Error(w, "invalid encrypted payload", http.StatusBadRequest)
		return
	}
	reply := m.handler.ApplySyncBundle(bundle)
	outEnv, err := encryptSyncBundle(syncKey, reply)
	if err != nil {
		http.Error(w, "failed to encrypt response", http.StatusInternalServerError)
		return
	}
	writeJSON(w, outEnv)
}

// --- Client RPCs ---

func (m *Manager) FetchState(ctx context.Context, peer Peer) (PeerState, error) {
	token := m.tokenForPeer(peer, "/v1/state")
	pCtx, cancel := context.WithTimeout(ctx, 900*time.Millisecond)
	out, err := m.fetchStateURL(pCtx, peer.BaseURL()+"/v1/state", token)
	cancel()
	if err != nil && token == "" && peer.Host != "127.0.0.1" && peer.Port > 0 {
		fbCtx, fbCancel := context.WithTimeout(context.Background(), 2*time.Second)
		fb, fbErr := m.fetchStateURL(fbCtx, fmt.Sprintf("http://127.0.0.1:%d/v1/state", peer.Port), "")
		fbCancel()
		if fbErr == nil {
			return fb, nil
		}
	}
	return out, err
}

func (m *Manager) fetchStateURL(ctx context.Context, url, token string) (PeerState, error) {
	var out PeerState
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return out, err
	}
	if token != "" {
		req.Header.Set(PairTokenHeader, token)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return out, fmt.Errorf("peer returned %s", resp.Status)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, maxJSONBytes)).Decode(&out)
	return out, err
}

func (m *Manager) SendControl(ctx context.Context, peer Peer, cmd ControlCommand) (PeerState, error) {
	var out PeerState
	err := m.postJSONWithFallback(ctx, peer, "/v1/control", cmd, &out)
	return out, err
}

func (m *Manager) SendHandoff(ctx context.Context, peer Peer, payload HandoffPayload) (PeerState, error) {
	var out PeerState
	err := m.postJSONWithFallback(ctx, peer, "/v1/handoff", payload, &out)
	return out, err
}

func (m *Manager) SyncEpisodes(ctx context.Context, peer Peer, episodes []EpisodeDTO) ([]EpisodeDTO, error) {
	var out EpisodesSyncPayload
	err := m.postJSONWithFallback(ctx, peer, "/v1/episodes/sync", EpisodesSyncPayload{Episodes: episodes}, &out)
	return out.Episodes, err
}

func (m *Manager) SendPairStart(ctx context.Context, peer Peer, req PairStartPayload) error {
	return m.postJSONWithFallback(ctx, peer, "/v1/pair/start", req, nil)
}

func (m *Manager) SendPairVerify(ctx context.Context, peer Peer, req PairVerifyRequest) (PairVerifyResponse, error) {
	var out PairVerifyResponse
	err := m.postJSONWithFallback(ctx, peer, "/v1/pair/verify", req, &out)
	return out, err
}

func (m *Manager) SendUnpair(ctx context.Context, peer Peer, deviceID string) error {
	return m.SendUnpairWithToken(ctx, peer, deviceID, m.tokenForPeer(peer, "/v1/pair/unpair"))
}

func (m *Manager) SendUnpairWithToken(ctx context.Context, peer Peer, deviceID, token string) error {
	return m.postJSONWithFallbackToken(ctx, peer, "/v1/pair/unpair", map[string]string{"deviceId": deviceID}, nil, token, maxJSONBytes)
}

func (m *Manager) SendSync(ctx context.Context, peer Peer, bundle SyncBundle) (SyncBundle, error) {
	var env encryptedEnvelope
	syncKey := m.SyncKey()
	payload, err := encryptSyncBundle(syncKey, bundle)
	if err != nil {
		return SyncBundle{}, err
	}
	token := m.tokenForPeer(peer, "/v1/sync")
	if err := m.postJSONWithFallbackToken(ctx, peer, "/v1/sync", payload, &env, token, maxWireSyncBytes); err != nil {
		return SyncBundle{}, err
	}
	return decryptSyncBundle(syncKey, env)
}

func (m *Manager) postJSONWithFallback(ctx context.Context, peer Peer, path string, body any, out any) error {
	return m.postJSONWithFallbackToken(ctx, peer, path, body, out, m.tokenForPeer(peer, path), maxJSONBytes)
}

func (m *Manager) postJSONWithFallbackToken(ctx context.Context, peer Peer, path string, body any, out any, token string, maxRespBytes int64) error {
	pCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	err := m.postJSON(pCtx, peer.BaseURL()+path, body, out, token, maxRespBytes)
	cancel()
	if err != nil && token == "" && path != "/v1/sync" && peer.Host != "127.0.0.1" && peer.Port > 0 {
		fbCtx, fbCancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		fbErr := m.postJSON(fbCtx, fmt.Sprintf("http://127.0.0.1:%d%s", peer.Port, path), body, out, "", maxRespBytes)
		fbCancel()
		if fbErr == nil {
			return nil
		}
	}
	return err
}

func (m *Manager) postJSON(ctx context.Context, url string, body any, out any, token string, maxRespBytes int64) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set(PairTokenHeader, token)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("peer returned %s", resp.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxRespBytes)).Decode(out)
}

// MergeEpisodeLists merges local and remote podcast episode progress slices, preferring finished
// episodes and further playback positions (or newer updatedAt timestamps when available).
func MergeEpisodeLists(local, remote []EpisodeDTO) []EpisodeDTO {
	byID := make(map[string]EpisodeDTO, len(local)+len(remote))
	mergeOne := func(ep EpisodeDTO) {
		if ep.VideoID == "" {
			return
		}
		cur, exists := byID[ep.VideoID]
		if !exists {
			byID[ep.VideoID] = ep
			return
		}
		winner := cur
		switch {
		case ep.Finished && !cur.Finished:
			winner = ep
		case cur.Finished && !ep.Finished:
			winner = cur
		case ep.UpdatedAt > 0 && cur.UpdatedAt > 0 && ep.UpdatedAt != cur.UpdatedAt:
			if ep.UpdatedAt > cur.UpdatedAt {
				winner = ep
			}
		case ep.PositionMs > cur.PositionMs:
			winner = ep
		}
		// Preserve richest metadata across both sides.
		if winner.Title == "" {
			winner.Title = firstNonEmpty(ep.Title, cur.Title)
		}
		if winner.Show == "" {
			winner.Show = firstNonEmpty(ep.Show, cur.Show)
		}
		if winner.Thumbnail == "" {
			winner.Thumbnail = firstNonEmpty(ep.Thumbnail, cur.Thumbnail)
		}
		if winner.DurationMs == 0 {
			winner.DurationMs = max(ep.DurationMs, cur.DurationMs)
		}
		byID[ep.VideoID] = winner
	}
	for _, ep := range local {
		mergeOne(ep)
	}
	for _, ep := range remote {
		mergeOne(ep)
	}
	out := make([]EpisodeDTO, 0, len(byID))
	for _, ep := range byID {
		out = append(out, ep)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].VideoID < out[j].VideoID
	})
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func decodeJSONBody(body io.Reader, dst any) error {
	return decodeJSONBodyLimit(body, dst, maxJSONBytes)
}

func decodeJSONBodyLimit(body io.Reader, dst any, limit int64) error {
	return json.NewDecoder(io.LimitReader(body, limit)).Decode(dst)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func randomHexID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func defaultDeviceName() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "Echo Desktop"
	}
	h = strings.TrimSuffix(h, ".local")
	return h
}
