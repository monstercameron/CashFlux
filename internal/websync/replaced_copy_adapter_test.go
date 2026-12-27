// SPDX-License-Identifier: MIT

package websync

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

type memReplacedDrawer struct {
	values map[string]string
	fail   bool
}

func (m *memReplacedDrawer) Get(name string) (string, error) { return m.values[name], nil }

func (m *memReplacedDrawer) Set(values map[string]string) error {
	if m.fail {
		return errors.New("storage full")
	}
	for k, v := range values {
		if v == "" {
			delete(m.values, k)
			continue
		}
		m.values[k] = v
	}
	return nil
}

func TestLocalAdapterApplyRemoteSnapshotTracksReplaced(t *testing.T) {
	ctx := context.Background()
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Store().Close() })

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return now })

	if err := app.PutAccount(domain.Account{
		ID: "acc-1", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	olderJSON, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}

	if err := app.PutAccount(domain.Account{
		ID: "acc-2", Name: "Sent Edit", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(2000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	withEditJSON, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}

	drawer := &memReplacedDrawer{values: map[string]string{}}
	dev := device.New(app, device.Options{Drawer: drawer})
	if _, err := dev.Save(ctx); err != nil {
		t.Fatal(err)
	}

	s := New(Options{
		App:       app,
		Drawer:    drawer,
		Copies:    dev,
		Household: dev,
		Now:       func() time.Time { return now },
	})
	t.Cleanup(s.Close)

	adapter := localAdapter{
		s:      s,
		bookID: "default",
		scope:  conflictcheckpoint.Scope{ServerID: "srv", AccountID: "acct", WorkspaceID: "default"},
	}

	// Normal whole copy that adds a record removes nothing -> no extra copy, lastReplaced stays 0.
	additiveDS, err := store.Import(withEditJSON)
	if err != nil {
		t.Fatal(err)
	}
	additiveDS.Accounts = append(additiveDS.Accounts, domain.Account{
		ID: "acc-3", Name: "Other Device", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(300, "USD"),
	})
	additiveJSON, err := store.Export(additiveDS)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.ApplyRemoteSnapshot(additiveJSON); err != nil {
		t.Fatalf("additive snapshot: %v", err)
	}
	if s.lastReplaced != 0 {
		t.Fatalf("lastReplaced after additive snapshot = %d, want 0", s.lastReplaced)
	}
	if safety, err := dev.Safety(ctx); err != nil || len(safety.Copies) != 0 {
		t.Fatalf("copies after additive snapshot = (%+v, %v), want 0", safety.Copies, err)
	}

	// Failing drawer refuses the older snapshot completely.
	drawer.fail = true
	if err := adapter.ApplyRemoteSnapshot(olderJSON); err == nil {
		t.Fatal("expected failure when drawer rejects atomic write")
	}
	drawer.fail = false
	if s.lastReplaced != 0 {
		t.Fatalf("lastReplaced after failed snapshot = %d, want 0", s.lastReplaced)
	}

	// Older whole copy removes acc-2, its balance snapshot, and acc-3 -> saves CopyReplaced and sets lastReplaced = 3.
	if err := adapter.ApplyRemoteSnapshot(olderJSON); err != nil {
		t.Fatalf("older snapshot: %v", err)
	}
	if s.lastReplaced != 3 {
		t.Fatalf("lastReplaced after older snapshot = %d, want 3", s.lastReplaced)
	}
	safety, err := dev.Safety(ctx)
	if err != nil || len(safety.Copies) != 1 || safety.Copies[0].Why != settings.CopyReplaced || safety.Copies[0].Count != 3 {
		t.Fatalf("copies after older snapshot = (%+v, %v), want 1 CopyReplaced(Count=3)", safety.Copies, err)
	}
}

func TestDroppedBySnapshotIgnoresTimestampOnlyPaidListDiff(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	mkDS := func(entryID, paidJSON string, at time.Time) []byte {
		t.Helper()
		rawVal, _ := json.Marshal(paidJSON)
		ds := store.Dataset{
			KV: map[string]string{
				bills.PaidKey: paidJSON,
			},
			AuditEntries: []auditlog.Entry{
				{
					ID:      entryID,
					At:      at,
					Command: "recurring.pay",
					Action:  "added",
					Changes: auditlog.Changes{
						{Table: "transactions", ID: "tx-r0", After: "h-tx"},
						{
							Table:  "appkv",
							ID:     bills.PaidKey,
							Before: "h-empty",
							After:  "h-" + entryID,
							Fields: []auditlog.FieldValues{{Key: "", Before: json.RawMessage(`"{}"`), After: rawVal}},
						},
					},
				},
			},
		}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	beforeRaw := mkDS("pay-local", `{"recurring:r0|2026-12-28":1798374237}`, now)
	afterRaw := mkDS("pay-server", `{"recurring:r0|2026-12-28":1798374238}`, now.Add(time.Second))

	dropped, _ := droppedBySnapshot(beforeRaw, afterRaw, now.Add(2*time.Second))
	if len(dropped) != 0 {
		t.Fatalf("timestamp-only paid-list difference falsely reported as dropped: %+v", dropped)
	}
}
