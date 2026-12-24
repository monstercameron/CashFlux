// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSyncRPCLimitsCORSHeadersAndNotFound(t *testing.T) {
	appDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(appDir, "index.html"), []byte("<html><head></head><body>SPA</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Token:                    "limits-cors-token",
		AppOrigin:                "https://app.example.test",
		AppDir:                   appDir,
		BlobSyncChangeMaxBytes:   256,
		BlobSyncSnapshotMaxBytes: 512,
		BlobSyncRatePerSecond:    1,
		BlobSyncRateBurst:        1,
	}
	_, srv, _, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	ctx := context.Background()

	// Too large change blob -> 413.
	_, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws",
		Changes:   []backendrpc.BlobChange{{ChangeID: "big", DeviceID: "d1", Blob: sealedBlob(t, strings.Repeat("A", 512))}},
	})
	if !errors.Is(err, syncrpc.ErrTooLarge) {
		t.Fatalf("oversized AppendChanges err = %v, want ErrTooLarge", err)
	}

	// Second call immediately hits rate limit (burst=1) -> 429 with Retry-After.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/_fw/rpc/"+syncrpc.ProcListChanges, strings.NewReader(`{"workspace":"ws"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate-limited status = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("rate-limited response missing Retry-After header")
	}
	if got := resp.Header.Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("Cache-Control = %q, want private, no-store", got)
	}

	// Foreign origin -> 403.
	foreignReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/_fw/rpc/"+syncrpc.ProcListChanges, strings.NewReader(`{"workspace":"ws"}`))
	foreignReq.Header.Set("Content-Type", "application/json")
	foreignReq.Header.Set("Origin", "https://evil.example.test")
	foreignResp, err := http.DefaultClient.Do(foreignReq)
	if err != nil {
		t.Fatal(err)
	}
	foreignResp.Body.Close()
	if foreignResp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d, want 403", foreignResp.StatusCode)
	}

	// Allowed origin preflight -> 204 with exact minimal headers.
	preReq, _ := http.NewRequest(http.MethodOptions, srv.URL+"/_fw/rpc/"+syncrpc.ProcListChanges, nil)
	preReq.Header.Set("Origin", "https://app.example.test")
	preReq.Header.Set("Access-Control-Request-Method", "POST")
	preResp, err := http.DefaultClient.Do(preReq)
	if err != nil {
		t.Fatal(err)
	}
	preResp.Body.Close()
	if preResp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", preResp.StatusCode)
	}
	if got := preResp.Header.Get("Access-Control-Allow-Headers"); got != syncRPCAllowHeaders {
		t.Fatalf("Allow-Headers = %q, want %q", got, syncRPCAllowHeaders)
	}
	if got := preResp.Header.Get("Access-Control-Allow-Methods"); got != syncRPCAllowMethods {
		t.Fatalf("Allow-Methods = %q, want %q", got, syncRPCAllowMethods)
	}
	if got := preResp.Header.Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("preflight Cache-Control = %q, want private, no-store", got)
	}

	// Unknown procedure and reserved /_fw paths must return 404, never the SPA shell.
	for _, path := range []string{"/_fw/rpc/no.such.proc", "/_fw/other", "/_fw"} {
		r, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404", path, r.StatusCode)
		}
		if strings.Contains(string(body), "SPA") {
			t.Errorf("%s served SPA shell: %s", path, body)
		}
		if got := r.Header.Get("Cache-Control"); got != "private, no-store" {
			t.Errorf("%s Cache-Control = %q, want private, no-store", path, got)
		}
	}
	// Go's ServeMux canonicalizes double-slash paths with a redirect (307);
	// confirm it never serves the SPA shell and that syncRPCHandler itself
	// refuses the leading-slash alias with 404.
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	aliasResp, err := noRedirect.Get(srv.URL + "/_fw/rpc//" + syncrpc.ProcListChanges)
	if err != nil {
		t.Fatal(err)
	}
	aliasBody, _ := io.ReadAll(aliasResp.Body)
	aliasResp.Body.Close()
	if aliasResp.StatusCode != http.StatusTemporaryRedirect && aliasResp.StatusCode != http.StatusNotFound {
		t.Errorf("double-slash alias status = %d, want 307 or 404", aliasResp.StatusCode)
	}
	if strings.Contains(string(aliasBody), "SPA") {
		t.Errorf("double-slash alias served SPA shell: %s", aliasBody)
	}
	postUnknown, err := http.Post(srv.URL+"/_fw/rpc/no.such.proc", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	postUnknown.Body.Close()
	if postUnknown.StatusCode != http.StatusNotFound {
		t.Errorf("POST unknown procedure status = %d, want 404", postUnknown.StatusCode)
	}
	if got := postUnknown.Header.Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("POST unknown procedure Cache-Control = %q, want private, no-store", got)
	}
}

func TestGRPCStatusErrorMappingTable(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantRetry  bool
		forbidText string
	}{
		{"unauthenticated", status.Error(codes.Unauthenticated, "secret"), http.StatusUnauthorized, false, "secret"},
		{"permission denied", status.Error(codes.PermissionDenied, "secret"), http.StatusForbidden, false, "secret"},
		{"invalid argument", status.Error(codes.InvalidArgument, "secret"), http.StatusBadRequest, false, "secret"},
		{"size exhausted", status.Error(codes.ResourceExhausted, "blob exceeds configured size limit"), http.StatusRequestEntityTooLarge, false, ""},
		{"rate exhausted", RichRateLimitError("slow down", 2500*time.Millisecond), http.StatusTooManyRequests, true, ""},
		{"failed precondition", status.Error(codes.FailedPrecondition, "deleted"), http.StatusPreconditionFailed, false, ""},
		{"already exists", status.Error(codes.AlreadyExists, "dup"), http.StatusConflict, false, ""},
		{"not found", status.Error(codes.NotFound, "missing"), http.StatusNotFound, false, ""},
		{"unavailable", status.Error(codes.Unavailable, "db down"), http.StatusServiceUnavailable, false, "db down"},
		{"internal sanitized", status.Error(codes.Internal, "sql: sensitive detail"), http.StatusInternalServerError, false, "sensitive detail"},
		{"plain error sanitized", errors.New("raw internal boom"), http.StatusInternalServerError, false, "raw internal boom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hdrBuf := rpc.NewSSRHeaderBuffer()
			ctx := rpc.WithSSRHeaders(context.Background(), hdrBuf, "localhost")
			se := statusErrorForGRPC(ctx, tc.err)
			if se.Status != tc.wantStatus {
				t.Fatalf("status = %d, want %d", se.Status, tc.wantStatus)
			}
			if tc.forbidText != "" && strings.Contains(se.Message, tc.forbidText) {
				t.Fatalf("leaked detail %q in message %q", tc.forbidText, se.Message)
			}
			h := make(http.Header)
			hdrBuf.FlushTo(h)
			if tc.wantRetry && h.Get("Retry-After") != "3" {
				t.Fatalf("Retry-After = %q, want 3", h.Get("Retry-After"))
			}
		})
	}
}

func TestLogsOmitTokensAndBlobsAndDoNotDuplicate(t *testing.T) {
	var buf bytes.Buffer
	mu := &sync.Mutex{}
	logger := slog.New(slog.NewTextHandler(syncWriter{mu: mu, w: &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	token := fmt.Sprintf("super-secret-bearer-%d", time.Now().UnixNano())
	blobMarker := "SENSITIVE_BLOB_MARKER_44219"
	cfg := Config{Token: token, Logger: logger}
	_, srv, _, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return token })
	ctx := context.Background()

	// One success, one unsealed refusal.
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws",
		Changes:   []backendrpc.BlobChange{{ChangeID: "ok", DeviceID: "d1", Blob: sealedBlob(t, blobMarker)}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws",
		Changes:   []backendrpc.BlobChange{{ChangeID: "bad", DeviceID: "d1", Blob: []byte(blobMarker)}},
	}); !errors.Is(err, syncrpc.ErrUnsealedData) {
		t.Fatalf("expected ErrUnsealedData, got %v", err)
	}
	// One unauthenticated failure.
	badClient := syncrpc.NewClient(srv.URL, func() string { return "bad-" + token })
	_, _ = badClient.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws"})

	mu.Lock()
	logged := buf.String()
	mu.Unlock()
	if strings.Contains(logged, token) {
		t.Fatalf("logs leaked bearer token:\n%s", logged)
	}
	if strings.Contains(logged, blobMarker) {
		t.Fatalf("logs leaked blob content:\n%s", logged)
	}
	if got := strings.Count(logged, "http request"); got != 3 {
		t.Fatalf("expected exactly 3 HTTP request log lines (no double logging), got %d:\n%s", got, logged)
	}
	if strings.Contains(logged, "http request complete") {
		t.Fatalf("Wire emitted duplicate completion log:\n%s", logged)
	}
}

type syncWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (s syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}
