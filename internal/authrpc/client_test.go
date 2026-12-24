// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package authrpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

func TestBodyLimitsAreSmallForAuthAndCoverBlobUpload(t *testing.T) {
	if MaxAuthBodyBytes > 8<<10 || MaxAuthTokenBodyBytes > 16<<10 || MaxEntitlementBodyBytes > 8<<10 || MaxDownloadBlobBodyBytes > 8<<10 {
		t.Fatalf("auth body limits unexpectedly large: auth=%d token=%d ent=%d dl=%d",
			MaxAuthBodyBytes, MaxAuthTokenBodyBytes, MaxEntitlementBodyBytes, MaxDownloadBlobBodyBytes)
	}
	if MaxUploadBlobBodyBytes <= MaxBlobBytes {
		t.Fatalf("MaxUploadBlobBodyBytes=%d must exceed MaxBlobBytes=%d", MaxUploadBlobBodyBytes, MaxBlobBytes)
	}
}

func TestClientUsesPOSTHeadersAndNeverQueryTokens(t *testing.T) {
	type seenReq struct {
		method   string
		path     string
		query    string
		auth     string
		deviceID string
		build    string
	}
	var seen []seenReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, seenReq{
			method:   r.Method,
			path:     r.URL.Path,
			query:    r.URL.RawQuery,
			auth:     r.Header.Get("Authorization"),
			deviceID: r.Header.Get(DeviceIDHeader),
			build:    r.Header.Get(rpc.HeaderFWBuild),
		})
		if r.URL.Path == "/_fw/rpc/"+ProcWatchPairingStatus {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("event: data\ndata: {\"status\":\"approved\",\"pairingCode\":\"123456\"}\n\nevent: end\ndata: {}\n\n"))
			return
		}
		if r.URL.Path == "/_fw/rpc/"+ProcDownloadBlob {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("event: data\ndata: {\"data\":\"aGVsbG8=\"}\n\nevent: end\ndata: {}\n\n"))
			return
		}
		if r.URL.Path == "/_fw/rpc/"+ProcUploadBlob {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("ParseMultipartForm: %v", err)
			}
			f, _, err := r.FormFile(UploadBlobFileField)
			if err != nil {
				t.Errorf("FormFile: %v", err)
			} else {
				_, _ = io.ReadAll(f)
				_ = f.Close()
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(backendrpc.UploadBlobResponse{Hash: r.FormValue(UploadFieldHash), Size: 5})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	defer srv.Close()

	c := NewClient(srv.URL, func() string { return "bearer-tok" },
		WithBuildVersion("v-9"),
		WithDeviceID(func() string { return "dev-bind-1" }),
	)
	ctx := context.Background()

	if _, err := c.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: "refresh-tok"}); err != nil {
		t.Fatalf("RefreshToken: %v", err)
	}
	if _, err := c.GetEntitlement(ctx, backendrpc.GetEntitlementRequest{}); err != nil {
		t.Fatalf("GetEntitlement: %v", err)
	}
	var gotEv backendrpc.PairingStatusEvent
	if err := c.WatchPairingStatus(ctx, backendrpc.WatchPairingStatusRequest{DeviceID: "pd-1"}, func(ev backendrpc.PairingStatusEvent) {
		gotEv = ev
	}); err != nil {
		t.Fatalf("WatchPairingStatus: %v", err)
	}
	if gotEv.Status != "approved" || gotEv.PairingCode != "123456" {
		t.Fatalf("WatchPairingStatus event = %+v", gotEv)
	}
	payload := []byte("hello")
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	if up, err := c.UploadBlob(ctx, "ws-1", hash, payload); err != nil || up.Hash != hash {
		t.Fatalf("UploadBlob = (%+v, %v)", up, err)
	}
	gotBytes, err := c.DownloadBlob(ctx, backendrpc.DownloadBlobRequest{WorkspaceID: "ws-1", Hash: hash})
	if err != nil || string(gotBytes) != "hello" {
		t.Fatalf("DownloadBlob = (%q, %v)", gotBytes, err)
	}

	for _, s := range seen {
		if s.method != http.MethodPost {
			t.Errorf("%s method = %s, want POST", s.path, s.method)
		}
		if s.query != "" {
			t.Errorf("%s unexpectedly carried query %q", s.path, s.query)
		}
		if s.auth != "Bearer bearer-tok" {
			t.Errorf("%s Authorization = %q, want Bearer bearer-tok", s.path, s.auth)
		}
		if s.build != "v-9" {
			t.Errorf("%s build = %q, want v-9", s.path, s.build)
		}
	}
	if seen[0].deviceID != "dev-bind-1" {
		t.Errorf("RefreshToken %s = %q, want dev-bind-1", DeviceIDHeader, seen[0].deviceID)
	}
}

func TestClientClassifiesErrorStatuses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ProcEnroll):
			w.WriteHeader(http.StatusNotImplemented)
			_, _ = w.Write([]byte(`{"status":501,"code":"unimplemented","message":"not implemented"}`))
		case strings.HasSuffix(r.URL.Path, ProcUploadBlob):
			w.WriteHeader(http.StatusInsufficientStorage)
			_, _ = w.Write([]byte(`{"status":507,"code":"resource_exhausted","message":"storage quota exceeded"}`))
		case strings.HasSuffix(r.URL.Path, ProcLogin):
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"status":401,"code":"unauthenticated","message":"authentication required"}`))
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	ctx := context.Background()
	if _, err := c.Enroll(ctx, backendrpc.EnrollRequest{}); !errors.Is(err, ErrUnimplemented) {
		t.Fatalf("Enroll err = %v, want ErrUnimplemented", err)
	}
	if _, err := c.Login(ctx, backendrpc.LoginRequest{Username: "u", Password: "p"}); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("Login err = %v, want ErrUnauthenticated", err)
	}
	if _, err := c.UploadBlob(ctx, "ws", "h", []byte("x")); !errors.Is(err, ErrStorageQuota) {
		t.Fatalf("UploadBlob err = %v, want ErrStorageQuota", err)
	}
}

// A server that stops ends the stream cleanly without an answer. The one who waits must not take that
// for a decision.
func TestWatchPairingStatusWithoutAnAnswerIsLost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = w.Write([]byte("event: end\ndata: {}\n\n"))
	}))
	defer srv.Close()
	err := NewClient(srv.URL, nil).WatchPairingStatus(context.Background(), backendrpc.WatchPairingStatusRequest{DeviceID: "pd-1"}, func(ev backendrpc.PairingStatusEvent) {
		t.Errorf("heard %+v", ev)
	})
	if !errors.Is(err, ErrStreamLost) {
		t.Fatalf("err = %v, want ErrStreamLost", err)
	}
}

func TestDownloadBlobRefusesOtherBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = w.Write([]byte("event: data\ndata: {\"data\":\"aGVsbG8=\"}\n\nevent: end\ndata: {}\n\n"))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, nil)
	right, other := sha256.Sum256([]byte("hello")), sha256.Sum256([]byte("hellO"))
	for _, tc := range []struct {
		hash string
		want error
	}{
		{hex.EncodeToString(right[:]), nil},
		{strings.ToUpper(hex.EncodeToString(right[:])), nil},
		{hex.EncodeToString(other[:]), ErrWrongBytes},
		{"", ErrWrongBytes},
	} {
		got, err := c.DownloadBlob(context.Background(), backendrpc.DownloadBlobRequest{WorkspaceID: "ws-1", Hash: tc.hash})
		if !errors.Is(err, tc.want) || (err != nil && got != nil) {
			t.Errorf("hash %q: (%q, %v), want %v", tc.hash, got, err, tc.want)
		}
	}
}
