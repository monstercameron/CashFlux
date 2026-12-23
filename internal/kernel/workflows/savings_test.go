// SPDX-License-Identifier: MIT

package workflows_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func saving() workflows.SavingDraft {
	return workflows.SavingDraft{ID: "pay", Name: "Pay yourself first", FromAccountID: "checking", ToAccountID: "savings", Amount: usd(5000)}
}

func TestSavingRegularlyIsSetUpOnce(t *testing.T) {
	f, api := household(t)
	must[kernel.Receipt](t)(api.AddSaving(t.Context(), saving()))
	p := page(t, api)
	want := workflows.Saving{WorkflowID: "pay", From: "Checking", To: "Savings", Amount: usd(5000), Cadence: domain.CadenceMonthly, Enabled: true}
	if !slices.Equal(p.Savings.Transfers, []workflows.Saving{want}) || !p.Workflows[0].NextRun.Equal(day(time.April, 1)) || !p.Workflows[0].Saving {
		t.Errorf("got %+v", p)
	}
	if again := must[kernel.Receipt](t)(api.AddSaving(t.Context(), saving())); len(again.Changes) != 0 {
		t.Error("pressing twice made two")
	}
	twin := saving()
	twin.ID = "other"
	if _, err := api.AddSaving(t.Context(), twin); codes(t, err)[0] != "to "+workflows.ProblemSavingExists {
		t.Errorf("got %v", err)
	}
	must[kernel.Receipt](t)(api.SetEnabled(t.Context(), "pay", false))
	if _, err := api.AddSaving(t.Context(), twin); codes(t, err)[0] != "to "+workflows.ProblemSavingExistsOff {
		t.Errorf("got %v", err)
	}
	must[kernel.Receipt](t)(api.SetEnabled(t.Context(), "pay", true))
	twin.Cadence = domain.CadenceWeekly
	must[kernel.Receipt](t)(api.AddSaving(t.Context(), twin))
	if next := rowOf(t, api, "other").NextRun; next.Before(day(time.March, 22)) || next.After(day(time.March, 23)) {
		t.Errorf("a weekly one starts on %v", next)
	}
	must[kernel.Receipt](t)(api.SetEnabled(t.Context(), "other", false))
	f.Clock.Set(at(time.April, 1))
	if runs := due(t, api); len(runs) != 1 || len(kerneltest.All(t, f, kernel.Transactions)) != 2 {
		t.Errorf("got %+v", runs)
	}
}

func TestUndoingANewSaving(t *testing.T) {
	f, api := household(t)
	receipt := must[kernel.Receipt](t)(api.AddSaving(t.Context(), saving()))
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || len(page(t, api).Workflows) != 0 {
		t.Errorf("undo: %v", err)
	}
}

func TestSavingForAGoalFindsTheAccounts(t *testing.T) {
	f, api := household(t)
	forGoal := workflows.SavingDraft{ID: "roof", GoalID: "roof", Amount: usd(5000)}
	must[kernel.Receipt](t)(api.AddSaving(t.Context(), forGoal))
	if got := rowOf(t, api, "roof").Draft.Actions[0]; got.FromAccountID != "checking" || got.ToAccountID != "savings" || got.Amount != usd(5000) || rowOf(t, api, "roof").Draft.Name != "New roof" {
		t.Errorf("got %+v", got)
	}
	forGoal.ID, forGoal.FromAccountID = "euro", "euro"
	must[kernel.Receipt](t)(api.AddSaving(t.Context(), forGoal))
	if got := rowOf(t, api, "euro").Draft.Actions[0]; got.Amount != money.New(4000, "EUR") {
		t.Errorf("the amount was not converted: %+v", got.Amount)
	}
	forGoal.ID, forGoal.FromAccountID = "yen", "yen"
	if _, err := api.AddSaving(t.Context(), forGoal); codes(t, err)[0] != "amount "+workflows.ProblemNoRate {
		t.Errorf("got %v", err)
	}
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "loose", Name: "Loose", TargetAmount: usd(100), CurrentAmount: usd(0)})
	if _, err := api.AddSaving(t.Context(), workflows.SavingDraft{ID: "x", Name: "x", GoalID: "loose", Amount: usd(1)}); codes(t, err)[0] != "to "+workflows.ProblemGoalAccount {
		t.Errorf("got %v", err)
	}
	if _, err := api.AddSaving(t.Context(), workflows.SavingDraft{ID: "x", GoalID: "gone"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if _, err := api.AddSaving(t.Context(), workflows.SavingDraft{ID: "x", FromAccountID: "checking"}); !slices.Contains(codes(t, err), "actions.0.amount "+workflows.ProblemTransferAmount) {
		t.Errorf("got %v", err)
	}
	for _, id := range []string{"checking", "euro"} {
		account := find(t, f, kernel.Accounts, id)
		account.Archived = true
		put(t, f, kernel.Accounts, account)
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "spare", Name: "Spare", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"})
	must[kernel.Receipt](t)(api.AddSaving(t.Context(), workflows.SavingDraft{ID: "z", Name: "z", GoalID: "roof", Amount: usd(1)}))
	if got := rowOf(t, api, "z").Draft.Actions[0].FromAccountID; got != "spare" {
		t.Errorf("got %q", got)
	}
}

func TestMonthlySweepsAreSaved(t *testing.T) {
	f, api := household(t)
	f.Store.Write(t, "settingskv", "cashflux:prefs", `{"theme":"dark","sweepLastPeriod":"2026-03"}`)
	sweep := workflows.Sweep{Enabled: true, FromAccountID: "checking", ToAccountID: "savings", Keep: usd(20000)}
	must[kernel.Receipt](t)(api.SetSweep(t.Context(), sweep))
	roundUp := workflows.RoundUp{Enabled: true, FromAccountID: "checking", ToAccountID: "savings", Step: 500}
	must[kernel.Receipt](t)(api.SetRoundUp(t.Context(), roundUp))
	if got := page(t, api).Savings; got.Sweep != sweep || got.RoundUp != roundUp || !slices.Contains(got.Steps, 500) {
		t.Errorf("got %+v", got)
	}
	raw := f.Store.Dump()["settingskv"]["cashflux:prefs"]
	for _, kept := range []string{"dark", "2026-03"} {
		if !strings.Contains(raw, kept) {
			t.Errorf("%q was lost: %s", kept, raw)
		}
	}
	if again := must[kernel.Receipt](t)(api.SetSweep(t.Context(), sweep)); len(again.Changes) != 0 {
		t.Error("saving it twice changed something")
	}
	sweep.Enabled = false
	receipt := must[kernel.Receipt](t)(api.SetSweep(t.Context(), sweep))
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil || !page(t, api).Savings.Sweep.Enabled {
		t.Errorf("undo: %v", err)
	}
	for name, test := range map[string]struct {
		sweep workflows.Sweep
		want  string
	}{
		"no source":   {workflows.Sweep{Enabled: true, ToAccountID: "savings", Keep: usd(0)}, "from " + workflows.ProblemTransferFrom},
		"no target":   {workflows.Sweep{Enabled: true, FromAccountID: "checking", Keep: usd(0)}, "to " + workflows.ProblemTransferTo},
		"same":        {workflows.Sweep{Enabled: true, FromAccountID: "checking", ToAccountID: "checking", Keep: usd(0)}, "to " + workflows.ProblemTransferSame},
		"closed from": {workflows.Sweep{Enabled: true, FromAccountID: "old", ToAccountID: "savings", Keep: usd(0)}, "from " + workflows.ProblemAccountUnusable},
		"closed to":   {workflows.Sweep{Enabled: true, FromAccountID: "checking", ToAccountID: "old", Keep: usd(0)}, "to " + workflows.ProblemAccountUnusable},
		"negative":    {workflows.Sweep{Keep: usd(-1)}, "keep " + workflows.ProblemKeep},
		"currency":    {workflows.Sweep{Keep: money.New(1, "EUR")}, "keep " + workflows.ProblemKeep},
	} {
		if _, err := api.SetSweep(t.Context(), test.sweep); codes(t, err)[0] != test.want {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if _, err := api.SetRoundUp(t.Context(), workflows.RoundUp{Step: 7}); codes(t, err)[0] != "step "+workflows.ProblemStep {
		t.Error("a strange step was saved")
	}
}

func TestThePageOffersWhatAFormCanUse(t *testing.T) {
	_, api := household(t, flow("w", workflow.TriggerManual, notify("x")))
	p := page(t, api)
	names := map[string]workflows.VariableKind{}
	for _, v := range p.Variables {
		names[v.Name] = v.About
	}
	for name, want := range map[string]workflows.VariableKind{"net_worth": workflows.AboutHousehold, "budget_food_spent": workflows.AboutRecord, "txn_payee": workflows.AboutTransaction} {
		if names[name] != want {
			t.Errorf("%s is %q, want %q", name, names[name], want)
		}
	}
	if len(p.Accounts) != 4 || p.Accounts[0].Name != "Checking" || len(p.Categories) != 2 || p.Currency != "USD" || !p.CanEdit {
		t.Errorf("got %+v", p)
	}
}
