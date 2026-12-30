// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// One device put a payment right after a sync, because its category is gone. The other one, which has
// not heard of that, changed the payment. Whichever copy is preferred, what a person did wins, nothing
// is named as lost, and the payment is put right again with an entry of its own.
func TestARepairGivesWayToWhatSomebodyDid(t *testing.T) {
	at := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	before := domain.Transaction{ID: "p", AccountID: "checking", CategoryID: "gone", Date: at, Amount: money.New(-500, "USD"), Payee: "Market"}
	raw := func(v any) json.RawMessage {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	command := func(id, name string, was, is *domain.Transaction) auditlog.Entry {
		change := kernel.Change{Table: transactionTable, ID: "p"}
		if was != nil {
			change.Before = raw(*was)
		}
		if is != nil {
			change.After = raw(*is)
		}
		return auditlog.Entry{ID: id, At: at, Action: "updated", Command: name, Changes: kernel.Describe([]kernel.Change{change})}
	}
	removal := auditlog.Entry{ID: "removal", At: at.Add(time.Hour), Action: "deleted", Command: "categories.remove", Changes: auditlog.Changes{{Table: categoryTable, ID: "gone", Before: "was"}}}
	added := command("added", "transactions.add", nil, &before)

	repairedDS := household(before)
	repairedDS.AuditEntries = []auditlog.Entry{removal, added}
	changes, err := repairGone(&repairedDS, goneFrom(&repairedDS, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 || repairedDS.Transactions[0].CategoryID != "" || len(repairedDS.AuditEntries) != 3 {
		t.Fatalf("repair made %d changes: %+v", len(changes), repairedDS)
	}
	repair := repairedDS.AuditEntries[2]
	if !repair.At.After(removal.At) {
		t.Errorf("Activity has the repair at %s, before the removal at %s that made it necessary", repair.At, removal.At)
	}
	edited := before
	edited.Note = "from a person"
	editedDS := household(edited)
	editedDS.AuditEntries = []auditlog.Entry{removal, added, command("edit", "transactions.edit", &before, &edited)}
	edits := []store.RecordChange{
		{Table: transactionTable, ID: "p", Before: raw(before), After: raw(edited)},
		{Table: auditLogTable, ID: "edit", After: raw(editedDS.AuditEntries[2])},
	}

	for _, side := range []struct {
		name          string
		local, server store.Dataset
		waiting       []store.RecordChange
	}{
		{"the edit is on this device", editedDS, repairedDS, edits},
		{"the repair is on this device", repairedDS, editedDS, changes},
	} {
		for _, prefer := range []MergePreference{PreferLocal, PreferServer} {
			t.Run(side.name+", prefer "+string(prefer), func(t *testing.T) {
				merged, summary, err := MergeDatasets(raw2JSON(t, side.local), raw2JSON(t, side.server), side.waiting, []RecordKey{{Table: transactionTable, ID: "p"}}, prefer)
				if err != nil {
					t.Fatal(err)
				}
				ds, err := store.Import(merged)
				if err != nil {
					t.Fatal(err)
				}
				if p := ds.Transactions[0]; p.Note != "from a person" || p.CategoryID != "" {
					t.Errorf("the payment is %+v", p)
				}
				if len(summary.Dropped) != 0 {
					t.Errorf("named as lost: %+v", summary.Dropped)
				}
				now := kernel.Describe([]kernel.Change{{Table: transactionTable, ID: "p", After: raw(ds.Transactions[0])}})[0].After
				if !slices.ContainsFunc(ds.AuditEntries, func(e auditlog.Entry) bool { return e.Command == repairCommand && e.Changes[0].After == now }) {
					t.Errorf("no entry says how the payment was put right: %+v", ds.AuditEntries)
				}
				if slices.ContainsFunc(ds.AuditEntries, func(e auditlog.Entry) bool { return e.ID == repair.ID }) {
					t.Error("the entry of the replaced repair is still there")
				}
			})
		}
	}
}

func raw2JSON(t *testing.T, ds store.Dataset) []byte {
	t.Helper()
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Two devices that put the same record right by themselves write the same entry.
func TestDevicesRepairWithTheSameEntry(t *testing.T) {
	change := store.RecordChange{Table: transactionTable, ID: "p", Before: json.RawMessage(`{"id":"p","categoryId":"gone"}`), After: json.RawMessage(`{"id":"p"}`)}
	at := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	repair := func(ds *store.Dataset) auditlog.Entry {
		if _, err := addRepairEntries(ds, []store.RecordChange{change}, func(RecordKey) time.Time { return at }); err != nil {
			t.Fatal(err)
		}
		return ds.AuditEntries[len(ds.AuditEntries)-1]
	}
	var a, b store.Dataset
	first, other := repair(&a), repair(&b)
	if first.ID != other.ID || !first.At.Equal(other.At) || !first.At.After(at) {
		t.Errorf("entries differ: %+v and %+v", first, other)
	}
	if again := repair(&a); again.ID == first.ID {
		t.Error("the same repair made a second time has the entry of the first")
	}
}
