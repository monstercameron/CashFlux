// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc/grpccodec"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"google.golang.org/grpc"
)

// watchOverSocket opens the old connection and watches a workspace on it. The
// channel gets the next head that the server reports.
func watchOverSocket(t *testing.T, ctx context.Context, url, token, workspace string) <-chan int64 {
	t.Helper()
	conn, err := syncbridge.Dial(ctx, syncbridge.Config{ServerURL: url, Token: token})
	if err != nil {
		t.Fatalf("open the old connection: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, backendrpc.MethodBlobSyncWatch, grpccodec.CallOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.SendMsg(&backendrpc.WatchRequest{Workspace: workspace}); err != nil {
		t.Fatal(err)
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatal(err)
	}
	heads := make(chan int64, 1)
	go func() {
		defer close(heads)
		var ev backendrpc.WatchEvent
		if stream.RecvMsg(&ev) == nil {
			heads <- ev.Head
		}
	}()
	return heads
}

// TestOldConnectionHearsOfWireChanges has one device on /grpc and one on Wire.
func TestOldConnectionHearsOfWireChanges(t *testing.T) {
	cfg := Config{Token: "old-and-new-token", AppOrigin: "*"}
	_, srv, _, _ := newWireTestServer(t, cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	heads := watchOverSocket(t, ctx, srv.URL, cfg.Token, "ws-1")
	time.Sleep(100 * time.Millisecond) // the server takes the watcher in after the call was sent

	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-1",
		Changes:   []backendrpc.BlobChange{{ChangeID: "c1", DeviceID: "d1", Blob: sealedBlob(t, "one")}},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case head, ok := <-heads:
		if !ok || head != 1 {
			t.Fatalf("head = %d, open = %v, want 1", head, ok)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the device on the old connection heard nothing")
	}
}

// TestStopDoesNotWaitForOldSockets keeps a socket open while the server stops.
func TestStopDoesNotWaitForOldSockets(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "stop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := Config{AuthMode: "token", Token: "stop-token", AppOrigin: "*"}
	ws, handler, err := NewServer(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(ln) }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watchOverSocket(t, ctx, "http://"+ln.Addr().String(), cfg.Token, "ws-1")
	time.Sleep(100 * time.Millisecond)

	start := time.Now()
	if err := Shutdown(srv, ws, st, 5*time.Second, time.Second, nil); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("the stop took %v with an old socket open", took)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/grpc", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("a new socket while stopping = %d, want 503", rr.Code)
	}
}

// TestReadableTextBesideTheSealIsRefused tries the ways around a check of the
// first bytes, and ids that carry more than an id.
func TestReadableTextBesideTheSealIsRefused(t *testing.T) {
	cfg := Config{Token: "beside-token"}
	_, srv, _, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	ctx := context.Background()
	good := string(sealedBlob(t, "x"))
	for name, blob := range map[string]string{
		"text after the marker": cryptobox.EnvelopeMarker + `{"accounts":["Joint Checking"]}`,
		"one more field":        strings.TrimSuffix(good, "}") + `,"payee":"Paper Lantern"}`,
		"text after the end":    good + "Paper Lantern",
	} {
		change := backendrpc.BlobChange{ChangeID: "c", DeviceID: "d", Blob: []byte(blob)}
		if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{Workspace: "ws", Changes: []backendrpc.BlobChange{change}}); !errors.Is(err, syncrpc.ErrUnsealedData) {
			t.Errorf("%s: append err = %v, want ErrUnsealedData", name, err)
		}
		if _, err := client.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: "ws", CoversSeq: 1, Blob: []byte(blob)}); !errors.Is(err, syncrpc.ErrUnsealedData) {
			t.Errorf("%s: snapshot err = %v, want ErrUnsealedData", name, err)
		}
	}
	long := strings.Repeat("n", maxNameBytes+1)
	for _, ids := range [][3]string{{long, "c", "d"}, {"ws", long, "d"}, {"ws", "c", long}} {
		_, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{Workspace: ids[0], Changes: []backendrpc.BlobChange{{ChangeID: ids[1], DeviceID: ids[2], Blob: []byte(good)}}})
		if err == nil {
			t.Errorf("an id of %d characters was taken", len(long))
		}
	}
	listed, err := client.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws"})
	if err != nil || listed.Head != 0 {
		t.Fatalf("head = %d, err = %v: something was stored", listed.Head, err)
	}
}

// TestStopEndsTheNewsOfARealServer goes through NewServer, which has to connect
// the stop with the streams.
func TestStopEndsTheNewsOfARealServer(t *testing.T) {
	cfg := Config{Token: "stop-news-token"}
	frame, srv, st, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	if _, err := client.AppendChanges(t.Context(), backendrpc.AppendChangesRequest{
		Workspace: "ws", Changes: []backendrpc.BlobChange{{ChangeID: "c", DeviceID: "d", Blob: sealedBlob(t, "x")}},
	}); err != nil {
		t.Fatal(err)
	}
	began, ended := make(chan struct{}), make(chan error, 1)
	go func() {
		ended <- client.Watch(t.Context(), backendrpc.WatchRequest{Workspace: "ws"}, func(backendrpc.WatchEvent) { close(began) })
	}()
	<-began
	start := time.Now()
	if err := Shutdown(srv.Config, frame, st, 5*time.Second, time.Second, nil); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("the stop took %v with a device watching", took)
	}
	if err := <-ended; err != nil {
		t.Fatalf("Watch = %v, want nil", err)
	}
}
