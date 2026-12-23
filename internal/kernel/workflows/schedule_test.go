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
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func due(t *testing.T, api workflows.OldAPI) []workflows.OldRun {
	t.Helper()
	return must[workflows.OldRan](t)(api.RunDue(t.Context())).Runs
}

func TestAScheduledTransferHappensOnceAPeriod(t *testing.T) {
	f, api := household(t, flow("pay", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.January, 31)), move("euro", "savings", 10000, "pyf:pay:{period}")))
	stored := func() []domain.Transaction { return kerneltest.All(t, f, kernel.Transactions) }

	// January's day is only noticed in March. It is made up for once.
	if runs := due(t, api); len(runs) != 1 || runs[0].Event != workflow.TriggerScheduled || runs[0].Effects[0].Amount != money.New(10000, "EUR") {
		t.Fatalf("got %+v", runs)
	}
	if got := stored(); len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	for _, txn := range stored() {
		want := money.New(-10000, "EUR")
		if txn.AccountID == "savings" {
			want = usd(12500)
		}
		if txn.Amount != want || !txn.Date.Equal(day(time.March, 18)) || txn.TransferGroupID == "" {
			t.Errorf("got %+v", txn)
		}
	}
	if next := find(t, f, kernel.Workflows, "pay").Trigger.NextRun; !next.Equal(day(time.March, 31)) {
		t.Errorf("next is %v", next)
	}
	if runs := due(t, api); len(runs) != 0 {
		t.Errorf("it ran twice: %+v", runs)
	}

	// Making up for January does not use up March.
	f.Clock.Set(at(time.March, 31))
	due(t, api)
	if len(stored()) != 4 {
		t.Fatalf("March was left out: %d", len(stored()))
	}
	// By hand in the same month it would move the money again.
	ran := must[workflows.OldRan](t)(api.Run(t.Context(), "r", "pay"))
	same(t, "by hand", states(ran.Runs[0]), []string{"transfer skipped alreadyMoved"})
	if !ran.Runs[0].Idle() || len(stored()) != 4 {
		t.Error("the money moved twice")
	}
	// Deleting the transactions does not bring them back.
	for _, txn := range stored() {
		f.Store.Write(t, kernel.Transactions.Table(), txn.ID, nil)
	}
	ran = must[workflows.OldRan](t)(api.Run(t.Context(), "r2", "pay"))
	same(t, "after deleting", states(ran.Runs[0]), []string{"transfer skipped alreadyMoved"})
}

func TestTwoDevicesBookTheSameTransfer(t *testing.T) {
	pay := flow("pay", workflow.TriggerScheduled, every(domain.CadenceWeekly, day(time.March, 16)),
		move("checking", "savings", 2500, "wf:pay:{period}"), move("checking", "euro", 2500, "wf:pay:{period}"), todo("Check"))
	one, first := household(t, pay)
	two, second := household(t, pay)
	two.Clock.Set(kerneltest.Now.Add(time.Hour))
	due(t, first)
	due(t, second)
	ids := func(f *kerneltest.Fixture) []string {
		var out []string
		for _, rows := range []string{kernel.Transactions.Table(), kernel.Tasks.Table(), kernel.WorkflowRuns.Table()} {
			for id := range f.Store.Dump()[rows] {
				out = append(out, id)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := ids(one); len(got) != 6 {
		t.Errorf("got %q", got)
	}
	same(t, "records", ids(one), ids(two))
}

func TestATransferThatCannotHappenIsNotRecordedAsDone(t *testing.T) {
	f, api := household(t,
		flow("rate", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), move("yen", "savings", 500, "a:{period}")),
		flow("closed", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), move("checking", "old", 500, "b:{period}")),
		flow("gone", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), move("gone", "savings", 500, "c:{period}")))
	ran := must[workflows.OldRan](t)(api.RunDue(t.Context()))
	if len(ran.Runs) != 3 || len(ran.Notices) != 3 {
		t.Fatalf("got %+v", ran)
	}
	want := map[string]string{"rate": "transfer failed noRate", "closed": "transfer failed accountUnusable", "gone": "transfer failed accountGone"}
	for _, run := range ran.Runs {
		same(t, run.WorkflowID, states(run), []string{want[run.WorkflowID]})
	}
	account := find(t, f, kernel.Accounts, "old")
	account.Archived = false
	put(t, f, kernel.Accounts, account)
	again := must[workflows.OldRan](t)(api.Run(t.Context(), "r", "closed"))
	same(t, "once the account is open", states(again.Runs[0]), []string{"transfer"})
	if len(kerneltest.All(t, f, kernel.Transactions)) != 2 {
		t.Error("the failed transfer blocked the month")
	}
}

func TestASchedulePlansItsNextDayWhateverHappens(t *testing.T) {
	f, api := household(t,
		flow("no", workflow.TriggerScheduled, every(domain.CadenceQuarterly, day(time.March, 18)), when("net_worth > 1000000"), notify("x")),
		flow("broken", workflow.TriggerScheduled, every(domain.CadenceDaily, day(time.March, 17)), when("gone > 1"), notify("x")),
		flow("unplanned", workflow.TriggerScheduled, every(domain.CadenceWeekly, time.Time{}), notify("x")),
		flow("later", workflow.TriggerScheduled, every(domain.CadenceYearly, day(time.March, 19)), notify("x")))
	if runs := due(t, api); len(runs) != 0 {
		t.Errorf("got %+v", runs)
	}
	for id, want := range map[string]time.Time{"no": day(time.June, 18), "broken": day(time.March, 19), "unplanned": day(time.March, 25), "later": day(time.March, 19)} {
		if got := find(t, f, kernel.Workflows, id).Trigger.NextRun; !got.Equal(want) {
			t.Errorf("%s: next is %v, want %v", id, got, want)
		}
	}
}

func TestABillCountsOncePerDueDate(t *testing.T) {
	f, api := household(t, flow("bill", workflow.TriggerBillDue, todo("Pay the bill")), flow("broken", workflow.TriggerBillDue, when("gone > 1"), notify("x")))
	bill := func(id string, amount int64, next time.Time) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: "checking", CategoryID: "food", Amount: usd(amount), Cadence: domain.CadenceMonthly, NextDue: next}
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("pay", 300000, day(time.March, 10)), bill("later", -1000, day(time.March, 19)))
	if runs := due(t, api); len(runs) != 0 {
		t.Errorf("a paycheck or a bill that is not due started it: %+v", runs)
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("rent", -90000, day(time.March, 18)))
	if runs := due(t, api); len(runs) != 1 || runs[0].Event != workflow.TriggerBillDue {
		t.Errorf("got %+v", runs)
	}
	if runs := due(t, api); len(runs) != 0 {
		t.Errorf("starting the app again repeated it: %+v", runs)
	}
	f.Clock.Set(at(time.March, 19))
	if runs := due(t, api); len(runs) != 1 {
		t.Errorf("the next bill did not count: %+v", runs)
	}
}

// A bill that is paused, or that somebody cancelled, is not due.
func TestABillThatStoppedStartsNothing(t *testing.T) {
	f, api := household(t, flow("bill", workflow.TriggerBillDue, todo("Pay the bill")))
	bill := func(id string) domain.Recurring {
		return domain.Recurring{ID: id, Label: id, AccountID: "checking", CategoryID: "food", Amount: usd(-1000), Cadence: domain.CadenceMonthly, NextDue: day(time.March, 18)}
	}
	paused := bill("Gym")
	paused.Paused = true
	kerneltest.Seed(t, f, kernel.Recurring, paused, bill("Films"))
	kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{ID: "c", SubName: "Films", CancelledOn: day(time.March, 2)})
	if runs := due(t, api); len(runs) != 0 {
		t.Errorf("got %+v", runs)
	}
	paused.Paused = false
	put(t, f, kernel.Recurring, paused)
	if runs := due(t, api); len(runs) != 1 {
		t.Errorf("a bill that goes on again does not count: %+v", runs)
	}
}

func TestErrandsAreDoneOnce(t *testing.T) {
	ask := workflow.Action{Kind: workflow.ActionAgentRun, Prompt: "How was {{ 1 + 1 }}?"}
	f, api := household(t,
		flow("w", workflow.TriggerScheduled, every(domain.CadenceYearly, day(time.March, 18)),
			does(workflow.Action{Kind: workflow.ActionPostRecurring}, ask, workflow.Action{Kind: workflow.ActionApplyRules})),
		flow("x", workflow.TriggerScheduled, every(domain.CadenceYearly, day(time.March, 18)), does(workflow.Action{Kind: workflow.ActionPostRecurring})))
	runs := due(t, api)
	same(t, "waiting", states(runs[0]), []string{"postRecurring waiting", "agentRun waiting", "applyRules waiting"})
	same(t, "the second of its kind", states(runs[1]), []string{"postRecurring skipped oncePerChange"})
	errands := must[[]workflows.Errand](t)(api.Errands(t.Context()))
	if len(errands) != 3 || errands[1].Question != "How was 2?" || errands[2].Place != 2 {
		t.Fatalf("got %+v", errands)
	}
	latest := func() []string { return states(*rowOf(t, api, "w").Last) }
	for _, errand := range errands {
		must[kernel.Receipt](t)(api.Begin(t.Context(), errand))
		if _, err := api.Begin(t.Context(), errand); err == nil {
			t.Error("an errand was begun twice")
		}
	}
	same(t, "begun", latest(), []string{"postRecurring started", "agentRun started", "applyRules started"})
	must[kernel.Receipt](t)(api.Finish(t.Context(), errands[0], ""))
	must[kernel.Receipt](t)(api.Finish(t.Context(), errands[1], workflows.ProblemNoAssistant))
	if _, err := api.Finish(t.Context(), errands[0], ""); err == nil {
		t.Error("an errand was finished twice")
	}
	if left := must[[]workflows.Errand](t)(api.Errands(t.Context())); len(left) != 0 {
		t.Errorf("left over: %+v", left)
	}
	f.Clock.Set(at(time.April, 18))
	same(t, "a month later", latest(), []string{"postRecurring", "agentRun failed noAssistant", "applyRules failed unfinished"})
	for _, wrong := range []workflows.Errand{{RunID: "gone"}, {RunID: errands[0].RunID, Place: 9}, {RunID: errands[0].RunID, Place: -1}} {
		if _, err := api.Begin(t.Context(), wrong); err == nil {
			t.Errorf("%+v was begun", wrong)
		}
	}
}

func TestAnOldErrandLapses(t *testing.T) {
	f, api := household(t, flow("w", workflow.TriggerManual, does(workflow.Action{Kind: workflow.ActionAgentRun, Prompt: "How was this week?"})))
	must[workflows.OldRan](t)(api.Run(t.Context(), "r", "w"))
	f.Clock.Set(at(time.March, 27))
	if left := must[[]workflows.Errand](t)(api.Errands(t.Context())); len(left) != 0 {
		t.Errorf("got %+v", left)
	}
	same(t, "lapsed", states(page(t, api).Runs[0]), []string{"agentRun failed lapsed"})
}

func TestOldRunsAreShownWithTheDayTheyKnow(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.WorkflowRuns,
		workflow.Run{ID: "a", WorkflowID: "w", At: "2026-03-01T00:00:00Z", Matched: true, Effects: []workflow.Effect{{Kind: workflow.ActionNotify, Summary: "Notify: hi"}}},
		workflow.Run{ID: "b", WorkflowID: "w", At: "nonsense"},
		workflow.Run{ID: "c", WorkflowID: "w", At: "2026-03-02T10:00:00+01:00"})
	runs := page(t, api).Runs
	if len(runs) != 3 || runs[0].ID != "c" || runs[0].DayOnly || runs[1].ID != "a" || !runs[1].DayOnly || !runs[1].At.Equal(day(time.March, 1)) || !runs[2].DayOnly {
		t.Errorf("got %+v", runs)
	}
}

// An import saves its transactions without the kernel and leaves the to-dos for budgets as an errand.
func TestTheBudgetsOfAnImportAreFlaggedWhenTheErrandIsTakenOn(t *testing.T) {
	f, api := household(t)
	left := workflow.Effect{Kind: workflow.ActionFlagBudgetOver, State: workflow.EffectWaiting}
	kerneltest.Seed(t, f, kernel.WorkflowRuns,
		workflow.Run{ID: "early", WorkflowID: "w", At: "2026-03-18T08:00:00Z", Matched: true, Effects: []workflow.Effect{left}},
		workflow.Run{ID: "late", WorkflowID: "w", At: "2026-03-18T09:00:00Z", Matched: true, Effects: []workflow.Effect{left}})
	errands := must[[]workflows.Errand](t)(api.Errands(t.Context()))
	if len(errands) != 2 || errands[0].RunID != "early" {
		t.Fatalf("got %+v", errands)
	}
	must[kernel.Receipt](t)(api.Begin(t.Context(), errands[0]))
	if tasks := kerneltest.All(t, f, kernel.Tasks); len(tasks) != 0 {
		t.Errorf("no budget is over, but got %+v", tasks)
	}
	put(t, f, kernel.Transactions, purchase("1", "Shop", -10100))
	must[kernel.Receipt](t)(api.Begin(t.Context(), errands[1]))
	if tasks := kerneltest.All(t, f, kernel.Tasks); len(tasks) != 1 || tasks[0].RelatedID != "food" {
		t.Errorf("got %+v", tasks)
	}
	runs := page(t, api).Runs
	same(t, "with a budget over", states(runs[0]), []string{"flagBudgetOver"})
	same(t, "with none over", states(runs[1]), []string{"flagBudgetOver skipped noneOver"})
}
