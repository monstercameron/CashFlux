// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"io"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func emptyHost(t *testing.T) (*appstate.App, *Host) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app, host
}

// snapshot is the dataset without its history.
func snapshot(t *testing.T, app *appstate.App) store.Dataset {
	t.Helper()
	ds, err := app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	ds.AuditEntries = nil
	return ds
}

// The kernel stores the sample exactly as a load does. Every kind of record the sample has is there,
// so a kind that somebody adds to it and forgets here fails.
func TestTheSampleIsTheOneOfALoad(t *testing.T) {
	app, host := emptyHost(t)
	receipt, err := host.Setup.LoadSample(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d records, OnlyNow %v", len(receipt.Changes), receipt.OnlyNow)
	loaded, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := store.SampleHousehold(host.Kernel.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.Store().Load(ds); err != nil {
		t.Fatal(err)
	}
	got, want := snapshot(t, app), snapshot(t, loaded)
	delete(got.KV, "cashflux:sampleActive")
	if len(got.KV) != 0 {
		t.Errorf("values = %v", got.KV)
	}
	got.KV = want.KV
	gotFields, wantFields := reflect.ValueOf(got), reflect.ValueOf(want)
	for i := range gotFields.NumField() {
		if !reflect.DeepEqual(gotFields.Field(i).Interface(), wantFields.Field(i).Interface()) {
			t.Errorf("%s differs", gotFields.Type().Field(i).Name)
		}
	}
}

// Nothing of the sample stays behind in the household that takes its place, whichever table it is in,
// and an undo brings all of it back, an own entry on a sample account and an own account included.
func TestStartOwnLeavesNothing(t *testing.T) {
	t.Parallel()
	app, host := emptyHost(t)
	if _, err := host.Setup.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	account := app.Accounts()[0]
	ran := len(app.WorkflowRuns())
	if _, err := host.Kernel.Do(t.Context(), kernel.Command{Name: "test.own", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return errors.Join(
			kernel.Put(tx, kernel.Accounts, domain.Account{ID: "own", Name: "My cash", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeCash,
				OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(5000, "USD")}),
			kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "own-lunch", AccountID: account.ID, Date: tx.Today(), Payee: "Corner Bakery",
				Desc: "Corner Bakery", Amount: money.New(-1250, account.Currency)}))
	}}); err != nil {
		t.Fatal(err)
	}
	// The first ordinary command sets off what follows from its own two records, and nothing for the
	// thousands that came with the sample.
	if after := len(app.WorkflowRuns()); after > ran+len(app.Workflows()) {
		t.Errorf("%d workflows ran after one entry", after-ran)
	}
	page, err := host.Setup.Page(t.Context(), setup.View{})
	if err != nil || page.Own.Added < 2 || page.Own.Unknown {
		t.Fatalf("own = %+v, %v", page.Own, err)
	}
	before := snapshot(t, app)
	receipt, err := host.Setup.StartOwn(t.Context(), page.Own.Mark)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d records, OnlyNow %v", len(receipt.Changes), receipt.OnlyNow)
	left := snapshot(t, app)
	if left.Settings.BaseCurrency != "USD" || len(left.Settings.FXRates) != 0 {
		t.Errorf("settings = %+v", left.Settings)
	}
	fields := reflect.ValueOf(left)
	for i := range fields.NumField() {
		if field := fields.Field(i); (field.Kind() == reflect.Slice || field.Kind() == reflect.Map) && field.Len() > 0 {
			t.Errorf("%s: %d are left", fields.Type().Field(i).Name, field.Len())
		}
	}
	if _, err := host.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if back := snapshot(t, app); !reflect.DeepEqual(back, before) {
		t.Error("the undo did not bring everything back")
	}
	if !slices.ContainsFunc(app.Transactions(), func(txn domain.Transaction) bool { return txn.ID == "own-lunch" }) {
		t.Error("the own entry is not back")
	}
}

// Every table of the storage is either emptied by StartOwn or on this list.
func TestStartOwnKnowsEveryTable(t *testing.T) {
	stays := map[string]string{
		"settings": "has a currency and the choices of the person", "settingskv": "keeps the preferences of the device",
		"audit_log": "an undo needs it", "transfer_operations": "says only which transfers were made, and goes with them at the next save",
		"debt_payment_link_txns": "is written with its link",
	}
	app, host := emptyHost(t)
	if _, err := host.Setup.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	tables := store.RecordTables()
	for _, table := range tables {
		if table == "appkv" || stays[table] != "" {
			continue
		}
		id := "left-behind"
		if table == kernel.Placements.Table() {
			id = "board/" + id // a place on a board is stored under both
		}
		if err := app.Store().ReplayChanges([]store.RecordChange{{Table: table, ID: id, After: []byte(`{"id":"left-behind","surface":"board","Name":"left-behind","name":"left-behind"}`)}}); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
	}
	page, err := host.Setup.Page(t.Context(), setup.View{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Setup.StartOwn(t.Context(), page.Own.Mark); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if table == "debt_payment_link_txns" {
			continue // cannot be listed
		}
		rows, _, err := app.Store().ListRecords(t.Context(), table)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) > 0 && stays[table] == "" {
			t.Errorf("%s: %d records are left. Add the kind to household in internal/kernel/setup, or say here why it stays", table, len(rows))
		}
	}
	for _, table := range slices.Sorted(maps.Keys(stays)) {
		if !slices.Contains(tables, table) {
			t.Errorf("there is no table %q any more", table)
		}
	}
}
