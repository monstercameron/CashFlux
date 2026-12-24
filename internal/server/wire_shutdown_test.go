// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWire/wire"
)

func TestRPCHandlerPanicReturns500WithoutLoggingValue(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(syncWriter{mu: &mu, w: &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	reg := rpc.NewRegistry()
	boom := rpc.Action[struct{}, struct{}](reg, "test.boom")
	ws, err := wire.New(
		wire.WithLogger(logger),
		wire.WithAccessLog(wire.AccessLog{Skip: func(*http.Request, int) bool { return true }}),
		wire.WithRPCMetrics(rpc.NewMetricsRegistry()),
		wire.WithRegistry(reg),
		wire.WithPublicProcedure(boom, func(context.Context, struct{}) (struct{}, error) {
			panic("RPC_PANIC_SECRET_88221")
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	h := ws.Wrap(ws.Binding().HTTPHandler(rpc.WithLogger(logger)))
	req := httptest.NewRequest(http.MethodPost, "/_fw/rpc/test.boom", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = ws.Shutdown(ctx)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "RPC_PANIC_SECRET_88221") {
		t.Fatalf("response leaked panic value: %q", rr.Body.String())
	}
	mu.Lock()
	logged := buf.String()
	mu.Unlock()
	if strings.Contains(logged, "RPC_PANIC_SECRET_88221") {
		t.Fatalf("logs leaked RPC panic value:\n%s", logged)
	}
}

func TestPanicReturnsPlain500WithoutLoggingValue(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(syncWriter{mu: &mu, w: &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ws, err := wire.New(
		wire.WithLogger(logger),
		wire.WithAccessLog(wire.AccessLog{Skip: func(*http.Request, int) bool { return true }}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = ws.Shutdown(ctx)
	}()

	const secretPanic = "PANIC_SECRET_TOKEN_XYZ_9911"
	h := ws.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(secretPanic)
	}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rr.Code)
	}
	if strings.Contains(rr.Body.String(), secretPanic) {
		t.Fatalf("response leaked panic value: %q", rr.Body.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = ws.Shutdown(ctx)

	mu.Lock()
	logged := buf.String()
	mu.Unlock()
	if strings.Contains(logged, secretPanic) {
		t.Fatalf("logs leaked panic value:\n%s", logged)
	}
}

func TestShutdownDrainsReadyzFirstAndKeepsLiveness204(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(filepath.Join(dir, "drain.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ws, handler, err := newServer(Config{DataDir: dir, AuthMode: "token", Token: "t"}, st, timing{drainDelay: 250 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	// Before drain, probes are all 204.
	for _, path := range []string{"/readyz", "/livez", "/healthz"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("before drain %s = %d, want 204", path, resp.StatusCode)
		}
	}

	drainDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		drainDone <- ws.BeginDrain(ctx)
	}()
	deadline := time.Now().Add(time.Second)
	for !ws.Draining() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !ws.Draining() {
		t.Fatal("wireServer did not enter draining state")
	}

	readyResp, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	readyResp.Body.Close()
	if readyResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("/readyz during drain = %d, want 503", readyResp.StatusCode)
	}
	for _, path := range []string{"/livez", "/healthz"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("%s during drain = %d, want 204", path, resp.StatusCode)
		}
	}
	if err := <-drainDone; err != nil {
		t.Fatalf("BeginDrain: %v", err)
	}
	// Even after admission stops, liveness stays 204.
	for _, path := range []string{"/livez", "/healthz"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("%s after stop = %d, want 204", path, resp.StatusCode)
		}
	}
}

func TestShutdownWaitsForRunningRequest(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "finish.db")
	st, err := OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ws, err := wire.New()
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	srv := &http.Server{
		Handler: ws.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(started)
			<-release
			w.WriteHeader(http.StatusOK)
		})),
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	reqDone := make(chan int, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/work")
		if err != nil {
			reqDone <- -1
			return
		}
		resp.Body.Close()
		reqDone <- resp.StatusCode
	}()
	<-started

	shutDone := make(chan error, 1)
	go func() {
		shutDone <- Shutdown(srv, &Frame{Server: ws}, st, 2*time.Second, 2*time.Second, nil)
	}()
	time.Sleep(40 * time.Millisecond)
	close(release)

	if code := <-reqDone; code != http.StatusOK {
		t.Fatalf("in-flight request status = %d, want 200", code)
	}
	if err := <-shutDone; err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	<-serveErr
}

func TestShutdownCheckpointsWALAfterDrainDeadline(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hang.db")
	st, err := OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertUser(User{ID: "u-wal", Provider: "test", Subject: "wal", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	// Confirm WAL file exists or can be truncated by CheckpointWAL.
	ws, err := wire.New()
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	srv := &http.Server{
		Handler: ws.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			select {
			case <-r.Context().Done():
			case <-release:
			}
			w.WriteHeader(http.StatusOK)
		})),
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/hang")
		if err == nil {
			resp.Body.Close()
		}
	}()
	<-started

	start := time.Now()
	if err := Shutdown(srv, &Frame{Server: ws}, st, 120*time.Millisecond, 2*time.Second, nil); err != nil {
		t.Fatalf("Shutdown returned error on drain deadline: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Fatalf("Shutdown took %v, expected close to drain deadline", elapsed)
	}
	// CheckpointWAL(TRUNCATE) leaves no uncheckpointed bytes in -wal.
	if info, err := os.Stat(dbPath + "-wal"); err == nil && info.Size() != 0 {
		t.Fatalf("WAL size after Shutdown = %d, want 0", info.Size())
	}
}
