// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc/grpccodec"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/server"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
)

func sealedTestEnvelope(t testing.TB, plain []byte) []byte {
	t.Helper()
	iv := bytes.Repeat([]byte{0x11}, 12)
	ct := make([]byte, len(plain)+16)
	copy(ct, plain)
	return cryptobox.Marshal(cryptobox.Envelope{
		V:      cryptobox.CurrentVersion,
		Alg:    cryptobox.AlgAESGCM,
		Salt:   base64.StdEncoding.EncodeToString([]byte("salt-16-bytes-ok")),
		IV:     base64.StdEncoding.EncodeToString(iv),
		Cipher: base64.StdEncoding.EncodeToString(ct),
	})
}

func newWireRealServer(t testing.TB, cfg server.Config) (*httptest.Server, *httptest.Server, *server.Store, *server.Frame) {
	t.Helper()
	st, err := server.OpenStore(filepath.Join(t.TempDir(), "wire-parity.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if cfg.DataDir == "" {
		cfg.DataDir = t.TempDir()
	}
	if cfg.AppOrigin == "" {
		cfg.AppOrigin = "*"
	}
	if cfg.SessionKey == "" {
		cfg.SessionKey = "0123456789abcdef0123456789abcdef"
	}
	frame, handler, err := server.NewServer(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = frame.Shutdown(ctx)
	})
	secure := httptest.NewTLSServer(handler)
	t.Cleanup(secure.Close)
	plain := httptest.NewServer(handler)
	t.Cleanup(plain.Close)
	return secure, plain, st, frame
}

func grpcCall(t *testing.T, dialURL, token, method string, req any, resp any) error {
	t.Helper()
	conn, err := syncbridge.DialEndpoint(context.Background(), dialURL)
	if err != nil {
		t.Fatalf("DialEndpoint: %v", err)
	}
	defer func() { _ = conn.Close() }()
	ctx := syncbridge.WithDeviceID(syncbridge.WithBearerToken(context.Background(), token), "parity-dev")
	in, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var out json.RawMessage
	err = conn.Invoke(ctx, method, json.RawMessage(in), &out, grpccodec.CallOptions()...)
	if err != nil {
		return &rpcprotocol.Error{Code: status.Code(err).String(), Message: status.Convert(err).Message()}
	}
	if resp != nil && len(out) > 0 {
		return json.Unmarshal(out, resp)
	}
	return nil
}

func TestWireUnknownMethodNeverLeavesDevice(t *testing.T) {
	var hits atomic.Int32
	c := Wire(WithTransport(tripper(func(*http.Request) (*http.Response, error) {
		hits.Add(1)
		return says(200, "{}"), nil
	})))
	for _, m := range []string{
		"/cashflux.v1.SyncService/ListWorkspaces",
		"/cashflux.v1.SyncService/PutWorkspace",
		"/cashflux.v1.SyncService/GetWorkspace",
		"/cashflux.v1.Evil/DropAll",
		"",
	} {
		err := c.Invoke(t.Context(), "https://one.example", secret, m, struct{}{}, nil)
		if code(err) != "Unimplemented" {
			t.Errorf("Invoke(%q): got %v, want Unimplemented", m, err)
		}
		if err := c.InvokeWithBinaryRequest(t.Context(), "https://one.example", secret, m, struct{}{}, nil, []byte("x")); code(err) != "Unimplemented" {
			t.Errorf("InvokeWithBinaryRequest(%q): got %v", m, err)
		}
		if _, err := c.InvokeWithBinaryResponse(t.Context(), "https://one.example", secret, m, struct{}{}, nil); code(err) != "Unimplemented" {
			t.Errorf("InvokeWithBinaryResponse(%q): got %v", m, err)
		}
		if err := c.UploadBlob(t.Context(), "https://one.example", secret, m, struct{}{}, nil, []byte("x")); code(err) != "Unimplemented" {
			t.Errorf("UploadBlob(%q): got %v", m, err)
		}
		if _, err := c.DownloadBlob(t.Context(), "https://one.example", secret, m, struct{}{}); code(err) != "Unimplemented" {
			t.Errorf("DownloadBlob(%q): got %v", m, err)
		}
		if _, err := c.Stream(t.Context(), "https://one.example", secret, m, struct{}{}); code(err) != "Unimplemented" {
			t.Errorf("Stream(%q): got %v", m, err)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("unknown methods sent %d HTTP requests, want 0", n)
	}
}

func TestWireUnsafeAddressAndRedirectsAndNobody(t *testing.T) {
	var hits atomic.Int32
	c := Wire(WithTransport(tripper(func(r *http.Request) (*http.Response, error) {
		hits.Add(1)
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("nobody token leaked Authorization header: %q", got)
		}
		return says(200, `{"workspaces":[]}`), nil
	})))
	for _, bad := range []string{
		"", "http://evil.example", "http://192.168.1.4", "ftp://one.example",
		"https://u:p@one.example", "https://one.example/sub", "https://ONE.example ",
	} {
		if err := c.Invoke(t.Context(), bad, secret, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, nil); !errors.Is(err, ErrUnsafe) {
			t.Errorf("Invoke(%q): got %v, want ErrUnsafe", bad, err)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("unsafe addresses sent %d requests", hits.Load())
	}
	// nobody token strips Authorization header.
	if err := c.Invoke(t.Context(), "https://one.example", nobody, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, nil); err != nil {
		t.Fatalf("nobody invoke failed: %v", err)
	}

	// Redirects must never be followed.
	var elsewhereHits atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		elsewhereHits.Add(1)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer elsewhere.Close()
	for _, st := range []int{301, 302, 303, 307, 308} {
		first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", elsewhere.URL+r.URL.Path)
			w.WriteHeader(st)
		}))
		wc := Wire(WithTransport(first.Client().Transport))
		err := wc.Invoke(t.Context(), first.URL, secret, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, nil)
		first.Close()
		if !errors.Is(err, ErrRedirect) {
			t.Errorf("redirect %d: got %v, want ErrRedirect", st, err)
		}
	}
	if elsewhereHits.Load() != 0 {
		t.Fatalf("redirect target received %d requests", elsewhereHits.Load())
	}
}

func TestWireOldServer404AndErrorSecrecy(t *testing.T) {
	// Plain 404 without Wire's JSON error body -> Unimplemented.
	old := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "404 page not found")
	}))
	defer old.Close()
	wc := Wire(WithTransport(old.Client().Transport))
	if err := wc.Invoke(t.Context(), old.URL, secret, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, nil); code(err) != "Unimplemented" {
		t.Errorf("plain 404: got %v, want Unimplemented", err)
	}
	// JSON 404 with Wire's "not_found" code -> NotFound.
	missing := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"status":404,"code":"not_found","message":"missing"}`)
	}))
	defer missing.Close()
	mc := Wire(WithTransport(missing.Client().Transport))
	if err := mc.Invoke(t.Context(), missing.URL, secret, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, nil); code(err) != "NotFound" {
		t.Errorf("JSON not_found: got %v, want NotFound", err)
	}
	// Network errors leak neither address nor token and set MayHaveApplied.
	netFail := Wire(WithTransport(tripper(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("boom " + r.URL.String() + " " + r.Header.Get("Authorization"))
	})))
	err := netFail.Invoke(t.Context(), "https://secret.example", secret, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, nil)
	var pe *rpcprotocol.Error
	if !errors.As(err, &pe) || pe.Code != "Unavailable" || !pe.MayHaveApplied || mentions(err.Error(), secret, "secret.example") {
		t.Errorf("network error = %v (pe=%+v)", err, pe)
	}
}

func TestWireStreamCancelAndBrokenOff(t *testing.T) {
	// Stream that drops EOF without event: end -> Unavailable with MayHaveApplied.
	cutSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: data\ndata: {\"workspace\":\"w1\",\"head\":2}\n\n")
	}))
	defer cutSrv.Close()
	wc := Wire(WithTransport(cutSrv.Client().Transport))
	ev, err := wc.Stream(t.Context(), cutSrv.URL, secret, backendrpc.MethodBlobSyncWatch, backendrpc.WatchRequest{Workspace: "w1"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ev.Next(t.Context())
	if err != nil || !strings.Contains(string(raw), `"head":2`) {
		t.Fatalf("first event = %q, %v", raw, err)
	}
	_, err = ev.Next(t.Context())
	var pe *rpcprotocol.Error
	if !errors.As(err, &pe) || pe.Code != "Unavailable" || !pe.MayHaveApplied {
		t.Fatalf("broken stream end = %v (pe=%+v), want Unavailable+MayHaveApplied", err, pe)
	}
	ev.Close()

	// Context cancellation ends a hanging stream.
	hangSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer hangSrv.Close()
	hc := Wire(WithTransport(hangSrv.Client().Transport))
	ctx, cancel := context.WithCancel(t.Context())
	s, err := hc.Stream(ctx, hangSrv.URL, secret, backendrpc.MethodBlobSyncWatch, backendrpc.WatchRequest{Workspace: "w1"})
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := s.Next(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled stream = %v, want context.Canceled", err)
	}
	s.Close()
}

// TestErrorCodeParityGRPCAndWire compares gRPC and Wire *rpcprotocol.Error codes
// against one real server.NewServer for the same mistakes, plus DeadlineExceeded
// and Canceled status mappings.
func TestErrorCodeParityGRPCAndWire(t *testing.T) {
	cfg := server.Config{
		AuthMode:         "token",
		Token:            "parity-static-token",
		RegistrationOpen: true,
		Billing:          true,
	}
	secure, plain, st, _ := newWireRealServer(t, cfg)
	wc := Wire(WithTransport(secure.Client().Transport))
	ctx := t.Context()

	// Register "alice" once so the second Register produces AlreadyExists.
	var pair backendrpc.TokenPairResponse
	regReq := backendrpc.RegisterRequest{Username: "alice", Password: "a-very-long-parity-password-123", DeviceLabel: "dev"}
	if err := wc.Invoke(ctx, secure.URL, nobody, backendrpc.MethodAuthRegister, regReq, &pair); err != nil {
		t.Fatalf("seed register alice: %v", err)
	}
	activeTok := pair.AccessToken
	aliceUser, _, ok, err := st.GetLocalUserByUsername("alice")
	if err != nil || !ok {
		t.Fatalf("GetLocalUserByUsername(alice): ok=%v err=%v", ok, err)
	}
	if err := st.PutSubscription(server.Subscription{
		UserID: aliceUser.ID, Provider: "stripe", ProviderCustomer: "cus_p1", ProviderSubscription: "sub_p1",
		Status: "active", Plan: "personal_monthly", CurrentPeriodEnd: time.Now().UTC().Add(24 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	var suspPair backendrpc.TokenPairResponse
	if err := wc.Invoke(ctx, secure.URL, nobody, backendrpc.MethodAuthRegister, backendrpc.RegisterRequest{
		Username: "bob", Password: "a-very-long-parity-password-456", DeviceLabel: "dev",
	}, &suspPair); err != nil {
		t.Fatalf("seed register bob: %v", err)
	}
	suspTok := suspPair.AccessToken
	bobUser, _, ok, err := st.GetLocalUserByUsername("bob")
	if err != nil || !ok {
		t.Fatalf("GetLocalUserByUsername(bob): ok=%v err=%v", ok, err)
	}
	if err := st.SetUserSuspended(bobUser.ID, true, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// Tombstone a workspace so AppendChanges produces FailedPrecondition.
	if err := wc.Invoke(ctx, secure.URL, activeTok, backendrpc.MethodBlobSyncAppendChanges, backendrpc.AppendChangesRequest{
		Workspace: "ws-dead", Changes: []backendrpc.BlobChange{{ChangeID: "c1", DeviceID: "d1", Blob: sealedTestEnvelope(t, []byte("x"))}},
	}, nil); err != nil {
		t.Fatalf("seed ws-dead: %v", err)
	}
	if err := wc.Invoke(ctx, secure.URL, activeTok, backendrpc.MethodBlobSyncDelete, backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: "ws-dead"}, nil); err != nil {
		t.Fatalf("delete ws-dead: %v", err)
	}

	cases := []struct {
		name      string
		token     string
		method    string
		req       any
		wantCode  string
		wantApply bool
	}{
		{
			name:     "Unauthenticated",
			token:    "bad-token",
			method:   backendrpc.MethodBlobSyncListChanges,
			req:      backendrpc.ListChangesRequest{Workspace: "w1"},
			wantCode: "Unauthenticated",
		},
		{
			name:     "AlreadyExists",
			token:    nobody,
			method:   backendrpc.MethodAuthRegister,
			req:      regReq,
			wantCode: "AlreadyExists",
		},
		{
			name:     "NotFound",
			token:    activeTok,
			method:   backendrpc.MethodAuthRevokeDevice,
			req:      backendrpc.RevokeDeviceRequest{FamilyID: "missing-family"},
			wantCode: "NotFound",
		},
		{
			name:     "PermissionDenied",
			token:    suspTok,
			method:   backendrpc.MethodBlobSyncListChanges,
			req:      backendrpc.ListChangesRequest{Workspace: "w1"},
			wantCode: "PermissionDenied",
		},
		{
			name:     "FailedPrecondition",
			token:    activeTok,
			method:   backendrpc.MethodBlobSyncAppendChanges,
			req:      backendrpc.AppendChangesRequest{Workspace: "ws-dead", Changes: []backendrpc.BlobChange{{ChangeID: "c2", DeviceID: "d1", Blob: sealedTestEnvelope(t, []byte("y"))}}},
			wantCode: "FailedPrecondition",
		},
		{
			name:     "InvalidArgument",
			token:    activeTok,
			method:   backendrpc.MethodBlobSyncListChanges,
			req:      backendrpc.ListChangesRequest{Workspace: ""},
			wantCode: "InvalidArgument",
		},
		{
			name:     "Unimplemented",
			token:    nobody,
			method:   backendrpc.MethodAuthEnroll,
			req:      backendrpc.EnrollRequest{},
			wantCode: "Unimplemented",
		},
		{
			name:     "ResourceExhausted",
			token:    activeTok,
			method:   backendrpc.MethodBlobSyncAppendChanges,
			req:      backendrpc.AppendChangesRequest{Workspace: "w-big", Changes: []backendrpc.BlobChange{{ChangeID: "big", DeviceID: "d1", Blob: sealedTestEnvelope(t, make([]byte, 2<<20))}}},
			wantCode: "ResourceExhausted",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gErr := grpcCall(t, plain.URL, tc.token, tc.method, tc.req, nil)
			wErr := wc.Invoke(ctx, secure.URL, tc.token, tc.method, tc.req, nil)
			gCode, wCode := code(gErr), code(wErr)
			if gCode != tc.wantCode {
				t.Errorf("gRPC code = %q (%v), want %q", gCode, gErr, tc.wantCode)
			}
			if wCode != tc.wantCode {
				t.Errorf("Wire code = %q (%v), want %q", wCode, wErr, tc.wantCode)
			}
			if gCode != wCode {
				t.Errorf("mismatch: gRPC=%q Wire=%q", gCode, wCode)
			}
		})
	}

	// Verify status translation for Unavailable, DeadlineExceeded, and Canceled
	// preserves MayHaveApplied.
	for _, st := range []struct {
		httpStatus int
		wireCode   string
		wantCode   string
	}{
		{http.StatusServiceUnavailable, "unavailable", "Unavailable"},
		{http.StatusGatewayTimeout, "deadline_exceeded", "DeadlineExceeded"},
		{499, "canceled", "Canceled"},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(st.httpStatus)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": st.httpStatus, "code": st.wireCode, "message": "err"})
		}))
		c := Wire(WithTransport(srv.Client().Transport))
		err := c.Invoke(ctx, srv.URL, activeTok, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, nil)
		srv.Close()
		var pe *rpcprotocol.Error
		if !errors.As(err, &pe) || pe.Code != st.wantCode || !pe.MayHaveApplied {
			t.Errorf("%s: got %+v (%v), want Code=%q MayHaveApplied=true", st.wireCode, pe, err, st.wantCode)
		}
	}
	_ = grpc.NewClient // keep import tidy if unused
	_ = codes.OK
	_ = connection.ErrRefused
	_ = syncrpc.MaxSnapshotBlobBytes
}

func benchmarkSnapshotSize(b *testing.B, size int) {
	cfg := server.Config{AuthMode: "token", Token: "bench-token"}
	secure, _, _, _ := newWireRealServer(b, cfg)
	wc := Wire(WithTransport(secure.Client().Transport))
	ctx := context.Background()
	blob := sealedTestEnvelope(b, bytes.Repeat([]byte{0x42}, size))
	// Seed workspace head so PutSnapshot accepts coversSeq=1.
	if err := wc.Invoke(ctx, secure.URL, cfg.Token, backendrpc.MethodBlobSyncAppendChanges, backendrpc.AppendChangesRequest{
		Workspace: "ws-bench",
		Changes:   []backendrpc.BlobChange{{ChangeID: "seed", DeviceID: "d1", Blob: sealedTestEnvelope(b, []byte("seed"))}},
	}, nil); err != nil {
		b.Fatal(err)
	}
	b.Run("e2e_put", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(blob)))
		for i := 0; i < b.N; i++ {
			var resp backendrpc.PutSnapshotResponse
			if err := wc.InvokeWithBinaryRequest(ctx, secure.URL, cfg.Token, backendrpc.MethodBlobSyncPutSnapshot, backendrpc.PutSnapshotRequest{
				Workspace: "ws-bench", CoversSeq: 1,
			}, &resp, blob); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("e2e_get_via_calls", func(b *testing.B) {
		// Seed snapshot so GetSnapshot returns the sealed blob.
		var putResp backendrpc.PutSnapshotResponse
		if err := wc.InvokeWithBinaryRequest(ctx, secure.URL, cfg.Token, backendrpc.MethodBlobSyncPutSnapshot, backendrpc.PutSnapshotRequest{
			Workspace: "ws-bench", CoversSeq: 1,
		}, &putResp, blob); err != nil {
			b.Fatal(err)
		}
		door := benchDoor{link: New(Options{Caller: wc, Transport: secure.Client().Transport}), addr: secure.URL, token: cfg.Token}
		calls := Calls{Door: door}
		b.ReportAllocs()
		b.SetBytes(int64(len(blob)))
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var resp backendrpc.GetSnapshotResponse
			got, err := calls.GetFile(ctx, connection.Who{}, backendrpc.MethodBlobSyncGetSnapshot, backendrpc.GetSnapshotRequest{Workspace: "ws-bench"}, &resp)
			if err != nil || len(got) != len(blob) {
				b.Fatalf("GetFile = %d bytes, %v", len(got), err)
			}
		}
	})
	b.Run("client_only_marshal", func(b *testing.B) {
		req := backendrpc.PutSnapshotRequest{Workspace: "ws-bench", CoversSeq: 1, Blob: blob}
		b.ReportAllocs()
		b.SetBytes(int64(len(blob)))
		for i := 0; i < b.N; i++ {
			raw, err := json.Marshal(req)
			if err != nil || len(raw) == 0 {
				b.Fatal(err)
			}
		}
	})
	b.Run("server_only_decode", func(b *testing.B) {
		raw, err := json.Marshal(backendrpc.PutSnapshotRequest{Workspace: "ws-bench", CoversSeq: 1, Blob: blob})
		if err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.SetBytes(int64(len(blob)))
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var req backendrpc.PutSnapshotRequest
			if err := json.Unmarshal(raw, &req); err != nil || len(req.Blob) != len(blob) {
				b.Fatal(err)
			}
		}
	})
}

type benchDoor struct {
	link  *Link
	addr  string
	token string
}

func (d benchDoor) Who() connection.Who { return connection.Who{} }
func (d benchDoor) Send(ctx context.Context, _ connection.Who, req connection.Request) (connection.Answer, error) {
	return d.link.Send(ctx, connection.Server{Address: d.addr}, connection.NewSecret(d.token), req)
}

func BenchmarkWirePutSnapshot5MB(b *testing.B)  { benchmarkSnapshotSize(b, 5<<20) }
func BenchmarkWirePutSnapshot20MB(b *testing.B) { benchmarkSnapshotSize(b, 20<<20) }
