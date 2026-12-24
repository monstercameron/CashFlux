// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// jsonConflictStateStore wraps memStateStore and round-trips StoredConflict through
// json.Marshal / json.Unmarshal, matching real drawer/browser state stores that compact
// json.RawMessage fields (stripping store.Export indentation).
type jsonConflictStateStore struct {
	*memStateStore
	rawConflict map[conflictcheckpoint.Scope][]byte
}

func newJSONConflictStateStore() *jsonConflictStateStore {
	return &jsonConflictStateStore{
		memStateStore: newMemStateStore(),
		rawConflict:   map[conflictcheckpoint.Scope][]byte{},
	}
}

func (s *jsonConflictStateStore) SaveConflict(c StoredConflict) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	s.rawConflict[c.Checkpoint.Scope] = raw
	return nil
}

func (s *jsonConflictStateStore) LoadConflict(scope conflictcheckpoint.Scope) (*StoredConflict, error) {
	raw, ok := s.rawConflict[scope]
	if !ok {
		return nil, nil
	}
	var c StoredConflict
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *jsonConflictStateStore) ClearConflict(scope conflictcheckpoint.Scope) error {
	delete(s.rawConflict, scope)
	return nil
}

// TestResolveMergeAcrossJSONStateStore proves #899:
// When a state store round-trips StoredConflict through JSON (compacting indented LocalJSON),
// ResolveMerge succeeds for both PreferLocal and PreferServer without any local edit,
// still refuses with ErrConflictCopyOutdated after a real local edit, and still refuses
// when a stored copy is invalid JSON.
func TestResolveMergeAcrossJSONStateStore(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 19, 0, 0, 0, time.UTC)

	setupConflict := func(t *testing.T) (*Engine, *sqliteLocalAdapter, *jsonConflictStateStore, conflictcheckpoint.Scope) {
		t.Helper()
		scope := conflictcheckpoint.Scope{ServerID: "srv-1", AccountID: "acct-1", WorkspaceID: "ws-merge"}
		srv := newMemBlobSyncServer()
		state := newJSONConflictStateStore()
		local := newSQLiteLocalAdapter(t)
		seedHousehold(t, local.db)

		// Build a distinct server copy with an overlapping edit to acc-1 and a server-only account.
		serverDB, err := store.NewMemory()
		if err != nil {
			t.Fatal(err)
		}
		defer serverDB.Close()
		seedHousehold(t, serverDB)
		if err := serverDB.PutAccount(domain.Account{
			ID: "acc-1", Name: "Server Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(50000, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		if err := serverDB.PutAccount(domain.Account{
			ID: "acc-server", Name: "Server Savings", Class: domain.ClassAsset, Type: domain.TypeSavings,
			Currency: "USD", OpeningBalance: money.New(25000, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		serverJSON, err := exportJSONFromStore(serverDB)
		if err != nil {
			t.Fatal(err)
		}

		// Local copy has an overlapping edit to acc-1 and a local-only account.
		if err := local.db.PutAccount(domain.Account{
			ID: "acc-1", Name: "Local Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(77700, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		if err := local.db.PutAccount(domain.Account{
			ID: "acc-local", Name: "Local Savings", Class: domain.ClassAsset, Type: domain.TypeSavings,
			Currency: "USD", OpeningBalance: money.New(15000, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		localJSON, err := local.ExportRedactedJSON()
		if err != nil {
			t.Fatal(err)
		}

		if err := state.SaveConflict(StoredConflict{
			Checkpoint: conflictcheckpoint.Checkpoint{
				ID:    "cp-json-merge",
				Scope: scope,
				State: conflictcheckpoint.StateKept,
			},
			LocalJSON:     localJSON,
			ServerJSON:    serverJSON,
			CollidingKeys: []RecordKey{{Table: "accounts", ID: "acc-1"}},
		}); err != nil {
			t.Fatal(err)
		}

		eng, err := New(Config{
			Scope:    scope,
			DeviceID: "dev-merge",
			Now:      func() time.Time { return now },
		}, srv, &fakeCipher{}, local, state)
		if err != nil {
			t.Fatal(err)
		}
		return eng, local, state, scope
	}

	for _, tc := range []struct {
		name     string
		prefer   MergePreference
		wantName string
		wantAmt  int64
	}{
		{name: "PreferLocal succeeds without edit", prefer: PreferLocal, wantName: "Local Checking", wantAmt: 77700},
		{name: "PreferServer succeeds without edit", prefer: PreferServer, wantName: "Server Checking", wantAmt: 50000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eng, local, _, _ := setupConflict(t)
			if _, err := eng.ResolveMerge(ctx, tc.prefer); err != nil {
				t.Fatalf("ResolveMerge(%v) failed across JSON state store: %v", tc.prefer, err)
			}
			accounts, err := local.db.ListAccounts()
			if err != nil {
				t.Fatal(err)
			}
			byID := map[string]domain.Account{}
			for _, a := range accounts {
				byID[a.ID] = a
			}
			if got := byID["acc-1"]; got.Name != tc.wantName || got.OpeningBalance.Amount != tc.wantAmt {
				t.Fatalf("merged acc-1 = (%q, %d), want (%q, %d)", got.Name, got.OpeningBalance.Amount, tc.wantName, tc.wantAmt)
			}
			if _, ok := byID["acc-local"]; !ok {
				t.Fatal("merged dataset lost acc-local")
			}
			if _, ok := byID["acc-server"]; !ok {
				t.Fatal("merged dataset lost acc-server")
			}
		})
	}

	t.Run("real edit after conflict is still refused", func(t *testing.T) {
		eng, local, _, _ := setupConflict(t)
		if err := local.db.PutAccount(domain.Account{
			ID: "acc-late", Name: "Edited After Conflict", Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(99900, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := eng.ResolveMerge(ctx, PreferLocal); !errors.Is(err, ErrConflictCopyOutdated) {
			t.Fatalf("ResolveMerge after real edit = %v, want ErrConflictCopyOutdated", err)
		}
	})

	t.Run("invalid JSON copy is still refused", func(t *testing.T) {
		eng, _, state, scope := setupConflict(t)
		// Bypass SaveConflict to inject non-JSON directly into the in-memory fallback.
		mem := newMemStateStore()
		c, err := state.LoadConflict(scope)
		if err != nil || c == nil {
			t.Fatalf("LoadConflict: (%+v, %v)", c, err)
		}
		c.LocalJSON = []byte("{not-valid-json")
		if err := mem.SaveConflict(*c); err != nil {
			t.Fatal(err)
		}
		eng.state = mem
		if _, err := eng.ResolveMerge(ctx, PreferLocal); !errors.Is(err, ErrConflictCopyOutdated) {
			t.Fatalf("ResolveMerge with invalid JSON = %v, want ErrConflictCopyOutdated", err)
		}
	})
}
