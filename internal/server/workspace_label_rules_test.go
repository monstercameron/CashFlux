// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
)

func TestPutSealedWorkspaceRefusesDeletedAndKeepsVersion(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := Config{AuthMode: "token", Token: "tok-rules", SessionKey: "0123456789abcdef0123456789abcdef", DataDir: t.TempDir()}
	frame, handler, err := NewServer(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = frame.Shutdown(context.Background()) })
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	if err := st.UpsertUser(User{ID: "u1", Provider: "token", Subject: "u1", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	tok, _, err := issueStoredSessionPair(cfg, st, "u1", time.Now().UTC(), "", "dev1")
	if err != nil {
		t.Fatal(err)
	}
	wc := syncrpc.NewClient(srv.URL, func() string { return tok })
	syncSvc := NewSyncService(st)
	ctx := ContextWithAuthUser(t.Context(), AuthUser{ID: "u1"})

	// Old /grpc client pushes version 1.
	first, err := syncSvc.PutWorkspaceRPC(ctx, backendrpc.PutWorkspaceRequest{
		Workspace:      backendrpc.Workspace{ID: "ws-v", Name: "Family", Color: "#112233", DeviceID: "old"},
		Dataset:        []byte(`{"accounts":[]}`),
		BaseVersion:    0,
		BaseVersionSet: true,
	})
	if err != nil || !first.Accepted || first.Version != 1 {
		t.Fatalf("first legacy put = %+v, %v", first, err)
	}

	// Wire seals the label: version MUST stay 1!
	label := sealedBlob(t, `{"name":"Family"}`)
	if _, err := wc.PutWorkspace(t.Context(), backendrpc.PutSealedWorkspaceRequest{
		ID: "ws-v", DeviceID: "new", Label: label,
	}); err != nil {
		t.Fatalf("PutSealedWorkspace: %v", err)
	}
	ws, ok, err := st.GetWorkspace("u1", "ws-v")
	if err != nil || !ok {
		t.Fatalf("GetWorkspace: ok=%v err=%v", ok, err)
	}
	if ws.Version != 1 {
		t.Fatalf("PutSealedWorkspace bumped version to %d, want 1", ws.Version)
	}

	// Old /grpc client pushes v2 using baseVersion=1: MUST be accepted!
	second, err := syncSvc.PutWorkspaceRPC(ctx, backendrpc.PutWorkspaceRequest{
		Workspace:      backendrpc.Workspace{ID: "ws-v", Name: "Family", DeviceID: "old"},
		Dataset:        []byte(`{"accounts":[{"id":"a1"}]}`),
		BaseVersion:    1,
		BaseVersionSet: true,
	})
	if err != nil || !second.Accepted || second.Version != 2 {
		t.Fatalf("legacy push with baseVersion=1 after sealing = accepted:%v v:%d reason:%q err:%v", second.Accepted, second.Version, second.Reason, err)
	}

	// Delete the workspace (race: another device tries to rename it after deletion).
	if _, err := wc.DeleteWorkspace(t.Context(), backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: "ws-v"}); err != nil {
		t.Fatal(err)
	}
	if _, err := wc.PutWorkspace(t.Context(), backendrpc.PutSealedWorkspaceRequest{
		ID: "ws-v", DeviceID: "stale-dev", Label: sealedBlob(t, `{"name":"Zombie"}`),
	}); err == nil {
		t.Fatal("PutWorkspace resurrected a deleted workspace")
	}
	wsAfter, ok, err := st.GetWorkspace("u1", "ws-v")
	if err != nil || !ok || !wsAfter.Deleted {
		t.Fatalf("deleted workspace after refused rename = deleted:%v ok:%v err:%v", wsAfter.Deleted, ok, err)
	}

	// Also refuse when only ws_head has deleted_at set.
	if _, err := wc.AppendChanges(t.Context(), backendrpc.AppendChangesRequest{
		Workspace: "ws-head-del",
		Changes:   []backendrpc.BlobChange{{ChangeID: "c1", DeviceID: "d1", Blob: sealedBlob(t, "x")}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := wc.DeleteWorkspace(t.Context(), backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: "ws-head-del"}); err != nil {
		t.Fatal(err)
	}
	if _, err := wc.PutWorkspace(t.Context(), backendrpc.PutSealedWorkspaceRequest{
		ID: "ws-head-del", DeviceID: "stale-dev", Label: sealedBlob(t, `{"name":"HeadZombie"}`),
	}); err == nil {
		t.Fatal("PutWorkspace succeeded on a workspace deleted in ws_head")
	}
}

func TestSecureDeleteWipesBlankedOldName(t *testing.T) {
	const secretName = "VELVETSECRET9921"
	dbPath := filepath.Join(t.TempDir(), "secure.db")
	st, err := OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	if err := st.UpsertUser(User{ID: "u1", Provider: "token", Subject: "u1", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutWorkspace(Workspace{ID: "ws-s", UserID: "u1", Name: secretName, Color: "#abcdef", Version: 1, UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := st.CheckpointWAL(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutSealedWorkspace("u1", "ws-s", "dev1", sealedBlob(t, `{"name":"clean"}`), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := st.CheckpointWAL(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dbPath, dbPath + "-wal"} {
		data, err := os.ReadFile(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(secretName)) {
			t.Fatalf("old readable name %q survived in %s after secure blanking", secretName, filepath.Base(p))
		}
	}
}
