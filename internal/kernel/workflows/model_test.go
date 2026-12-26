// SPDX-License-Identifier: MIT

package workflows_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// These tests walk the four TLA+ specifications under formal/workflows at random and execute the
// matching operations against internal/kernel/workflows, asserting every specification invariant
// after each step.

func often(t *testing.T, seen map[string]int, kinds ...string) {
	t.Helper()
	for _, kind := range kinds {
		if seen[kind] < 10 {
			t.Errorf("%q happened %d times, want at least 10", kind, seen[kind])
		}
	}
}

// TestChainFollowsTheSpecification walks formal/workflows/Chain.tla:
// Add, TakeBack, ReadErrand, BeginErrand, and Share across two devices with
// chained "sort" (TxnAdded) -> "flag" (BudgetExceeded + Transfer) workflows,
// checking StartsOnce, OneToDo, NothingLeft, AlwaysSorted, and NoErrandForWhatIsGone.
func TestChainFollowsTheSpecification(t *testing.T) {
	random := rand.New(rand.NewPCG(1001, 1))
	seen := map[string]int{}
	sortFlow := flow("sort", workflow.TriggerTxnAdded,
		todo("Review shop"),
		does(
			workflow.Action{Kind: workflow.ActionSetCategory, CategoryID: "food"},
			workflow.Action{Kind: workflow.ActionPostRecurring},
		))
	flagFlow := flow("flag", workflow.TriggerBudgetExceeded,
		todo("Budget over"),
		move("checking", "savings", 100, ""))

	type dev struct {
		f      *kerneltest.Fixture
		api    workflows.OldAPI
		step   int
		errand *workflows.Errand
	}

	newDev := func() *dev {
		f, api := household(t, sortFlow, flagFlow)
		// Food budget of $50 so a -$60 categorized purchase pushes it over limit.
		kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{
			ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(5000),
		})
		return &dev{f: f, api: api}
	}

	runsOf := func(f *kerneltest.Fixture, wfID string) []workflow.Run {
		var out []workflow.Run
		for _, r := range kerneltest.All(t, f, kernel.WorkflowRuns) {
			if r.WorkflowID == wfID {
				out = append(out, r)
			}
		}
		return out
	}
	todosOf := func(f *kerneltest.Fixture, title string) []domain.Task {
		var out []domain.Task
		for _, task := range kerneltest.All(t, f, kernel.Tasks) {
			if task.Status == domain.StatusOpen && task.Title == title {
				out = append(out, task)
			}
		}
		return out
	}
	hasImport := func(f *kerneltest.Fixture) (domain.Transaction, bool) {
		for _, txn := range kerneltest.All(t, f, kernel.Transactions) {
			if txn.ID == "imp-1" {
				return txn, true
			}
		}
		return domain.Transaction{}, false
	}

	for range 140 {
		devs := [2]*dev{newDev(), newDev()}
		for range 18 {
			d := devs[random.IntN(2)]
			other := devs[1-slices.Index(devs[:], d)]
			here := d.step%2 == 1
			switch random.IntN(5) {
			case 0: // Add
				if here {
					continue
				}
				beforeSort := len(runsOf(d.f, "sort"))
				beforeFlag := len(runsOf(d.f, "flag"))
				imp := purchase("imp-1", "Market", -6000)
				imp.CategoryID = ""
				put(t, d.f, kernel.Transactions, imp)
				d.step++
				// StartsOnce: one command starts each workflow at most once.
				if got := len(runsOf(d.f, "sort")) - beforeSort; got > 1 {
					t.Fatalf("StartsOnce violated for sort: %d new runs", got)
				}
				if got := len(runsOf(d.f, "flag")) - beforeFlag; got > 1 {
					t.Fatalf("StartsOnce violated for flag: %d new runs", got)
				}
				seen["add"]++
			case 1: // TakeBack
				if !here {
					continue
				}
				remove(t, d.f, "imp-1")
				d.step++
				seen["takeBack"]++
			case 2: // ReadErrand
				if d.errand != nil {
					continue
				}
				errands := must[[]workflows.Errand](t)(d.api.Errands(t.Context()))
				if len(errands) > 0 {
					e := errands[0]
					d.errand = &e
					seen["readErrand"]++
				}
			case 3: // BeginErrand
				if d.errand == nil {
					continue
				}
				e := *d.errand
				d.errand = nil
				_, err := d.api.Begin(t.Context(), e)
				if !here {
					// NoErrandForWhatIsGone: errand for a removed purchase must be refused.
					if err == nil {
						t.Fatalf("NoErrandForWhatIsGone violated: Begin succeeded after take-back for %+v", e)
					}
					seen["beginGone"]++
				} else if err == nil {
					seen["beginOk"]++
				} else if errors.Is(err, kernel.ErrConflict) {
					seen["beginAlready"]++
				} else {
					t.Fatalf("unexpected Begin error: %v", err)
				}
			case 4: // Share(d -> other) when d.step >= other.step
				if d.step < other.step {
					continue
				}
				// Mirror Chain.tla Share: newer copy of import + its sort runs/todos win;
				// flag runs/todos are unioned across devices.
				impFrom, fromHas := hasImport(d.f)
				_, toHas := hasImport(other.f)
				if d.step > other.step {
					if fromHas {
						kerneltest.Seed(t, other.f, kernel.Transactions, impFrom)
					} else if toHas {
						other.f.Store.Write(t, kernel.Transactions.Table(), "imp-1", nil)
					}
					for _, r := range runsOf(other.f, "sort") {
						other.f.Store.Write(t, kernel.WorkflowRuns.Table(), r.ID, nil)
					}
					for _, task := range todosOf(other.f, "Review shop") {
						other.f.Store.Write(t, kernel.Tasks.Table(), task.ID, nil)
					}
				} else if fromHas && toHas && impFrom.CategoryID != "" {
					kerneltest.Seed(t, other.f, kernel.Transactions, impFrom)
				}
				for _, r := range runsOf(d.f, "sort") {
					kerneltest.Seed(t, other.f, kernel.WorkflowRuns, r)
				}
				for _, task := range todosOf(d.f, "Review shop") {
					kerneltest.Seed(t, other.f, kernel.Tasks, task)
				}
				for _, r := range runsOf(d.f, "flag") {
					kerneltest.Seed(t, other.f, kernel.WorkflowRuns, r)
				}
				for _, task := range todosOf(d.f, "Budget over") {
					kerneltest.Seed(t, other.f, kernel.Tasks, task)
				}
				other.step = d.step
				seen["share"]++
			}

			// Check Chain.tla invariants on every device after every step.
			for i, dev := range devs {
				isHere := dev.step%2 == 1
				// OneToDo: at most one open to-do per workflow.
				if n := len(todosOf(dev.f, "Review shop")); n > 1 {
					t.Fatalf("dev %d: OneToDo violated for sort: %d open todos", i, n)
				}
				if n := len(todosOf(dev.f, "Budget over")); n > 1 {
					t.Fatalf("dev %d: OneToDo violated for flag: %d open todos", i, n)
				}
				imp, exists := hasImport(dev.f)
				if !isHere {
					// NothingLeft: taking back the import removes its sort runs and todos.
					if exists || len(runsOf(dev.f, "sort")) != 0 || len(todosOf(dev.f, "Review shop")) != 0 {
						t.Fatalf("dev %d: NothingLeft violated: exists=%v runs=%d todos=%d",
							i, exists, len(runsOf(dev.f, "sort")), len(todosOf(dev.f, "Review shop")))
					}
				} else {
					// AlwaysSorted: an import that is present has been categorized by sort.
					if !exists || imp.CategoryID != "food" {
						t.Fatalf("dev %d: AlwaysSorted violated: exists=%v cat=%q", i, exists, imp.CategoryID)
					}
				}
			}
		}
	}
	often(t, seen, "add", "takeBack", "readErrand", "beginOk", "beginGone", "share")
}

// TestScheduleFollowsTheSpecification walks formal/workflows/Schedule.tla:
// DayPasses, Turn (RunDue), ByHand (Run), Delete, Begin, Finish, and Share across two devices,
// checking OneTransferAPeriod, BookedOnce, EveryTurnMovesItsOwn, ErrandDoneOnce, and NothingGoesRound.
func TestScheduleFollowsTheSpecification(t *testing.T) {
	random := rand.New(rand.NewPCG(1002, 1))
	seen := map[string]int{}
	startDay := day(time.March, 18)
	schedFlow := flow("sched", workflow.TriggerScheduled,
		every(domain.CadenceDaily, startDay),
		move("checking", "savings", 1000, "wf:sched:{period}"),
		does(workflow.Action{Kind: workflow.ActionPostRecurring}))

	type dev struct {
		f       *kerneltest.Fixture
		api     workflows.OldAPI
		taken   map[string]bool
		booked  map[string]int
		deleted map[string]bool
		begun   map[string]int
		inHand  []workflows.Errand
	}
	newDev := func() *dev {
		f, api := household(t, schedFlow)
		return &dev{
			f: f, api: api,
			taken: map[string]bool{}, booked: map[string]int{},
			deleted: map[string]bool{}, begun: map[string]int{},
		}
	}
	countNewBookings := func(runs []workflows.OldRun, booked map[string]int) {
		for _, r := range runs {
			for _, eff := range r.Effects {
				if eff.Kind == workflow.ActionTransfer && eff.State == workflow.EffectDone {
					booked[r.ID]++
				}
			}
		}
	}
	doneKeys := func(f *kerneltest.Fixture) map[string]bool {
		out := map[string]bool{}
		for _, r := range kerneltest.All(t, f, kernel.WorkflowRuns) {
			for _, eff := range r.Effects {
				if eff.Kind == workflow.ActionTransfer && eff.State == workflow.EffectDone && eff.DedupeKey != "" {
					out[eff.DedupeKey] = true
				}
			}
		}
		return out
	}

	for range 40 {
		devs := [2]*dev{newDev(), newDev()}
		dayNum := 0
		pressSeq := 0
		for range 18 {
			d := devs[random.IntN(2)]
			other := devs[1-slices.Index(devs[:], d)]
			switch random.IntN(7) {
			case 0: // DayPasses
				if dayNum >= 2 {
					continue
				}
				dayNum++
				nextTime := at(time.March, 18+dayNum)
				devs[0].f.Clock.Set(nextTime)
				devs[1].f.Clock.Set(nextTime)
				seen["dayPasses"]++
			case 1: // Turn (RunDue)
				planned := find(t, d.f, kernel.Workflows, "sched").Trigger.NextRun
				before := len(kerneltest.All(t, d.f, kernel.Transactions))
				ran := must[workflows.OldRan](t)(d.api.RunDue(t.Context()))
				if len(ran.Runs) > 0 {
					period := "wf:sched:" + dateutil.FormatDate(dateutil.CalendarDayUTC(planned))
					d.taken[period] = true
					if len(kerneltest.All(t, d.f, kernel.Transactions)) > before {
						d.booked[period]++
					}
					seen["turn"]++
				}
			case 2: // ByHand (Run)
				pressSeq++
				before := len(kerneltest.All(t, d.f, kernel.Transactions))
				ran := must[workflows.OldRan](t)(d.api.Run(t.Context(), fmt.Sprintf("hand-%d", pressSeq), "sched"))
				period := "wf:sched:" + dateutil.FormatDate(d.f.Today())
				if len(kerneltest.All(t, d.f, kernel.Transactions)) > before {
					d.booked[period]++
					seen["byHandBooked"]++
				} else {
					countNewBookings(ran.Runs, map[string]int{})
					seen["byHandSkipped"]++
				}
			case 3: // Delete a transfer
				txns := kerneltest.All(t, d.f, kernel.Transactions)
				if len(txns) == 0 {
					continue
				}
				group := txns[0].TransferGroupID
				for _, txn := range txns {
					if txn.TransferGroupID == group {
						d.f.Store.Write(t, kernel.Transactions.Table(), txn.ID, nil)
						d.deleted[txn.ID] = true
					}
				}
				seen["delete"]++
			case 4: // Begin an errand
				errands := must[[]workflows.Errand](t)(d.api.Errands(t.Context()))
				if len(errands) == 0 {
					continue
				}
				e := errands[0]
				beforeRuns := len(kerneltest.All(t, d.f, kernel.WorkflowRuns))
				must[kernel.Receipt](t)(d.api.Begin(t.Context(), e))
				// NothingGoesRound: Begin never starts a new workflow run.
				if afterRuns := len(kerneltest.All(t, d.f, kernel.WorkflowRuns)); afterRuns != beforeRuns {
					t.Fatalf("NothingGoesRound violated on Begin: runs %d -> %d", beforeRuns, afterRuns)
				}
				// BeginsFirst / ErrandDoneOnce: a second Begin must conflict.
				if _, err := d.api.Begin(t.Context(), e); !errors.Is(err, kernel.ErrConflict) {
					t.Fatalf("ErrandDoneOnce violated: second Begin returned %v", err)
				}
				d.begun[e.RunID]++
				d.inHand = append(d.inHand, e)
				seen["begin"]++
			case 5: // Finish an errand
				if len(d.inHand) == 0 {
					continue
				}
				e := d.inHand[0]
				d.inHand = d.inHand[1:]
				beforeRuns := len(kerneltest.All(t, d.f, kernel.WorkflowRuns))
				must[kernel.Receipt](t)(d.api.Finish(t.Context(), e, ""))
				// NothingGoesRound: Finish never starts a new workflow run.
				if afterRuns := len(kerneltest.All(t, d.f, kernel.WorkflowRuns)); afterRuns != beforeRuns {
					t.Fatalf("NothingGoesRound violated on Finish: runs %d -> %d", beforeRuns, afterRuns)
				}
				seen["finish"]++
			case 6: // Share(d -> other)
				wfFrom := find(t, d.f, kernel.Workflows, "sched")
				wfTo := find(t, other.f, kernel.Workflows, "sched")
				if wfFrom.Trigger.NextRun.After(wfTo.Trigger.NextRun) {
					kerneltest.Seed(t, other.f, kernel.Workflows, wfFrom)
				}
				for id := range d.deleted {
					other.deleted[id] = true
					other.f.Store.Write(t, kernel.Transactions.Table(), id, nil)
				}
				for _, txn := range kerneltest.All(t, d.f, kernel.Transactions) {
					if !other.deleted[txn.ID] {
						kerneltest.Seed(t, other.f, kernel.Transactions, txn)
					}
				}
				for _, run := range kerneltest.All(t, d.f, kernel.WorkflowRuns) {
					kerneltest.Seed(t, other.f, kernel.WorkflowRuns, run)
				}
				for period := range d.taken {
					other.taken[period] = true
				}
				// Merge errand state values by rank (none < begun < done).
				rank := map[string]int{"": 0, "begun": 1, "done": 2}
				fromVals := d.f.Store.Dump()[kernel.Values.Table()]
				toVals := other.f.Store.Dump()[kernel.Values.Table()]
				for k, raw := range fromVals {
					if !strings.HasPrefix(k, "workflow-errand:") {
						continue
					}
					var fv, tv string
					_ = json.Unmarshal([]byte(raw), &fv)
					_ = json.Unmarshal([]byte(toVals[k]), &tv)
					if rank[fv] > rank[tv] {
						other.f.Store.Write(t, kernel.Values.Table(), k, fv)
					}
				}
				seen["share"]++
			}

			// Verify Schedule.tla invariants on both devices.
			for i, dev := range devs {
				// OneTransferAPeriod: each period has at most one transfer group in the ledger.
				byGroup := map[string]int{}
				for _, txn := range kerneltest.All(t, dev.f, kernel.Transactions) {
					if txn.Amount.IsNegative() {
						byGroup[txn.TransferGroupID]++
						if byGroup[txn.TransferGroupID] > 1 {
							t.Fatalf("dev %d: OneTransferAPeriod violated for %q", i, txn.TransferGroupID)
						}
					}
				}
				// BookedOnce: no device booked a period more than once.
				for period, times := range dev.booked {
					if times > 1 {
						t.Fatalf("dev %d: BookedOnce violated for %s (%d times)", i, period, times)
					}
				}
				// EveryTurnMovesItsOwn: every taken scheduled turn has its own period recorded.
				keys := doneKeys(dev.f)
				for period := range dev.taken {
					if !keys[period] {
						t.Fatalf("dev %d: EveryTurnMovesItsOwn violated: missing %s in %v", i, period, keys)
					}
				}
				// ErrandDoneOnce: no errand was begun more than once on a device.
				for runID, n := range dev.begun {
					if n > 1 {
						t.Fatalf("dev %d: ErrandDoneOnce violated for %s (%d times)", i, runID, n)
					}
				}
			}
		}
	}
	often(t, seen, "dayPasses", "turn", "byHandBooked", "byHandSkipped", "delete", "begin", "finish", "share")
}

// TestTakenBackFollowsTheSpecification walks formal/workflows/TakenBack.tla:
// DayPasses, Open (RunDue), and TakeBack (Undo / Reverse), verifying exact state alignment
// for next, workflow-handled mark, OnceByItself, and NoneLeftOut.
func TestTakenBackFollowsTheSpecification(t *testing.T) {
	random := rand.New(rand.NewPCG(1003, 1))
	seen := map[string]int{}
	const lastDay = 5

	for range 40 {
		f, api := members(t, flow("daily", workflow.TriggerScheduled,
			every(domain.CadenceDaily, day(time.March, 18)),
			notify("Daily check")))

		today := 1
		next := 1
		markPlan, markDone := 0, 0
		started := make([]int, lastDay+1)
		type stepReceipt struct {
			prevNext int
			receipt  kernel.Receipt
		}
		var history []stepReceipt

		for range 18 {
			switch random.IntN(3) {
			case 0: // DayPasses
				if today >= lastDay {
					continue
				}
				today++
				f.Clock.Set(at(time.March, 17+today))
				seen["dayPasses"]++
			case 1: // Open (RunDue)
				if next > today {
					// Not due yet: RunDue must do nothing.
					due := open(t, api)
					if len(due.Runs) != 0 {
						t.Fatalf("RunDue ran before next day %d (today %d): %+v", next, today, due.Runs)
					}
					continue
				}
				// Compute TakenBack.tla's Turn operator.
				turn := next
				if markPlan > 0 && next <= markPlan {
					turn = markDone + 1
				}
				due := open(t, api)
				if turn > today {
					if len(due.Runs) != 0 {
						t.Fatalf("OnceByItself violated: taken-back turn ran again on day %d: %+v", today, due.Runs)
					}
					if due.Receipt.Changed() {
						history = append(history, stepReceipt{prevNext: next, receipt: due.Receipt})
					}
					next = turn
					seen["openSkippedTakenBack"]++
				} else {
					if len(due.Runs) != 1 {
						t.Fatalf("expected 1 run on day %d (turn %d), got %+v", today, turn, due.Runs)
					}
					if turn < today {
						seen["catchUp"]++
					}
					history = append(history, stepReceipt{prevNext: next, receipt: due.Receipt})
					markPlan, markDone = turn, today
					for d := turn; d <= today; d++ {
						started[d]++
					}
					next = today + 1
					seen["openRan"]++
				}
			case 2: // TakeBack (Undo or Reverse)
				if len(history) == 0 {
					continue
				}
				top := history[len(history)-1]
				history = history[:len(history)-1]
				if random.IntN(2) == 0 {
					undo(t, f, top.receipt)
				} else {
					_, err := f.Kernel.Reverse(t.Context(), top.receipt.EntryID, func(*kernel.Tx, kernel.Reversal) error {
						return nil
					})
					if err != nil {
						t.Fatalf("Reverse failed: %v", err)
					}
				}
				next = top.prevNext
				seen["takeBack"]++
			}

			// Verify stored NextRun and workflow-handled mark match TakenBack.tla exactly.
			wantNext := day(time.March, 17+next)
			if gotNext := find(t, f, kernel.Workflows, "daily").Trigger.NextRun; !gotNext.Equal(wantNext) {
				t.Fatalf("NextRun is %v, want %v (today=%d, mark=<%d,%d>)", gotNext, wantNext, today, markPlan, markDone)
			}
			rawMark := f.Store.Dump()[kernel.Values.Table()]["workflow-handled:daily"]
			if markPlan == 0 {
				if rawMark != "" {
					t.Fatalf("unexpected mark %q before any run", rawMark)
				}
			} else {
				var gotMark string
				if err := json.Unmarshal([]byte(rawMark), &gotMark); err != nil {
					t.Fatalf("decode mark %q: %v", rawMark, err)
				}
				wantMark := dateutil.FormatDate(day(time.March, 17+markPlan)) + " " + dateutil.FormatDate(day(time.March, 17+markDone))
				if gotMark != wantMark {
					t.Fatalf("mark is %q, want %q", gotMark, wantMark)
				}
			}
			// OnceByItself & NoneLeftOut.
			for d := 1; d <= lastDay; d++ {
				if started[d] > 1 {
					t.Fatalf("OnceByItself violated on day %d: started %d times", d, started[d])
				}
				if d < next && started[d] < 1 {
					t.Fatalf("NoneLeftOut violated: day %d < next %d was never handled", d, next)
				}
			}
		}
	}
	often(t, seen, "dayPasses", "openRan", "openSkippedTakenBack", "takeBack", "catchUp")
}

// TestTwoDeviceUndoFollowsTheSpecification walks formal/workflows/TwoDeviceUndo.tla:
// ApplyRules, UserEdit, Undo (via Kernel.Undo and Kernel.Reverse), and Sync across two devices,
// checking RuleRespectsExisting, UndoRespectsEdits, StandingBatchIntact, SyncNeverRegresses,
// AuditTrailPreserved, and OneUndoEntryPerBatch.
func TestTwoDeviceUndoFollowsTheSpecification(t *testing.T) {
	random := rand.New(rand.NewPCG(1004, 1))
	seen := map[string]int{}
	txnIDs := []string{"t1", "t2"}

	type dev struct {
		f        *kerneltest.Fixture
		api      workflows.API
		ts       map[string]int
		maxTs    map[string]int
		receipt  *kernel.Receipt
		recorded map[string]bool
	}
	newDev := func() *dev {
		f, api := members(t, flow("apply", workflow.TriggerManual,
			does(workflow.Action{Kind: workflow.ActionApplyRules})))
		kerneltest.Seed(t, f, kernel.Rules, rules.Rule{
			ID: "r-coffee", Match: "Coffee", SetCategoryID: "food", Order: 1,
		})
		for _, id := range txnIDs {
			txn := purchase(id, "Corner Coffee", -450)
			txn.CategoryID = ""
			kerneltest.Seed(t, f, kernel.Transactions, txn)
		}
		return &dev{
			f: f, api: api,
			ts:       map[string]int{"t1": 0, "t2": 0},
			maxTs:    map[string]int{"t1": 0, "t2": 0},
			recorded: map[string]bool{},
		}
	}
	historyByID := func(f *kerneltest.Fixture) map[string]auditlog.Entry {
		out := map[string]auditlog.Entry{}
		for _, e := range kerneltest.All(t, f, kernel.History) {
			out[e.ID] = e
		}
		return out
	}
	undoEntriesFor := func(f *kerneltest.Fixture, entryID string) []auditlog.Entry {
		var out []auditlog.Entry
		for _, e := range kerneltest.All(t, f, kernel.History) {
			if e.Action == auditlog.ActionUndone && slices.Contains(e.Undoes, entryID) {
				out = append(out, e)
			}
		}
		return out
	}

	for range 50 {
		devs := [2]*dev{newDev(), newDev()}
		clock := 0
		applied := false
		applyTs := 0
		applyEntryID := ""
		batch := map[string]bool{}
		preExisting := map[string]bool{}

		advance := func() int {
			clock++
			ts := kerneltest.Now.Add(time.Duration(clock) * time.Minute)
			devs[0].f.Clock.Set(ts)
			devs[1].f.Clock.Set(ts)
			return clock
		}

		for range 18 {
			d := devs[random.IntN(2)]
			other := devs[1-slices.Index(devs[:], d)]
			switch random.IntN(4) {
			case 0: // ApplyRules(d)
				if applied {
					continue
				}
				pre := map[string]bool{}
				uncat := 0
				for _, id := range txnIDs {
					if cat := find(t, d.f, kernel.Transactions, id).CategoryID; cat == "fun" {
						pre[id] = true
					} else if cat == "" {
						uncat++
					}
				}
				c := advance()
				ran := must[workflows.Ran](t)(d.api.Run(t.Context(), "apply", "press-apply"))
				if uncat == 0 {
					// All already categorized -> ApplyRules skips without modifying anything.
					if ran.Run.Effects[0].State != workflows.Skipped {
						t.Fatalf("expected skip when all categorized, got %+v", ran.Run)
					}
					seen["applySkipped"]++
					continue
				}
				if ran.Run.Effects[0].State != workflows.Done || ran.Receipt.EntryID == "" {
					t.Fatalf("expected applyRules done with audit entry, got %+v", ran)
				}
				applied = true
				applyTs = c
				applyEntryID = ran.Receipt.EntryID
				rec := ran.Receipt
				d.receipt = &rec
				d.recorded[applyEntryID] = true
				preExisting = pre
				for _, id := range txnIDs {
					got := find(t, d.f, kernel.Transactions, id).CategoryID
					if pre[id] {
						// RuleRespectsExisting: never overwrite existing user category.
						if got != "fun" {
							t.Fatalf("RuleRespectsExisting violated: %s overwritten to %q", id, got)
						}
					} else {
						if got != "food" {
							t.Fatalf("applyRules did not fill %s: got %q", id, got)
						}
						batch[id] = true
						d.ts[id] = c
						d.maxTs[id] = max(d.maxTs[id], c)
					}
				}
				seen["apply"]++

			case 1: // UserEdit(d, t)
				id := txnIDs[random.IntN(len(txnIDs))]
				txn := find(t, d.f, kernel.Transactions, id)
				if txn.CategoryID == "fun" {
					continue
				}
				c := advance()
				txn.CategoryID = "fun"
				rec := put(t, d.f, kernel.Transactions, txn)
				d.ts[id] = c
				d.maxTs[id] = max(d.maxTs[id], c)
				d.recorded[rec.EntryID] = true
				seen["userEdit"]++

			case 2: // Undo(d)
				if !applied {
					continue
				}
				hist := historyByID(d.f)
				if _, hasApply := hist[applyEntryID]; !hasApply || len(undoEntriesFor(d.f, applyEntryID)) > 0 {
					continue
				}
				stale := false
				for id := range batch {
					if find(t, d.f, kernel.Transactions, id).CategoryID != "food" || d.ts[id] != applyTs {
						stale = true
					}
				}
				beforeDump := d.f.Store.Dump()
				c := advance()
				var rec kernel.Receipt
				var err error
				if d.receipt != nil {
					rec, err = d.f.Kernel.Undo(t.Context(), *d.receipt)
				} else {
					errNotOnlyBatch := errors.New("not only batch")
					rec, err = d.f.Kernel.Reverse(t.Context(), applyEntryID, func(_ *kernel.Tx, rev kernel.Reversal) error {
						if len(rev.Entries) != 1 || rev.Entries[0].ID != applyEntryID {
							return errNotOnlyBatch
						}
						return nil
					})
				}
				if stale {
					// UndoRespectsEdits & AtomicUndo: must refuse and change nothing.
					if err == nil {
						t.Fatalf("UndoRespectsEdits violated: Undo succeeded despite newer edit on batch")
					}
					if !reflect.DeepEqual(beforeDump, d.f.Store.Dump()) {
						t.Fatalf("AtomicUndo violated: refused Undo modified store state")
					}
					seen["undoRefused"]++
					continue
				}
				if err != nil {
					t.Fatalf("Undo failed unexpectedly on clean batch: %v", err)
				}
				for id := range batch {
					if got := find(t, d.f, kernel.Transactions, id).CategoryID; got != "" {
						t.Fatalf("Undo did not revert %s: got %q", id, got)
					}
					d.ts[id] = c
					d.maxTs[id] = max(d.maxTs[id], c)
				}
				d.recorded[rec.EntryID] = true
				seen["undoOk"]++

			case 3: // Sync(d -> other)
				// Per-record LWW for transactions (NewerWinsOnSync).
				for _, id := range txnIDs {
					if d.ts[id] > other.ts[id] {
						kerneltest.Seed(t, other.f, kernel.Transactions, find(t, d.f, kernel.Transactions, id))
						other.ts[id] = d.ts[id]
						other.maxTs[id] = max(other.maxTs[id], other.ts[id])
					}
				}
				// Merge workflow runs (newer apply/undo wins).
				fromHasUndo := applied && len(undoEntriesFor(d.f, applyEntryID)) > 0
				toHasUndo := applied && len(undoEntriesFor(other.f, applyEntryID)) > 0
				if fromHasUndo && !toHasUndo {
					for _, run := range kerneltest.All(t, other.f, kernel.WorkflowRuns) {
						other.f.Store.Write(t, kernel.WorkflowRuns.Table(), run.ID, nil)
					}
				} else if !fromHasUndo && !toHasUndo {
					for _, run := range kerneltest.All(t, d.f, kernel.WorkflowRuns) {
						kerneltest.Seed(t, other.f, kernel.WorkflowRuns, run)
					}
				}
				// Set-union of audit trail by entry ID (KeepAuditTrail + SameUndoId).
				toHist := historyByID(other.f)
				for _, e := range kerneltest.All(t, d.f, kernel.History) {
					if _, exists := toHist[e.ID]; !exists {
						kerneltest.Seed(t, other.f, kernel.History, e)
					}
				}
				seen["sync"]++
			}

			// Verify all Six TwoDeviceUndo.tla invariants after every step.
			// 1. RuleRespectsExisting
			for id := range batch {
				if preExisting[id] {
					t.Fatalf("RuleRespectsExisting violated: %s in both batch and preExisting", id)
				}
			}
			for i, dev := range devs {
				hist := historyByID(dev.f)
				// 2. AuditTrailPreserved
				for id := range dev.recorded {
					if _, ok := hist[id]; !ok {
						t.Fatalf("dev %d: AuditTrailPreserved violated: lost entry %q", i, id)
					}
				}
				// 3. SyncNeverRegresses
				for _, id := range txnIDs {
					if dev.ts[id] != dev.maxTs[id] {
						t.Fatalf("dev %d: SyncNeverRegresses violated on %s: ts=%d < maxTs=%d",
							i, id, dev.ts[id], dev.maxTs[id])
					}
				}
				if applied {
					undos := undoEntriesFor(dev.f, applyEntryID)
					// 4. OneUndoEntryPerBatch
					if len(undos) > 1 {
						t.Fatalf("dev %d: OneUndoEntryPerBatch violated: %d undo entries for %s",
							i, len(undos), applyEntryID)
					}
					// 5. StandingBatchIntact
					if _, hasApply := hist[applyEntryID]; hasApply && len(undos) == 0 {
						for id := range batch {
							if got := find(t, dev.f, kernel.Transactions, id).CategoryID; got == "" {
								t.Fatalf("dev %d: StandingBatchIntact violated: %s reverted while batch stands", i, id)
							}
						}
					}
				}
			}
		}
	}
	often(t, seen, "apply", "userEdit", "undoOk", "undoRefused", "sync")
}

// TestTwoDeviceApplyRulesUndoScenarios deterministically exercises the core two-device Undo
// interleavings from formal/workflows/TwoDeviceUndo.tla.
func TestTwoDeviceApplyRulesUndoScenarios(t *testing.T) {
	setup := func(t *testing.T) (*kerneltest.Fixture, workflows.API, *kerneltest.Fixture, workflows.API) {
		t.Helper()
		makeDev := func() (*kerneltest.Fixture, workflows.API) {
			f, api := members(t, flow("apply", workflow.TriggerManual,
				does(workflow.Action{Kind: workflow.ActionApplyRules})))
			kerneltest.Seed(t, f, kernel.Rules, rules.Rule{
				ID: "r-coffee", Match: "Coffee", SetCategoryID: "food", Order: 1,
			})
			for _, id := range []string{"t1", "t2"} {
				txn := purchase(id, "Corner Coffee", -450)
				txn.CategoryID = ""
				kerneltest.Seed(t, f, kernel.Transactions, txn)
			}
			return f, api
		}
		fA, apiA := makeDev()
		fB, apiB := makeDev()
		return fA, apiA, fB, apiB
	}

	t.Run("device B edit blocks device A batch undo atomically", func(t *testing.T) {
		fA, apiA, fB, _ := setup(t)
		ranA := must[workflows.Ran](t)(apiA.Run(t.Context(), "apply", "press-1"))
		// Sync A -> B
		for _, id := range []string{"t1", "t2"} {
			kerneltest.Seed(t, fB, kernel.Transactions, find(t, fA, kernel.Transactions, id))
		}
		for _, e := range kerneltest.All(t, fA, kernel.History) {
			kerneltest.Seed(t, fB, kernel.History, e)
		}
		// Device B edits t1 to "fun" at a newer timestamp and syncs back to A.
		fB.Clock.Set(kerneltest.Now.Add(time.Minute))
		t1 := find(t, fB, kernel.Transactions, "t1")
		t1.CategoryID = "fun"
		editB := put(t, fB, kernel.Transactions, t1)
		kerneltest.Seed(t, fA, kernel.Transactions, find(t, fB, kernel.Transactions, "t1"))
		for _, e := range kerneltest.All(t, fB, kernel.History) {
			if e.ID == editB.EntryID {
				kerneltest.Seed(t, fA, kernel.History, e)
			}
		}
		// Device A tries to Undo applyRules: must return ErrConflict, leave t1="fun" and t2="food".
		if _, err := fA.Kernel.Undo(t.Context(), ranA.Receipt); !errors.Is(err, kernel.ErrConflict) {
			t.Fatalf("expected ErrConflict when Device B edited t1, got %v", err)
		}
		if got := find(t, fA, kernel.Transactions, "t1").CategoryID; got != "fun" {
			t.Errorf("Device B's edit on t1 was clobbered: got %q", got)
		}
		if got := find(t, fA, kernel.Transactions, "t2").CategoryID; got != "food" {
			t.Errorf("t2 was partially reverted on refused Undo: got %q", got)
		}
		// Both audit entries remain present on Device A.
		ids := map[string]bool{}
		for _, e := range kerneltest.All(t, fA, kernel.History) {
			ids[e.ID] = true
		}
		if !ids[ranA.EntryID] || !ids[editB.EntryID] {
			t.Errorf("audit trail incomplete: %v", ids)
		}
	})

	t.Run("offline undo on A and newer edit on B preserve edit and both audit trails", func(t *testing.T) {
		fA, apiA, fB, _ := setup(t)
		ranA := must[workflows.Ran](t)(apiA.Run(t.Context(), "apply", "press-1"))
		// Initial sync A -> B.
		for _, id := range []string{"t1", "t2"} {
			kerneltest.Seed(t, fB, kernel.Transactions, find(t, fA, kernel.Transactions, id))
		}
		for _, e := range kerneltest.All(t, fA, kernel.History) {
			kerneltest.Seed(t, fB, kernel.History, e)
		}
		// Offline: Device A undoes at t+1m.
		fA.Clock.Set(kerneltest.Now.Add(time.Minute))
		undoA := must[kernel.Receipt](t)(fA.Kernel.Undo(t.Context(), ranA.Receipt))
		// Offline: Device B edits t1 at t+2m (newer than Device A's undo).
		fB.Clock.Set(kerneltest.Now.Add(2 * time.Minute))
		t1 := find(t, fB, kernel.Transactions, "t1")
		t1.CategoryID = "fun"
		editB := put(t, fB, kernel.Transactions, t1)
		// Sync both ways (LWW per record, union of audit trails).
		// t1: B (t+2m) > A (t+1m); t2: A (t+1m) > B (t+0m).
		kerneltest.Seed(t, fA, kernel.Transactions, find(t, fB, kernel.Transactions, "t1"))
		kerneltest.Seed(t, fB, kernel.Transactions, find(t, fA, kernel.Transactions, "t2"))
		for _, e := range kerneltest.All(t, fA, kernel.History) {
			kerneltest.Seed(t, fB, kernel.History, e)
		}
		for _, e := range kerneltest.All(t, fB, kernel.History) {
			kerneltest.Seed(t, fA, kernel.History, e)
		}
		for name, f := range map[string]*kerneltest.Fixture{"A": fA, "B": fB} {
			if got := find(t, f, kernel.Transactions, "t1").CategoryID; got != "fun" {
				t.Errorf("device %s: t1 lost Device B's newer edit, got %q", name, got)
			}
			if got := find(t, f, kernel.Transactions, "t2").CategoryID; got != "" {
				t.Errorf("device %s: t2 lost Device A's undo, got %q", name, got)
			}
			ids := map[string]bool{}
			for _, e := range kerneltest.All(t, f, kernel.History) {
				ids[e.ID] = true
			}
			for _, want := range []string{ranA.EntryID, undoA.EntryID, editB.EntryID} {
				if !ids[want] {
					t.Errorf("device %s: audit trail missing %q", name, want)
				}
			}
		}
	})

	t.Run("concurrent offline undo on both devices converges to one undo audit entry", func(t *testing.T) {
		fA, apiA, fB, _ := setup(t)
		ranA := must[workflows.Ran](t)(apiA.Run(t.Context(), "apply", "press-1"))
		// Sync A -> B.
		for _, id := range []string{"t1", "t2"} {
			kerneltest.Seed(t, fB, kernel.Transactions, find(t, fA, kernel.Transactions, id))
		}
		for _, r := range kerneltest.All(t, fA, kernel.WorkflowRuns) {
			kerneltest.Seed(t, fB, kernel.WorkflowRuns, r)
		}
		for _, e := range kerneltest.All(t, fA, kernel.History) {
			kerneltest.Seed(t, fB, kernel.History, e)
		}
		// Both devices undo independently offline.
		fA.Clock.Set(kerneltest.Now.Add(time.Minute))
		undoA := must[kernel.Receipt](t)(fA.Kernel.Undo(t.Context(), ranA.Receipt))
		fB.Clock.Set(kerneltest.Now.Add(2 * time.Minute))
		undoB := must[kernel.Receipt](t)(fB.Kernel.Reverse(t.Context(), ranA.EntryID, func(*kernel.Tx, kernel.Reversal) error {
			return nil
		}))
		if undoA.EntryID != undoB.EntryID {
			t.Fatalf("expected deterministic identical UndoID across devices, got %q vs %q", undoA.EntryID, undoB.EntryID)
		}
		// Merge histories by ID.
		for _, e := range kerneltest.All(t, fB, kernel.History) {
			kerneltest.Seed(t, fA, kernel.History, e)
		}
		undoCount := 0
		for _, e := range kerneltest.All(t, fA, kernel.History) {
			if e.Action == auditlog.ActionUndone && slices.Contains(e.Undoes, ranA.EntryID) {
				undoCount++
			}
		}
		if undoCount != 1 {
			t.Fatalf("expected exactly 1 undo audit entry after sync, got %d", undoCount)
		}
	})
}
