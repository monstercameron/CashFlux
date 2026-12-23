// SPDX-License-Identifier: MIT

package workflows_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// dice makes up the same numbers for the same seed.
type dice struct{ state uint64 }

// upTo returns a number from 0 to below n. It is SplitMix64, whose numbers are even enough for a test.
func (d *dice) upTo(n int) int {
	d.state += 0x9e3779b97f4a7c15
	z := d.state
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return int((z ^ z>>31) % uint64(n))
}

// rolls returns the numbers of one case of a test.
func rolls(seed, test uint64) *dice { return &dice{seed<<8 | test} }

// anyFlow makes up a workflow, also one that cannot work.
func anyFlow(random *dice, trigger workflow.TriggerKind) workflow.Workflow {
	pick := func(from ...string) string { return from[random.upTo(len(from))] }
	texts := []string{"", " ", "Look", "Look", "{{net_worth}}", "{{txn_payee}}", "{{gone}}", "At {{txn_abs}}"}
	w := flow("w", trigger, when(pick("", "", "", "net_worth > 1", "net_worth < 1", "txn_abs > 1", "gone > 1")))
	for range 1 + random.upTo(5) {
		a := workflow.Action{Kind: workflow.ActionKind(pick("createTask", "notify", "applyRules", "setCategory", "addTag", "flagReview", "postRecurring",
			"flagBudgetOver", "agentRun", "transfer", "transfer", "dance"))}
		a.Title, a.Notes, a.Message, a.Prompt = pick(texts...), pick(texts...), pick(texts...), pick(texts...)
		a.CategoryID, a.Tag = pick("food", "fun", "fun", "gone"), pick("a", "b", "")
		a.TransferFromAccountID, a.TransferToAccountID = pick("checking", "euro", "yen", "old", "gone", ""), pick("checking", "savings", "savings", "euro", "")
		a.TransferAmount, a.DedupeKey = int64(random.upTo(5000)-100), pick("", "", "k:{period}")
		w.Actions = append(w.Actions, a)
	}
	return w
}

// What a workflow is said to do now is what it then does, action by action (#406).
func TestATryPredictsTheRun(t *testing.T) {
	for seed := range uint64(300) {
		random := rolls(seed, 1)
		w := anyFlow(random, workflow.TriggerManual)
		f, api := members(t, w)
		spent := purchase("1", "Shop", -int64(5000+random.upTo(10000)))
		kerneltest.Seed(t, f, kernel.Transactions, spent)
		before := f.Store.Dump()
		now := detailsOf(t, api, "w").Now
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Fatalf("%d: looking changed something", seed)
		}
		ran := must[workflows.Ran](t)(api.Run(t.Context(), "w", "press"))
		predicted(t, seed, w, now, ran.Run)
		if ran.Run.Failed && (len(kerneltest.All(t, f, kernel.Tasks)) != 0 || len(kerneltest.All(t, f, kernel.Transactions)) != 1) {
			t.Errorf("%d: a run that failed changed something: %+v", seed, w)
		}
	}
	for seed := range uint64(300) {
		w := anyFlow(rolls(seed, 2), workflow.TriggerTxnAdded)
		bought := purchase("1", "Shop", -int64(5000+seed*30))
		f, api := members(t, w)
		kerneltest.Seed(t, f, kernel.Transactions, bought)
		now := detailsOf(t, api, "w").Now

		f, api = members(t, w)
		put(t, f, kernel.Transactions, bought)
		var ran workflows.Run
		if last := detailsOf(t, api, "w").Last; len(last) > 0 {
			ran = last[0]
		} else if now.Matched {
			t.Errorf("%d: it was said to do %q and did nothing: %+v", seed, acts(now), w)
			continue
		} else {
			continue
		}
		predicted(t, seed, w, now, ran)
		if got := find(t, f, kernel.Transactions, "1"); ran.Failed && !reflect.DeepEqual(got.Tags, bought.Tags) {
			t.Errorf("%d: a run that failed changed %+v", seed, got)
		}
	}
}

func predicted(t *testing.T, seed uint64, w workflow.Workflow, now, ran workflows.Run) {
	t.Helper()
	want := acts(now)
	for i := range want {
		want[i] = strings.Replace(want[i], "|"+string(workflows.Would), "|"+string(workflows.Done), 1)
	}
	if got := acts(ran); !slices.Equal(got, want) || now.Done != ran.Done || now.Skipped != ran.Skipped || now.Broken != ran.Broken {
		t.Errorf("%d: %+v\nsaid %q\ndid  %q", seed, w, want, got)
	}
}

// Whatever workflows a household has, one purchase starts each of them once, and nothing they do
// starts another run.
func TestOnePurchaseStartsEachWorkflowOnce(t *testing.T) {
	for seed := range uint64(100) {
		random := rolls(seed, 3)
		var flows []workflow.Workflow
		for i, trigger := range []workflow.TriggerKind{workflow.TriggerTxnAdded, workflow.TriggerTxnAdded, workflow.TriggerBudgetExceeded, workflow.TriggerBudgetExceeded, workflow.TriggerGoalReached} {
			w := anyFlow(random, trigger)
			w.ID = string(rune('a' + i))
			flows = append(flows, w)
		}
		f, _ := members(t, flows...)
		put(t, f, kernel.Transactions, purchase("1", "Shop", -20000))
		count := map[string]int{}
		for _, run := range kerneltest.All(t, f, kernel.WorkflowRuns) {
			if count[run.WorkflowID]++; count[run.WorkflowID] > 1 {
				t.Errorf("%d: %s ran twice: %+v", seed, run.WorkflowID, flows)
			}
		}
		if count["e"] != 0 {
			t.Errorf("%d: a goal was reached by spending", seed)
		}
		if slices.ContainsFunc(kerneltest.All(t, f, kernel.Transactions), func(txn domain.Transaction) bool { return txn.ID == "" }) {
			t.Errorf("%d: a transaction without an id", seed)
		}
	}
}
