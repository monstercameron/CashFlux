// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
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
	now := time.Now().UTC()

	verifyWatchCORS(t, cfg, now)
	verifyWatchPerCodeCap(t, cfg, now)
	verifyWatchPerCodeRelease(t, cfg, now)
	verifyWatchPerIPCap(t, cfg, now)
	verifyWatchPerIPRelease(t, cfg, now)
	verifyWatchLifetimeAndStop(t, cfg, now)
	verifyUntrustedXFFIgnored(t, now)
}

type watchResult struct {
	status int
	body   string
	err    error
}

type activeWatch struct {
	cancel context.CancelFunc
	done   chan watchResult
}

type watchCompletion struct {
	idx int
	res watchResult
}

type watchGroup struct {
	watches  []activeWatch
	events   chan watchCompletion
	results  []watchResult
	received []bool
}

func newWatchGroup(watches []activeWatch) *watchGroup {
	g := &watchGroup{
		watches:  watches,
		events:   make(chan watchCompletion, len(watches)),
		results:  make([]watchResult, len(watches)),
		received: make([]bool, len(watches)),
	}
	for i, w := range watches {
		go func(idx int, done <-chan watchResult) {
			g.events <- watchCompletion{idx: idx, res: <-done}
		}(i, w.done)
	}
	return g
}

func (g *watchGroup) cancelAll() {
	for _, w := range g.watches {
		w.cancel()
	}
}

func (g *watchGroup) waitNext(t *testing.T, timeout time.Duration, label string) (int, watchResult) {
	t.Helper()
	select {
	case ev := <-g.events:
		g.results[ev.idx] = ev.res
		g.received[ev.idx] = true
		return ev.idx, ev.res
	case <-time.After(timeout):
		g.cancelAll()
		t.Fatalf("%s: timed out waiting for watch completion after %v", label, timeout)
		return -1, watchResult{}
	}
}

func (g *watchGroup) waitIndex(t *testing.T, idx int, timeout time.Duration, label string) watchResult {
	t.Helper()
	deadline := time.After(timeout)
	for !g.received[idx] {
		select {
		case ev := <-g.events:
			g.results[ev.idx] = ev.res
			g.received[ev.idx] = true
		case <-deadline:
			g.cancelAll()
			t.Fatalf("%s: timed out waiting for watch %d after %v", label, idx, timeout)
		}
	}
	return g.results[idx]
}

func (g *watchGroup) waitAll(t *testing.T, timeout time.Duration, label string) []watchResult {
	t.Helper()
	deadline := time.After(timeout)
	for i := range g.watches {
		for !g.received[i] {
			select {
			case ev := <-g.events:
				g.results[ev.idx] = ev.res
				g.received[ev.idx] = true
			case <-deadline:
				g.cancelAll()
				t.Fatalf("%s: timed out waiting for watch %d after %v", label, i, timeout)
			}
		}
	}
	return g.results
}

func startWatch(t *testing.T, baseURL, deviceID, xff string) activeWatch {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/_fw/rpc/"+authrpc.ProcWatchPairingStatus, strings.NewReader(`{"deviceId":"`+deviceID+`"}`))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan watchResult, 1)
	go func() {
		defer resp.Body.Close()
		body, readErr := io.ReadAll(resp.Body)
		done <- watchResult{status: resp.StatusCode, body: string(body), err: readErr}
	}()
	return activeWatch{cancel: cancel, done: done}
}

func drainWatch(t *testing.T, w activeWatch, timeout time.Duration, label string) watchResult {
	t.Helper()
	select {
	case res := <-w.done:
		return res
	case <-time.After(timeout):
		w.cancel()
		t.Fatalf("%s: timed out waiting for watch after %v", label, timeout)
		return watchResult{}
	}
}

func isResourceExhausted(res watchResult) bool {
	return res.status == http.StatusOK &&
		strings.Contains(res.body, "event: error") &&
		strings.Contains(res.body, "resource_exhausted") &&
		strings.Contains(res.body, "rate limit exceeded")
}

func isCanceledStream(res watchResult) bool {
	return res.err == nil &&
		res.status == http.StatusOK &&
		strings.Contains(res.body, `"status":"canceled"`) &&
		!strings.Contains(res.body, "event: error") &&
		!strings.Contains(res.body, "resource_exhausted")
}

func assertCapResults(t *testing.T, results []watchResult, wantOpen int, label string) {
	t.Helper()
	var exhausted, canceled int
	for _, res := range results {
		switch {
		case isResourceExhausted(res):
			exhausted++
		case isCanceledStream(res):
			canceled++
		default:
			t.Fatalf("%s: unexpected watch result status=%d err=%v body=%q", label, res.status, res.err, res.body)
		}
	}
	if exhausted != 1 || canceled != wantOpen {
		t.Fatalf("%s: got %d resource_exhausted and %d canceled watches, want 1 and %d", label, exhausted, canceled, wantOpen)
	}
}

func mintPendingDevices(t *testing.T, st *Store, label string, count int, now time.Time) []string {
	t.Helper()
	ids := make([]string, 0, count)
	for i := range count {
		id, _, err := st.MintPendingDevice(fmt.Sprintf("%s-%d", label, i), now)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func cancelPendingDevices(t *testing.T, st *Store, ids ...string) {
	t.Helper()
	for _, id := range ids {
		ok, err := st.CancelPendingDevice(id)
		if err != nil {
			t.Fatalf("CancelPendingDevice(%q): %v", id, err)
		}
		if !ok {
			t.Fatalf("CancelPendingDevice(%q) returned ok=false", id)
		}
	}
}

func newLongWatchServer(t *testing.T, cfg Config) (*httptest.Server, *Store) {
	t.Helper()
	// Keep watches open long enough that expiry cannot race with concurrency checks.
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{
		watchPairingPoll:    20 * time.Millisecond,
		watchPairingMaxLife: 5 * time.Second,
	})
	return srv, st
}

func verifyWatchCORS(t *testing.T, cfg Config, now time.Time) {
	t.Helper()
	srv, st := newLongWatchServer(t, cfg)
	pd := mintPendingDevices(t, st, "cors", 1, now)[0]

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
	forResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+authrpc.ProcWatchPairingStatus, `{"deviceId":"`+pd+`"}`, "https://evil.example.test", "")
	forResp.Body.Close()
	if forResp.StatusCode != http.StatusForbidden {
		t.Fatalf("WatchPairingStatus foreign origin = %d, want 403", forResp.StatusCode)
	}
}

func verifyWatchPerCodeCap(t *testing.T, cfg Config, now time.Time) {
	t.Helper()
	srv, st := newLongWatchServer(t, cfg)
	pd := mintPendingDevices(t, st, "code-cap", 1, now)[0]

	watches := make([]activeWatch, 0, maxWatchPairingPerCode+1)
	for i := range maxWatchPairingPerCode + 1 {
		watches = append(watches, startWatch(t, srv.URL, pd, fmt.Sprintf("203.0.113.%d", 10+i)))
	}
	g := newWatchGroup(watches)
	defer g.cancelAll()

	_, first := g.waitNext(t, 2*time.Second, "per-code cap")
	if !isResourceExhausted(first) {
		g.cancelAll()
		t.Fatalf("per-code cap first completed watch = status=%d err=%v body=%q, want resource_exhausted", first.status, first.err, first.body)
	}
	cancelPendingDevices(t, st, pd)
	assertCapResults(t, g.waitAll(t, 2*time.Second, "per-code cap"), maxWatchPairingPerCode, "per-code cap")
}

func verifyWatchPerCodeRelease(t *testing.T, cfg Config, now time.Time) {
	t.Helper()
	srv, st := newLongWatchServer(t, cfg)
	pd := mintPendingDevices(t, st, "code-rel", 1, now)[0]

	watches := make([]activeWatch, 0, maxWatchPairingPerCode+1)
	for i := range maxWatchPairingPerCode + 1 {
		watches = append(watches, startWatch(t, srv.URL, pd, fmt.Sprintf("203.0.113.%d", 20+i)))
	}
	g := newWatchGroup(watches)
	defer g.cancelAll()

	refusedIdx, first := g.waitNext(t, 2*time.Second, "per-code release fill")
	if !isResourceExhausted(first) {
		g.cancelAll()
		t.Fatalf("per-code release fill first completed watch = status=%d err=%v body=%q, want resource_exhausted", first.status, first.err, first.body)
	}
	releasedIdx, keptIdx := pickTwoOtherIndices(len(watches), refusedIdx)
	g.watches[releasedIdx].cancel()
	relRes := g.waitIndex(t, releasedIdx, 2*time.Second, "per-code released watch")
	if strings.Contains(relRes.body, "event: error") || strings.Contains(relRes.body, "resource_exhausted") {
		g.cancelAll()
		t.Fatalf("per-code released watch ended with error: status=%d err=%v body=%q", relRes.status, relRes.err, relRes.body)
	}

	// Retry only while the server reports resource_exhausted after close, then prove
	// the replacement is open using both a probe watch and a canceled status event.
	deadline := time.Now().Add(2 * time.Second)
	for attempt := 0; ; attempt++ {
		repl := startWatch(t, srv.URL, pd, fmt.Sprintf("203.0.113.%d", 40+(attempt%50)))
		select {
		case res := <-repl.done:
			if !isResourceExhausted(res) {
				g.cancelAll()
				t.Fatalf("per-code replacement watch failed: status=%d err=%v body=%q", res.status, res.err, res.body)
			}
			if time.Now().After(deadline) {
				g.cancelAll()
				t.Fatalf("per-code replacement watch did not reopen after slot release: %q", res.body)
			}
			time.Sleep(15 * time.Millisecond)
		case <-time.After(50 * time.Millisecond):
			probe := startWatch(t, srv.URL, pd, fmt.Sprintf("203.0.113.%d", 100+(attempt%50)))
			pair := newWatchGroup([]activeWatch{repl, probe})
			defer pair.cancelAll()
			_, pairFirst := pair.waitNext(t, 2*time.Second, "per-code replacement probe")
			if !isResourceExhausted(pairFirst) {
				pair.cancelAll()
				g.cancelAll()
				t.Fatalf("per-code replacement probe first completed watch = status=%d err=%v body=%q, want resource_exhausted", pairFirst.status, pairFirst.err, pairFirst.body)
			}
			cancelPendingDevices(t, st, pd)
			keptRes := g.waitIndex(t, keptIdx, 2*time.Second, "per-code kept watch")
			if !isCanceledStream(keptRes) {
				pair.cancelAll()
				g.cancelAll()
				t.Fatalf("per-code kept watch = status=%d err=%v body=%q, want canceled event", keptRes.status, keptRes.err, keptRes.body)
			}
			assertCapResults(t, pair.waitAll(t, 2*time.Second, "per-code replacement pair"), 1, "per-code replacement pair")
			return
		}
	}
}

func pickTwoOtherIndices(n, skip int) (int, int) {
	var picked [2]int
	k := 0
	for i := range n {
		if i == skip {
			continue
		}
		picked[k] = i
		k++
		if k == 2 {
			break
		}
	}
	return picked[0], picked[1]
}

func verifyWatchPerIPCap(t *testing.T, cfg Config, now time.Time) {
	t.Helper()
	srv, st := newLongWatchServer(t, cfg)
	ids := mintPendingDevices(t, st, "ip-cap", 3, now)
	watchIDs := []string{ids[0], ids[0], ids[1], ids[1], ids[2]}

	watches := make([]activeWatch, 0, len(watchIDs))
	for _, id := range watchIDs {
		watches = append(watches, startWatch(t, srv.URL, id, "198.51.100.7"))
	}
	g := newWatchGroup(watches)
	defer g.cancelAll()

	_, first := g.waitNext(t, 2*time.Second, "per-IP cap")
	if !isResourceExhausted(first) {
		g.cancelAll()
		t.Fatalf("per-IP cap first completed watch = status=%d err=%v body=%q, want resource_exhausted", first.status, first.err, first.body)
	}
	cancelPendingDevices(t, st, ids...)
	assertCapResults(t, g.waitAll(t, 2*time.Second, "per-IP cap"), maxWatchPairingPerIP, "per-IP cap")
}

func verifyWatchPerIPRelease(t *testing.T, cfg Config, now time.Time) {
	t.Helper()
	srv, st := newLongWatchServer(t, cfg)
	ids := mintPendingDevices(t, st, "ip-rel", 3, now)
	watchIDs := []string{ids[0], ids[0], ids[1], ids[1], ids[2]}

	watches := make([]activeWatch, 0, len(watchIDs))
	for _, id := range watchIDs {
		watches = append(watches, startWatch(t, srv.URL, id, "198.51.100.7"))
	}
	g := newWatchGroup(watches)
	defer g.cancelAll()

	refusedIdx, first := g.waitNext(t, 2*time.Second, "per-IP release fill")
	if !isResourceExhausted(first) {
		g.cancelAll()
		t.Fatalf("per-IP release fill first completed watch = status=%d err=%v body=%q, want resource_exhausted", first.status, first.err, first.body)
	}
	releasedIdx := 0
	if refusedIdx == 0 {
		releasedIdx = 1
	}
	g.watches[releasedIdx].cancel()
	relRes := g.waitIndex(t, releasedIdx, 2*time.Second, "per-IP released watch")
	if strings.Contains(relRes.body, "event: error") || strings.Contains(relRes.body, "resource_exhausted") {
		g.cancelAll()
		t.Fatalf("per-IP released watch ended with error: status=%d err=%v body=%q", relRes.status, relRes.err, relRes.body)
	}

	// Each attempt uses a fresh pending device and cancels it immediately so the
	// replacement succeeds only after acquiring a real slot and receiving the event.
	deadline := time.Now().Add(2 * time.Second)
	for {
		tryID := mintPendingDevices(t, st, "ip-reopen", 1, now)[0]
		repl := startWatch(t, srv.URL, tryID, "198.51.100.7")
		cancelPendingDevices(t, st, tryID)
		replRes := drainWatch(t, repl, 2*time.Second, "per-IP replacement watch")
		if isCanceledStream(replRes) {
			break
		}
		if !isResourceExhausted(replRes) {
			g.cancelAll()
			t.Fatalf("per-IP replacement watch failed: status=%d err=%v body=%q", replRes.status, replRes.err, replRes.body)
		}
		if time.Now().After(deadline) {
			g.cancelAll()
			t.Fatalf("per-IP replacement watch did not reopen after slot release: %q", replRes.body)
		}
		time.Sleep(15 * time.Millisecond)
	}

	cancelPendingDevices(t, st, ids...)
	for i := range watches {
		if i == refusedIdx || i == releasedIdx {
			continue
		}
		res := g.waitIndex(t, i, 2*time.Second, "per-IP remaining watch")
		if !isCanceledStream(res) {
			g.cancelAll()
			t.Fatalf("per-IP remaining watch %d = status=%d err=%v body=%q, want canceled event", i, res.status, res.err, res.body)
		}
	}
}

func verifyWatchLifetimeAndStop(t *testing.T, cfg Config, now time.Time) {
	t.Helper()
	_, shortSrv, shortSt, _ := newAuthWireTestServer(t, cfg, timing{
		watchPairingPoll:    20 * time.Millisecond,
		watchPairingMaxLife: 180 * time.Millisecond,
	})
	pdLife := mintPendingDevices(t, shortSt, "life", 1, now)[0]
	start := time.Now()
	wLife := startWatch(t, shortSrv.URL, pdLife, "203.0.113.20")
	lifeRes := drainWatch(t, wLife, 2*time.Second, "max lifetime watch")
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("WatchPairingStatus did not honor max lifetime: %v", elapsed)
	}
	if lifeRes.err != nil || strings.Contains(lifeRes.body, "event: error") || !strings.Contains(lifeRes.body, "event: end") {
		t.Fatalf("WatchPairingStatus max lifetime ended unexpectedly: err=%v body=%q", lifeRes.err, lifeRes.body)
	}

	stopFrame, stopSrv, stopSt, _ := newAuthWireTestServer(t, Config{}, timing{
		watchPairingPoll:    20 * time.Millisecond,
		watchPairingMaxLife: 5 * time.Second,
	})
	pdStop := mintPendingDevices(t, stopSt, "stop", 1, now)[0]
	wStop := startWatch(t, stopSrv.URL, pdStop, "198.51.100.99")
	stopFrame.news.send()
	stopRes := drainWatch(t, wStop, 500*time.Millisecond, "stopSignal watch")
	if stopRes.err != nil || strings.Contains(stopRes.body, "event: error") || !strings.Contains(stopRes.body, "event: end") {
		t.Fatalf("WatchPairingStatus stopSignal ended unexpectedly: err=%v body=%q", stopRes.err, stopRes.body)
	}
}

func verifyUntrustedXFFIgnored(t *testing.T, now time.Time) {
	t.Helper()
	srv, st := newLongWatchServer(t, Config{})
	ids := mintPendingDevices(t, st, "untrusted-xff", maxWatchPairingPerIP+1, now)
	watches := make([]activeWatch, 0, len(ids))
	for i, id := range ids {
		xff := fmt.Sprintf("203.0.113.%d", 1+i)
		if i == maxWatchPairingPerIP {
			xff = "198.51.100.250"
		}
		watches = append(watches, startWatch(t, srv.URL, id, xff))
	}
	g := newWatchGroup(watches)
	defer g.cancelAll()

	_, first := g.waitNext(t, 2*time.Second, "untrusted X-Forwarded-For")
	if !isResourceExhausted(first) {
		g.cancelAll()
		t.Fatalf("untrusted X-Forwarded-For first completed watch = status=%d err=%v body=%q, want resource_exhausted", first.status, first.err, first.body)
	}
	cancelPendingDevices(t, st, ids...)
	assertCapResults(t, g.waitAll(t, 2*time.Second, "untrusted X-Forwarded-For"), maxWatchPairingPerIP, "untrusted X-Forwarded-For")
}
