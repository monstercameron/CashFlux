// SPDX-License-Identifier: MIT

package device_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

type syncTestDrawer struct {
	mu      sync.Mutex
	values  map[string]string
	failSet error
	batches []map[string]string
}

func newSyncTestDrawer() *syncTestDrawer {
	return &syncTestDrawer{values: map[string]string{}}
}

func (d *syncTestDrawer) Get(name string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.values[name], nil
}

func (d *syncTestDrawer) Set(values map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failSet != nil {
		return d.failSet
	}
	snap := make(map[string]string, len(values))
	for k, v := range values {
		snap[k] = v
		if v == "" {
			delete(d.values, k)
		} else {
			d.values[k] = v
		}
	}
	d.batches = append(d.batches, snap)
	return nil
}

func TestKeepSyncCopiesStoresLocalAndServerSeparately(t *testing.T) {
	ctx := t.Context()

	localApp, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := localApp.PutAccount(domain.Account{
		ID: "acc-1", Name: "Local Checking", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(11100, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	localJSON, err := localApp.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}

	serverApp, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := serverApp.PutAccount(domain.Account{
		ID: "acc-1", Name: "Server Checking", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(22200, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	serverJSON, err := serverApp.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}

	dev := device.New(localApp, device.Options{})
	if err := dev.KeepSyncCopies(ctx, localJSON, serverJSON); err != nil {
		t.Fatalf("KeepSyncCopies: %v", err)
	}

	safety, err := dev.Safety(ctx)
	if err != nil {
		t.Fatalf("Safety: %v", err)
	}
	if len(safety.Copies) != 2 {
		t.Fatalf("copies count = %d, want 2", len(safety.Copies))
	}

	var gotLocal, gotServer string
	for _, c := range safety.Copies {
		f, err := dev.CopyFile(ctx, c.ID)
		if err != nil {
			t.Fatalf("CopyFile(%s): %v", c.ID, err)
		}
		ds, err := store.Import(f.Data)
		if err != nil {
			t.Fatalf("store.Import(%s): %v", c.Why, err)
		}
		if len(ds.Accounts) != 1 {
			t.Fatalf("copy %s accounts = %d, want 1", c.Why, len(ds.Accounts))
		}
		switch c.Why {
		case settings.CopyConflict:
			gotLocal = ds.Accounts[0].Name
		case settings.CopyServer:
			gotServer = ds.Accounts[0].Name
		}
	}
	if gotLocal != "Local Checking" {
		t.Fatalf("CopyConflict account = %q, want Local Checking", gotLocal)
	}
	if gotServer != "Server Checking" {
		t.Fatalf("CopyServer account = %q, want Server Checking", gotServer)
	}

	if err := dev.KeepSyncCopies(ctx, localJSON, []byte("{not-json")); err == nil {
		t.Fatal("expected error for unreadable serverJSON")
	}
}

func TestIsBareInspectsAllDatasetTables(t *testing.T) {
	if !device.IsBare(store.EmptyDataset()) {
		t.Fatal("empty dataset reported as non-bare")
	}
	withTask := store.EmptyDataset()
	withTask.Tasks = []domain.Task{{ID: "t-1", Title: "Pay taxes", Status: domain.StatusOpen, Priority: domain.PriorityMedium}}
	if device.IsBare(withTask) {
		t.Fatal("dataset with a task reported as bare")
	}
}

func TestSaveWritesUnsentAtomicallyAndApplySyncGuardsBookAndDisk(t *testing.T) {
	ctx := t.Context()
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	drawer := newSyncTestDrawer()
	var keptBook string
	var keptChanges int
	var released bool
	dev := device.New(app, device.Options{
		Drawer: drawer,
		KeepUnsent: func(bookID string, changes []store.RecordChange, _ bool, values map[string]string) (func(), error) {
			keptBook = bookID
			keptChanges = len(changes)
			values["test:unsent"] = "batch-1"
			return func() { released = true }, nil
		},
	})
	if _, err := dev.Books(ctx); err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(domain.Account{
		ID: "acc-1", Name: "Checking", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(10000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	saved, err := dev.Save(ctx)
	if err != nil || !saved {
		t.Fatalf("Save = (%v, %v), want (true, nil)", saved, err)
	}
	if keptBook != "default" || keptChanges == 0 || !released {
		t.Fatalf("KeepUnsent state = (book=%q, changes=%d, released=%v)", keptBook, keptChanges, released)
	}
	lastBatch := drawer.batches[len(drawer.batches)-1]
	if lastBatch["cashflux:dataset"] == "" || lastBatch["test:unsent"] != "batch-1" {
		t.Fatalf("dataset and unsent were not written in one atomic Set: %v", lastBatch)
	}

	// ExportForSync refuses when another book is expected.
	if _, err := dev.ExportForSync("other-book"); !errors.Is(err, device.ErrBookChanged) {
		t.Fatalf("ExportForSync wrong book = %v, want ErrBookChanged", err)
	}

	// ApplySync refuses when checkWaiting is true.
	if err := dev.ApplySync(ctx, "default", func() bool { return true }, func() error {
		t.Fatal("apply called while waiting")
		return nil
	}); !errors.Is(err, device.ErrUnsaved) {
		t.Fatalf("ApplySync while waiting = %v, want ErrUnsaved", err)
	}

	// ApplySync rolls back in-memory app state if writing to disk fails.
	drawer.failSet = errors.New("disk error")
	err = dev.ApplySync(ctx, "default", nil, func() error {
		return app.PutAccount(domain.Account{
			ID: "acc-remote", Name: "Remote", OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
			OpeningBalance: money.New(99900, "USD"),
		})
	})
	drawer.failSet = nil
	if err == nil {
		t.Fatal("ApplySync succeeded despite drawer write error")
	}
	if len(app.Accounts()) != 1 {
		t.Fatalf("ApplySync did not roll back in-memory change after disk failure: %+v", app.Accounts())
	}

	// ApplySync succeeds when disk works and persists the remote account.
	if err := dev.ApplySync(ctx, "default", nil, func() error {
		return app.PutAccount(domain.Account{
			ID: "acc-remote", Name: "Remote", OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
			OpeningBalance: money.New(99900, "USD"),
		})
	}); err != nil {
		t.Fatalf("ApplySync: %v", err)
	}
	if len(app.Accounts()) != 2 {
		t.Fatalf("ApplySync did not keep remote account: %+v", app.Accounts())
	}
}

func TestS3SwitchAndEnterReturnKeepUnsentErrors(t *testing.T) {
	ctx := t.Context()
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	drawer := newSyncTestDrawer()
	var failKeep error
	dev := device.New(app, device.Options{
		Drawer: drawer,
		KeepUnsent: func(bookID string, changes []store.RecordChange, whole bool, values map[string]string) (func(), error) {
			if failKeep != nil {
				return func() {}, failKeep
			}
			return func() {}, nil
		},
	})
	if _, err := dev.Books(ctx); err != nil {
		t.Fatal(err)
	}
	if err := dev.AddBook(ctx, "book-2", "Second"); err != nil {
		t.Fatal(err)
	}
	if err := dev.OpenBook(ctx, "default"); err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(domain.Account{
		ID: "acc-unsaved", Name: "Unsaved", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(5000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}

	// Failing KeepUnsent must refuse Save AND OpenBook without losing the unsaved account.
	failKeep = errors.New("sync state unreadable")
	if _, err := dev.Save(ctx); err == nil {
		t.Fatal("Save succeeded despite KeepUnsent error (S1d)")
	}
	if err := dev.OpenBook(ctx, "book-2"); err == nil {
		t.Fatal("OpenBook succeeded despite KeepUnsent error (S3)")
	}
	if len(app.Accounts()) != 1 || app.Accounts()[0].ID != "acc-unsaved" {
		t.Fatalf("failed OpenBook altered active household: %+v", app.Accounts())
	}

	// Recovery once error clears succeeds cleanly.
	failKeep = nil
	if err := dev.OpenBook(ctx, "book-2"); err != nil {
		t.Fatalf("recovery OpenBook: %v", err)
	}
}

func TestKeepDailySyncCopyKeepsAtMostOnePerDayAndSkipsBare(t *testing.T) {
	ctx := t.Context()
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return now })
	drawer := newSyncTestDrawer()
	dev := device.New(app, device.Options{Drawer: drawer})

	bareJSON, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := dev.KeepDailySyncCopy(ctx, bareJSON); err != nil {
		t.Fatalf("KeepDailySyncCopy bare: %v", err)
	}
	if safety, err := dev.Safety(ctx); err != nil || len(safety.Copies) != 0 {
		t.Fatalf("bare household created a daily copy: (%+v, %v)", safety.Copies, err)
	}

	if err := app.PutAccount(domain.Account{
		ID: "acc-1", Name: "Checking", OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(10000, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	day1JSON, err := app.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := dev.KeepDailySyncCopy(ctx, day1JSON); err != nil {
		t.Fatalf("KeepDailySyncCopy day 1 first: %v", err)
	}
	// Second combination later the same day must not add another copy.
	now = now.Add(3 * time.Hour)
	if err := dev.KeepDailySyncCopy(ctx, day1JSON); err != nil {
		t.Fatalf("KeepDailySyncCopy day 1 second: %v", err)
	}
	safety, err := dev.Safety(ctx)
	if err != nil || len(safety.Copies) != 1 || safety.Copies[0].Why != settings.CopySync {
		t.Fatalf("after day 1 copies = (%+v, %v), want 1 CopySync", safety.Copies, err)
	}

	// Next day keeps a new daily copy.
	now = now.Add(24 * time.Hour)
	if err := dev.KeepDailySyncCopy(ctx, day1JSON); err != nil {
		t.Fatalf("KeepDailySyncCopy day 2: %v", err)
	}
	safety, err = dev.Safety(ctx)
	if err != nil || len(safety.Copies) != 2 {
		t.Fatalf("after day 2 copies = (%+v, %v), want 2", safety.Copies, err)
	}

	// Unreadable snapshot fails cleanly.
	if err := dev.KeepDailySyncCopy(ctx, []byte("{bad")); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestKeepSyncCopiesNeverRemovesOtherHouseholdOrDistinctConflictCopies(t *testing.T) {
	ctx := t.Context()
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	app.SetClock(func() time.Time { return now })
	drawer := newSyncTestDrawer()
	dev := device.New(app, device.Options{Drawer: drawer})

	makeJSON := func(accName string) []byte {
		t.Helper()
		a, err := appstate.New(nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.PutAccount(domain.Account{
			ID: "acc-1", Name: accName, OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
			OpeningBalance: money.New(10000, "USD"),
		}); err != nil {
			t.Fatal(err)
		}
		raw, err := a.ExportJSON()
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	homeLocal := makeJSON("Home Local")
	homeServer1 := makeJSON("Home Server 1")
	homeServer2 := makeJSON("Home Server 2")
	secondLocal := makeJSON("Second Local")
	secondServer := makeJSON("Second Server")

	// Household 1 saves a daily copy + conflict 1 pair.
	if err := dev.KeepDailySyncCopy(ctx, homeLocal); err != nil {
		t.Fatal(err)
	}
	if err := dev.KeepSyncConflictCopies(ctx, "conf-1", homeLocal, homeServer1); err != nil {
		t.Fatal(err)
	}
	// Repeated try of conflict 1 replaces only conflict 1 in place; daily copy stays.
	now = now.Add(time.Minute)
	if err := dev.KeepSyncConflictCopies(ctx, "conf-1", homeLocal, homeServer1); err != nil {
		t.Fatal(err)
	}
	// Distinct conflict 2 in household 1 keeps conflict 1's pair as well (total 5 in household 1).
	now = now.Add(time.Minute)
	if err := dev.KeepSyncConflictCopies(ctx, "conf-2", homeLocal, homeServer2); err != nil {
		t.Fatal(err)
	}
	// Add and switch to household 2; create 6 copies there (exceeding MaxEntries on its own).
	if err := dev.AddBook(ctx, "second", "Second"); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		now = now.Add(time.Minute)
		if err := dev.KeepSyncConflictCopies(ctx, "sec-"+string(rune('a'+i)), secondLocal, secondServer); err != nil {
			t.Fatal(err)
		}
	}

	safety, err := dev.Safety(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byBook := map[string]int{}
	for _, c := range safety.Copies {
		byBook[c.Workspace]++
	}
	if byBook["Household"] != 5 {
		t.Fatalf("household 1 copies = %d (all: %+v), want 5 (untouched by household 2)", byBook["Household"], byBook)
	}
	if byBook["Second"] != 5 {
		t.Fatalf("household 2 copies = %d (all: %+v), want 5 (capped within household 2)", byBook["Second"], byBook)
	}
}
