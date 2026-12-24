// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
)

func TestWorkspaceLabelMigrationAndSealing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "label.db")
	st, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Create a legacy v22 database by dropping label and setting version = 22.
	if err := st.UpsertUser(User{ID: "u1", Provider: "token", Subject: "u1", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertUser(User{ID: "u2", Provider: "token", Subject: "u2", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`INSERT INTO workspaces(id, user_id, name, color, sort, deleted, version, updated_at, device_id, label) VALUES('ws-legacy', 'u1', 'OldReadableName', '#ff0000', 0, 0, 1, '2026-01-01T00:00:00Z', 'dev1', X'')`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`ALTER TABLE workspaces DROP COLUMN label`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE schema_meta SET version = 22 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen: migrates to v23 and preserves legacy row with empty label.
	st, err = OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if v, err := st.SchemaVersion(); err != nil || v != CurrentServerSchemaVersion {
		t.Fatalf("schema version = %d, %v; want %d", v, err, CurrentServerSchemaVersion)
	}

	cfg := Config{AuthMode: "token", Token: "tok-label", SessionKey: "0123456789abcdef0123456789abcdef", DataDir: t.TempDir()}
	frame, handler, err := NewServer(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = frame.Shutdown(context.Background()) })
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	tok1, _, err := issueStoredSessionPair(cfg, st, "u1", time.Now().UTC(), "", "dev1")
	if err != nil {
		t.Fatal(err)
	}
	tok2, _, err := issueStoredSessionPair(cfg, st, "u2", time.Now().UTC(), "", "dev2")
	if err != nil {
		t.Fatal(err)
	}
	c1 := syncrpc.NewClient(srv.URL, func() string { return tok1 })
	c2 := syncrpc.NewClient(srv.URL, func() string { return tok2 })
	ctx := t.Context()

	// Legacy row returns oldName until sealed.
	listed, err := c1.ListWorkspaces(ctx, backendrpc.ListSealedWorkspacesRequest{})
	if err != nil || len(listed.Workspaces) != 1 || listed.Workspaces[0].OldName != "OldReadableName" || len(listed.Workspaces[0].Label) != 0 {
		t.Fatalf("legacy ListWorkspaces = %+v, err=%v", listed, err)
	}

	// Unsealed, empty, and oversized (> 4 KiB) labels must be refused.
	for name, bad := range map[string][]byte{
		"empty":     nil,
		"plaintext": []byte("My Secret House"),
		"json":      []byte(`{"name":"My Secret House"}`),
		"oversized": sealedBlob(t, string(bytes.Repeat([]byte("a"), 5000))),
	} {
		_, err := c1.PutWorkspace(ctx, backendrpc.PutSealedWorkspaceRequest{ID: "ws-legacy", DeviceID: "dev1", Label: bad})
		if err == nil {
			t.Errorf("%s: PutWorkspace accepted bad label", name)
		}
		if name != "oversized" && !errors.Is(err, syncrpc.ErrUnsealedData) {
			t.Errorf("%s: err = %v, want ErrUnsealedData", name, err)
		}
		if name == "oversized" && !errors.Is(err, syncrpc.ErrTooLarge) {
			t.Errorf("%s: err = %v, want ErrTooLarge", name, err)
		}
	}

	// Valid sealed label stores label and blanks name and color in the same transaction.
	label := sealedBlob(t, `{"name":"Family Home"}`)
	putResp, err := c1.PutWorkspace(ctx, backendrpc.PutSealedWorkspaceRequest{ID: "ws-legacy", DeviceID: "dev1", Label: label})
	if err != nil || !putResp.Accepted || !bytes.Equal(putResp.Workspace.Label, label) || putResp.Workspace.OldName != "" {
		t.Fatalf("PutWorkspace = %+v, err=%v", putResp, err)
	}
	var dbName, dbColor string
	var dbLabel []byte
	if err := st.db.QueryRow(`SELECT name, color, label FROM workspaces WHERE user_id = 'u1' AND id = 'ws-legacy'`).Scan(&dbName, &dbColor, &dbLabel); err != nil {
		t.Fatal(err)
	}
	if dbName != "" || dbColor != "" || !bytes.Equal(dbLabel, label) {
		t.Fatalf("after sealing DB has name=%q color=%q labelLen=%d", dbName, dbColor, len(dbLabel))
	}

	// ExportAccount (HTTP and Wire) must show blank name and color.
	ac := accountrpc.NewClient(srv.URL, func() string { return tok1 })
	exp, err := ac.ExportAccount(ctx, backendrpc.ExportAccountRequest{})
	if err != nil || len(exp.Workspaces) != 1 || exp.Workspaces[0].Name != "" || exp.Workspaces[0].Color != "" {
		t.Fatalf("Wire ExportAccount workspaces = %+v, err=%v", exp.Workspaces, err)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/v1/account/export", nil)
	req.Header.Set("Authorization", "Bearer "+tok1)
	httpResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer httpResp.Body.Close()
	var httpExp AccountExport
	if err := json.NewDecoder(httpResp.Body).Decode(&httpExp); err != nil {
		t.Fatal(err)
	}
	if len(httpExp.Workspaces) != 1 || httpExp.Workspaces[0].Name != "" || httpExp.Workspaces[0].Color != "" {
		t.Fatalf("HTTP ExportAccount workspaces = %+v", httpExp.Workspaces)
	}

	// Later old-client PutWorkspace over /grpc must NOT restore readable name or color.
	syncSvc := NewSyncService(st)
	grpcCtx := ContextWithAuthUser(ctx, AuthUser{ID: "u1"})
	legacyPut, err := syncSvc.PutWorkspaceRPC(grpcCtx, backendrpc.PutWorkspaceRequest{
		Workspace: backendrpc.Workspace{ID: "ws-legacy", Name: "LeakedAgain", Color: "#00ff00", DeviceID: "old-dev"},
		Force:     true,
	})
	if err != nil || !legacyPut.Accepted {
		t.Fatalf("legacy PutWorkspaceRPC = %+v, err=%v", legacyPut, err)
	}
	if legacyPut.Workspace.Name != NeutralWorkspaceName || legacyPut.Workspace.Color != "" {
		t.Fatalf("legacy PutWorkspaceRPC returned name=%q color=%q, want %q / \"\"", legacyPut.Workspace.Name, legacyPut.Workspace.Color, NeutralWorkspaceName)
	}
	if err := st.db.QueryRow(`SELECT name, color FROM workspaces WHERE user_id = 'u1' AND id = 'ws-legacy'`).Scan(&dbName, &dbColor); err != nil {
		t.Fatal(err)
	}
	if dbName != "" || dbColor != "" {
		t.Fatalf("legacy PutWorkspace restored DB name=%q color=%q", dbName, dbColor)
	}

	// Old ListWorkspacesRPC answers with neutral "Household".
	legacyList, err := syncSvc.ListWorkspacesRPC(grpcCtx, backendrpc.ListWorkspacesRequest{})
	if err != nil || len(legacyList.Workspaces) != 1 || legacyList.Workspaces[0].Name != NeutralWorkspaceName || legacyList.Workspaces[0].Color != "" {
		t.Fatalf("legacy ListWorkspacesRPC = %+v, err=%v", legacyList, err)
	}

	// Wrong user isolation: u2 cannot see u1's workspace, and writing same id creates u2's own row.
	u2List, err := c2.ListWorkspaces(ctx, backendrpc.ListSealedWorkspacesRequest{})
	if err != nil || len(u2List.Workspaces) != 0 {
		t.Fatalf("u2 saw workspaces = %+v, err=%v", u2List, err)
	}
	u2Label := sealedBlob(t, `{"name":"User Two Home"}`)
	if _, err := c2.PutWorkspace(ctx, backendrpc.PutSealedWorkspaceRequest{ID: "ws-legacy", DeviceID: "dev2", Label: u2Label}); err != nil {
		t.Fatalf("u2 PutWorkspace: %v", err)
	}
	u1ListAfter, err := c1.ListWorkspaces(ctx, backendrpc.ListSealedWorkspacesRequest{})
	if err != nil || len(u1ListAfter.Workspaces) != 1 || !bytes.Equal(u1ListAfter.Workspaces[0].Label, label) {
		t.Fatalf("u2 overwrote u1's workspace label: %+v, err=%v", u1ListAfter, err)
	}
}
