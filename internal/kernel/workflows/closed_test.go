// SPDX-License-Identifier: MIT

package workflows_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// booked is a bill that the app books for a day.
func booked(id string, on time.Time, minor int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Payee: id, Desc: id, CategoryID: "food", Date: on, Amount: usd(minor), Source: domain.TxnSourceRecurring}
}

// The app was closed over the end of a month. The bill of the 28th counts in its own month, and the workflow does what
// it would have done on that day: also its transfer belongs to that month, and the to-do is about its budget.
func TestABudgetThatWentOverWhileTheAppWasClosed(t *testing.T) {
	for name, days := range map[string][]time.Time{
		"open every day": {day(time.March, 28), day(time.April, 2)},
		"closed":         {day(time.April, 2)},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t, flow("over", workflow.TriggerBudgetExceeded, does(workflow.Action{Kind: workflow.ActionFlagBudgetOver}), move("checking", "savings", 700, "k:{period}")))
			bills := []domain.Transaction{booked("gym", day(time.March, 28), -11000), booked("tea", day(time.March, 30), -100), booked("gas", day(time.April, 2), -12000)}
			for _, on := range days {
				f.Clock.Set(on.Add(9 * time.Hour))
				var due []domain.Transaction
				for len(bills) > 0 && !bills[0].Date.After(on) {
					due, bills = append(due, bills[0]), bills[1:]
				}
				put(t, f, kernel.Transactions, due...)
			}
			if n := len(page(t, api).Runs); n != 2 {
				t.Errorf("%d runs, want one for March and one for April", n)
			}
			moved := int64(0)
			for _, txn := range kerneltest.All(t, f, kernel.Transactions) {
				if txn.AccountID == "savings" {
					moved += txn.Amount.Amount
				}
			}
			if tasks := kerneltest.All(t, f, kernel.Tasks); moved != 1400 || len(tasks) != 1 || tasks[0].RelatedID != "food" {
				t.Errorf("moved %d and added %+v", moved, tasks)
			}
		})
	}
}

// What somebody enters or imports today for an earlier month is no news of that month.
func TestAnOldPurchaseStartsNothing(t *testing.T) {
	f, api := household(t, flow("over", workflow.TriggerBudgetExceeded, todo("Slow down")))
	old := booked("old", day(time.February, 3), -11000)
	old.Source = domain.TxnSourceImported
	put(t, f, kernel.Transactions, old)
	if n := len(page(t, api).Runs); n != 0 {
		t.Errorf("%d runs", n)
	}
}

func TestEachGoalThatIsReachedCounts(t *testing.T) {
	f, api := household(t, flow("party", workflow.TriggerGoalReached, move("checking", "savings", 700, "")))
	goal := func(id string, saved int64) domain.Goal {
		return domain.Goal{ID: id, Name: id, TargetAmount: usd(1000), CurrentAmount: usd(saved)}
	}
	kerneltest.Seed(t, f, kernel.Goals, goal("bike", 0), goal("sofa", 0), goal("trip", 0))
	receipt := put(t, f, kernel.Goals, goal("bike", 1000), goal("sofa", 1000), goal("trip", 999))
	runs := page(t, api).Runs
	if len(runs) != 2 {
		t.Fatalf("%d runs for two goals", len(runs))
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || len(page(t, api).Runs) != 0 {
		t.Errorf("one Undo leaves %d runs: %v", len(page(t, api).Runs), err)
	}
}

// waits is a workflow that has waited for bills since a day.
func waits(id string, since time.Time, options ...option) workflow.Workflow {
	w := flow(id, workflow.TriggerBillDue, options...)
	w.Trigger.Since = since
	return w
}

// Every due date since the workflow was made starts it once, whether the app was opened every day or once, and also
// while an earlier one is not paid. Those from before do not.
func TestEveryDueDateSinceTheWorkflowWasMade(t *testing.T) {
	weekly := bill("lesson", day(time.March, 5))
	weekly.Cadence = domain.CadenceWeekly
	for name, step := range map[string]int{"every day": 1, "once": 29} {
		t.Run(name, func(t *testing.T) {
			f, api := members(t, waits("save", day(time.March, 9), move("checking", "savings", 700, "")))
			kerneltest.Seed(t, f, kernel.Recurring, weekly)
			ran, often := 0, []kernel.Notice(nil)
			for d := 9 + step - 1; d <= 9+28; d += step {
				f.Clock.Set(at(time.March, d))
				due := open(t, api)
				ran += len(due.Runs)
				often = append(often, due.Notices...)
			}
			// March 12, 19 and 26 and April 2.
			if ran != 4 {
				t.Errorf("it ran %d times, want 4", ran)
			}
			told := slices.ContainsFunc(often, func(n kernel.Notice) bool {
				return n.Code == workflows.NoticeOften && n.Args[0] == "Name of save" && n.Args[1] == 4
			})
			if told != (step > 1) {
				t.Errorf("notices %+v", often)
			}
		})
	}
}

// A transfer that is done once a month belongs to the month of the due date and not to the one in which it is caught up.
func TestATransferForABillBelongsToTheMonthOfItsDueDate(t *testing.T) {
	for name, days := range map[string][]time.Time{
		"open every month": {day(time.March, 31), day(time.April, 30)},
		"closed":           {day(time.April, 30)},
	} {
		f, api := members(t, waits("save", day(time.March, 18), move("checking", "savings", 700, "k:{period}")))
		rent := bill("rent", day(time.March, 31))
		rent.DueDay = 31
		kerneltest.Seed(t, f, kernel.Recurring, rent)
		for _, on := range days {
			f.Clock.Set(on.Add(9 * time.Hour))
			open(t, api)
		}
		if n := len(kerneltest.All(t, f, kernel.Transactions)); n != 4 {
			t.Errorf("%s: %d entries, want two transfers", name, n)
		}
	}
}

// Switching off and on again starts the count anew, taking that back does not, and neither does another edit.
func TestTheDayFromWhichDueDatesCount(t *testing.T) {
	since := func(t *testing.T, f *kerneltest.Fixture) time.Time {
		return find(t, f, kernel.Workflows, "w").Trigger.Since
	}
	f, api := members(t)
	f.Clock.Set(at(time.March, 9))
	draft := workflows.Draft{ID: "w", Name: "Pay", On: true, Start: workflows.Start{Kind: workflows.StartBillDue},
		Actions: []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "Pay the bill"}}}
	must[kernel.Receipt](t)(api.Add(t.Context(), draft))
	if got := since(t, f); !got.Equal(day(time.March, 9)) {
		t.Fatalf("a new one counts from %v", got)
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("rent", day(time.March, 11)))

	f.Clock.Set(at(time.March, 10))
	off := must[kernel.Receipt](t)(api.SetOn(t.Context(), "w", false))
	if got := since(t, f); !got.IsZero() {
		t.Errorf("one that is off counts from %v", got)
	}
	undo(t, f, off)
	if got := since(t, f); !got.Equal(day(time.March, 9)) {
		t.Errorf("after the Undo it counts from %v", got)
	}
	must[kernel.Receipt](t)(api.SetOn(t.Context(), "w", false))
	f.Clock.Set(at(time.March, 12))
	if due := open(t, api); len(due.Runs) != 0 {
		t.Errorf("one that is off ran: %+v", due.Runs)
	}
	must[kernel.Receipt](t)(api.SetOn(t.Context(), "w", true))
	if due := open(t, api); len(due.Runs) != 0 || !since(t, f).Equal(day(time.March, 12)) {
		t.Errorf("it counts the due date from when it was off: %+v, from %v", due.Runs, since(t, f))
	}
	f.Clock.Set(at(time.April, 20))
	if due := open(t, api); len(due.Runs) != 1 {
		t.Errorf("the next due date: %+v", due.Runs)
	}
}

// While the condition of a workflow does not hold, a due date stays open for it, and those after it wait behind it.
func TestADueDateWaitsForTheCondition(t *testing.T) {
	f, api := members(t, waits("w", day(time.March, 9), when("net_worth > 1000"), todo("Celebrate")))
	kerneltest.Seed(t, f, kernel.Recurring, bill("rent", day(time.March, 10)))
	f.Clock.Set(at(time.April, 12))
	if due := open(t, api); len(due.Runs) != 0 {
		t.Fatalf("got %+v", due.Runs)
	}
	put(t, f, kernel.Transactions, domain.Transaction{ID: "pay", AccountID: "checking", Date: day(time.April, 12), Payee: "Work", Desc: "Work", Amount: usd(500000)})
	if due := open(t, api); len(due.Runs) != 2 {
		t.Errorf("%d runs for two due dates", len(due.Runs))
	}
	if due := open(t, api); len(due.Runs) != 0 {
		t.Errorf("they count again: %+v", due.Runs)
	}
}
