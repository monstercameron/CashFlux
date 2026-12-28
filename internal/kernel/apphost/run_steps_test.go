// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

// stepsHome is a household on March 4 with $1,000.00 in checking, nothing in savings, a budget for fun, and a rule
// that files what is paid to the gym under it.
type stepsHome struct {
	t   *testing.T
	app *appstate.App
	*Host
}

func stepDay(d int) time.Time { return time.Date(2027, time.March, d, 0, 0, 0, 0, time.UTC) }

func newStepsHome(t *testing.T, limit int64) *stepsHome {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Store().Close() })
	h := &stepsHome{t: t, app: app}
	app.SetClock(func() time.Time { return stepDay(4).Add(12 * time.Hour) })
	h.Host, err = New(app, Options{})
	h.ok(err)
	for id, held := range map[string]int64{"checking": 100000, "savings": 0} {
		h.ok(app.PutAccount(domain.Account{ID: id, Name: id, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(held, "USD")}))
	}
	h.ok(app.PutCategory(domain.Category{ID: "fun", Name: "fun", Kind: domain.KindExpense}))
	_, err = h.Budgets.Add(t.Context(), budgets.Draft{ID: "fun", Name: "Fun", CategoryIDs: []string{"fun"}, Amount: money.New(limit, "USD"),
		OwnerID: domain.GroupOwnerID, Period: budgets.Monthly, Day: stepDay(4)})
	h.ok(err)
	_, err = h.Rules.Add(t.Context(), rules.Draft{ID: "r", Text: "gym", Category: "fun"})
	h.ok(err)
	return h
}

func (h *stepsHome) ok(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

// records are all records but the history and what is remembered about work that starts by itself.
func (h *stepsHome) records() map[string][]byte {
	out := dumpNonHistoryTables(h.t, h.t.Context(), h.app)
	for table, rows := range out {
		out[table] = bytes.Join(slices.DeleteFunc(bytes.Split(rows, []byte("\n")), func(row []byte) bool {
			return bytes.HasPrefix(row, []byte("workflow-handled:")) || bytes.HasPrefix(row, []byte("workflow-bills="))
		}), []byte("\n"))
	}
	return out
}

// seen is what a person sees afterwards: payments, to-dos and balances, without ids.
func (h *stepsHome) seen() string {
	var rows []string
	for _, txn := range h.app.Transactions() {
		rows = append(rows, fmt.Sprint(txn.Date.Format(time.DateOnly), txn.AccountID, txn.Amount.Amount, txn.Desc, txn.CategoryID, txn.Tags))
	}
	for _, task := range h.app.Tasks() {
		rows = append(rows, task.Title+task.Notes)
	}
	slices.Sort(rows)
	return fmt.Sprintf("%q", rows)
}

func (h *stepsHome) holds(id string) int64 {
	h.t.Helper()
	held, err := h.Accounts.Balance(h.t.Context(), id)
	h.ok(err)
	return held.Now.Amount
}

func states(run workflows.Run) (out []string) {
	for _, effect := range run.Effects {
		state := effect.State
		if state == workflows.Would {
			state = workflows.Done
		}
		out = append(out, fmt.Sprint(effect.Action.Kind, " ", state, " ", effect.Reason, " ", effect.Count))
	}
	return out
}

// A workflow gives the same result by hand, on a schedule, and when a goal or a new payment starts it: each step sees
// what those before it did. The preview says it beforehand, and it is one change with an exact Undo and Redo.
func TestAWorkflowDoesTheSameHoweverItStarts(t *testing.T) {
	for seed := range 20 { // 300 have passed
		rng := rand.New(rand.NewPCG(uint64(seed), 11))
		limit, move := 1+rng.Int64N(9000), money.New(1+rng.Int64N(5000), "USD")
		var bills []domain.Recurring
		for i := range 1 + rng.IntN(3) {
			name := []string{"gym", "tea"}[rng.IntN(2)]
			bills = append(bills, domain.Recurring{ID: fmt.Sprint(name, i), Label: name, Amount: money.New(-300-rng.Int64N(6000), "USD"), Cadence: domain.CadenceMonthly,
				NextDue: stepDay(1 + rng.IntN(4)), AccountID: "checking", CategoryID: []string{"", "fun"}[rng.IntN(2)], Autopost: true})
		}
		steps := []workflows.Action{{Kind: workflows.ActionPostRecurring}, {Kind: workflows.ActionApplyRules}, {Kind: workflows.ActionFlagBudgetOver},
			{Kind: workflows.ActionTransfer, FromAccountID: "checking", ToAccountID: "savings", Amount: &move}}
		rng.Shuffle(len(steps), func(i, j int) { steps[i], steps[j] = steps[j], steps[i] })
		steps = steps[:2+rng.IntN(3)]

		// Plain sums: the purchase of one cent, the transfer, and the bills if a step books them. What the gym gets counts
		// for the budget from the step that files it.
		checking, fun, unfiled, flags := int64(99999), int64(1), int64(0), 0
		for _, step := range steps {
			switch step.Kind {
			case workflows.ActionTransfer:
				checking -= move.Amount
			case workflows.ActionPostRecurring:
				for _, bill := range bills {
					checking += bill.Amount.Amount
					switch {
					case bill.CategoryID == "fun":
						fun -= bill.Amount.Amount
					case bill.Label == "gym":
						unfiled -= bill.Amount.Amount
					}
				}
			case workflows.ActionApplyRules:
				fun, unfiled = fun+unfiled, 0
			case workflows.ActionFlagBudgetOver:
				if fun > limit {
					flags = 1
				}
			}
		}

		seen := map[workflows.StartKind]string{}
		starts := []workflows.StartKind{workflows.StartManual, workflows.StartScheduled, workflows.StartGoalReached}
		if !slices.ContainsFunc(steps, func(step workflows.Action) bool { return step.Kind == workflows.ActionTransfer }) {
			starts = append(starts, workflows.StartTxnAdded) // which moves no money
		}
		for _, start := range starts {
			h := newStepsHome(t, limit)
			for _, bill := range bills {
				h.ok(h.app.PutRecurring(bill))
			}
			// The pen and the bicycle are there in every case, and are what starts two of them.
			do := func(plan func(tx *kernel.Tx) error) kernel.Receipt {
				receipt, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.do", Needs: kernel.EditRecords, Plan: plan})
				h.ok(err)
				return receipt
			}
			buy := func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "pen", AccountID: "checking", CategoryID: "fun", Date: stepDay(2), Payee: "pen", Desc: "pen", Amount: money.New(-1, "USD")})
			}
			reach := func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Goals, domain.Goal{ID: "bicycle", Name: "Bicycle", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, TargetAmount: money.New(500, "USD"), CurrentAmount: money.New(500, "USD")})
			}
			if start != workflows.StartTxnAdded {
				do(buy)
			}
			if start != workflows.StartGoalReached {
				do(reach)
			}
			draft := workflows.Draft{ID: "w", Name: "Tidy up", On: true, Start: workflows.Start{Kind: start}, Actions: steps}
			if start == workflows.StartScheduled {
				draft.Start.Every, draft.Start.FirstDay = workflows.Monthly, stepDay(4)
			}
			_, err := h.Workflows.Add(t.Context(), draft)
			h.ok(err)
			before := h.records()

			var receipt kernel.Receipt
			switch start {
			case workflows.StartTxnAdded:
				receipt = do(buy)
			case workflows.StartGoalReached:
				receipt = do(reach)
			default:
				tried, err := h.Workflows.Try(t.Context(), draft)
				h.ok(err)
				assertTablesEqual(t, fmt.Sprint("seed ", seed, ": the preview"), before, h.records())
				var ran workflows.Run
				if start == workflows.StartManual {
					out, err := h.Workflows.Run(t.Context(), "w", "press")
					h.ok(err)
					ran, receipt = out.Run, out.Receipt
				} else {
					out, err := h.Workflows.RunDue(t.Context())
					h.ok(err)
					if len(out.Runs) != 1 {
						t.Fatalf("seed %d: %d runs", seed, len(out.Runs))
					}
					ran, receipt = out.Runs[0], out.Receipt
				}
				if said, did := states(tried), states(ran); !slices.Equal(said, did) {
					t.Errorf("seed %d, %s: the preview says %q, and it did %q", seed, start, said, did)
				}
			}
			if got, tasks := h.holds("checking"), len(h.app.Tasks()); got != checking || tasks != flags {
				t.Errorf("seed %d, %s: checking holds %d, want %d, and %d to-dos, want %d\nsteps %+v\n%s", seed, start, got, checking, tasks, flags, steps, h.seen())
			}
			seen[start] = h.seen()
			after := h.records()
			undone, err := h.Kernel.Undo(t.Context(), receipt)
			h.ok(err)
			assertTablesEqual(t, fmt.Sprintf("seed %d, %s: Undo", seed, start), before, h.records())
			_, err = h.Kernel.Undo(t.Context(), undone)
			h.ok(err)
			assertTablesEqual(t, fmt.Sprintf("seed %d, %s: Redo", seed, start), after, h.records())
		}
		if len(slices.Compact(slices.Sorted(maps.Values(seen)))) != 1 {
			t.Errorf("seed %d: the starts differ: %v\nsteps %+v", seed, seen, steps)
		}
		if t.Failed() {
			return
		}
	}
}
