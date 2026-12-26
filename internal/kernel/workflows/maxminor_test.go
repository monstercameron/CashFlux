// SPDX-License-Identifier: MIT

package workflows_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func TestMaxMinorEnforcedOnWorkflowDrafts(t *testing.T) {
	_, api := members(t)
	atMax := usd(money.MaxMinor)
	overMax := usd(money.MaxMinor + 1)
	underNegMax := usd(-money.MaxMinor - 1)
	wrongCurrencyOver := money.New(money.MaxMinor+1, "EUR")

	transferDraft := func(id string, amount *money.Money) workflows.Draft {
		return workflows.Draft{
			ID:    id,
			Name:  "Move",
			On:    true,
			Start: workflows.Start{Kind: workflows.StartManual},
			Actions: []workflows.Action{{
				Kind:          workflows.ActionTransfer,
				FromAccountID: "checking",
				ToAccountID:   "savings",
				Amount:        amount,
			}},
		}
	}

	// Exactly MaxMinor is accepted.
	must[kernel.Receipt](t)(api.Add(t.Context(), transferDraft("ok-max", &atMax)))

	// Exceeding MaxMinor (positive, negative, or wrong currency) is refused once with ProblemTransferAmount.
	for name, amt := range map[string]*money.Money{
		"over max":           &overMax,
		"under negative max": &underNegMax,
		"wrong currency max": &wrongCurrencyOver,
	} {
		_, err := api.Add(t.Context(), transferDraft("bad-"+name, amt))
		if got := codes(t, err); !slices.Equal(got, []string{"actions.0.amount " + workflows.ProblemTransferAmount}) {
			t.Errorf("%s: got %q", name, got)
		}
		tried := must[workflows.Run](t)(api.Try(t.Context(), transferDraft("try-"+name, amt)))
		if !tried.Failed || tried.Reason != workflows.ProblemTransferAmount {
			t.Errorf("Try %s: got %+v", name, tried)
		}
	}

	// Edit also rejects amounts exceeding MaxMinor.
	form := formOf(t, api, workflows.Seed{WorkflowID: "ok-max"})
	edit := workflows.Edit{Draft: form.Draft, Stamp: form.Stamp}
	edit.Actions[0].Amount = &overMax
	if _, err := api.Edit(t.Context(), edit); !slices.Equal(codes(t, err), []string{"actions.0.amount " + workflows.ProblemTransferAmount}) {
		t.Errorf("Edit over max: got %v", err)
	}
}

func TestMaxMinorEnforcedOnConditionThresholds(t *testing.T) {
	f, api := members(t)
	atMax := usd(money.MaxMinor)
	negAtMax := usd(-money.MaxMinor)
	overMax := usd(money.MaxMinor + 1)
	underNegMax := usd(-money.MaxMinor - 1)

	clauseDraft := func(id string, amount *money.Money) workflows.Draft {
		return workflows.Draft{
			ID:    id,
			Name:  "Check",
			On:    true,
			Start: workflows.Start{Kind: workflows.StartManual},
			Only:  &workflows.Clause{Name: "net_worth", Is: workflows.More, Amount: amount},
			Actions: []workflows.Action{{
				Kind: workflows.ActionNotify,
				Text: "Notice",
			}},
		}
	}

	must[kernel.Receipt](t)(api.Add(t.Context(), clauseDraft("clause-max", &atMax)))
	must[kernel.Receipt](t)(api.Add(t.Context(), clauseDraft("clause-neg-max", &negAtMax)))

	for name, amt := range map[string]*money.Money{
		"clause over max":      &overMax,
		"clause under neg max": &underNegMax,
	} {
		if _, err := api.Add(t.Context(), clauseDraft("bad-"+name, amt)); !slices.Equal(codes(t, err), []string{"only.amount " + workflows.ProblemCondition}) {
			t.Errorf("%s: got %v", name, err)
		}
	}

	formulaDraft := func(id, expr string) workflows.Draft {
		return workflows.Draft{
			ID:      id,
			Name:    "Formula",
			On:      true,
			Start:   workflows.Start{Kind: workflows.StartManual},
			Formula: expr,
			Actions: []workflows.Action{{Kind: workflows.ActionNotify, Text: "Notice"}},
		}
	}

	// Valid formula thresholds at or below MaxMinor (including ratios with extra decimals and sci notation).
	for name, expr := range map[string]string{
		"at max":            "net_worth > 1000000000000",
		"at max decimals":   "net_worth > 1000000000000.00",
		"at max sci":        "net_worth > 1e12",
		"tiny sci":          "net_worth > 1e-9999999999999999999",
		"zero":              "net_worth > 0.00",
		"ratio 3 decimals":  "net_worth > 1.255",
		"small neg sci exp": "net_worth > 5e-200000",
	} {
		if _, err := api.Add(t.Context(), formulaDraft("ok-"+name, expr)); err != nil {
			t.Errorf("%s (%q) unexpectedly failed: %v", name, expr, err)
		}
	}

	// Formula thresholds exceeding MaxMinor are rejected.
	for name, expr := range map[string]string{
		"over max frac":     "net_worth > 1000000000000.01",
		"over max whole":    "net_worth > 1000000000001",
		"negative over max": "net_worth < -1000000000000.01",
		"over max sci":      "net_worth > 1e13",
		"huge sci":          "net_worth > 1e200000",
		"overflow sci":      "net_worth > 1e9999999999999999999",
		"inside call":       "max(net_worth, 1000000000001) > 0",
	} {
		_, err := api.Add(t.Context(), formulaDraft("bad-"+name, expr))
		if got := codes(t, err); !slices.Equal(got, []string{"formula " + workflows.ProblemCondition}) {
			t.Errorf("%s (%q): got %q", name, expr, got)
		}
	}

	// Zero-decimal base currency (JPY): MaxMinor is 100_000_000_000_000 whole units.
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "JPY", FXRates: currency.Quotes(map[string]float64{"USD": 150})})
	if _, err := api.Add(t.Context(), formulaDraft("jpy-ok", "net_worth > 100000000000000")); err != nil {
		t.Errorf("JPY at MaxMinor failed: %v", err)
	}
	if _, err := api.Add(t.Context(), formulaDraft("jpy-bad", "net_worth > 100000000000001")); !slices.Equal(codes(t, err), []string{"formula " + workflows.ProblemCondition}) {
		t.Errorf("JPY over MaxMinor: got %v", err)
	}
}

func TestMaxMinorEnforcedOnOldAPIAndRuntime(t *testing.T) {
	f, api := household(t,
		flow("stored-huge", workflow.TriggerManual, move("checking", "savings", money.MaxMinor+1, "")),
		flow("stored-ok", workflow.TriggerScheduled, every(domain.CadenceMonthly, day(time.March, 18)), move("checking", "savings", money.MaxMinor, "wf:ok:{period}")),
	)

	// OldAPI.Add & Check reject transfer amounts and condition literals exceeding MaxMinor.
	hugeTransfer := workflows.OldDraft{
		ID: "old-huge", Name: "Huge", Enabled: true, Trigger: workflow.TriggerManual,
		Actions: []workflows.OldAction{{Kind: workflow.ActionTransfer, FromAccountID: "checking", ToAccountID: "savings", Amount: usd(money.MaxMinor + 1)}},
	}
	if _, err := api.Add(t.Context(), hugeTransfer); !slices.Equal(codes(t, err), []string{"actions.0.amount " + workflows.ProblemTransferAmount}) {
		t.Errorf("OldAPI transfer over max: got %v", err)
	}
	hugeCond := workflows.OldDraft{
		ID: "old-cond", Name: "Cond", Enabled: true, Trigger: workflow.TriggerManual,
		Condition: "net_worth > 1000000000000.01",
		Actions:   []workflows.OldAction{{Kind: workflow.ActionNotify, Message: "hi"}},
	}
	if _, err := api.Add(t.Context(), hugeCond); !slices.Equal(codes(t, err), []string{"condition " + workflows.ProblemCondition}) {
		t.Errorf("OldAPI condition over max: got %v", err)
	}

	// OldAPI.AddSaving rejects direct and post-FX-conversion amounts exceeding MaxMinor.
	if _, err := api.AddSaving(t.Context(), workflows.SavingDraft{
		ID: "s-over", Name: "Over", FromAccountID: "checking", ToAccountID: "savings", Amount: usd(money.MaxMinor + 1),
	}); !slices.Equal(codes(t, err), []string{"actions.0.amount " + workflows.ProblemTransferAmount}) {
		t.Errorf("AddSaving over max: got %v", err)
	}
	if _, err := api.AddSaving(t.Context(), workflows.SavingDraft{
		ID: "s-fx-over", Name: "FX Over", FromAccountID: "checking", ToAccountID: "savings", Amount: money.New(900_000_000_000_00, "EUR"),
	}); !slices.Equal(codes(t, err), []string{"actions.0.amount " + workflows.ProblemTransferAmount}) {
		t.Errorf("AddSaving converted over max: got %v", err)
	}

	// OldAPI.SetSweep accepts Keep == MaxMinor and rejects Keep > MaxMinor.
	must[kernel.Receipt](t)(api.SetSweep(t.Context(), workflows.Sweep{
		Enabled: true, FromAccountID: "checking", ToAccountID: "savings", Keep: usd(money.MaxMinor),
	}))
	if _, err := api.SetSweep(t.Context(), workflows.Sweep{
		Enabled: true, FromAccountID: "checking", ToAccountID: "savings", Keep: usd(money.MaxMinor + 1),
	}); !slices.Equal(codes(t, err), []string{"keep " + workflows.ProblemKeep}) {
		t.Errorf("SetSweep over max: got %v", err)
	}

	// Runtime execution rejects a pre-stored workflow whose transfer exceeds MaxMinor.
	ran := must[workflows.OldRan](t)(api.Run(t.Context(), "run-huge", "stored-huge"))
	if len(ran.Runs) != 1 || ran.Runs[0].Effects[0].State != workflow.EffectFailed || ran.Runs[0].Effects[0].Problem != workflows.ProblemTransferAmount {
		t.Errorf("runtime huge transfer: got %+v", ran.Runs)
	}
	if txns := kerneltest.All(t, f, kernel.Transactions); len(txns) != 0 {
		t.Errorf("runtime huge transfer booked transactions: %+v", txns)
	}
}
