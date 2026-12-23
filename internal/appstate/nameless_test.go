// SPDX-License-Identifier: MIT

package appstate_test

import (
	"encoding/json"
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A file can bring a bill without a name and an ID (#724). It gets both on the way in. That is nothing a
// person did: undo has nothing to take back, Activity does not tell it, and every load gives the same bill.
func TestABillWithoutANameFromAFile(t *testing.T) {
	const unnamed = "Payment without a name"
	ok := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	ok(t, app.PutAccount(domain.Account{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(100_00, "USD")}))
	host, err := apphost.New(app, apphost.Options{})
	ok(t, err)
	ctx := t.Context()
	_, err = host.Recurring.Add(ctx, recurring.Draft{ID: "gym", Name: "Gym", Amount: money.New(-30_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: app.ClockNow().AddDate(0, 0, 3), AccountID: "checking"})
	ok(t, err)

	export := func() []byte {
		t.Helper()
		raw, err := app.ExportJSONWithBlobs()
		ok(t, err)
		return raw
	}
	// second returns the household's file with a second bill in it, which has the given ID and name.
	second := func(id, name string) []byte {
		t.Helper()
		var ds store.Dataset
		ok(t, json.Unmarshal(export(), &ds))
		water := ds.Recurring[0]
		water.ID, water.Label, water.Amount = id, name, money.New(-20_00, "USD")
		ds.Recurring = append(ds.Recurring, water)
		raw, err := json.Marshal(ds)
		ok(t, err)
		return raw
	}
	named, nameless := second("water", "Water"), second("", "")

	// bill returns the only bill beside Gym.
	bill := func() domain.Recurring {
		t.Helper()
		all, err := app.Store().ListRecurring()
		ok(t, err)
		var out []domain.Recurring
		for _, r := range all {
			if r.ID != "gym" {
				out = append(out, r)
			}
		}
		if len(out) != 1 {
			t.Fatalf("%d bills beside Gym: %+v", len(out), out)
		}
		return out[0]
	}
	history := func() (int, activity.Change) {
		t.Helper()
		page, err := host.Activity.Page(ctx, activity.View{})
		ok(t, err)
		if len(page.Days) == 0 {
			t.Fatal("no history")
		}
		return page.Matching, page.Days[0].Changes[0]
	}
	// load loads a file and returns how much was written, which is what the undo key looks through.
	load := func(file []byte) int {
		t.Helper()
		from, err := app.Store().ChangeCursor()
		ok(t, err)
		ok(t, app.ImportJSONWithBlobs(file))
		_, groups, err := app.Store().ChangeGroups(from)
		ok(t, err)
		written := 0
		for _, group := range groups {
			if written += len(group.Changes); group.Committed {
				t.Errorf("loading is a step of its own: %+v", group)
			}
		}
		return written
	}

	count, newest := history()
	if newest.Name != "Gym" || newest.State != activity.Possible {
		t.Fatalf("the newest change is %+v", newest)
	}
	untold := func(when string) {
		t.Helper()
		if now, last := history(); now != count || last.ID != newest.ID || last.State != newest.State {
			t.Errorf("%s: %d changes in Activity, the newest %+v, want %d and %+v", when, now, last, count, newest)
		}
	}
	load(named)
	plain := load(named)
	load(nameless)
	untold("loaded")
	first := bill()
	if first.ID == "" || first.Label != unnamed {
		t.Fatalf("loaded %+v", first)
	}
	if written := load(nameless); written != plain {
		t.Errorf("%d changes are written for a file without the name, %d with it", written, plain)
	}
	if again := bill(); again.ID != first.ID || again.Label != unnamed {
		t.Errorf("the same file gives %+v, the first time %+v", again, first)
	}

	load(export())
	untold("saved and loaded")
	if again := bill(); again.ID != first.ID || again.Label != unnamed {
		t.Errorf("saved and loaded it is %+v, not %+v", again, first)
	}

	// With a name of its own it stays the same bill. Loading the first file once more replaces the whole
	// household, as every file does: there is one bill and not two, and it has no name of its own again.
	form, err := host.Recurring.Form(ctx, first.ID)
	ok(t, err)
	form.Name = "Water"
	_, err = host.Recurring.Edit(ctx, form)
	ok(t, err)
	if renamed := bill(); renamed.ID != first.ID || renamed.Label != "Water" {
		t.Fatalf("renamed it is %+v", renamed)
	}
	renamed := export()
	load(nameless)
	untold("loaded once more")
	if again := bill(); again.ID != first.ID || again.Label != unnamed {
		t.Errorf("loaded once more it is %+v", again)
	}
	load(renamed)
	if back := bill(); back.ID != first.ID || back.Label != "Water" {
		t.Errorf("from the file with the new name it is %+v", back)
	}
}
