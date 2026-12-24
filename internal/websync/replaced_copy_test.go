// SPDX-License-Identifier: MIT

package websync_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/checkpoint"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/websync"
)

type flakyDrawer struct {
	values map[string]string
	fail   bool
}

func (f *flakyDrawer) Get(name string) (string, error) {
	return f.values[name], nil
}

func (f *flakyDrawer) Set(values map[string]string) error {
	if f.fail {
		return errors.New("drawer full")
	}
	for k, v := range values {
		if v == "" {
			delete(f.values, k)
			continue
		}
		f.values[k] = v
	}
	return nil
}

func TestOlderWholeCopySavesReplacedCopyAtomicallyAndRespectsCap(t *testing.T) {
	ctx := context.Background()
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Store().Close() })

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return now })

	if err := app.PutAccount(domain.Account{
		ID: "acc-base", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(1000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	olderDS, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}

	// Device A adds an edit (later sent, so outbox is clean).
	if err := app.PutAccount(domain.Account{
		ID: "acc-sent", Name: "Already Sent", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(2000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	withSentDS, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}

	drawer := &flakyDrawer{values: map[string]string{}}
	dev := device.New(app, device.Options{Drawer: drawer})
	if _, err := dev.Save(ctx); err != nil {
		t.Fatal(err)
	}
	// Seed today's daily sync copy to prove the replaced copy is kept even when today's copy exists.
	if err := dev.KeepDailySyncCopy(ctx, withSentDS); err != nil {
		t.Fatal(err)
	}

	// 1. A normal whole copy that removes nothing creates no extra copy.
	additiveDS, err := store.Import(withSentDS)
	if err != nil {
		t.Fatal(err)
	}
	additiveDS.Accounts = append(additiveDS.Accounts, domain.Account{
		ID: "acc-extra", Name: "From Other Device", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(300, "USD"),
	})
	additiveJSON, err := store.Export(additiveDS)
	if err != nil {
		t.Fatal(err)
	}
	replaced, err := dev.ApplySyncSnapshotAt(ctx, "default", nil, additiveJSON, func(base uint64) (uint64, error) {
		return app.ImportJSONWithBlobsAt(additiveJSON, base)
	})
	if err != nil || replaced != 0 {
		t.Fatalf("additive ApplySyncSnapshotAt = (%d, %v), want (0, nil)", replaced, err)
	}
	safety, err := dev.Safety(ctx)
	if err != nil || len(safety.Copies) != 1 || safety.Copies[0].Why != settings.CopySync {
		t.Fatalf("after additive snapshot copies = (%+v, %v), want only 1 CopySync", safety.Copies, err)
	}

	// 2. If the copy cannot be kept atomically, nothing is accepted.
	drawer.fail = true
	_, err = dev.ApplySyncSnapshotAt(ctx, "default", nil, olderDS, func(base uint64) (uint64, error) {
		return app.ImportJSONWithBlobsAt(olderDS, base)
	})
	if err == nil {
		t.Fatal("expected error when drawer fails")
	}
	drawer.fail = false
	hasAcc := func(id string) bool {
		for _, a := range app.Accounts() {
			if a.ID == id {
				return true
			}
		}
		return false
	}
	if !hasAcc("acc-sent") || !hasAcc("acc-extra") {
		t.Fatal("failed atomic snapshot apply did not keep existing local records")
	}
	safety, err = dev.Safety(ctx)
	if err != nil || len(safety.Copies) != 1 {
		t.Fatalf("failed atomic snapshot apply changed copies: (%+v, %v)", safety.Copies, err)
	}

	// 3. Exact rollout case: older whole copy removes acc-sent, its balance snapshot, and acc-extra,
	//    keeping a CopyReplaced copy even though today's CopySync copy already exists.
	replaced, err = dev.ApplySyncSnapshotAt(ctx, "default", nil, olderDS, func(base uint64) (uint64, error) {
		return app.ImportJSONWithBlobsAt(olderDS, base)
	})
	if err != nil || replaced != 3 {
		t.Fatalf("older ApplySyncSnapshotAt = (%d, %v), want (3, nil)", replaced, err)
	}
	safety, err = dev.Safety(ctx)
	if err != nil || len(safety.Copies) != 2 {
		t.Fatalf("after older snapshot copies = (%+v, %v), want 2", safety.Copies, err)
	}
	if safety.Copies[0].Why != settings.CopyReplaced || safety.Copies[0].Count != 3 {
		t.Fatalf("newest copy = %+v, want CopyReplaced with Count=3", safety.Copies[0])
	}

	// 4. Cap at checkpoint.MaxEntries (5 newest non-repair copies).
	for i := range checkpoint.MaxEntries + 1 {
		now = now.Add(time.Minute)
		if err := app.PutAccount(domain.Account{
			ID: "acc-cap-" + string(rune('a'+i)), Name: "Temp", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(100, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := dev.Save(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := dev.ApplySyncSnapshotAt(ctx, "default", nil, olderDS, func(base uint64) (uint64, error) {
			return app.ImportJSONWithBlobsAt(olderDS, base)
		}); err != nil {
			t.Fatalf("cap round %d: %v", i, err)
		}
	}
	safety, err = dev.Safety(ctx)
	if err != nil || len(safety.Copies) != checkpoint.MaxEntries {
		t.Fatalf("after cap rounds copies = %d (%v), want %d", len(safety.Copies), err, checkpoint.MaxEntries)
	}
	var _ websync.ReplacedSyncCopyApplier = dev
	var _ websync.ReplacedSyncCopies = dev
}
