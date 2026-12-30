// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/store"
)

// sampleOn is the sample household of a day.
func sampleOn(t *testing.T, now time.Time) *appstate.App {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := store.SampleHousehold(now)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Store().Load(ds); err != nil {
		t.Fatal(err)
	}
	return app
}

// sampleDays are ends and beginnings of months, a short month before, and one after the month in which a
// membership that is paid once a year falls on the weekend away.
var sampleDays = []string{"2026-12-22", "2026-10-31", "2027-03-01", "2027-01-05", "2027-08-01"}

// tables are the records of a dataset by kind and id, without the history.
func tables(t *testing.T, app *appstate.App) map[string]map[string]map[string]any {
	t.Helper()
	raw, err := json.Marshal(snapshot(t, app))
	if err != nil {
		t.Fatal(err)
	}
	var kinds map[string]any
	if err := json.Unmarshal(raw, &kinds); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]map[string]any{}
	for kind, value := range kinds {
		rows, ok := value.([]any)
		if !ok {
			rows = []any{map[string]any{"id": kind, "value": value}}
		}
		out[kind] = map[string]map[string]any{}
		for _, row := range rows {
			fields := row.(map[string]any)
			id, _ := fields["id"].(string)
			out[kind][id] = fields
		}
	}
	return out
}

// The history brings every record to where the sample has it. All that stays of it is written here:
// when a task was done, that somebody has looked at a category, the import itself, and the events with
// the payments that belong to them.
func TestTheHistoryOfTheSampleLeavesItAsItWas(t *testing.T) {
	t.Parallel()
	stays := map[string][]string{
		"tasks": {"doneAt"}, "transactions": {"reviewed"}, "goals": {"lastReviewedAt"}, "recurring": {"pastAmounts"},
	}
	for _, day := range sampleDays {
		t.Run(day, func(t *testing.T) {
			now, err := time.Parse(time.DateTime, day+" 14:30:00")
			if err != nil {
				t.Fatal(err)
			}
			plain, told := sampleOn(t, now), sampleOn(t, now)
			if err := addSampleHistory(t.Context(), told, now); err != nil {
				t.Fatal(err)
			}
			want, got := tables(t, plain), tables(t, told)
			for kind, rows := range got {
				for id, row := range rows {
					before := want[kind][id]
					if before == nil {
						if kind != "documents" && kind != "events" && !(kind == "txnLinks" && (row["eventId"] != nil || paysItsBill(row, want))) && !(kind == "appState" && onlyTheImport(row)) {
							t.Errorf("%s has %s: %v", kind, id, row)
						}
						continue
					}
					if kind == "tasks" && row["relatedType"] == "none" { // as the kernel writes that there is none
						delete(row, "relatedType")
					}
					for _, name := range stays[kind] {
						delete(row, name)
						delete(before, name)
					}
					for name := range row {
						if !reflect.DeepEqual(row[name], before[name]) {
							t.Errorf("%s %s: %s is %v, and %v without the history", kind, id, name, row[name], before[name])
						}
					}
					for name := range before {
						if _, there := row[name]; !there {
							t.Errorf("%s %s lost %s", kind, id, name)
						}
					}
				}
				for id := range want[kind] {
					if rows[id] == nil {
						t.Errorf("%s lacks %s", kind, id)
					}
				}
			}
		})
	}
}

// paysItsBill says that a link ties a payment of the sample to the bill of its own day. The kernel does
// that after every change of a payment.
func paysItsBill(link map[string]any, sample map[string]map[string]map[string]any) bool {
	ids, _ := link["txnIds"].([]any)
	if link["kind"] != "bill-match" || len(ids) != 1 {
		return false
	}
	payment, on := sample["transactions"][ids[0].(string)], link["occurrenceDate"]
	return payment != nil && on != nil && payment["date"] == on
}

// onlyTheImport says that the settings of the app hold what is known of the import, and nothing else.
func onlyTheImport(row map[string]any) bool {
	kept, _ := row["value"].(map[string]any)
	for name := range kept {
		if !strings.HasPrefix(name, "cashflux:import") || !strings.HasSuffix(name, ":import-example") {
			return false
		}
	}
	return len(kept) > 0
}

// Reports and Events tell what the nursery and a weekend cost, and that nothing has been paid for a
// wedding. The sums are added up here from the plain sample, payment by payment, and are the same on
// every day: only what belongs to an event is in it, and not what was paid on the same days.
func TestTheHistoryOfTheSampleGivesTheEventsTheirPayments(t *testing.T) {
	t.Parallel()
	for _, day := range sampleDays {
		t.Run(day, func(t *testing.T) {
			now, err := time.Parse(time.DateTime, day+" 14:30:00")
			if err != nil {
				t.Fatal(err)
			}
			plain, told := sampleOn(t, now), sampleOn(t, now)
			if err := addSampleHistory(t.Context(), told, now); err != nil {
				t.Fatal(err)
			}
			story := &sampleStory{now: now, who: samplePriya}
			k, err := kernel.New(kernel.Config{Storage: storage{told.Store()}, Clock: story, Identity: story, Log: told.Log()})
			if err != nil {
				t.Fatal(err)
			}
			page, err := events.New(k).Page(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			rows := map[string]events.Row{}
			for _, row := range page.Events {
				rows[row.Name] = row
			}
			for _, event := range []struct {
				name     string
				payments []string
				sum      int64
				left     int64 // of what was planned
			}{
				{"Nursery", []string{"tx-nursery-2026-05", "tx-receipt-hardware-2026-06", "tx-babyreg-2026-06", "tx-card-nursery", "tx-goalfunded-crib"}, -3656_50, 343_50},
				{"Weekend away", []string{"tx-2026-06-getaway", "tx-2026-06-raw2", "tx-2026-06-smokes-1"}, -652_13, -52_13},
				{"Wedding", nil, 0, 12000_00},
			} {
				var sum int64
				for _, id := range event.payments {
					payment, there, err := plain.Store().GetTransaction(id)
					if err != nil || !there {
						t.Fatalf("the sample has no %s: %v", id, err)
					}
					sum += payment.Amount.Amount
				}
				row := rows[event.name]
				if row.Transactions != len(event.payments) || row.Net.Amount.Amount != sum || sum != event.sum {
					t.Errorf("%s has %d payments of %d; the sample has %d of %d, and %d is expected",
						event.name, row.Transactions, row.Net.Amount.Amount, len(event.payments), sum, event.sum)
				}
				if row.Left == nil || row.Left.Amount.Amount != event.left {
					t.Errorf("%s has %v left of its plan, not %d", event.name, row.Left, event.left)
				}
			}
			if len(page.Events) != 3 {
				t.Errorf("there are %d events", len(page.Events))
			}
		})
	}
}

// The history is worth looking at: many days have something, both adults appear, everything can be taken
// back or says why not, and one change is already undone.
func TestTheHistoryOfTheSampleCanBeRead(t *testing.T) {
	t.Parallel()
	app, err := appstate.New(io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.LoadSample(); err != nil {
		t.Fatal(err)
	}
	if err := AddSampleHistory(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	page, err := host.Activity.Page(t.Context(), activity.View{Days: 28, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	people, states := map[string]int{}, map[activity.State]int{}
	for _, day := range page.Days {
		for _, change := range day.Changes {
			people[change.By.Name]++
			states[change.State]++
			plan, err := host.Activity.Plan(t.Context(), change.ID)
			if err != nil {
				t.Errorf("%s: %v", change.Command, err)
				continue
			}
			t.Logf("%s %-24s %s %s %q ×%d: %s, blocked %q", change.At.Format("Jan 02 15:04"), change.Command, change.Action, change.Kind, change.Name, change.Records, change.State, plan.Blocked)
			if change.State == activity.Possible && plan.Blocked != activity.NotBlocked {
				t.Errorf("%s offers to be undone, but is blocked: %s by %s", change.Command, plan.Blocked, plan.BlockedBy)
			}
			if change.State == activity.Fixed && change.Final == "" {
				t.Errorf("%s does not say why it is final", change.Command)
			}
		}
	}
	busy := slices.DeleteFunc(slices.Clone(page.Lately), func(d activity.DayCount) bool { return d.Count == 0 })
	if len(busy) < 14 || page.Matching < 22 {
		t.Errorf("%d changes on %d days", page.Matching, len(busy))
	}
	if people["Marcus Hartley"] < 8 || people["Priya Hartley"] < 8 || len(people) != 2 {
		t.Errorf("made by %v", people)
	}
	if states[activity.Undone] != 1 || states[activity.Reversal] != 1 || states[activity.Fixed] != 0 {
		t.Errorf("states are %v", states)
	}
}

// A household that lacks a record of the sample is not the sample. The history stops there and says
// which step missed it, instead of telling half of a story.
func TestTheHistoryOfTheSampleNeedsItsRecords(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 14, 30, 0, 0, time.UTC)
	for _, missing := range []struct {
		id, step string
		remove   func(*store.SQLiteStore, string) (bool, error)
	}{
		{"task-h-faucet", "set the sample back", (*store.SQLiteStore).DeleteTask},
		{"tx-nursery-2026-05", "set the sample back", (*store.SQLiteStore).DeleteTransaction},
		{"goal-emergency", "set the sample back", (*store.SQLiteStore).DeleteGoal},
		{"tx-2026-06-getaway", "weekend", (*store.SQLiteStore).DeleteTransaction},
		{"tx-ob-2026-06", "visit", (*store.SQLiteStore).DeleteTransaction},
		{"bud-dining", "raise", (*store.SQLiteStore).DeleteBudget},
	} {
		t.Run(missing.id, func(t *testing.T) {
			app := sampleOn(t, now)
			if there, err := missing.remove(app.Store(), missing.id); err != nil || !there {
				t.Fatalf("the sample has no %s: %v", missing.id, err)
			}
			err := addSampleHistory(t.Context(), app, now)
			if !errors.Is(err, kernel.ErrNotFound) || !strings.Contains(err.Error(), missing.step) {
				t.Errorf("without %s: %v", missing.id, err)
			}
		})
	}
}

// Only a budget that has a change can have it undone.
func TestTheHistoryOfTheSampleUndoesOnlyWhatHappened(t *testing.T) {
	app := sampleOn(t, time.Date(2026, 12, 22, 14, 30, 0, 0, time.UTC))
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := &sampleWork{history: host.Activity}
	if _, err := w.newest(activity.Ref{Kind: activity.Budget, ID: "bud-dining"})(t.Context()); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a budget without a change: %v", err)
	}
}

// A step that cannot read what it changes saves nothing.
func TestTheHistoryOfTheSampleSavesNothingItCouldNotRead(t *testing.T) {
	saved := false
	err := changed(func(context.Context) (int, error) { return 0, kernel.ErrNotFound }, func(context.Context, int) (int, error) {
		saved = true
		return 0, nil
	})(t.Context())
	if !errors.Is(err, kernel.ErrNotFound) || saved {
		t.Errorf("saved is %v, the error %v", saved, err)
	}
}
