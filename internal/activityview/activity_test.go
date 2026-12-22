// SPDX-License-Identifier: MIT

package activityview

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/checkpoint"
)

var noon = time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)

func ids(rows []Row) []string {
	var out []string
	for _, row := range rows {
		out = append(out, row.Entry.ID)
	}
	return out
}

func TestBuildOrdersReadsAndGroups(t *testing.T) {
	entries := []auditlog.Entry{
		{ID: "older", At: noon.Add(-time.Hour), EntityType: "placements", Summary: "Added 20 placements records"},
		{ID: "undated", EntityType: "settingsState", Summary: "Added settingsState legacy"},
		{ID: "newer", At: noon, Actor: "system", EntityType: "transaction", Summary: "Added a transaction"},
	}
	model := Build(Input{Entries: entries})
	if got := ids(model.Rows); !reflect.DeepEqual(got, []string{"newer", "older", "undated"}) {
		t.Fatalf("got %v", got)
	}
	if model.Rows[1].Entry.Summary != "Added 20 dashboard layout records" || model.Rows[2].Entry.Summary != "Added settings" {
		t.Errorf("got %q and %q", model.Rows[1].Entry.Summary, model.Rows[2].Entry.Summary)
	}
	if h := model.Hero; h.Count != 3 || h.YouCount != 2 || h.OtherCount != 1 || !h.HasLatest || h.Latest.Entry.ID != "newer" {
		t.Errorf("hero = %+v", h)
	}
	if len(model.Days) != 2 || model.Days[0].Key != "2026-10-21" || model.Days[1].Key != "" {
		t.Errorf("days = %+v", model.Days)
	}
	if entries[0].EntityType != "placements" {
		t.Error("Build changed its input")
	}
}

// Nothing is made up when nothing is recorded (#597).
func TestAnEmptyHistoryStaysEmpty(t *testing.T) {
	if model := Build(Input{}); len(model.Rows) != 0 || model.Hero.HasLatest || model.Hero.Count != 0 {
		t.Errorf("got %+v", model)
	}
}

// The filter comes before the limit, so an older match is found (#597).
func TestFilterBeforeLimit(t *testing.T) {
	entries := []auditlog.Entry{{ID: "budget", At: noon.Add(-time.Hour), EntityType: "budget"}}
	for i := range 60 {
		entries = append(entries, auditlog.Entry{ID: fmt.Sprint(i), At: noon.Add(time.Duration(i) * time.Second), EntityType: "transaction"})
	}
	if got := ids(Build(Input{Entries: entries, Filter: "budget"}).Rows); !reflect.DeepEqual(got, []string{"budget"}) {
		t.Errorf("got %v", got)
	}
	model := Build(Input{Entries: entries, Filter: "transaction", Limit: 40})
	if len(model.Rows) != 40 || model.More != 20 || model.Rows[0].Entry.ID != "59" || model.Hero.Count != 61 {
		t.Errorf("%d rows, %d more, first %s, %d in all", len(model.Rows), model.More, model.Rows[0].Entry.ID, model.Hero.Count)
	}
}

// Undo stands on the entry it takes back, whatever the filter shows first (#594).
func TestUndoStandsOnItsOwnEntry(t *testing.T) {
	entries := []auditlog.Entry{
		{ID: "todo", At: noon, EntityType: "task"},
		{ID: "payment", At: noon.Add(time.Minute), EntityType: "transaction"},
	}
	for _, row := range Build(Input{Entries: entries, UndoID: "payment", Filter: "task"}).Rows {
		if row.CanUndo {
			t.Errorf("%s offers to undo the payment", row.Entry.ID)
		}
	}
	rows := Build(Input{Entries: entries, UndoID: "payment"}).Rows
	if !rows[0].CanUndo || rows[1].CanUndo {
		t.Errorf("got %+v", rows)
	}
	// Once undone, the entry says so and the one before it is next.
	entries = append(entries, auditlog.Entry{ID: "undo", At: noon.Add(2 * time.Minute), Action: auditlog.ActionUndone, EntityType: "transaction", Undoes: []string{"payment"}})
	rows = Build(Input{Entries: entries, UndoID: "todo"}).Rows
	if rows[0].Undone || rows[0].CanUndo || !rows[1].Undone || rows[1].CanUndo || !rows[2].CanUndo {
		t.Errorf("got %+v", rows)
	}
	if rows := Build(Input{Entries: []auditlog.Entry{{}}}).Rows; rows[0].CanUndo {
		t.Error("an entry without an id can be undone")
	}
}

func TestTheDayIsTheHouseholds(t *testing.T) {
	entries := []auditlog.Entry{{ID: "late", At: time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)}}
	model := Build(Input{Entries: entries, Zone: time.FixedZone("New York", -5*60*60)})
	if model.Days[0].Key != "2026-12-21" || model.Rows[0].Entry.At.Hour() != 21 {
		t.Errorf("got %s at %v", model.Days[0].Key, model.Rows[0].Entry.At)
	}
}

func TestWhoMadeAChange(t *testing.T) {
	for name, c := range map[string]struct {
		entry   auditlog.Entry
		members int
		by      Maker
		name    string
	}{
		"oneself":                   {auditlog.Entry{Actor: "user", MemberID: "priya", MemberName: "Priya"}, 2, You, ""},
		"somebody else":             {auditlog.Entry{Actor: "user", MemberID: "alex", MemberName: "Alex"}, 2, Named, "Alex"},
		"somebody who has no name":  {auditlog.Entry{Actor: "user", MemberID: "alex"}, 2, Unknown, ""},
		"an old entry, two members": {auditlog.Entry{Actor: "user"}, 2, Unknown, ""},
		"an old entry, one member":  {auditlog.Entry{Actor: "user"}, 1, You, ""},
		"written by name":           {auditlog.Entry{Actor: "Marcus Hartley"}, 2, Named, "Marcus Hartley"},
		"a rule":                    {auditlog.Entry{Actor: "rule", MemberID: "priya"}, 2, Rule, ""},
		"a file":                    {auditlog.Entry{Actor: "import"}, 2, Import, ""},
		"the assistant":             {auditlog.Entry{Actor: "assistant"}, 2, Assistant, ""},
		"the app":                   {auditlog.Entry{Actor: "system"}, 2, App, ""},
	} {
		row := Build(Input{Entries: []auditlog.Entry{c.entry}, MemberID: "priya", Members: c.members}).Rows[0]
		if row.By != c.by || row.Name != c.name {
			t.Errorf("%s: got %v %q", name, row.By, row.Name)
		}
	}
}

func TestSnapshotsAreAssessedAgainstTheWholeHistory(t *testing.T) {
	entries := []auditlog.Entry{
		{ID: "a", At: noon, EntityType: "budget"},
		{ID: "b", At: noon.Add(time.Minute), EntityType: "transaction"},
	}
	rows := Build(Input{Entries: entries, Filter: "budget", Checkpoints: []checkpoint.Checkpoint{{ID: "before", At: noon.Add(-time.Hour)}}}).Rows
	if rows[0].Snapshot.Route != "checkpoint" || rows[0].Snapshot.AlsoReverses != 1 {
		t.Errorf("got %+v", rows[0].Snapshot)
	}
}

func TestHumanizeSummary(t *testing.T) {
	for in, want := range map[string]string{
		"Added a settings": "Added settings", "Updated 3 transaction records": "Updated 3 transaction records",
		"Added recurring rec-1": "Added recurring item", "Added customPages p1": "Added page",
		"Updated 2 sharedExpenses records": "Updated 2 shared expense records", "Deleted auditEntry x": "Deleted history", "Anything at all here now": "Anything at all here now",
	} {
		if got := HumanizeSummary(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
