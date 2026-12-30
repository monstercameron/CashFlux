// SPDX-License-Identifier: MIT

package websync

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

// Both devices renamed the same bill. The list before Combine both and the report after it have to call
// the change that goes by the same name, or the report reads as if something else was lost.
func TestTheReportCallsALossWhatTheListBeforeCalledIt(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	side := func(name string) (store.Dataset, []byte, auditlog.Entry) {
		e := auditlog.Entry{ID: name, At: now, Command: "recurring.edit", Action: "updated", Summary: "Changed a bill", Changes: auditlog.Changes{
			{Table: "recurring", ID: "r0", Name: name, Before: "before", After: name},
		}}
		ds := store.EmptyDataset()
		ds.Recurring = []domain.Recurring{{ID: "r0", Label: name, Amount: money.New(-100, "USD"), Cadence: domain.CadenceMonthly, NextDue: now}}
		ds.AuditEntries = []auditlog.Entry{e}
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return ds, raw, e
	}
	local, localJSON, mine := side("Rent")
	server, serverJSON, theirs := side("Flat")
	stored := syncengine.StoredConflict{
		LocalJSON: localJSON, ServerJSON: serverJSON,
		CollidingKeys:  []syncengine.RecordKey{{Table: "recurring", ID: "r0"}},
		PendingChanges: []store.RecordChange{{Table: "recurring", ID: "r0", Before: []byte(`{}`), After: []byte(`{}`)}},
	}
	for _, lost := range []auditlog.Entry{mine, theirs} {
		before := describeDroppedEntries([]auditlog.Entry{lost}, server, local)
		after := settledSummaryCombine(syncengine.MergeSummary{Dropped: []auditlog.Entry{lost}}, stored, localJSON, serverJSON).Dropped
		if !slices.EqualFunc(before, after, sameDrop) {
			t.Errorf("before the choice %+v, after it %+v", before, after)
		}
	}
}

// Some records have no name of their own, such as the link that puts a payment into an event. A lost
// change to one is told by what it belongs to and never by the name of a table.
func TestALostChangeToANamelessRecordIsToldByWhatItBelongsTo(t *testing.T) {
	ds := store.EmptyDataset()
	ds.Accounts = []domain.Account{{ID: "a", Name: "Checking"}}
	ds.Goals = []domain.Goal{{ID: "g", Name: "Holiday"}}
	ds.Members = []domain.Member{{ID: "m", Name: "Robin"}}
	ds.Transactions = []domain.Transaction{{ID: "t", Payee: "Hotel"}}
	ds.TxnLinks = []domain.TxnLink{{ID: "still", TxnIDs: []string{"t"}, EventID: "e"}}
	ds.SweepRules = []domain.SweepRule{{ID: "s", SourceAccountID: "a", KeepMinor: 100}}
	ds.AuditEntries = []auditlog.Entry{{ID: "undo", Changes: auditlog.Changes{{Table: "txnlinks", ID: "undone", Before: "now", Record: []byte(`{"txnIds":["t"]}`)}}}, {ID: "removal", Changes: auditlog.Changes{{Table: "transactions", ID: "removed", Name: "Museum", Before: "was"}}}}
	added := func(table, key, value string) auditlog.RecordChange {
		return auditlog.RecordChange{Table: table, ID: "x", After: "now", Fields: []auditlog.FieldValues{{Key: key, After: []byte(value)}}}
	}
	for what, test := range map[string]struct {
		change auditlog.RecordChange
		action string
		want   settings.DroppedChange
	}{
		"a payment put into an event":     {added("txnlinks", "txnIds", `["t"]`), "added", settings.DroppedChange{Kind: "updated", Name: "Hotel"}},
		"a payment taken out of an event": {auditlog.RecordChange{Table: "txnlinks", ID: "x", Before: "was", Record: []byte(`{"txnIds":["t"]}`)}, "deleted", settings.DroppedChange{Kind: "updated", Name: "Hotel"}},
		"a link whose values are gone":    {auditlog.RecordChange{Table: "txnlinks", ID: "still", After: "now"}, "added", settings.DroppedChange{Kind: "updated", Name: "Hotel"}},
		"a link that was undone":          {auditlog.RecordChange{Table: "txnlinks", ID: "undone", After: "now"}, "added", settings.DroppedChange{Kind: "updated", Name: "Hotel"}},
		"a payment that was removed too":  {added("txnlinks", "txnIds", `["removed"]`), "added", settings.DroppedChange{Kind: "updated", Name: "Museum"}},
		"a payment nobody knows":          {added("txnlinks", "txnIds", `["gone"]`), "added", settings.DroppedChange{Kind: "added"}},
		"a saved balance":                 {added("balance_snapshots", "accountId", `"a"`), "added", settings.DroppedChange{Kind: "updated", Name: "Checking"}},
		"another amount to keep":          {auditlog.RecordChange{Table: "sweeprules", ID: "s", Before: "was", After: "now", Fields: []auditlog.FieldValues{{Key: "keepMinor", Before: []byte("1"), After: []byte("100")}}}, "updated", settings.DroppedChange{Kind: "updated", Name: "Checking"}},
		"money set aside":                 {added("earmarks", "destinationId", `"g"`), "added", settings.DroppedChange{Kind: "updated", Name: "Holiday"}},
		"money paid back":                 {added("settlements", "toId", `"m"`), "added", settings.DroppedChange{Kind: "updated", Name: "Robin"}},
	} {
		e := auditlog.Entry{ID: what, Action: test.action, EntityType: test.change.Table, EntityID: test.change.ID, Changes: auditlog.Changes{test.change}}
		if got := describeDroppedEntry(e, ds); !sameDrop(got, test.want) {
			t.Errorf("%s is told as %+v, want %+v", what, got, test.want)
		}
	}
}

// A saved insight has no name. It is told by how it begins, up to a whole word.
func TestALostInsightIsToldByHowItBegins(t *testing.T) {
	ds := store.EmptyDataset()
	ds.SavedInsights = []domain.SavedInsight{{ID: "short", Text: "Groceries\n cost less"}, {ID: "long", Text: strings.Repeat("Groceries cost less in March. ", 5)}}
	for id, want := range map[string]string{"short": "Groceries cost less", "long": "Groceries cost less in March. Groceries cost less in March.…"} {
		e := auditlog.Entry{ID: "e", Action: "added", EntityType: "savedinsights", EntityID: id, Changes: auditlog.Changes{{Table: "savedinsights", ID: id, After: "now"}}}
		if got := describeDroppedEntry(e, ds); got.Name != want {
			t.Errorf("%s is told as %q, want %q", id, got.Name, want)
		}
	}
}

// The list of what differs calls every record what a person calls it, says on which side it is new or
// gone, and shows no id of a record and no name of a table.
func TestTheListOfDifferencesNamesEveryKindOfRecord(t *testing.T) {
	both := func() store.Dataset {
		ds := store.EmptyDataset()
		ds.Accounts = []domain.Account{{ID: "a", Name: "Checking", Currency: "USD"}}
		ds.Goals = []domain.Goal{{ID: "g", Name: "Holiday"}}
		ds.Transactions = []domain.Transaction{{ID: "t", Payee: "Hotel", AccountID: "a"}}
		return ds
	}
	for what, test := range map[string]struct {
		only func(*store.Dataset) // what one device has and the other does not
		// here is what the device that made it is told, there what the one that removed it is told.
		here, there settings.Difference
		table       string
	}{
		"rule": {
			only:  func(ds *store.Dataset) { ds.Rules = []rules.Rule{{ID: "x", Match: "Coffee"}} },
			table: "rules", here: settings.Difference{Record: "rule", Name: "Coffee", NewHere: true}, there: settings.Difference{Record: "rule", Name: "Coffee", GoneHere: true},
		},
		"shared cost": {
			only:  func(ds *store.Dataset) { ds.SharedExpenses = []domain.SharedExpense{{ID: "x", Desc: "Dinner"}} },
			table: "sharedexpenses", here: settings.Difference{Record: "shared", Name: "Dinner", NewHere: true}, there: settings.Difference{Record: "shared", Name: "Dinner", GoneHere: true},
		},
		"cancelled subscription": {
			only: func(ds *store.Dataset) {
				ds.SubscriptionCancellations = []domain.SubscriptionCancellation{{ID: "x", SubName: "Music"}}
			},
			table: "subcancellations", here: settings.Difference{Record: "subscription", Name: "Music", NewHere: true}, there: settings.Difference{Record: "subscription", Name: "Music", GoneHere: true},
		},
		"payment in an event": {
			only: func(ds *store.Dataset) {
				ds.TxnLinks = []domain.TxnLink{{ID: "x", TxnIDs: []string{"t"}, EventID: "e"}}
			},
			table: "txnlinks", here: settings.Difference{Record: "transaction", Name: "Hotel"}, there: settings.Difference{Record: "transaction", Name: "Hotel"},
		},
		"money set aside": {
			only:  func(ds *store.Dataset) { ds.Earmarks = []domain.Earmark{{ID: "x", DestinationID: "g"}} },
			table: "earmarks", here: settings.Difference{Record: "earmark", Name: "Holiday"}, there: settings.Difference{Record: "earmark", Name: "Holiday"},
		},
		"rule for what is left over": {
			only:  func(ds *store.Dataset) { ds.SweepRules = []domain.SweepRule{{ID: "x", SourceAccountID: "a"}} },
			table: "sweeprules", here: settings.Difference{Record: "sweep", Name: "Checking"}, there: settings.Difference{Record: "sweep", Name: "Checking"},
		},
		"nobody knows whose": {
			only: func(ds *store.Dataset) {
				ds.Settlements = []domain.Settlement{{ID: "x", ToID: "gone"}, {ID: "y", ToID: "gone"}}
			},
			table: "settlements", here: settings.Difference{Record: "other", Name: "Other saved settings"}, there: settings.Difference{Record: "other", Name: "Other saved settings"},
		},
	} {
		with, without := both(), both()
		test.only(&with)
		for _, side := range []struct {
			local, server store.Dataset
			change        store.RecordChange
			want          settings.Difference
		}{
			{with, without, store.RecordChange{Table: test.table, ID: "x", After: []byte(`{}`)}, test.here},
			{without, with, store.RecordChange{Table: test.table, ID: "x", Before: []byte(`{}`)}, test.there},
		} {
			var raw [2][]byte
			for i, ds := range []store.Dataset{side.local, side.server} {
				var err error
				if raw[i], err = store.Export(ds); err != nil {
					t.Fatal(err)
				}
			}
			got, err := buildConflict(syncengine.StoredConflict{LocalJSON: raw[0], ServerJSON: raw[1], PendingChanges: []store.RecordChange{side.change}}, time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Differences, []settings.Difference{side.want}) {
				t.Errorf("%s: got %+v, want %+v", what, got.Differences, side.want)
			}
		}
	}
}
