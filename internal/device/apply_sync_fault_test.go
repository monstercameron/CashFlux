// SPDX-License-Identifier: MIT

package device_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

type applySyncMutatingDrawer struct {
	mu     sync.Mutex
	values map[string]string
	onSet  func(values map[string]string) error
}

func (d *applySyncMutatingDrawer) Get(name string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.values[name], nil
}

func (d *applySyncMutatingDrawer) Set(values map[string]string) error {
	d.mu.Lock()
	hook := d.onSet
	d.mu.Unlock()
	if hook != nil {
		if err := hook(values); err != nil {
			return err
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, v := range values {
		if v == "" {
			delete(d.values, k)
		} else {
			d.values[k] = v
		}
	}
	return nil
}

// Review-4 C: If a household change commits concurrently while ApplySync is inside
// Drawer.Set and Drawer.Set then fails, ApplySync must NOT wipe that concurrent change
// out of memory, and the next Save must persist it and hand it to KeepUnsent so it is sent.
func TestApplySyncDrawerMutatesAndFailsKeepsInMemoryChangeForNextSave(t *testing.T) {
	ctx := t.Context()

	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(domain.Account{
		ID: "acc-base", Name: "Base", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(10000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}

	drawer := &applySyncMutatingDrawer{values: map[string]string{}}
	var (
		recordedMu      sync.Mutex
		recordedChanges []store.RecordChange
		recordedWhole   bool
	)
	dev := device.New(app, device.Options{
		Drawer: drawer,
		KeepUnsent: func(_ string, changes []store.RecordChange, whole bool, values map[string]string) (func(), error) {
			recordedMu.Lock()
			recordedChanges = append(recordedChanges, changes...)
			if whole {
				recordedWhole = true
			}
			recordedMu.Unlock()
			values["test:unsent"] = "recorded"
			return func() {}, nil
		},
	})
	if _, err := dev.Books(ctx); err != nil {
		t.Fatalf("dev.Books: %v", err)
	}
	if _, err := dev.Save(ctx); err != nil {
		t.Fatalf("initial dev.Save: %v", err)
	}
	// Reset recorded unsent tracking before ApplySync.
	recordedMu.Lock()
	recordedChanges = nil
	recordedWhole = false
	recordedMu.Unlock()

	// During ApplySync's Drawer.Set, a concurrent household change commits to app's store,
	// and then Drawer.Set fails.
	drawer.onSet = func(map[string]string) error {
		if err := app.Store().PutAccount(domain.Account{
			ID: "acc-concurrent", Name: "Concurrent During Set", OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
			OpeningBalance: money.New(91000, "USD"),
		}); err != nil {
			t.Errorf("concurrent PutAccount inside Set: %v", err)
		}
		return errors.New("injected drawer write failure")
	}

	err = dev.ApplySync(ctx, "default", nil, func() error {
		return app.PutAccount(domain.Account{
			ID: "acc-remote", Name: "Remote Incoming", OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
			OpeningBalance: money.New(25000, "USD"),
		})
	})
	if err == nil {
		t.Fatal("ApplySync succeeded despite Drawer.Set failure")
	}

	// Clear drawer fault. The concurrent change MUST still be in memory.
	drawer.onSet = nil
	foundInMem := false
	for _, a := range app.Accounts() {
		if a.ID == "acc-concurrent" && a.OpeningBalance.Amount == 91000 {
			foundInMem = true
		}
	}
	if !foundInMem {
		t.Fatalf("ApplySync rollback wiped concurrent in-memory change acc-concurrent: accounts=%+v (Review-4 C)", app.Accounts())
	}

	// The next Save MUST persist acc-concurrent to the drawer AND hand it to KeepUnsent.
	wrote, err := dev.Save(ctx)
	if err != nil {
		t.Fatalf("next Save after failed ApplySync: %v (Review-4 C)", err)
	}
	if !wrote {
		t.Fatal("next Save reported wrote=false and skipped acc-concurrent (Review-4 C)")
	}

	raw, _ := drawer.Get("cashflux:dataset")
	ds, err := store.Import([]byte(raw))
	if err != nil {
		t.Fatalf("import saved dataset: %v", err)
	}
	foundOnDisk := false
	for _, a := range ds.Accounts {
		if a.ID == "acc-concurrent" && a.OpeningBalance.Amount == 91000 {
			foundOnDisk = true
		}
	}
	if !foundOnDisk {
		t.Fatalf("next Save did not persist acc-concurrent to drawer: %+v (Review-4 C)", ds.Accounts)
	}

	recordedMu.Lock()
	sawConcurrent := recordedWhole
	for _, ch := range recordedChanges {
		if ch.ID == "acc-concurrent" {
			sawConcurrent = true
		}
	}
	recordedMu.Unlock()
	if !sawConcurrent {
		t.Fatalf("next Save did not pass acc-concurrent to KeepUnsent: whole=%v changes=%+v (Review-4 C)", recordedWhole, recordedChanges)
	}
}
