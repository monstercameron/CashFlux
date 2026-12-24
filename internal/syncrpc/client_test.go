// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package syncrpc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/wireclient"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

func TestBase64LimitsCoverEncodedSealedPayloads(t *testing.T) {
	cases := []struct {
		raw  int64
		want int64
	}{
		{raw: 0, want: 0},
		{raw: -5, want: 0},
		{raw: 1, want: 4},
		{raw: 3, want: 4},
		{raw: 4, want: 8},
		{raw: 1 << 20, want: 1398104},
		{raw: 32 << 20, want: 44739244},
	}
	for _, tc := range cases {
		if got := Base64EncodedBytes(tc.raw); got != tc.want {
			t.Errorf("Base64EncodedBytes(%d) = %d, want %d", tc.raw, got, tc.want)
		}
	}
	if MaxAppendBodyBytes <= Base64EncodedBytes(MaxSnapshotBlobBytes) {
		t.Fatalf("MaxAppendBodyBytes=%d does not include framing overhead", MaxAppendBodyBytes)
	}
	if MaxPutSnapshotBodyBytes <= Base64EncodedBytes(MaxSnapshotBlobBytes) {
		t.Fatalf("MaxPutSnapshotBodyBytes=%d does not include framing overhead", MaxPutSnapshotBodyBytes)
	}
	if MaxPutKeyringBodyBytes <= Base64EncodedBytes(MaxKeyringBlobBytes) {
		t.Fatalf("MaxPutKeyringBodyBytes=%d does not include framing overhead", MaxPutKeyringBodyBytes)
	}
	if MaxCreatePairingBodyBytes <= Base64EncodedBytes(MaxPairingBlobBytes) {
		t.Fatalf("MaxCreatePairingBodyBytes=%d does not include framing overhead", MaxCreatePairingBodyBytes)
	}
}

func TestClassifyErrorSentinels(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{
			name: "unsealed data code",
			err:  &rpc.StatusError{Status: http.StatusBadRequest, Code: CodeUnsealedData, Message: "unsealed"},
			want: ErrUnsealedData,
		},
		{
			name: "401 unauthenticated",
			err:  &rpc.StatusError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "nope"},
			want: ErrUnauthenticated,
		},
		{
			name: "403 forbidden",
			err:  &rpc.StatusError{Status: http.StatusForbidden, Code: "permission_denied", Message: "nope"},
			want: ErrForbidden,
		},
		{
			name: "404 not found",
			err:  &rpc.StatusError{Status: http.StatusNotFound, Code: "not_found", Message: "missing"},
			want: ErrNotFound,
		},
		{
			name: "413 too large",
			err:  &rpc.StatusError{Status: http.StatusRequestEntityTooLarge, Code: "resource_exhausted", Message: "big"},
			want: ErrTooLarge,
		},
		{
			name: "429 rate limited",
			err:  &rpc.StatusError{Status: http.StatusTooManyRequests, Code: "resource_exhausted", Message: "slow"},
			want: ErrRateLimited,
		},
		{
			name: "409 conflict",
			err:  &rpc.StatusError{Status: http.StatusConflict, Code: "aborted", Message: "conflict"},
			want: ErrPreconditionFailed,
		},
		{
			name: "412 precondition failed",
			err:  &rpc.StatusError{Status: http.StatusPreconditionFailed, Code: "failed_precondition", Message: "deleted"},
			want: ErrPreconditionFailed,
		},
		{
			name: "503 unavailable",
			err:  &rpc.StatusError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "down"},
			want: ErrUnavailable,
		},
		{
			name: "url error maps to offline",
			err:  &url.Error{Op: "Post", URL: "http://127.0.0.1:1", Err: errors.New("connection refused")},
			want: ErrOffline,
		},
		{
			name: "eof maps to offline",
			err:  io.ErrUnexpectedEOF,
			want: ErrOffline,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyError(context.Background(), tc.err)
			if !errors.Is(got, tc.want) {
				t.Fatalf("classifyError(%v) = %v, want errors.Is(%v)", tc.err, got, tc.want)
			}
			if tc.want == ErrOffline && !errors.Is(got, syncengine.ErrOffline) {
				t.Fatalf("offline error must also match syncengine.ErrOffline: %v", got)
			}
		})
	}
}

func TestClassifyErrorPreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := classifyError(ctx, &url.Error{Op: "Post", URL: "http://127.0.0.1:1", Err: context.Canceled})
	if errors.Is(got, ErrOffline) {
		t.Fatalf("canceled request must not be classified as offline: %v", got)
	}
	if !errors.Is(got, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", got)
	}
	if got := classifyError(context.Background(), context.DeadlineExceeded); errors.Is(got, ErrOffline) {
		t.Fatalf("deadline exceeded must not be classified as offline: %v", got)
	}
}

func TestClientUsesPOSTAndBearerHeader(t *testing.T) {
	type seenReq struct {
		method string
		path   string
		auth   string
		build  string
	}
	var seen []seenReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, seenReq{
			method: r.Method,
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
			build:  r.Header.Get(rpc.HeaderFWBuild),
		})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	defer srv.Close()

	token := "tok-alpha"
	client := NewClient(srv.URL, func() string { return token }, WithBuildVersion("b-1"))
	ctx := context.Background()

	if _, err := client.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws-secret", Since: 1}); err != nil {
		t.Fatalf("ListChanges: %v", err)
	}
	if _, err := client.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: "ws-secret"}); err != nil {
		t.Fatalf("GetSnapshot: %v", err)
	}
	token = "tok-beta"
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{Workspace: "ws-secret"}); err != nil {
		t.Fatalf("AppendChanges: %v", err)
	}
	if _, err := client.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: "ws-secret"}); err != nil {
		t.Fatalf("PutSnapshot: %v", err)
	}

	if len(seen) != 4 {
		t.Fatalf("saw %d requests, want 4", len(seen))
	}
	wantPaths := []string{
		"/_fw/rpc/" + ProcListChanges,
		"/_fw/rpc/" + ProcGetSnapshot,
		"/_fw/rpc/" + ProcAppendChanges,
		"/_fw/rpc/" + ProcPutSnapshot,
	}
	wantAuth := []string{"Bearer tok-alpha", "Bearer tok-alpha", "Bearer tok-beta", "Bearer tok-beta"}
	for i, s := range seen {
		if s.method != http.MethodPost {
			t.Errorf("call %d (%s): method = %s, want POST", i, s.path, s.method)
		}
		if s.path != wantPaths[i] {
			t.Errorf("call %d: path = %s, want %s", i, s.path, wantPaths[i])
		}
		if s.auth != wantAuth[i] {
			t.Errorf("call %d: Authorization = %q, want %q", i, s.auth, wantAuth[i])
		}
		if s.build != "b-1" {
			t.Errorf("call %d: %s = %q, want b-1", i, rpc.HeaderFWBuild, s.build)
		}
	}
}

func TestReadSSEStreamAndSingleAttemptWatch(t *testing.T) {
	var data []string
	var errs []error
	ended, err := wireclient.ReadSSEStream(strings.NewReader(
		": ping\n\n"+
			"event: data\ndata: {\"workspace\":\"ws\",\"head\":2}\n\n"+
			"event: error\ndata: {\"status\":403,\"code\":\"permission_denied\",\"message\":\"denied\"}\n\n"+
			"event: end\ndata: {}\n\n",
	), func(b []byte) { data = append(data, string(b)) }, func(e error) { errs = append(errs, e) })
	if err != nil || !ended {
		t.Fatalf("readSSEStream = (%v, %v), want (true, nil)", ended, err)
	}
	if len(data) != 1 || data[0] != `{"workspace":"ws","head":2}` {
		t.Fatalf("data = %v", data)
	}
	if len(errs) != 1 {
		t.Fatalf("errs = %v", errs)
	}
	if !errors.Is(classifyError(context.Background(), errs[0]), ErrForbidden) {
		t.Fatalf("error event classified as %v, want ErrForbidden", classifyError(context.Background(), errs[0]))
	}

	// Verify Client.Watch sends POST with Bearer header, no token in URL, and
	// does NOT reconnect after a dropped stream (SingleAttempt).
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if r.Method != http.MethodPost || r.URL.Path != "/_fw/rpc/"+ProcWatch {
			t.Errorf("unexpected watch request: %s %s", r.Method, r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("watch URL must not carry query/token: %q", r.URL.RawQuery)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer watch-secret" {
			t.Errorf("Authorization = %q, want Bearer watch-secret", got)
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("event: data\ndata: {\"workspace\":\"ws\",\"head\":7}\n\n"))
		// Close without event: end to simulate a drop.
	}))
	defer srv.Close()

	var events []backendrpc.WatchEvent
	c := NewClient(srv.URL, func() string { return "watch-secret" })
	watchErr := c.Watch(context.Background(), backendrpc.WatchRequest{Workspace: "ws"}, func(ev backendrpc.WatchEvent) {
		events = append(events, ev)
	})
	if watchErr == nil {
		t.Fatal("expected error when stream closed without end event")
	}
	if attempts != 1 {
		t.Fatalf("Watch made %d attempts, want 1 (caller owns reconnect)", attempts)
	}
	if len(events) != 1 || events[0].Workspace != "ws" || events[0].Head != 7 {
		t.Fatalf("events = %+v", events)
	}
}
