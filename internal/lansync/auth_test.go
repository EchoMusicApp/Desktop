package lansync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestLANEndpointsRejectRequestsWithoutPairToken(t *testing.T) {
	mgr := NewManager("desk-1", "Mac", "desktop", &fakeHandler{})
	mgr.SetPairAuth("secret-token", "phone-1")
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer mgr.Stop()

	base := "http://127.0.0.1:" + strconv.Itoa(mgr.Port())
	for _, route := range []string{
		"/v1/state", "/v1/control", "/v1/handoff", "/v1/episodes/sync",
		"/v1/pair/unpair", "/v1/sync",
	} {
		method := http.MethodPost
		if route == "/v1/state" {
			method = http.MethodGet
		}
		req, err := http.NewRequest(method, base+route, bytes.NewReader([]byte("{}")))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without token: status = %d, want 401", route, resp.StatusCode)
		}
	}
}

func TestLANEndpointsRejectWrongToken(t *testing.T) {
	mgr := NewManager("desk-1", "Mac", "desktop", &fakeHandler{})
	mgr.SetPairAuth("secret-token", "phone-1")
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer mgr.Stop()

	req, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(mgr.Port())+"/v1/state", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	req.Header.Set("X-EchoMusic-Peer-ID", "phone-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestLANEndpointsAcceptMatchingTokenAndPeerID(t *testing.T) {
	mgr := NewManager("desk-1", "Mac", "desktop", &fakeHandler{})
	mgr.SetPairAuth("secret-token", "phone-1")
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer mgr.Stop()

	base := "http://127.0.0.1:" + strconv.Itoa(mgr.Port())
	req, _ := http.NewRequest(http.MethodGet, base+"/v1/state", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("X-EchoMusic-Peer-ID", "phone-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/v1/state status = %d, want 200", resp.StatusCode)
	}

	body, _ := json.Marshal(SyncBundle{SenderID: "phone-1"})
	req, _ = http.NewRequest(http.MethodPost, base+"/v1/sync", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("X-EchoMusic-Peer-ID", "phone-1")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/v1/sync status = %d, want 200", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, base+"/v1/sync", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("X-EchoMusic-Peer-ID", "attacker")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("/v1/sync with wrong peer ID: status = %d, want 401", resp.StatusCode)
	}
}

func TestLANPairEndpointsExemptFromToken(t *testing.T) {
	mgr := NewManager("desk-1", "Mac", "desktop", &fakeHandler{})
	mgr.SetPairAuth("secret-token", "phone-1")
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer mgr.Stop()

	base := "http://127.0.0.1:" + strconv.Itoa(mgr.Port())
	for _, route := range []string{"/v1/pair/start", "/v1/pair/verify"} {
		resp, err := http.Post(base+route, "application/json", bytes.NewReader([]byte("{}")))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s without token: status = %d, want 200", route, resp.StatusCode)
		}
	}
}

func TestLANClientRPCsSendBearerToken(t *testing.T) {
	var gotAuth, gotPeer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPeer = r.Header.Get("X-EchoMusic-Peer-ID")
		writeJSON(w, PeerState{DeviceID: "phone-1"})
	}))
	defer srv.Close()

	mgr := NewManager("desk-1", "Mac", "desktop", &fakeHandler{})
	mgr.SetPairAuth("secret-token", "phone-1")
	var port int
	_, _ = fmt.Sscanf(srv.URL, "http://127.0.0.1:%d", &port)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if _, err := mgr.FetchState(ctx, Peer{ID: "phone-1", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatalf("FetchState: %v", err)
	}
	if gotAuth != "Bearer secret-token" || gotPeer != "desk-1" {
		t.Errorf("FetchState headers = (%q, %q), want bearer token and local device ID", gotAuth, gotPeer)
	}
}
