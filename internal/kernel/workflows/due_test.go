// SPDX-License-Identifier: MIT

package workflows_test

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// open does what the app does with workflows when it opens.
func open(t *testing.T, api workflows.API) workflows.Due {
	t.Helper()
	return must[workflows.Due](t)(api.RunDue(t.Context()))
}

func undo(t *testing.T, f *kerneltest.Fixture, receipt kernel.Receipt) {
	t.Helper()
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
}

func bill(id string, next time.Time) domain.Recurring {
	return domain.Recurring{ID: id, Label: id, AccountID: "checking", CategoryID: "food", Amount: usd(-90000), Cadence: domain.CadenceMonthly, NextDue: next}
}

// book leaves what a bill that books itself leaves behind when its due date has come.
func book(t *testing.T, f *kerneltest.Fixture, id string, due, paid time.Time) {
	t.Helper()
	change(t, f, func(tx *kernel.Tx) error {
		item, err := kernel.Require(tx, kernel.Recurring, id)
		if err != nil {
			return err
		}
		if err := kernel.SetValue(tx, kernel.Values, bills.BookedKey(id, due), `[{"id":"x","date":"`+paid.Format(time.RFC3339)+`"}]`); err != nil {
			return err
		}
		item.NextDue = due.AddDate(0, 1, 0)
		return kernel.Put(tx, kernel.Recurring, item)
	})
}

func TestOpeningTheAppSaysWhatItDid(t *testing.T) {
	flows := []workflow.Workflow{
		flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), move("checking", "savings", 2500, "wf:pay:{period}")),
		flow("closed", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), move("checking", "old", 500, "wf:closed:{period}")),
		flow("broken", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), when("gone > 1"), notify("x")),
		flow("no", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), when("net_worth > 1000000"), notify("x")),
	}
	f, api := members(t, flows...)
	got := map[string]workflows.Run{}
	done := open(t, api)
	for _, run := range done.Runs {
		got[run.WorkflowID] = run
	}
	if len(done.Runs) != 3 || got["pay"].Failed || got["pay"].Name != "Name of pay" || !got["closed"].Failed || !got["broken"].Failed || got["broken"].Reason == "" {
		t.Fatalf("got %+v", done.Runs)
	}
	if again := open(t, api); len(again.Runs) != 0 {
		t.Errorf("opening it again repeated %+v", again.Runs)
	}
	// Another device gives the runs the same ids, also those that failed.
	_, other := members(t, flows...)
	for _, run := range open(t, other).Runs {
		if run.ID == "" || run.ID != got[run.WorkflowID].ID {
			t.Errorf("%s: got the id %q, want %q", run.WorkflowID, run.ID, got[run.WorkflowID].ID)
		}
	}
	// A run that failed waits for its next turn.
	f.Clock.Set(at(time.April, 18))
	if later := open(t, api); len(later.Runs) != 3 {
		t.Errorf("a month later: %+v", later.Runs)
	}
}

func TestAScheduleThatWasTakenBackWaitsForItsNextTurn(t *testing.T) {
	for name, planned := range map[string]time.Time{"on its day": day(time.March, 18), "two turns late": day(time.January, 18)} {
		t.Run(name, func(t *testing.T) {
			f, api := members(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, planned), move("checking", "savings", 2500, "wf:pay:{period}")))
			booked := func() int { return len(kerneltest.All(t, f, kernel.Transactions)) }
			first := open(t, api)
			if len(first.Runs) != 1 || booked() != 2 {
				t.Fatalf("got %+v", first.Runs)
			}
			undo(t, f, first.Receipt)
			if booked() != 0 {
				t.Fatal("undoing left the transfer")
			}
			for _, now := range []time.Time{at(time.March, 18), at(time.April, 17)} {
				f.Clock.Set(now)
				if again := open(t, api); len(again.Runs) != 0 || booked() != 0 {
					t.Errorf("on %v it was done again: %+v", now, again.Runs)
				}
			}
			f.Clock.Set(at(time.April, 18))
			if next := open(t, api); len(next.Runs) != 1 || booked() != 2 {
				t.Errorf("the next turn did not come: %+v", next.Runs)
			}
		})
	}
}

// The app is not opened between the undoing and the next turn, so the schedule still has its old day.
func TestTakingATurnBackLeavesTheNextOneAlone(t *testing.T) {
	f, api := members(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), move("checking", "savings", 2500, "wf:pay:{period}")))
	undo(t, f, open(t, api).Receipt)
	f.Clock.Set(at(time.April, 18))
	if next := open(t, api); len(next.Runs) != 1 || len(kerneltest.All(t, f, kernel.Transactions)) != 2 {
		t.Errorf("got %+v", next.Runs)
	}
	if next := find(t, f, kernel.Workflows, "pay").Trigger.NextRun; !next.Equal(day(time.May, 18)) {
		t.Errorf("next is %v", next)
	}
}

func TestWhatWasTakenBackCanBeDoneByHand(t *testing.T) {
	f, api := members(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), move("checking", "savings", 2500, "wf:pay:{period}")))
	undo(t, f, open(t, api).Receipt)
	ran := must[workflows.Ran](t)(api.Run(t.Context(), "pay", "press"))
	if ran.Run.Failed || len(kerneltest.All(t, f, kernel.Transactions)) != 2 {
		t.Errorf("got %q", acts(ran.Run))
	}
	if again := open(t, api); len(again.Runs) != 0 || len(kerneltest.All(t, f, kernel.Transactions)) != 2 {
		t.Errorf("it came a second time by itself: %+v", again.Runs)
	}
}

func TestABillThatWasTakenBackDoesNotCountAgain(t *testing.T) {
	f, api := members(t, flow("bill", workflow.TriggerBillDue, todo("Pay the bill")), flow("not yet", workflow.TriggerBillDue, when("net_worth > 1000"), todo("Celebrate")))
	kerneltest.Seed(t, f, kernel.Recurring, bill("rent", day(time.March, 18)))
	first := open(t, api)
	if len(first.Runs) != 1 {
		t.Fatalf("got %+v", first.Runs)
	}
	undo(t, f, first.Receipt)
	if again := open(t, api); len(again.Runs) != 0 || len(kerneltest.All(t, f, kernel.Tasks)) != 0 {
		t.Errorf("got %+v", again.Runs)
	}
	// Another bill still counts, and so does this one for a workflow that has done nothing for it.
	kerneltest.Seed(t, f, kernel.Recurring, bill("power", day(time.March, 18)))
	put(t, f, kernel.Transactions, domain.Transaction{ID: "pay", AccountID: "checking", Date: day(time.March, 18), Payee: "Work", Desc: "Work", Amount: usd(500000)})
	next := open(t, api)
	ran := map[string]int{}
	for _, run := range next.Runs {
		ran[run.WorkflowID]++
	}
	// Each due date is a run of its own: power for both, and rent for the one that waited for the money.
	if len(next.Runs) != 3 || ran["bill"] != 1 || ran["not yet"] != 2 {
		t.Errorf("got %+v", next.Runs)
	}
}

// A bill that books itself moves on to its next due date before anybody asks for bills that are due.
func TestABillThatBooksItselfCounts(t *testing.T) {
	f, api := members(t, flow("bill", workflow.TriggerBillDue, todo("Look at the bill")))
	rent := bill("rent", day(time.March, 18))
	rent.Autopost = true
	kerneltest.Seed(t, f, kernel.Recurring, rent)
	book(t, f, "rent", day(time.March, 18), day(time.March, 18))
	if first := open(t, api); len(first.Runs) != 1 {
		t.Fatalf("got %+v", first.Runs)
	}
	for range 2 {
		if again := open(t, api); len(again.Runs) != 0 {
			t.Errorf("it counted twice: %+v", again.Runs)
		}
	}
	// The app stays closed over the next due date.
	f.Clock.Set(at(time.April, 25))
	book(t, f, "rent", day(time.April, 18), day(time.April, 18))
	late := open(t, api)
	if len(late.Runs) != 1 {
		t.Fatalf("a due date that passed did not count: %+v", late.Runs)
	}
	undo(t, f, late.Receipt)
	if again := open(t, api); len(again.Runs) != 0 {
		t.Errorf("what was taken back came again: %+v", again.Runs)
	}
}

func TestBookingsThatDoNotStartAWorkflow(t *testing.T) {
	f, api := members(t, flow("bill", workflow.TriggerBillDue, off, todo("Look at the bill")))
	rent := bill("rent", day(time.March, 10))
	rent.Autopost = true
	kerneltest.Seed(t, f, kernel.Recurring, rent)
	book(t, f, "rent", day(time.March, 10), day(time.March, 10))
	open(t, api)
	must[kernel.Receipt](t)(api.SetOn(t.Context(), "bill", true))
	if runs := open(t, api).Runs; len(runs) != 0 {
		t.Errorf("a bill from before it was turned on counts: %+v", runs)
	}
	// Turned off and on again, it does not catch up either.
	must[kernel.Receipt](t)(api.SetOn(t.Context(), "bill", false))
	open(t, api)
	f.Clock.Set(at(time.April, 12))
	book(t, f, "rent", day(time.April, 10), day(time.April, 10))
	open(t, api)
	must[kernel.Receipt](t)(api.SetOn(t.Context(), "bill", true))
	if runs := open(t, api).Runs; len(runs) != 0 {
		t.Errorf("a bill from while it was off counts: %+v", runs)
	}
	// Somebody who pays before the due date has nothing left to be told.
	book(t, f, "rent", day(time.April, 14), day(time.April, 11))
	f.Clock.Set(at(time.April, 14))
	if runs := open(t, api).Runs; len(runs) != 0 {
		t.Errorf("a bill that was paid early counts: %+v", runs)
	}
}

// The bill of an archived debt waits, so it starts nothing until the debt is back.
func TestABillOfAnArchivedDebtStartsNothing(t *testing.T) {
	f, api := members(t, flow("bill", workflow.TriggerBillDue, todo("Pay the bill")))
	loan := domain.Account{ID: "loan", Name: "Loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", Archived: true}
	rate := bill("rate", day(time.March, 18))
	rate.PaysAccountID = loan.ID
	kerneltest.Seed(t, f, kernel.Accounts, loan)
	kerneltest.Seed(t, f, kernel.Recurring, rate)
	if runs := open(t, api).Runs; len(runs) != 0 {
		t.Errorf("it counted: %+v", runs)
	}
	loan.Archived = false
	put(t, f, kernel.Accounts, loan)
	if runs := open(t, api).Runs; len(runs) != 1 {
		t.Errorf("it did not come back with its debt: %+v", runs)
	}
}

// The day a payment was moved to counts, not the one in its rhythm.
func TestABillThatWasMovedCountsOnItsNewDay(t *testing.T) {
	f, api := members(t, flow("bill", workflow.TriggerBillDue, todo("Pay the bill")))
	rent := bill("rent", day(time.March, 17))
	rent.Moves = []domain.DueMove{{From: day(time.March, 17), To: day(time.March, 20)}}
	kerneltest.Seed(t, f, kernel.Recurring, rent)
	if runs := open(t, api).Runs; len(runs) != 0 {
		t.Errorf("it counted before its day: %+v", runs)
	}
	f.Clock.Set(at(time.March, 20))
	if runs := open(t, api).Runs; len(runs) != 1 {
		t.Errorf("it did not count on its day: %+v", runs)
	}
}

func TestAViewerStartsNothing(t *testing.T) {
	f, api := members(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), todo("Check")))
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.RunDue(t.Context()); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("got %v", err)
	}
}

func TestMarksThatCannotBeReadStopTheWork(t *testing.T) {
	f, api := members(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), todo("Check")))
	change(t, f, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, "workflow-handled:pay", "2026-03-18 soon")
	})
	if _, err := api.RunDue(t.Context()); err == nil {
		t.Error("a mark that cannot be read was passed over")
	}
	f, api = members(t, flow("bill", workflow.TriggerBillDue, todo("Pay the bill")))
	rent := bill("rent", day(time.April, 18))
	rent.Autopost = true
	kerneltest.Seed(t, f, kernel.Recurring, rent)
	change(t, f, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, bills.BookedKey("rent", day(time.March, 18)), "nonsense")
	})
	if _, err := api.RunDue(t.Context()); err == nil {
		t.Error("a booking that cannot be read was passed over")
	}
}

// The app can be closed at any moment, so there must be none at which the work is saved and the note
// about it is not. Otherwise work that somebody takes back came once more (#773).
func TestTheNoteIsSavedWithTheWork(t *testing.T) {
	for name, takeBack := range map[string]func(*testing.T, *kerneltest.Fixture, kernel.Receipt){
		"from the message": undo,
		"from the history": func(t *testing.T, f *kerneltest.Fixture, receipt kernel.Receipt) {
			if _, err := f.Kernel.Reverse(t.Context(), receipt.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := members(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), todo("Check")),
				flow("bill", workflow.TriggerBillDue, todo("Pay the bill")))
			kerneltest.Seed(t, f, kernel.Recurring, bill("rent", day(time.March, 18)))
			full := errors.New("the app is closed")
			f.Store.BeforeCommit(func() { f.Store.BeforeCommit(func() { f.Store.FailCommits(full) }) })
			done, err := api.RunDue(t.Context())
			if err != nil || len(done.Runs) != 2 || len(kerneltest.All(t, f, kernel.Tasks)) != 2 {
				t.Fatalf("got %+v and %v", done, err)
			}
			f.Store.BeforeCommit(nil)
			takeBack(t, f, done.Receipt)
			if len(kerneltest.All(t, f, kernel.Tasks)) != 0 || len(kerneltest.All(t, f, kernel.WorkflowRuns)) != 0 {
				t.Fatal("taking it back left something")
			}
			if again := open(t, api); len(again.Runs) != 0 || len(kerneltest.All(t, f, kernel.Tasks)) != 0 {
				t.Errorf("it was done again: %+v", again.Runs)
			}
		})
	}
}

func TestWorkThatCannotBeSavedIsDoneAtTheNextOpening(t *testing.T) {
	f, api := members(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), todo("Check")))
	full := errors.New("disk full")
	f.Store.FailCommits(full)
	if done, err := api.RunDue(t.Context()); !errors.Is(err, full) || len(done.Runs) != 0 {
		t.Errorf("got %+v and %v", done, err)
	}
	f.Store.FailCommits(nil)
	if done := open(t, api); len(done.Runs) != 1 || len(kerneltest.All(t, f, kernel.Tasks)) != 1 {
		t.Errorf("got %+v", done.Runs)
	}
}
