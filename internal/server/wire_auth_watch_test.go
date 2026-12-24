// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

func TestAuthWireNoEnumerationHeadersAndDebugLogs(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(syncWriter{mu: &mu, w: &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := Config{
		RegistrationOpen: true,
		AppOrigin:        "https://app.example.test",
		Logger:           logger,
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	ctx := context.Background()

	const (
		secretPass  = "ULTRA_SECRET_PASS_99812"
		secretEmail = "alice-private@example.invalid"
		secretName  = "Alice Private Display"
		secretDev   = "Alice-MacBook-Pro-Secret"
	)
	now := time.Now().UTC()
	if err := st.UpsertUser(User{ID: "log-u", Provider: "local", Subject: "loguser", Email: secretEmail, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	client := authrpc.NewClient(srv.URL, nil)
	regPair, err := client.Register(ctx, backendrpc.RegisterRequest{
		Username: "loguser2", Password: secretPass, DeviceLabel: secretDev,
	})
	if err != nil {
		t.Fatal(err)
	}
	noUserResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+authrpc.ProcLogin,
		`{"username":"nobody-exists","password":"`+secretPass+`","deviceLabel":"`+secretDev+`"}`, "", "")
	noUserBody, _ := io.ReadAll(noUserResp.Body)
	noUserResp.Body.Close()

	badPassResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+authrpc.ProcLogin,
		`{"username":"loguser2","password":"WRONG_`+secretPass+`","deviceLabel":"`+secretDev+`"}`, "", "")
	badPassBody, _ := io.ReadAll(badPassResp.Body)
	badPassResp.Body.Close()

	if noUserResp.StatusCode != http.StatusUnauthorized || badPassResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("login statuses: noUser=%d badPass=%d, want 401/401", noUserResp.StatusCode, badPassResp.StatusCode)
	}
	if string(noUserBody) != string(badPassBody) {
		t.Fatalf("login error mismatch: noUser=%s badPass=%s", noUserBody, badPassBody)
	}

	okResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+authrpc.ProcLogin,
		`{"username":"loguser2","password":"`+secretPass+`","deviceLabel":"`+secretDev+`"}`, "", "")
	okResp.Body.Close()
	if cc := okResp.Header.Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("Login Cache-Control = %q, want private, no-store", cc)
	}

	foreignResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+authrpc.ProcLogin, `{"username":"u","password":"p"}`, "https://evil.example.test", "")
	foreignResp.Body.Close()
	if foreignResp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin Login status = %d, want 403", foreignResp.StatusCode)
	}
	for _, tc := range []struct {
		proc  string
		limit int64
		token string
	}{
		{authrpc.ProcLogin, authrpc.MaxAuthBodyBytes, ""},
		{authrpc.ProcResetPassword, authrpc.MaxAuthTokenBodyBytes, ""},
		{authrpc.ProcRefreshToken, authrpc.MaxAuthTokenBodyBytes, ""},
		{authrpc.ProcLogout, authrpc.MaxAuthTokenBodyBytes, ""},
		{authrpc.ProcGetEntitlement, authrpc.MaxEntitlementBodyBytes, regPair.AccessToken},
		{authrpc.ProcWatchPairingStatus, authrpc.MaxAuthBodyBytes, ""},
		{authrpc.ProcDownloadBlob, authrpc.MaxDownloadBlobBodyBytes, regPair.AccessToken},
	} {
		huge := `{"x":"` + strings.Repeat("a", int(tc.limit)+1024) + `"}`
		bigResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+tc.proc, huge, "", tc.token)
		bigResp.Body.Close()
		if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("oversized %s status = %d, want 413", tc.proc, bigResp.StatusCode)
		}
	}

	mu.Lock()
	logged := buf.String()
	mu.Unlock()
	for _, secret := range []string{secretPass, secretEmail, secretName, secretDev, regPair.AccessToken, regPair.RefreshToken, regPair.RecoveryCode} {
		if secret != "" && strings.Contains(logged, secret) {
			t.Fatalf("debug logs leaked sensitive value %q:\n%s", secret, logged)
		}
	}
}

func TestWatchPairingStatusBoundsAndShutdownAndCORS(t *testing.T) {
	_, proxyNet, err := net.ParseCIDR("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		AppOrigin:      "https://app.example.test",
		TrustedProxies: []*net.IPNet{proxyNet},
	}
	// Keep watches alive for several seconds while testing per-code and per-IP bounds
	// so busy machines cannot expire earlier watches before the cap is reached.
	longTimes := timing{
		watchPairingPoll:    20 * time.Millisecond,
		watchPairingMaxLife: 5 * time.Second,
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, longTimes)
	now := time.Now().UTC()
	pd1, _, err := st.MintPendingDevice("d1", now)
	if err != nil {
		t.Fatal(err)
	}
	pd2, _, err := st.MintPendingDevice("d2", now)
	if err != nil {
		t.Fatal(err)
	}
	pd3, _, err := st.MintPendingDevice("d3", now)
	if err != nil {
		t.Fatal(err)
	}

	preReq, _ := http.NewRequest(http.MethodOptions, srv.URL+"/_fw/rpc/"+authrpc.ProcWatchPairingStatus, nil)
	preReq.Header.Set("Origin", "https://app.example.test")
	preResp, err := http.DefaultClient.Do(preReq)
	if err != nil {
		t.Fatal(err)
	}
	preResp.Body.Close()
	if preResp.StatusCode != http.StatusNoContent {
		t.Fatalf("WatchPairingStatus preflight = %d, want 204", preResp.StatusCode)
	}
	forResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+authrpc.ProcWatchPairingStatus, `{"deviceId":"`+pd1+`"}`, "https://evil.example.test", "")
	forResp.Body.Close()
	if forResp.StatusCode != http.StatusForbidden {
		t.Fatalf("WatchPairingStatus foreign origin = %d, want 403", forResp.StatusCode)
	}

	openWatch := func(baseURL, deviceID, xff string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, baseURL+"/_fw/rpc/"+authrpc.ProcWatchPairingStatus, strings.NewReader(`{"deviceId":"`+deviceID+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	// waitOpen retries briefly after closing a watch until the server notices the
	// closed connection and frees its slot.
	waitOpen := func(baseURL, deviceID, xff, label string) *http.Response {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			resp := openWatch(baseURL, deviceID, xff)
			if resp.StatusCode == http.StatusOK {
				return resp
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if time.Now().After(deadline) {
				t.Fatalf("%s did not reopen after slot release: status=%d body=%q", label, resp.StatusCode, body)
			}
			time.Sleep(15 * time.Millisecond)
		}
	}

	// Per-code limit and slot release on close.
	w1 := openWatch(srv.URL, pd1, "203.0.113.10")
	w2 := openWatch(srv.URL, pd1, "203.0.113.11")
	w3 := openWatch(srv.URL, pd1, "203.0.113.12")
	w3Body, _ := io.ReadAll(w3.Body)
	w3.Body.Close()
	if !strings.Contains(string(w3Body), "resource_exhausted") {
		w1.Body.Close()
		w2.Body.Close()
		t.Fatalf("3rd watch on same code body = %q, want resource_exhausted", w3Body)
	}
	w1.Body.Close()
	w1Reopened := waitOpen(srv.URL, pd1, "203.0.113.13", "per-code replacement watch")
	w1Reopened.Body.Close()
	w2.Body.Close()

	// Per-IP limit and slot release on close.
	ipWatches := make([]*http.Response, 0, maxWatchPairingPerIP)
	for i := range maxWatchPairingPerIP {
		id := pd2
		if i >= 2 {
			id = pd3
		}
		ipWatches = append(ipWatches, openWatch(srv.URL, id, "198.51.100.7"))
	}
	overIP := openWatch(srv.URL, "unused-id-over-ip", "198.51.100.7")
	overIPBody, _ := io.ReadAll(overIP.Body)
	overIP.Body.Close()
	if !strings.Contains(string(overIPBody), "resource_exhausted") {
		for _, r := range ipWatches {
			r.Body.Close()
		}
		t.Fatalf("5th watch from same IP body = %q, want resource_exhausted", overIPBody)
	}
	ipWatches[0].Body.Close()
	ipReopened := waitOpen(srv.URL, pd2, "198.51.100.7", "per-IP replacement watch")
	ipReopened.Body.Close()
	for _, r := range ipWatches[1:] {
		r.Body.Close()
	}

	// Maximum watch lifetime on its own short-lived server.
	_, shortSrv, shortSt, _ := newAuthWireTestServer(t, cfg, timing{
		watchPairingPoll:    20 * time.Millisecond,
		watchPairingMaxLife: 180 * time.Millisecond,
	})
	pdLife, _, err := shortSt.MintPendingDevice("d-life", now)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	wLife := openWatch(shortSrv.URL, pdLife, "203.0.113.20")
	_, _ = io.ReadAll(wLife.Body)
	wLife.Body.Close()
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("WatchPairingStatus did not honor max lifetime: %v", elapsed)
	}

	stopFrame, stopSrv, stopSt, _ := newAuthWireTestServer(t, Config{}, timing{watchPairingPoll: 20 * time.Millisecond, watchPairingMaxLife: 5 * time.Second})
	pdStop, _, err := stopSt.MintPendingDevice("d-stop", now)
	if err != nil {
		t.Fatal(err)
	}
	stopDone := make(chan struct{})
	stopResp := openWatch(stopSrv.URL, pdStop, "198.51.100.99")
	go func() {
		defer stopResp.Body.Close()
		_, _ = io.ReadAll(stopResp.Body)
		close(stopDone)
	}()
	stopFrame.news.send()
	select {
	case <-stopDone:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("WatchPairingStatus did not stop promptly when stopSignal fired")
	}

	verifyUntrustedXFFIgnored(t, now, openWatch)
}

func verifyUntrustedXFFIgnored(t *testing.T, now time.Time, openWatch func(baseURL, deviceID, xff string) *http.Response) {
	t.Helper()
	_, srv, st, _ := newAuthWireTestServer(t, Config{}, timing{watchPairingPoll: 20 * time.Millisecond, watchPairingMaxLife: 5 * time.Second})
	ids := make([]string, 0, maxWatchPairingPerIP+1)
	for range maxWatchPairingPerIP + 1 {
		id, _, err := st.MintPendingDevice("spoof", now)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	held := make([]*http.Response, 0, maxWatchPairingPerIP)
	for i := range maxWatchPairingPerIP {
		held = append(held, openWatch(srv.URL, ids[i], "203.0.113."+string(rune('1'+i))))
	}
	defer func() {
		for _, r := range held {
			r.Body.Close()
		}
	}()
	over := openWatch(srv.URL, ids[maxWatchPairingPerIP], "198.51.100.250")
	body, _ := io.ReadAll(over.Body)
	over.Body.Close()
	if !strings.Contains(string(body), "resource_exhausted") {
		t.Fatalf("spoofed X-Forwarded-For bypassed per-IP cap: %q", body)
	}
}
