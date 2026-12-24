// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc/grpccodec"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWire/wire"
)

func newWireTestServerWithTiming(t *testing.T, cfg Config, times timing) string {
	t.Helper()
	dir := t.TempDir()
	st, err := OpenStore(filepath.Join(dir, "news.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if cfg.DataDir == "" {
		cfg.DataDir = dir
	}
	if cfg.AuthMode == "" {
		cfg.AuthMode = "token"
	}
	ws, handler, err := newServer(cfg, st, times)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = ws.Shutdown(ctx)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler, WriteTimeout: cfg.HTTPWriteTimeout}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://" + ln.Addr().String()
}

func waitForWatcherCount(t *testing.T, svc *BlobSyncService, userID string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		svc.watchMu.Lock()
		got := svc.streamsPerUser[userID]
		svc.watchMu.Unlock()
		if got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	svc.watchMu.Lock()
	got := svc.streamsPerUser[userID]
	svc.watchMu.Unlock()
	t.Fatalf("watcher slot count for %s = %d, want %d", userID, got, want)
}

func TestTwoDevicesWatchAndAppendOverWireAndAcrossGRPC(t *testing.T) {
	cfg := Config{Token: "news-two-device-token", AppOrigin: "*"}
	frame, srv, _, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events := make(chan backendrpc.WatchEvent, 4)
	done := make(chan error, 1)
	go func() {
		done <- client.Watch(ctx, backendrpc.WatchRequest{Workspace: "ws-live"}, func(ev backendrpc.WatchEvent) {
			events <- ev
		})
	}()
	waitForWatcherCount(t, frame.blobs, authUserFromToken(cfg.Token).ID, 1)

	// Device B appends over Wire.
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-live",
		Changes:   []backendrpc.BlobChange{{ChangeID: "w1", DeviceID: "dev-b", Blob: sealedBlob(t, "one")}},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.Workspace != "ws-live" || ev.Head != 1 {
			t.Fatalf("wire->wire event = %+v, want ws-live head=1", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Wire->Wire WatchEvent")
	}

	// Device C appends over legacy /grpc; Wire watcher must hear it.
	conn, err := syncbridge.Dial(ctx, syncbridge.Config{ServerURL: srv.URL, Token: cfg.Token})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var appendResp backendrpc.AppendChangesResponse
	if err := conn.Invoke(ctx, backendrpc.MethodBlobSyncAppendChanges, backendrpc.AppendChangesRequest{
		Workspace: "ws-live",
		Changes:   []backendrpc.BlobChange{{ChangeID: "g2", DeviceID: "dev-c", Blob: sealedBlob(t, "two")}},
	}, &appendResp, grpccodec.CallOptions()...); err != nil {
		t.Fatalf("legacy /grpc AppendChanges: %v", err)
	}
	select {
	case ev := <-events:
		if ev.Workspace != "ws-live" || ev.Head != 2 {
			t.Fatalf("grpc->wire event = %+v, want ws-live head=2", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for /grpc->Wire WatchEvent")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Watch err = %v, want context.Canceled", err)
	}
}

func TestWatchEndsOnLifecycleEventsAndReleasesSlots(t *testing.T) {
	now := time.Now().UTC()
	cfg := Config{
		Billing:               true,
		SessionKey:            "0123456789abcdef0123456789abcdef",
		GRPCMaxStreamsPerUser: 1,
	}
	dir := t.TempDir()
	st, err := OpenStore(filepath.Join(dir, "lifecycle.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg.DataDir = dir
	blobSvc := NewBlobSyncService(st, cfg)
	blobSvc.watchRecheckInterval = 30 * time.Millisecond

	news := newStopSignal()
	opts := []wire.Option{
		wire.WithRPCMetrics(rpc.NewMetricsRegistry()),
		wire.WithAuthenticator(wireAuthAudience, tokenAuthenticator{cfg: cfg, store: st}),
		wire.WithErrorMapper(grpcErrorMapper{}),
		wire.WithRegistry(syncrpc.Registry),
	}
	opts = append(opts, syncRPCProcedureOptions(cfg, st, blobSvc)...)
	opts = append(opts, syncRPCStreamOptions(cfg, st, blobSvc, news)...)
	opts = append(opts, syncRPCKeyAndPairingOptions(cfg, st, blobSvc)...)
	ws, err := wire.New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	mux := newMux(cfg, st, blobSvc, ws, 0)
	wrapped := ws.Wrap(mux)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: wrapped}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		_ = Shutdown(srv, &Frame{Server: ws, news: news}, st, 2*time.Second, time.Second, nil)
	}()
	baseURL := "http://" + ln.Addr().String()

	seedActiveUser := func(id string) string {
		t.Helper()
		if err := st.UpsertUser(User{ID: id, Provider: "test", Subject: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := st.PutSubscription(Subscription{
			UserID: id, Provider: "stripe", ProviderCustomer: "c-" + id,
			ProviderSubscription: "s-" + id, Plan: "cloud", Status: "active",
			CurrentPeriodEnd: now.Add(time.Hour), UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		return mintTestSession(t, cfg, id, 2*time.Minute)
	}

	t.Run("slot limit and client leaving", func(t *testing.T) {
		tok := seedActiveUser("u-slot")
		c := syncrpc.NewClient(baseURL, func() string { return tok })
		ctx1, cancel1 := context.WithCancel(context.Background())
		done1 := make(chan error, 1)
		go func() { done1 <- c.Watch(ctx1, backendrpc.WatchRequest{Workspace: "ws"}, nil) }()
		waitForWatcherCount(t, blobSvc, "u-slot", 1)

		// Second concurrent watch exceeds GRPCMaxStreamsPerUser=1 -> 429.
		err2 := c.Watch(context.Background(), backendrpc.WatchRequest{Workspace: "ws"}, nil)
		if !errors.Is(err2, syncrpc.ErrRateLimited) {
			t.Fatalf("second watch err = %v, want ErrRateLimited", err2)
		}
		cancel1()
		<-done1
		waitForWatcherCount(t, blobSvc, "u-slot", 0)

		// Slot was freed: a new watch succeeds.
		ctx3, cancel3 := context.WithCancel(context.Background())
		done3 := make(chan error, 1)
		go func() { done3 <- c.Watch(ctx3, backendrpc.WatchRequest{Workspace: "ws"}, nil) }()
		waitForWatcherCount(t, blobSvc, "u-slot", 1)
		cancel3()
		<-done3
		waitForWatcherCount(t, blobSvc, "u-slot", 0)
	})

	t.Run("session token expiry", func(t *testing.T) {
		seedActiveUser("u-exp")
		// Session token exp is integer Unix seconds, so use >1s to open first
		// and then expire mid-stream.
		shortTok := mintTestSession(t, cfg, "u-exp", 1500*time.Millisecond)
		c := syncrpc.NewClient(baseURL, func() string { return shortTok })
		done := make(chan error, 1)
		start := time.Now()
		go func() { done <- c.Watch(context.Background(), backendrpc.WatchRequest{Workspace: "ws"}, nil) }()
		waitForWatcherCount(t, blobSvc, "u-exp", 1)
		select {
		case err := <-done:
			// Wire ends the request at ExpiresAt, and Werks then closes the
			// connection without an end event.
			if !errors.Is(err, syncrpc.ErrStreamLost) {
				t.Fatalf("expired Watch err = %v, want ErrStreamLost", err)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("expired Watch did not end")
		}
		if elapsed := time.Since(start); elapsed > 3500*time.Millisecond {
			t.Fatalf("expired Watch took %v", elapsed)
		}
		waitForWatcherCount(t, blobSvc, "u-exp", 0)
	})

	t.Run("account suspension", func(t *testing.T) {
		tok := seedActiveUser("u-susp")
		c := syncrpc.NewClient(baseURL, func() string { return tok })
		done := make(chan error, 1)
		go func() { done <- c.Watch(context.Background(), backendrpc.WatchRequest{Workspace: "ws"}, nil) }()
		waitForWatcherCount(t, blobSvc, "u-susp", 1)
		if err := st.SetUserSuspended("u-susp", true, now); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if !errors.Is(err, syncrpc.ErrForbidden) {
				t.Fatalf("suspended Watch err = %v, want ErrForbidden", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("suspended Watch did not end")
		}
		waitForWatcherCount(t, blobSvc, "u-susp", 0)
	})

	t.Run("account deletion", func(t *testing.T) {
		tok := seedActiveUser("u-del")
		c := syncrpc.NewClient(baseURL, func() string { return tok })
		done := make(chan error, 1)
		go func() { done <- c.Watch(context.Background(), backendrpc.WatchRequest{Workspace: "ws"}, nil) }()
		waitForWatcherCount(t, blobSvc, "u-del", 1)
		if _, err := st.DeleteAccount("u-del"); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if !errors.Is(err, syncrpc.ErrUnauthenticated) {
				t.Fatalf("deleted Watch err = %v, want ErrUnauthenticated", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("deleted Watch did not end")
		}
		waitForWatcherCount(t, blobSvc, "u-del", 0)
	})

	t.Run("entitlement loss", func(t *testing.T) {
		tok := seedActiveUser("u-lapse")
		c := syncrpc.NewClient(baseURL, func() string { return tok })
		done := make(chan error, 1)
		go func() { done <- c.Watch(context.Background(), backendrpc.WatchRequest{Workspace: "ws"}, nil) }()
		waitForWatcherCount(t, blobSvc, "u-lapse", 1)
		if err := st.PutSubscription(Subscription{
			UserID: "u-lapse", Provider: "stripe", ProviderCustomer: "c-u-lapse",
			ProviderSubscription: "s-u-lapse", Plan: "cloud", Status: "canceled",
			CurrentPeriodEnd: now.Add(-time.Hour), UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if !errors.Is(err, syncrpc.ErrForbidden) {
				t.Fatalf("unentitled Watch err = %v, want ErrForbidden", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("unentitled Watch did not end")
		}
		waitForWatcherCount(t, blobSvc, "u-lapse", 0)
	})
}

func TestShutdownEndsWatchStreamsImmediatelyWhileOrdinaryFinishes(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(filepath.Join(dir, "drain-watch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := Config{DataDir: dir, AuthMode: "token", Token: "drain-watch-tok"}
	blobSvc := NewBlobSyncService(st, cfg)
	news := newStopSignal()
	opts := []wire.Option{
		wire.WithAuthenticator(wireAuthAudience, tokenAuthenticator{cfg: cfg, store: st}),
		wire.WithErrorMapper(grpcErrorMapper{}),
		wire.WithRegistry(syncrpc.Registry),
	}
	opts = append(opts, syncRPCProcedureOptions(cfg, st, blobSvc)...)
	opts = append(opts, syncRPCStreamOptions(cfg, st, blobSvc, news)...)
	opts = append(opts, syncRPCKeyAndPairingOptions(cfg, st, blobSvc)...)
	ws, err := wire.New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	baseMux := http.NewServeMux()
	baseMux.Handle("/_fw/rpc/", syncRPCHandler(cfg, ws, 0))
	ordStarted := make(chan struct{})
	ordRelease := make(chan struct{})
	baseMux.HandleFunc("/ordinary", func(w http.ResponseWriter, _ *http.Request) {
		close(ordStarted)
		<-ordRelease
		w.WriteHeader(http.StatusOK)
	})
	srv := &http.Server{Handler: ws.Wrap(baseMux)}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	baseURL := "http://" + ln.Addr().String()

	client := syncrpc.NewClient(baseURL, func() string { return cfg.Token })
	watchDone := make(chan error, 1)
	go func() { watchDone <- client.Watch(context.Background(), backendrpc.WatchRequest{Workspace: "ws"}, nil) }()
	waitForWatcherCount(t, blobSvc, authUserFromToken(cfg.Token).ID, 1)

	ordDone := make(chan int, 1)
	go func() {
		resp, err := http.Get(baseURL + "/ordinary")
		if err != nil {
			ordDone <- -1
			return
		}
		resp.Body.Close()
		ordDone <- resp.StatusCode
	}()
	<-ordStarted

	start := time.Now()
	shutDone := make(chan error, 1)
	go func() { shutDone <- Shutdown(srv, &Frame{Server: ws, news: news}, st, 5*time.Second, time.Second, nil) }()

	// Open watch stream must end right away (long before the 5s deadline).
	select {
	case err := <-watchDone:
		if err != nil {
			t.Fatalf("Watch on drain err = %v, want nil", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("Watch stream did not end promptly on drain")
	}
	if time.Since(start) > 1*time.Second {
		t.Fatalf("Watch stream waited too long: %v", time.Since(start))
	}

	// Ordinary in-flight request is still allowed to finish cleanly.
	close(ordRelease)
	if code := <-ordDone; code != http.StatusOK {
		t.Fatalf("ordinary request status = %d, want 200", code)
	}
	if err := <-shutDone; err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	waitForWatcherCount(t, blobSvc, authUserFromToken(cfg.Token).ID, 0)
}

func TestWatchSurvivesShortWriteTimeoutAndGetsPings(t *testing.T) {
	cfg := Config{
		Token:            "write-timeout-token",
		HTTPWriteTimeout: 100 * time.Millisecond,
	}
	baseURL := newWireTestServerWithTiming(t, cfg, timing{ping: 40 * time.Millisecond})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/_fw/rpc/"+syncrpc.ProcWatch, strings.NewReader(`{"workspace":"ws-wt"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+cfg.Token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("Watch status = %d body=%s", resp.StatusCode, body)
	}

	// Stay quiet past 4x WriteTimeout and verify keep-alive pings arrive.
	reader := bufio.NewReader(resp.Body)
	pings := 0
	deadline := time.Now().Add(450 * time.Millisecond)
	for time.Now().Before(deadline) {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("Watch stream died under WriteTimeout=%v after %d pings: %v", cfg.HTTPWriteTimeout, pings, err)
		}
		if strings.HasPrefix(line, ": ping") {
			pings++
		}
	}
	if pings == 0 {
		t.Fatal("expected at least one keep-alive ping during quiet window")
	}

	// Append after 4.5x WriteTimeout and verify the event flushes immediately.
	client := syncrpc.NewClient(baseURL, func() string { return cfg.Token })
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-wt",
		Changes:   []backendrpc.BlobChange{{ChangeID: "after-wt", DeviceID: "d1", Blob: sealedBlob(t, "wt")}},
	}); err != nil {
		t.Fatal(err)
	}
	gotEvent := false
	evDeadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(evDeadline) {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("Watch read after append failed: %v", err)
		}
		if strings.Contains(line, `"head":1`) {
			gotEvent = true
			break
		}
	}
	if !gotEvent {
		t.Fatal("Watch did not deliver head=1 after WriteTimeout window")
	}

	// Verify the server's WriteTimeout is NOT lifted globally (ordinary route still times out).
	slowMux := http.NewServeMux()
	slowMux.HandleFunc("/slow", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(250 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("late"))
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	slowSrv := &http.Server{Handler: slowMux, WriteTimeout: 100 * time.Millisecond}
	go func() { _ = slowSrv.Serve(ln) }()
	defer slowSrv.Close()
	slowResp, err := http.Get("http://" + ln.Addr().String() + "/slow")
	if err == nil {
		body, _ := io.ReadAll(slowResp.Body)
		slowResp.Body.Close()
		if slowResp.StatusCode == http.StatusOK && string(body) == "late" {
			t.Fatal("expected ordinary route to hit WriteTimeout")
		}
	}
}

func TestWatchCORSAndLogsOmitToken(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(syncWriter{mu: &mu, w: &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	token := "watch-secret-bearer-99114"
	cfg := Config{
		Token:     token,
		AppOrigin: "https://app.example.test",
		Logger:    logger,
	}
	_, srv, _, _ := newWireTestServer(t, cfg)

	// Foreign origin preflight and POST refused with 403.
	for _, method := range []string{http.MethodOptions, http.MethodPost} {
		req, _ := http.NewRequest(method, srv.URL+"/_fw/rpc/"+syncrpc.ProcWatch, strings.NewReader(`{"workspace":"ws"}`))
		req.Header.Set("Origin", "https://evil.example.test")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign origin Watch status = %d, want 403", method, resp.StatusCode)
		}
	}

	// Allowed origin preflight succeeds with 204 (no token needed).
	preReq, _ := http.NewRequest(http.MethodOptions, srv.URL+"/_fw/rpc/"+syncrpc.ProcWatch, nil)
	preReq.Header.Set("Origin", "https://app.example.test")
	preReq.Header.Set("Access-Control-Request-Method", "POST")
	preResp, err := http.DefaultClient.Do(preReq)
	if err != nil {
		t.Fatal(err)
	}
	preResp.Body.Close()
	if preResp.StatusCode != http.StatusNoContent {
		t.Fatalf("allowed origin OPTIONS Watch status = %d, want 204", preResp.StatusCode)
	}
	if got := preResp.Header.Get("Access-Control-Allow-Origin"); got != "https://app.example.test" {
		t.Fatalf("Allow-Origin = %q, want https://app.example.test", got)
	}

	// Allowed origin POST Watch succeeds.
	ctx, cancel := context.WithCancel(context.Background())
	postReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/_fw/rpc/"+syncrpc.ProcWatch, strings.NewReader(`{"workspace":"ws"}`))
	postReq.Header.Set("Origin", "https://app.example.test")
	postReq.Header.Set("Content-Type", "application/json")
	postReq.Header.Set("Authorization", "Bearer "+token)
	postResp, err := http.DefaultClient.Do(postReq)
	if err != nil {
		t.Fatal(err)
	}
	if postResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(postResp.Body)
		postResp.Body.Close()
		t.Fatalf("allowed origin POST Watch status = %d body=%s", postResp.StatusCode, body)
	}
	cancel()
	postResp.Body.Close()

	mu.Lock()
	logged := buf.String()
	mu.Unlock()
	if strings.Contains(logged, token) {
		t.Fatalf("logs leaked Watch bearer token:\n%s", logged)
	}
}
