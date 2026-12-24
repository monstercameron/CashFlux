// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"github.com/monstercameron/GoWebFrameWire/identity"
	"github.com/monstercameron/GoWebFrameWire/wire"
)

type testEnvelopeCipher struct {
	key []byte
}

func newTestEnvelopeCipher(t *testing.T) *testEnvelopeCipher {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return &testEnvelopeCipher{key: key}
}

func (c *testEnvelopeCipher) Ready() error { return nil }

func (c *testEnvelopeCipher) Encrypt(_ context.Context, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	ct := gcm.Seal(nil, iv, plain, nil)
	return cryptobox.Marshal(cryptobox.Envelope{
		V:      cryptobox.CurrentVersion,
		Alg:    cryptobox.AlgAESGCM,
		Salt:   base64.StdEncoding.EncodeToString([]byte("test-salt-16byte")),
		IV:     base64.StdEncoding.EncodeToString(iv),
		Cipher: base64.StdEncoding.EncodeToString(ct),
	}), nil
}

func (c *testEnvelopeCipher) Decrypt(_ context.Context, data []byte) ([]byte, error) {
	env, ok := cryptobox.Parse(data)
	if !ok {
		return nil, errors.New("not a cryptobox envelope")
	}
	iv, err := base64.StdEncoding.DecodeString(env.IV)
	if err != nil {
		return nil, err
	}
	ct, err := base64.StdEncoding.DecodeString(env.Cipher)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(c.key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, iv, ct, nil)
}

type wireTestLocalDataset struct {
	db *store.SQLiteStore
}

func newWireTestLocalDataset(t *testing.T) *wireTestLocalDataset {
	t.Helper()
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &wireTestLocalDataset{db: db}
}

func (l *wireTestLocalDataset) ExportRedactedJSON() ([]byte, error) {
	ds, err := l.db.Snapshot()
	if err != nil {
		return nil, err
	}
	return store.Export(ds)
}
func (l *wireTestLocalDataset) Units() (currency.Units, error) {
	s, err := l.db.GetSettings()
	return s.TwoDecimals, err
}
func (l *wireTestLocalDataset) ApplyRemoteChanges(changes []store.RecordChange, units currency.Units) error {
	return l.db.ReplayFrom(changes, units)
}
func (l *wireTestLocalDataset) ApplyRemoteSnapshot(snapshotJSON []byte) error {
	snap, err := store.Import(snapshotJSON)
	if err != nil {
		return err
	}
	return l.db.Load(snap)
}

type wireTestStateStore struct {
	mu        sync.Mutex
	cursors   map[conflictcheckpoint.Scope]syncengine.WorkspaceCursor
	outbox    []syncengine.OutboxEntry
	conflicts map[conflictcheckpoint.Scope]*syncengine.StoredConflict
}

func newWireTestStateStore() *wireTestStateStore {
	return &wireTestStateStore{
		cursors:   map[conflictcheckpoint.Scope]syncengine.WorkspaceCursor{},
		conflicts: map[conflictcheckpoint.Scope]*syncengine.StoredConflict{},
	}
}

func (m *wireTestStateStore) LoadCursor(scope conflictcheckpoint.Scope) (syncengine.WorkspaceCursor, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cursors[scope], nil
}
func (m *wireTestStateStore) SaveCursor(c syncengine.WorkspaceCursor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cursors[c.Scope()] = c
	return nil
}
func (m *wireTestStateStore) LoadOutbox() ([]syncengine.OutboxEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]syncengine.OutboxEntry(nil), m.outbox...), nil
}
func (m *wireTestStateStore) SaveOutbox(entries []syncengine.OutboxEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.outbox = append([]syncengine.OutboxEntry(nil), entries...)
	return nil
}
func (m *wireTestStateStore) LoadConflict(scope conflictcheckpoint.Scope) (*syncengine.StoredConflict, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.conflicts[scope]
	if c == nil {
		return nil, nil
	}
	cp := *c
	return &cp, nil
}
func (m *wireTestStateStore) SaveConflict(c syncengine.StoredConflict) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := c
	m.conflicts[c.Checkpoint.Scope] = &cp
	return nil
}
func (m *wireTestStateStore) ClearConflict(scope conflictcheckpoint.Scope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.conflicts, scope)
	return nil
}

func newWireTestServer(t *testing.T, cfg Config) (*wire.Server, *httptest.Server, *Store, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "cashflux-server.db")
	st, err := OpenStore(dbPath)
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
	if cfg.Addr == "" {
		cfg.Addr = ":0"
	}
	ws, handler, err := NewServer(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = ws.Shutdown(ctx)
	})
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return ws, srv, st, dbPath
}

func sealedBlob(t *testing.T, marker string) []byte {
	t.Helper()
	return cryptobox.Marshal(cryptobox.Envelope{
		V:      cryptobox.CurrentVersion,
		Alg:    cryptobox.AlgAESGCM,
		Salt:   base64.StdEncoding.EncodeToString([]byte("salt-value-16byt")),
		IV:     base64.StdEncoding.EncodeToString([]byte("iv-value-12b")),
		Cipher: base64.StdEncoding.EncodeToString([]byte(marker + "-tag-of-16-bytes")),
	})
}

func mintTestSession(t *testing.T, cfg Config, userID string, ttl time.Duration) string {
	t.Helper()
	tok, err := issueSessionToken(cfg, userID, "access", ttl, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestTwoSyncEnginesExchangeSealedHouseholdOverWire(t *testing.T) {
	cfg := Config{Token: "sync-token-wire-test", SessionKey: "0123456789abcdef0123456789abcdef"}
	_, srv, st, dbPath := newWireTestServer(t, cfg)

	const (
		markerAccount = "MARKER_ACCT_SUNRISE_98421"
		markerPayee   = "MARKER_PAYEE_COBALT_77319"
		markerDesc    = "MARKER_DESC_LANTERN_55102"
	)

	c := newTestEnvelopeCipher(t)
	scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-home"}
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })

	localA := newWireTestLocalDataset(t)
	localB := newWireTestLocalDataset(t)

	if err := localA.db.PutAccount(domain.Account{ID: "acc-1", Name: markerAccount, Class: domain.ClassAsset, Type: domain.AccountType("checking"), Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err := localA.db.PutCategory(domain.Category{ID: "cat-1", Name: "Groceries", Kind: domain.CategoryKind("expense")}); err != nil {
		t.Fatal(err)
	}
	engA, err := syncengine.New(syncengine.Config{
		Scope:            scope,
		DeviceID:         "dev-a",
		SnapshotInterval: 1,
	}, client, c, localA, newWireTestStateStore())
	if err != nil {
		t.Fatal(err)
	}
	engB, err := syncengine.New(syncengine.Config{
		Scope:            scope,
		DeviceID:         "dev-b",
		SnapshotInterval: 1,
	}, client, c, localB, newWireTestStateStore())
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := engA.SyncOnce(ctx); err != nil {
		t.Fatalf("engA initial sync: %v", err)
	}
	if err := engB.SyncOnce(ctx); err != nil {
		t.Fatalf("engB initial pull: %v", err)
	}

	// Capture an incremental record change from A and sync to B.
	before, err := localA.db.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	if err := localA.db.PutTransaction(domain.Transaction{
		ID: "tx-1", AccountID: "acc-1", CategoryID: "cat-1",
		Date:   time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Amount: money.New(-4200, "USD"),
		Payee:  markerPayee,
		Desc:   markerDesc,
	}); err != nil {
		t.Fatal(err)
	}
	after, err := localA.db.ChangeCursor()
	if err != nil {
		t.Fatal(err)
	}
	_, changes, err := localA.db.ChangesSince(before)
	if err != nil || after <= before || len(changes) == 0 {
		t.Fatalf("capture changes: before=%d after=%d len=%d err=%v", before, after, len(changes), err)
	}
	if err := engA.EnqueueRecords("chg-tx-1", changes); err != nil {
		t.Fatal(err)
	}
	if err := engA.SyncOnce(ctx); err != nil {
		t.Fatalf("engA delta sync: %v", err)
	}
	if err := engB.SyncOnce(ctx); err != nil {
		t.Fatalf("engB delta pull: %v", err)
	}

	gotTx, found, err := localB.db.GetTransaction("tx-1")
	if err != nil || !found || gotTx.Payee != markerPayee || gotTx.Desc != markerDesc {
		t.Fatalf("engB transaction = %+v, found=%v err=%v", gotTx, found, err)
	}
	gotAcct, found, err := localB.db.GetAccount("acc-1")
	if err != nil || !found || gotAcct.Name != markerAccount {
		t.Fatalf("engB account = %+v, found=%v err=%v", gotAcct, found, err)
	}

	// Checkpoint so all rows are flushed into the main DB file before scanning.
	if err := st.CheckpointWAL(ctx); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dbPath, dbPath + "-wal"} {
		data, readErr := os.ReadFile(path)
		if os.IsNotExist(readErr) {
			continue
		}
		if readErr != nil {
			t.Fatal(readErr)
		}
		for _, marker := range []string{markerAccount, markerPayee, markerDesc} {
			if bytes.Contains(data, []byte(marker)) {
				t.Fatalf("database file %s contains plaintext marker %q", filepath.Base(path), marker)
			}
		}
	}
}

func TestUnsealedPayloadsRefusedAtomically(t *testing.T) {
	cfg := Config{Token: "sealed-check-token", SessionKey: "0123456789abcdef0123456789abcdef"}
	_, srv, _, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	ctx := context.Background()

	// Readable JSON on AppendChanges.
	_, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-1",
		Changes: []backendrpc.BlobChange{
			{ChangeID: "c1", DeviceID: "d1", Blob: []byte(`{"plaintext":"secret"}`)},
		},
	})
	if !errors.Is(err, syncrpc.ErrUnsealedData) {
		t.Fatalf("unsealed AppendChanges err = %v, want ErrUnsealedData", err)
	}

	// Mixed batch: one valid envelope + one unsealed blob -> nothing stored.
	_, err = client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-1",
		Changes: []backendrpc.BlobChange{
			{ChangeID: "good", DeviceID: "d1", Blob: sealedBlob(t, "good-ct")},
			{ChangeID: "bad", DeviceID: "d1", Blob: []byte(`{"bad":true}`)},
		},
	})
	if !errors.Is(err, syncrpc.ErrUnsealedData) {
		t.Fatalf("mixed AppendChanges err = %v, want ErrUnsealedData", err)
	}

	// Empty blob on AppendChanges.
	_, err = client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-1",
		Changes:   []backendrpc.BlobChange{{ChangeID: "empty", DeviceID: "d1", Blob: nil}},
	})
	if !errors.Is(err, syncrpc.ErrUnsealedData) {
		t.Fatalf("empty AppendChanges err = %v, want ErrUnsealedData", err)
	}

	listed, err := client.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws-1"})
	if err != nil {
		t.Fatal(err)
	}
	if listed.Head != 0 || len(listed.Changes) != 0 {
		t.Fatalf("unsealed appends leaked into store: head=%d len=%d", listed.Head, len(listed.Changes))
	}

	// Seed one valid change so PutSnapshot could advance if not rejected.
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-1",
		Changes:   []backendrpc.BlobChange{{ChangeID: "valid-1", DeviceID: "d1", Blob: sealedBlob(t, "ok")}},
	}); err != nil {
		t.Fatal(err)
	}

	for _, badBlob := range [][]byte{[]byte(`{"plain":"snap"}`), nil} {
		_, err = client.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{
			Workspace: "ws-1", CoversSeq: 1, Blob: badBlob,
		})
		if !errors.Is(err, syncrpc.ErrUnsealedData) {
			t.Fatalf("unsealed PutSnapshot err = %v, want ErrUnsealedData", err)
		}
	}
	snap, err := client.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: "ws-1"})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Found {
		t.Fatal("unsealed PutSnapshot was stored")
	}
}

func TestSyncRPCAuthMatrixAndTenantIsolation(t *testing.T) {
	cfg := Config{
		Billing:    true,
		SessionKey: "0123456789abcdef0123456789abcdef",
	}
	_, srv, st, _ := newWireTestServer(t, cfg)
	now := time.Now().UTC()

	for _, u := range []User{
		{ID: "u-active", Provider: "test", Subject: "active", CreatedAt: now},
		{ID: "u-other", Provider: "test", Subject: "other", CreatedAt: now},
		{ID: "u-deleted", Provider: "test", Subject: "deleted", CreatedAt: now},
		{ID: "u-suspended", Provider: "test", Subject: "suspended", CreatedAt: now},
		{ID: "u-viewer", Provider: "test", Subject: "viewer", CreatedAt: now},
		{ID: "u-unpaid", Provider: "test", Subject: "unpaid", CreatedAt: now},
	} {
		if err := st.UpsertUser(u); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"u-active", "u-other", "u-viewer", "u-suspended"} {
		if err := st.PutSubscription(Subscription{
			UserID:               id,
			Provider:             "stripe",
			ProviderCustomer:     "cus-" + id,
			ProviderSubscription: "sub-" + id,
			Plan:                 "cloud",
			Status:               "active",
			CurrentPeriodEnd:     now.Add(24 * time.Hour),
			UpdatedAt:            now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetUserRole("u-viewer", RoleViewer); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserSuspended("u-suspended", true, now); err != nil {
		t.Fatal(err)
	}
	deletedTok := mintTestSession(t, cfg, "u-deleted", time.Minute)
	if ok, err := st.DeleteAccount("u-deleted"); err != nil || !ok {
		t.Fatalf("DeleteAccount = (%v, %v)", ok, err)
	}

	callAll := func(token string) [4]error {
		c := syncrpc.NewClient(srv.URL, func() string { return token })
		ctx := context.Background()
		_, e0 := c.AppendChanges(ctx, backendrpc.AppendChangesRequest{
			Workspace: "ws",
			Changes:   []backendrpc.BlobChange{{ChangeID: "c1", DeviceID: "d1", Blob: sealedBlob(t, "x")}},
		})
		_, e1 := c.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "ws"})
		_, e2 := c.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{Workspace: "ws", CoversSeq: 1, Blob: sealedBlob(t, "s")})
		_, e3 := c.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: "ws"})
		return [4]error{e0, e1, e2, e3}
	}

	cases := []struct {
		name  string
		token string
		want  [4]error
	}{
		{"no token", "", [4]error{syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated}},
		{"bad token", "not-a-valid-token", [4]error{syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated}},
		{"expired session", mintTestSession(t, cfg, "u-active", -time.Minute), [4]error{syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated}},
		{"deleted account", deletedTok, [4]error{syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated}},
		{"suspended account", mintTestSession(t, cfg, "u-suspended", time.Minute), [4]error{syncrpc.ErrForbidden, syncrpc.ErrForbidden, syncrpc.ErrForbidden, syncrpc.ErrForbidden}},
		{"not entitled", mintTestSession(t, cfg, "u-unpaid", time.Minute), [4]error{syncrpc.ErrForbidden, syncrpc.ErrForbidden, syncrpc.ErrForbidden, syncrpc.ErrForbidden}},
		{"viewer read-only", mintTestSession(t, cfg, "u-viewer", time.Minute), [4]error{syncrpc.ErrForbidden, nil, syncrpc.ErrForbidden, nil}},
	}
	names := [4]string{"AppendChanges", "ListChanges", "PutSnapshot", "GetSnapshot"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := callAll(tc.token)
			for i := range 4 {
				if tc.want[i] == nil {
					if got[i] != nil {
						t.Errorf("%s err = %v, want nil", names[i], got[i])
					}
					continue
				}
				if !errors.Is(got[i], tc.want[i]) {
					t.Errorf("%s err = %v, want errors.Is(%v)", names[i], got[i], tc.want[i])
				}
			}
		})
	}

	// Tenant isolation: u-active writes, u-other sees nothing.
	activeClient := syncrpc.NewClient(srv.URL, func() string { return mintTestSession(t, cfg, "u-active", time.Minute) })
	otherClient := syncrpc.NewClient(srv.URL, func() string { return mintTestSession(t, cfg, "u-other", time.Minute) })
	ctx := context.Background()
	if _, err := activeClient.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "shared-name",
		Changes:   []backendrpc.BlobChange{{ChangeID: "a1", DeviceID: "d1", Blob: sealedBlob(t, "alice-secret")}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := activeClient.PutSnapshot(ctx, backendrpc.PutSnapshotRequest{
		Workspace: "shared-name", CoversSeq: 1, Blob: sealedBlob(t, "alice-snap"),
	}); err != nil {
		t.Fatal(err)
	}
	listOther, err := otherClient.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: "shared-name"})
	if err != nil || listOther.Head != 0 || len(listOther.Changes) != 0 {
		t.Fatalf("tenant leak in ListChanges: head=%d len=%d err=%v", listOther.Head, len(listOther.Changes), err)
	}
	snapOther, err := otherClient.GetSnapshot(ctx, backendrpc.GetSnapshotRequest{Workspace: "shared-name"})
	if err != nil || snapOther.Found {
		t.Fatalf("tenant leak in GetSnapshot: found=%v err=%v", snapOther.Found, err)
	}
}

func TestTokenAuthenticatorUnavailableWhenStoreClosed(t *testing.T) {
	cfg := Config{Token: "auth-store-down-token", SessionKey: "0123456789abcdef0123456789abcdef"}
	_, srv, st, _ := newWireTestServer(t, cfg)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	_, err := client.ListChanges(context.Background(), backendrpc.ListChangesRequest{Workspace: "ws"})
	if !errors.Is(err, syncrpc.ErrUnavailable) {
		t.Fatalf("closed store err = %v, want ErrUnavailable", err)
	}
	// Verify authenticator directly also returns Unavailable (not Allow).
	cred, cErr := identity.NewCredential(http.Header{"Authorization": {"Bearer " + cfg.Token}})
	if cErr != nil {
		t.Fatal(cErr)
	}
	_, outcome := (tokenAuthenticator{cfg: cfg, store: st}).Authenticate(context.Background(), cred, wireAuthAudience)
	var httpErr interface{ HTTPStatus() int }
	if !errors.As(outcome.Err(), &httpErr) || httpErr.HTTPStatus() != http.StatusServiceUnavailable {
		t.Fatalf("authenticator outcome err = %v, want 503 Unavailable", outcome.Err())
	}
}
