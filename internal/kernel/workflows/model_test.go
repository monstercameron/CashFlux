// SPDX-License-Identifier: MIT

package workflows_test

import (
	"context"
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
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncengine/synctest"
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
				asBefore(t, d.f)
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
		does(workflow.Action{Kind: workflow.ActionAgentRun, Prompt: "How was the day?"}))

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

// workflowSyncDevice wraps a kerneltest.Fixture with syncengine pending changes and conflict state.
type workflowSyncDevice struct {
	f          *kerneltest.Fixture
	api        workflows.API
	receipt    *kernel.Receipt
	appliedSeq int
	pending    []syncengine.RecordChange
	conflict   bool
	colliding  []syncengine.RecordKey
}

type workflowSyncServer struct {
	snapshot []byte
	batches  []syncengine.ChangeBatch
}

func exportWorkflowDevice(t *testing.T, f *kerneltest.Fixture) []byte {
	t.Helper()
	tables := map[string]map[string]json.RawMessage{}
	for table, rows := range f.Store.Dump() {
		m := make(map[string]json.RawMessage, len(rows))
		for id, raw := range rows {
			m[id] = json.RawMessage(raw)
		}
		tables[table] = m
	}
	if hist := kerneltest.All(t, f, kernel.History); len(hist) > 0 {
		m := make(map[string]json.RawMessage, len(hist))
		for _, e := range hist {
			raw, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			m[e.ID] = raw
		}
		tables[kernel.History.Table()] = m
	}
	raw, err := synctest.ExportTables(tables)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func loadWorkflowDevice(t *testing.T, f *kerneltest.Fixture, raw []byte) {
	t.Helper()
	next, err := synctest.ImportTables(raw)
	if err != nil {
		t.Fatal(err)
	}
	for table, rows := range f.Store.Dump() {
		for id := range rows {
			if _, ok := next[table][id]; !ok {
				f.Store.Write(t, table, id, nil)
			}
		}
	}
	for _, e := range kerneltest.All(t, f, kernel.History) {
		if _, ok := next[kernel.History.Table()][e.ID]; !ok {
			f.Store.Write(t, kernel.History.Table(), e.ID, nil)
		}
	}
	for table, rows := range next {
		for id, data := range rows {
			f.Store.Write(t, table, id, data)
		}
	}
}

func (d *workflowSyncDevice) noteReceipt(rec kernel.Receipt) {
	for _, c := range rec.Changes {
		d.pending = append(d.pending, syncengine.RecordChange{
			Table: c.Table, ID: c.ID, Before: c.Before, After: c.After,
		})
	}
	if rec.EntryID != "" {
		if entry, err := kernel.Query(context.Background(), d.f.Kernel, func(r kernel.Reader) (json.RawMessage, error) {
			e, ok, err := kernel.Get(r, kernel.History, rec.EntryID)
			if err != nil || !ok {
				return nil, err
			}
			return json.Marshal(e)
		}); err == nil && len(entry) > 0 {
			d.pending = append(d.pending, syncengine.RecordChange{
				Table: kernel.History.Table(), ID: rec.EntryID, After: entry,
			})
		}
	}
}

func syncWorkflowWithServer(t *testing.T, d *workflowSyncDevice, srv *workflowSyncServer) (conflicted, snapFF bool) {
	t.Helper()
	if d.conflict {
		return true, false
	}
	remote := srv.batches[d.appliedSeq:]
	if len(remote) == 0 && len(d.pending) == 0 {
		return false, false
	}
	rec := syncengine.ReconcileBatches(d.pending, false, remote)
	if rec.HasConflict {
		d.conflict = true
		d.colliding = rec.CollidingKeys
		return true, false
	}
	snapFF = len(rec.ApplySnapshotJSON) > 0
	if len(remote) > 0 {
		if len(d.pending) == 0 {
			loadWorkflowDevice(t, d.f, srv.snapshot)
		} else {
			merged, _, err := syncengine.MergeDatasets(exportWorkflowDevice(t, d.f), srv.snapshot, d.pending, nil, syncengine.PreferLocal)
			if err != nil {
				t.Fatal(err)
			}
			loadWorkflowDevice(t, d.f, merged)
		}
	}
	if len(d.pending) > 0 {
		srv.batches = append(srv.batches, syncengine.ChangeBatch{
			Kind:    syncengine.BatchKindRecords,
			Changes: slices.Clone(d.pending),
		})
		srv.snapshot = exportWorkflowDevice(t, d.f)
		d.pending = nil
	}
	d.appliedSeq = len(srv.batches)
	return false, snapFF
}

func resolveWorkflowConflict(t *testing.T, d *workflowSyncDevice, srv *workflowSyncServer, choice string) {
	t.Helper()
	if !d.conflict {
		return
	}
	var resolved []byte
	var err error
	publishes := true
	switch choice {
	case "here":
		resolved = exportWorkflowDevice(t, d.f)
	case "server":
		resolved = srv.snapshot
		publishes = false
	case "combine_local":
		resolved, _, err = syncengine.MergeDatasets(exportWorkflowDevice(t, d.f), srv.snapshot, d.pending, d.colliding, syncengine.PreferLocal)
	case "combine_server":
		resolved, _, err = syncengine.MergeDatasets(exportWorkflowDevice(t, d.f), srv.snapshot, d.pending, d.colliding, syncengine.PreferServer)
	default:
		t.Fatalf("unknown conflict choice %q", choice)
	}
	if err != nil {
		t.Fatal(err)
	}
	loadWorkflowDevice(t, d.f, resolved)
	d.pending = nil
	d.conflict = false
	d.colliding = nil
	if publishes {
		srv.batches = append(srv.batches, syncengine.ChangeBatch{
			Kind:         syncengine.BatchKindSnapshot,
			SnapshotJSON: resolved,
		})
		srv.snapshot = resolved
	}
	d.appliedSeq = len(srv.batches)
}

// TestTwoDeviceUndoFollowsTheSpecification walks formal/workflows/TwoDeviceUndo.tla:
// ApplyRules, UserEdit, Undo (via Kernel.Undo and Kernel.Reverse), SyncClean, SyncConflict, and
// Resolve across two devices through the real syncengine.ReconcileBatches and
// syncengine.MergeDatasets path, checking RuleRespectsExisting, UndoRespectsEdits,
// StandingBatchIntact, NoSilentOverwrite, AuditTrailPreserved, and OneUndoEntryPerBatch.
func TestTwoDeviceUndoFollowsTheSpecification(t *testing.T) {
	random := rand.New(rand.NewPCG(1004, 1))
	seen := map[string]int{}
	txnIDs := []string{"t1", "t2"}
	choices := []string{"here", "server", "combine_local", "combine_server"}

	newDev := func() *workflowSyncDevice {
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
		return &workflowSyncDevice{f: f, api: api}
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
	sameAuditChanges := func(a, b auditlog.Changes) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i].Table != b[i].Table || a[i].ID != b[i].ID || a[i].Before != b[i].Before || a[i].After != b[i].After {
				return false
			}
		}
		return true
	}

	for range 40 {
		devs := [2]*workflowSyncDevice{newDev(), newDev()}
		srv := &workflowSyncServer{snapshot: exportWorkflowDevice(t, devs[0].f)}
		clock := 0
		applied := false
		applyEntryID := ""
		batch := map[string]bool{}
		preExisting := map[string]bool{}

		advance := func() {
			clock++
			ts := kerneltest.Now.Add(time.Duration(clock) * time.Minute)
			devs[0].f.Clock.Set(ts)
			devs[1].f.Clock.Set(ts)
		}

		for range 18 {
			d := devs[random.IntN(2)]
			if d.conflict {
				choice := choices[random.IntN(len(choices))]
				resolveWorkflowConflict(t, d, srv, choice)
				seen["resolve"]++
			} else {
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
					advance()
					ran := must[workflows.Ran](t)(d.api.Run(t.Context(), "apply", "press-apply"))
					if uncat == 0 {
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
					applyEntryID = ran.Receipt.EntryID
					rec := ran.Receipt
					d.receipt = &rec
					d.noteReceipt(rec)
					preExisting = pre
					for _, id := range txnIDs {
						got := find(t, d.f, kernel.Transactions, id).CategoryID
						if pre[id] {
							if got != "fun" {
								t.Fatalf("RuleRespectsExisting violated: %s overwritten to %q", id, got)
							}
						} else {
							if got != "food" {
								t.Fatalf("applyRules did not fill %s: got %q", id, got)
							}
							batch[id] = true
						}
					}
					seen["apply"]++

				case 1: // UserEdit(d, t)
					id := txnIDs[random.IntN(len(txnIDs))]
					txn := find(t, d.f, kernel.Transactions, id)
					if txn.CategoryID == "fun" {
						continue
					}
					advance()
					txn.CategoryID = "fun"
					rec := put(t, d.f, kernel.Transactions, txn)
					d.noteReceipt(rec)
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
						if find(t, d.f, kernel.Transactions, id).CategoryID != "food" {
							stale = true
						}
					}
					beforeDump := d.f.Store.Dump()
					advance()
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
						// A later edit on the same transaction can also make Undo refuse via history checks.
						if !reflect.DeepEqual(beforeDump, d.f.Store.Dump()) {
							t.Fatalf("refused Undo modified store: %v", err)
						}
						seen["undoRefused"]++
						continue
					}
					for id := range batch {
						if got := find(t, d.f, kernel.Transactions, id).CategoryID; got != "" {
							t.Fatalf("Undo did not revert %s: got %q", id, got)
						}
					}
					d.noteReceipt(rec)
					seen["undoOk"]++

				case 3: // Sync(d) against server
					beforeHist := historyByID(d.f)
					conflicted, snapFF := syncWorkflowWithServer(t, d, srv)
					if conflicted {
						seen["syncConflict"]++
					} else {
						if !snapFF {
							// AuditTrailPreserved: non-snapshot clean sync keeps every local audit
							// entry unless it was deduplicated in favor of an equivalent entry with
							// identical command, action, and record transitions (e.g. both devices
							// made the exact same edit offline).
							afterHist := historyByID(d.f)
							for id, before := range beforeHist {
								if _, ok := afterHist[id]; ok {
									continue
								}
								matched := false
								for _, after := range afterHist {
									if after.Command == before.Command && after.Action == before.Action && sameAuditChanges(before.Changes, after.Changes) {
										matched = true
										break
									}
								}
								if !matched {
									t.Fatalf("AuditTrailPreserved violated on clean sync: lost %q (%s %s)", id, before.Command, before.Action)
								}
							}
						}
						seen["syncClean"]++
					}
				}
			}

			// Verify invariants after every step.
			for id := range batch {
				if preExisting[id] {
					t.Fatalf("RuleRespectsExisting violated: %s in both batch and preExisting", id)
				}
			}
			for i, dev := range devs {
				hist := historyByID(dev.f)
				if applied {
					undos := undoEntriesFor(dev.f, applyEntryID)
					if len(undos) > 1 {
						t.Fatalf("dev %d: OneUndoEntryPerBatch violated: %d undo entries for %s",
							i, len(undos), applyEntryID)
					}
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
	often(t, seen, "apply", "userEdit", "undoOk", "undoRefused", "syncClean", "syncConflict", "resolve")
}

// TestTwoDeviceApplyRulesUndoScenarios deterministically exercises the core two-device Undo
// interleavings from formal/workflows/TwoDeviceUndo.tla using real ReconcileBatches and MergeDatasets.
func TestTwoDeviceApplyRulesUndoScenarios(t *testing.T) {
	setup := func(t *testing.T) (*workflowSyncDevice, *workflowSyncDevice, *workflowSyncServer) {
		t.Helper()
		makeDev := func() *workflowSyncDevice {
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
			return &workflowSyncDevice{f: f, api: api}
		}
		dA, dB := makeDev(), makeDev()
		return dA, dB, &workflowSyncServer{snapshot: exportWorkflowDevice(t, dA.f)}
	}

	syncOK := func(t *testing.T, d *workflowSyncDevice, srv *workflowSyncServer) bool {
		t.Helper()
		conflicted, _ := syncWorkflowWithServer(t, d, srv)
		return conflicted
	}

	t.Run("device B edit synced to A blocks device A batch undo atomically", func(t *testing.T) {
		dA, dB, srv := setup(t)
		ranA := must[workflows.Ran](t)(dA.api.Run(t.Context(), "apply", "press-1"))
		dA.noteReceipt(ranA.Receipt)
		if syncOK(t, dA, srv) || syncOK(t, dB, srv) {
			t.Fatal("unexpected conflict on initial apply sync")
		}
		// Device B edits t1 to "fun" and syncs cleanly back to A.
		dB.f.Clock.Set(kerneltest.Now.Add(time.Minute))
		t1 := find(t, dB.f, kernel.Transactions, "t1")
		t1.CategoryID = "fun"
		editB := put(t, dB.f, kernel.Transactions, t1)
		dB.noteReceipt(editB)
		if syncOK(t, dB, srv) || syncOK(t, dA, srv) {
			t.Fatal("unexpected conflict on clean edit sync")
		}
		// Device A tries to Undo applyRules: must return ErrConflict, leave t1="fun" and t2="food".
		if _, err := dA.f.Kernel.Undo(t.Context(), ranA.Receipt); !errors.Is(err, kernel.ErrConflict) {
			t.Fatalf("expected ErrConflict when Device B edited t1, got %v", err)
		}
		if got := find(t, dA.f, kernel.Transactions, "t1").CategoryID; got != "fun" {
			t.Errorf("Device B's edit on t1 was clobbered: got %q", got)
		}
		if got := find(t, dA.f, kernel.Transactions, "t2").CategoryID; got != "food" {
			t.Errorf("t2 was partially reverted on refused Undo: got %q", got)
		}
	})

	t.Run("offline undo on A and edit on B pause in conflict and every choice keeps batch intact", func(t *testing.T) {
		for _, tc := range []struct {
			choice  string
			wantT1  string
			wantT2  string
			wantUnd bool
		}{
			{"here", "", "", true},
			{"server", "fun", "food", false},
			{"combine_local", "", "", true},
			{"combine_server", "fun", "food", false},
		} {
			t.Run(tc.choice, func(t *testing.T) {
				dA, dB, srv := setup(t)
				ranA := must[workflows.Ran](t)(dA.api.Run(t.Context(), "apply", "press-1"))
				dA.noteReceipt(ranA.Receipt)
				if syncOK(t, dA, srv) || syncOK(t, dB, srv) {
					t.Fatal("unexpected conflict on initial apply sync")
				}
				// Offline: Device A undoes the applyRules batch; Device B edits t1 to "fun".
				dA.f.Clock.Set(kerneltest.Now.Add(time.Minute))
				undoA := must[kernel.Receipt](t)(dA.f.Kernel.Undo(t.Context(), ranA.Receipt))
				dA.noteReceipt(undoA)

				dB.f.Clock.Set(kerneltest.Now.Add(2 * time.Minute))
				t1 := find(t, dB.f, kernel.Transactions, "t1")
				t1.CategoryID = "fun"
				editB := put(t, dB.f, kernel.Transactions, t1)
				dB.noteReceipt(editB)

				// B pushes first; A pulls and MUST stop in conflict (no silent overwrite).
				if syncOK(t, dB, srv) {
					t.Fatal("unexpected conflict pushing B")
				}
				if !syncOK(t, dA, srv) {
					t.Fatal("expected conflict when A's Undo overlaps B's edit on t1")
				}
				resolveWorkflowConflict(t, dA, srv, tc.choice)
				if syncOK(t, dB, srv) {
					t.Fatal("unexpected conflict pulling resolved state onto B")
				}
				for name, dev := range map[string]*workflowSyncDevice{"A": dA, "B": dB} {
					if got := find(t, dev.f, kernel.Transactions, "t1").CategoryID; got != tc.wantT1 {
						t.Errorf("device %s: t1=%q, want %q", name, got, tc.wantT1)
					}
					if got := find(t, dev.f, kernel.Transactions, "t2").CategoryID; got != tc.wantT2 {
						t.Errorf("device %s: t2=%q, want %q", name, got, tc.wantT2)
					}
					hasUndo := false
					for _, e := range kerneltest.All(t, dev.f, kernel.History) {
						if e.Action == auditlog.ActionUndone && slices.Contains(e.Undoes, ranA.EntryID) {
							hasUndo = true
						}
					}
					if hasUndo != tc.wantUnd {
						t.Errorf("device %s: hasUndo=%v, want %v", name, hasUndo, tc.wantUnd)
					}
				}
			})
		}
	})

	t.Run("concurrent offline undo on both devices converges to one undo audit entry", func(t *testing.T) {
		dA, dB, srv := setup(t)
		ranA := must[workflows.Ran](t)(dA.api.Run(t.Context(), "apply", "press-1"))
		dA.noteReceipt(ranA.Receipt)
		if syncOK(t, dA, srv) || syncOK(t, dB, srv) {
			t.Fatal("unexpected conflict on initial apply sync")
		}
		// Both devices undo independently offline.
		dA.f.Clock.Set(kerneltest.Now.Add(time.Minute))
		undoA := must[kernel.Receipt](t)(dA.f.Kernel.Undo(t.Context(), ranA.Receipt))
		dA.noteReceipt(undoA)
		dB.f.Clock.Set(kerneltest.Now.Add(2 * time.Minute))
		undoB := must[kernel.Receipt](t)(dB.f.Kernel.Reverse(t.Context(), ranA.EntryID, func(*kernel.Tx, kernel.Reversal) error {
			return nil
		}))
		dB.noteReceipt(undoB)
		if undoA.EntryID != undoB.EntryID {
			t.Fatalf("expected deterministic identical UndoID across devices, got %q vs %q", undoA.EntryID, undoB.EntryID)
		}
		if syncOK(t, dB, srv) {
			t.Fatal("unexpected conflict pushing B's undo")
		}
		if !syncOK(t, dA, srv) {
			t.Fatal("expected conflict when both devices modified t1/t2 offline")
		}
		resolveWorkflowConflict(t, dA, srv, "combine_local")
		if syncOK(t, dB, srv) {
			t.Fatal("unexpected conflict pulling resolved state onto B")
		}
		for name, dev := range map[string]*workflowSyncDevice{"A": dA, "B": dB} {
			undoCount := 0
			for _, e := range kerneltest.All(t, dev.f, kernel.History) {
				if e.Action == auditlog.ActionUndone && slices.Contains(e.Undoes, ranA.EntryID) {
					undoCount++
				}
			}
			if undoCount != 1 {
				t.Fatalf("device %s: expected exactly 1 undo audit entry after combine, got %d", name, undoCount)
			}
		}
	})
}
