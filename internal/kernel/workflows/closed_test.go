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
