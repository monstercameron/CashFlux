// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/GoGRPCBridge/pkg/grpctunnel"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type stubServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s stubServerStream) Context() context.Context { return s.ctx }

type rpcLogRecord struct {
	Msg         string `json:"msg"`
	RequestID   string `json:"request_id"`
	UserID      string `json:"user_id"`
	WorkspaceID string `json:"workspace_id"`
	DeviceID    string `json:"device_id"`
}

func parseRPCLogRecords(t *testing.T, raw string) map[string]rpcLogRecord {
	t.Helper()
	got := make(map[string]rpcLogRecord)
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec rpcLogRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("parse log line %q: %v", line, err)
		}
		if rec.Msg == "grpc request" || rec.Msg == "grpc request failed" {
			got[rec.RequestID] = rec
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan logs: %v", err)
	}
	return got
}

// TestLoggingInterceptorsIsolateConcurrentScopesOnSharedTunnel verifies that
// concurrent unary and stream RPCs sharing one tunnel context each get their
// own copy of the tunnel's LogScope, never race on SetLogScope, and never
// overwrite each other's or the tunnel's logged scope.
func TestLoggingInterceptorsIsolateConcurrentScopesOnSharedTunnel(t *testing.T) {
	const workers = 24

	var buf lockedBuffer
	logger := NewLogger(&buf, Config{LogFormat: "json", LogLevel: "info"})
	unary := LoggingUnaryInterceptor(logger, nil)
	stream := LoggingStreamInterceptor(logger, nil)

	tunnelCtx := ContextWithLogScope(context.Background())
	SetLogScope(tunnelCtx, LogScope{DeviceID: "tunnel-device"})

	type expected struct {
		userID      string
		workspaceID string
		deviceID    string
	}
	want := make(map[string]expected, workers*2)

	var ready sync.WaitGroup
	ready.Add(workers * 2)
	release := make(chan struct{})
	var done sync.WaitGroup

	for i := 0; i < workers; i++ {
		i := i
		uReqID := fmt.Sprintf("unary-%02d", i)
		uUser := fmt.Sprintf("user-u-%02d", i)
		uWS := fmt.Sprintf("ws-u-%02d", i)
		uDev := fmt.Sprintf("dev-u-%02d", i)
		wantUDev := uDev
		if i%2 == 1 {
			uDev = ""
			wantUDev = "tunnel-device"
		}
		want[uReqID] = expected{userID: uUser, workspaceID: uWS, deviceID: wantUDev}

		done.Add(1)
		go func() {
			defer done.Done()
			ctx := ContextWithRequestID(tunnelCtx, uReqID)
			_, err := unary(ctx, "req", &grpc.UnaryServerInfo{FullMethod: "/cashflux.v1.SyncService/PutWorkspace"}, func(ctx context.Context, _ any) (any, error) {
				SetLogScope(ctx, LogScope{UserID: uUser, WorkspaceID: uWS, DeviceID: uDev})
				ready.Done()
				<-release
				return "ok", nil
			})
			if err != nil {
				t.Errorf("unary %s: %v", uReqID, err)
			}
		}()

		sReqID := fmt.Sprintf("stream-%02d", i)
		sUser := fmt.Sprintf("user-s-%02d", i)
		sWS := fmt.Sprintf("ws-s-%02d", i)
		sDev := fmt.Sprintf("dev-s-%02d", i)
		wantSDev := sDev
		if i%2 == 1 {
			sDev = ""
			wantSDev = "tunnel-device"
		}
		want[sReqID] = expected{userID: sUser, workspaceID: sWS, deviceID: wantSDev}

		done.Add(1)
		go func() {
			defer done.Done()
			ctx := ContextWithRequestID(tunnelCtx, sReqID)
			err := stream(nil, stubServerStream{ctx: ctx}, &grpc.StreamServerInfo{FullMethod: "/cashflux.v1.SyncService/WatchWorkspaces"}, func(_ any, ss grpc.ServerStream) error {
				SetLogScope(ss.Context(), LogScope{UserID: sUser, WorkspaceID: sWS, DeviceID: sDev})
				ready.Done()
				<-release
				return nil
			})
			if err != nil {
				t.Errorf("stream %s: %v", sReqID, err)
			}
		}()
	}

	ready.Wait()
	close(release)
	done.Wait()

	if parentScope, ok := LogScopeFromContext(tunnelCtx); !ok || parentScope != (LogScope{DeviceID: "tunnel-device"}) {
		t.Fatalf("tunnel scope mutated: ok=%v scope=%+v", ok, parentScope)
	}

	records := parseRPCLogRecords(t, buf.String())
	if len(records) != len(want) {
		t.Fatalf("logged %d grpc records, want %d", len(records), len(want))
	}
	for reqID, exp := range want {
		rec, ok := records[reqID]
		if !ok {
			t.Errorf("missing log record for %s", reqID)
			continue
		}
		if rec.UserID != exp.userID || rec.WorkspaceID != exp.workspaceID || rec.DeviceID != exp.deviceID {
			t.Errorf("%s logged (user=%q ws=%q dev=%q), want (user=%q ws=%q dev=%q)",
				reqID, rec.UserID, rec.WorkspaceID, rec.DeviceID, exp.userID, exp.workspaceID, exp.deviceID)
		}
	}
}

// TestGRPCTunnelConcurrentRPCsIsolateLogScopes runs many concurrent PutWorkspace
// RPCs for different accounts, workspaces, and devices over a single /grpc
// WebSocket tunnel and checks that each logged RPC line carries its own scope.
func TestGRPCTunnelConcurrentRPCsIsolateLogScopes(t *testing.T) {
	const (
		accountCount = 4
		callsPerUser = 6
		totalCalls   = accountCount * callsPerUser
	)

	var buf lockedBuffer
	store, err := OpenStore(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()

	cfg := Config{
		Addr:                              ":0",
		DataDir:                           t.TempDir(),
		AuthMode:                          "token",
		SessionKey:                        "scope-race-test-session-key-0123456789",
		Logger:                            NewLogger(&buf, Config{LogFormat: "json", LogLevel: "info"}),
		HTTPRateLimitPerMinute:            1000,
		HTTPUserRateLimitPerMinute:        1000,
		HTTPMaxInFlight:                   64,
		GRPCMaxActiveConnections:          16,
		GRPCMaxConnectionsPerClient:       16,
		GRPCMaxUpgradesPerClientPerMinute: 60,
	}

	now := time.Now().UTC()
	userIDs := make([]string, accountCount)
	tokens := make([]string, accountCount)
	for i := 0; i < accountCount; i++ {
		uname := fmt.Sprintf("scopeuser%d", i)
		createAdminSessionUser(t, store, uname, operatorPassword, RoleMember)
		userIDs[i] = "local:" + uname
		tok, err := issueSessionToken(cfg, userIDs[i], "access", time.Hour, now)
		if err != nil {
			t.Fatalf("issueSessionToken(%s): %v", userIDs[i], err)
		}
		tokens[i] = tok
	}

	srv := httptest.NewServer(NewMux(cfg, store))
	defer srv.Close()

	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/grpc"
	conn, err := grpctunnel.BuildTunnelConn(context.Background(), grpctunnel.TunnelConfig{
		Target:      wsURL,
		Headers:     http.Header{"Origin": {srv.URL}},
		GRPCOptions: grpctunnel.ApplyTunnelInsecureCredentials(nil),
	})
	if err != nil {
		t.Fatalf("BuildTunnelConn: %v", err)
	}

	type callSpec struct {
		reqID  string
		userID string
		token  string
		wsID   string
		devID  string
	}
	specs := make([]callSpec, 0, totalCalls)
	for u := 0; u < accountCount; u++ {
		for j := 0; j < callsPerUser; j++ {
			specs = append(specs, callSpec{
				reqID:  fmt.Sprintf("tunnel-req-%d-%d", u, j),
				userID: userIDs[u],
				token:  tokens[u],
				wsID:   fmt.Sprintf("ws-%d-%d", u, j),
				devID:  fmt.Sprintf("dev-%d-%d", u, j),
			})
		}
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, len(specs))

	for _, sp := range specs {
		sp := sp
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			ctx = metadata.AppendToOutgoingContext(ctx,
				"authorization", "Bearer "+sp.token,
				"x-request-id", sp.reqID,
			)
			req := backendrpc.PutWorkspaceRequest{
				Workspace: backendrpc.Workspace{
					ID:       sp.wsID,
					Name:     sp.wsID,
					DeviceID: sp.devID,
				},
				Dataset: []byte(`{"schemaVersion":2,"accounts":[],"transactions":[]}`),
			}
			var resp backendrpc.PutWorkspaceResponse
			if err := conn.Invoke(ctx, backendrpc.MethodSyncPutWorkspace, req, &resp, grpc.ForceCodec(backendrpc.JSONCodec{})); err != nil {
				errs <- fmt.Errorf("%s: %w", sp.reqID, err)
			}
		}()
	}

	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	_ = conn.Close()
	srv.Close()

	records := parseRPCLogRecords(t, buf.String())
	for _, sp := range specs {
		rec, ok := records[sp.reqID]
		if !ok {
			t.Errorf("missing grpc log record for %s", sp.reqID)
			continue
		}
		if rec.UserID != sp.userID || rec.WorkspaceID != sp.wsID || rec.DeviceID != sp.devID {
			t.Errorf("%s logged (user=%q ws=%q dev=%q), want (user=%q ws=%q dev=%q)",
				sp.reqID, rec.UserID, rec.WorkspaceID, rec.DeviceID, sp.userID, sp.wsID, sp.devID)
		}
	}
}
