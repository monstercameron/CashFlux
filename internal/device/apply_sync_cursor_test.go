// SPDX-License-Identifier: MIT

package device_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func testAcct(id, name string, cents int64) domain.Account {
	return domain.Account{
		ID: id, Name: name, OwnerID: domain.GroupOwnerID,
		Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
		OpeningBalance: money.New(cents, "USD"),
	}
}

// TestApplySyncDoesNotSwallowConcurrentLocalEdit reproduces the permanent sync loss where a local
// edit commits after remote apply finishes and before ApplySync reads the post-apply cursor.
// ApplySync must leave that local edit unsent/pending for the next Save instead of advancing
// savedThrough past it and pruning it from the change journal.
func TestApplySyncDoesNotSwallowConcurrentLocalEdit(t *testing.T) {
	ctx := t.Context()
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(testAcct("acc-base", "Base", 10000)); err != nil {
		t.Fatal(err)
	}

	drawer := &applySyncMutatingDrawer{values: map[string]string{}}
	var recorded []store.RecordChange
	var recordedWhole bool
	dev := device.New(app, device.Options{
		Drawer: drawer,
		KeepUnsent: func(_ string, changes []store.RecordChange, whole bool, values map[string]string) (func(), error) {
			recorded = append(recorded, changes...)
			recordedWhole = recordedWhole || whole
			if whole || len(changes) > 0 {
				values["test:unsent"] = "yes"
			}
			return func() {}, nil
		},
	})
	if _, err := dev.Books(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.Save(ctx); err != nil {
		t.Fatal(err)
	}
	recorded = nil
	recordedWhole = false

	// Commit a local edit right after remote apply writes to SQLite, before ApplySyncAt exports/saves.
	err = dev.ApplySyncAt(ctx, "default", nil, func(base uint64) (uint64, error) {
		after, err := app.SaveChangesOfOthersAt([]store.RecordChange{{
			Table: "accounts",
			ID:    "acc-from-a",
			After: []byte(`{"id":"acc-from-a","name":"From A","ownerId":"household","scope":"shared","currency":"USD","class":"asset","type":"checking","openingBalance":{"amount":25000,"currency":"USD"}}`),
		}}, nil, base)
		if err != nil {
			return 0, err
		}
		if err := app.Store().PutAccount(testAcct("acc-from-b", "From B", 35000)); err != nil {
			return 0, err
		}
		return after, nil
	})
	if err != nil {
		t.Fatalf("ApplySyncAt: %v", err)
	}

	// ApplySyncAt itself must already have recorded acc-from-b in KeepUnsent alongside dataset,
	// AND the next Save must also see acc-from-b (because savedThrough stopped at after).
	if drawer.values["test:unsent"] != "yes" {
		t.Fatalf("ApplySyncAt saved dataset with concurrent acc-from-b without recording KeepUnsent: recorded=%+v whole=%v", recorded, recordedWhole)
	}
	recorded = nil
	recordedWhole = false
	if _, err := dev.Save(ctx); err != nil {
		t.Fatalf("Save after ApplySyncAt: %v", err)
	}
	foundB := recordedWhole
	for _, c := range recorded {
		if c.Table == "accounts" && c.ID == "acc-from-b" {
			foundB = true
		}
	}
	if !foundB {
		t.Fatalf("acc-from-b was swallowed by ApplySyncAt and never passed to KeepUnsent: recorded=%+v whole=%v", recorded, recordedWhole)
	}
}

// TestApplySyncAtConcurrentKernelEditCanStillBeUndone verifies that a kernel command committed
// right after remote apply inside ApplySyncAt can still be undone exactly afterwards.
func TestApplySyncAtConcurrentKernelEditCanStillBeUndone(t *testing.T) {
	ctx := t.Context()
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(app, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutAccount(testAcct("acc-base", "Base", 10000)); err != nil {
		t.Fatal(err)
	}
	drawer := &applySyncMutatingDrawer{values: map[string]string{}}
	dev := device.New(app, device.Options{Drawer: drawer})
	if _, err := dev.Books(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.Save(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := host.Tasks.Add(ctx, tasks.Draft{ID: "t-before", Fields: tasks.Fields{Title: "Before"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.Save(ctx); err != nil {
		t.Fatal(err)
	}

	var concurrentReceipt kernel.Receipt
	err = dev.ApplySyncAt(ctx, "default", nil, func(base uint64) (uint64, error) {
		after, err := app.SaveChangesOfOthersAt([]store.RecordChange{{
			Table: "accounts",
			ID:    "acc-from-a",
			After: []byte(`{"id":"acc-from-a","name":"From A","ownerId":"household","scope":"shared","currency":"USD","class":"asset","type":"checking","openingBalance":{"amount":25000,"currency":"USD"}}`),
		}}, nil, base)
		if err != nil {
			return 0, err
		}
		var addErr error
		concurrentReceipt, addErr = host.Tasks.Add(ctx, tasks.Draft{ID: "t-during", Fields: tasks.Fields{Title: "During"}})
		if addErr != nil {
			return 0, addErr
		}
		return after, nil
	})
	if err != nil {
		t.Fatalf("ApplySyncAt: %v", err)
	}
	if _, err := dev.Save(ctx); err != nil {
		t.Fatalf("Save after ApplySyncAt: %v", err)
	}
	if _, err := host.Kernel.Undo(ctx, concurrentReceipt); err != nil {
		t.Fatalf("Undo concurrent edit after ApplySyncAt: %v", err)
	}
	var titles []string
	for _, tk := range app.Tasks() {
		titles = append(titles, tk.Title)
	}
	if len(titles) != 1 || titles[0] != "Before" {
		t.Fatalf("tasks after exact undo = %v, want [Before]", titles)
	}
	var hasFromA bool
	for _, a := range app.Accounts() {
		if a.ID == "acc-from-a" {
			hasFromA = true
		}
	}
	if !hasFromA {
		t.Fatal("Undo accidentally removed remote acc-from-a")
	}
}
