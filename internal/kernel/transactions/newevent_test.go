// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// An event that is named on the form is created with the transaction, and goes with it.
func TestNewEvent(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Paris", Start: day(9)})
	edit := form(t, api, "whole-1")
	before := f.Store.Dump()
	edit.NewEvent = &transactions.Choice{ID: "party", Name: " Garden party "}
	receipt := done(t)(api.Edit(t.Context(), edit.Edit))
	event := record(t, f, kernel.Events, "party")
	same(t, "event", []any{event.Name, event.Start, event.End}, []any{"Garden party", edit.Day, edit.Day})
	same(t, "in it", form(t, api, "whole-1").EventID, "party")
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	same(t, "one step back", f.Store.Dump(), before)

	// One with the same name is taken, so that there are not two of them.
	draft := transactions.Draft{ID: "new", Amount: size(9_50), Payee: "Cinema", CategoryID: "fun", AccountID: "checking", Day: day(17),
		NewEvent: &transactions.Choice{ID: "second", Name: "paris"}}
	done(t)(api.Add(t.Context(), draft))
	same(t, "known event", []bool{exists(t, f, kernel.Events, "second"), exists(t, f, kernel.TxnLinks, "event-trip-new")}, []bool{false, true})
}

// A refused save leaves no event behind.
func TestNewEventRefusedSaveLeavesNone(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()

	// Add refused for missing category.
	refused(t, transactions.ProblemCategory)(api.Add(t.Context(), transactions.Draft{
		ID: "bad", Amount: size(9_50), Payee: "Cinema", AccountID: "checking", Day: day(17),
		NewEvent: &transactions.Choice{ID: "ghost-add", Name: "Ghost"},
	}))
	same(t, "add refused", exists(t, f, kernel.Events, "ghost-add"), false)
	same(t, "add dump", f.Store.Dump(), before)

	// Edit refused for invalid amount.
	edit := form(t, api, "whole-1")
	edit.Amount = size(0)
	edit.NewEvent = &transactions.Choice{ID: "ghost-edit", Name: "Ghost edit"}
	refused(t, transactions.ProblemAmount)(api.Edit(t.Context(), edit.Edit))
	same(t, "edit refused", exists(t, f, kernel.Events, "ghost-edit"), false)
	same(t, "edit dump", f.Store.Dump(), before)

	// Edit refused for a stale stamp.
	stale := form(t, api, "whole-1")
	stale.Stamp = "stale"
	stale.NewEvent = &transactions.Choice{ID: "ghost-stale", Name: "Ghost stale"}
	if _, err := api.Edit(t.Context(), stale.Edit); err == nil {
		t.Fatal("stale edit succeeded")
	}
	same(t, "stale refused", exists(t, f, kernel.Events, "ghost-stale"), false)
	same(t, "stale dump", f.Store.Dump(), before)
}
