// SPDX-License-Identifier: MIT

package wfpreset

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/formula"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// Every preset must survive the same validation a hand-built workflow does. A
// gallery entry that cannot be saved is worse than no gallery entry: the user
// picks it, it fails, and the whole feature reads as broken.
func TestEveryPresetInstantiatesIntoAValidWorkflow(t *testing.T) {
	for _, p := range All() {
		wf := p.Instantiate("wf-"+p.ID, "Test "+p.ID)
		if errs := workflow.Validate(wf); len(errs) > 0 {
			t.Errorf("%s: %v", p.ID, errs)
		}
		if !wf.Enabled {
			t.Errorf("%s: instantiated disabled — a preset the user picked should run", p.ID)
		}
		if len(wf.Actions) == 0 {
			t.Errorf("%s: no actions", p.ID)
		}
	}
}

// The conditions are written by hand into the catalog, so they are exactly the
// kind of thing that rots silently. Parse them.
func TestPresetConditionsParse(t *testing.T) {
	for _, p := range All() {
		if p.Condition == "" {
			continue
		}
		if _, err := formula.Parse(p.Condition); err != nil {
			t.Errorf("%s: condition %q does not parse: %v", p.ID, p.Condition, err)
		}
	}
}

func TestCatalogIdsAndKeysAreUniqueAndPresent(t *testing.T) {
	seenID, seenName := map[string]bool{}, map[string]bool{}
	for _, p := range All() {
		if p.ID == "" || seenID[p.ID] {
			t.Errorf("id %q is empty or duplicated", p.ID)
		}
		seenID[p.ID] = true
		if p.NameKey == "" || seenName[p.NameKey] {
			t.Errorf("%s: name key %q is empty or duplicated", p.ID, p.NameKey)
		}
		seenName[p.NameKey] = true
		if p.DescKey == "" {
			t.Errorf("%s: no description key", p.ID)
		}
	}
}

func TestFind(t *testing.T) {
	if _, ok := Find("overdue-bill-task"); !ok {
		t.Error("a catalog id did not resolve")
	}
	if _, ok := Find("no-such-preset"); ok {
		t.Error("an unknown id resolved")
	}
}

// Instantiate must deep-copy: a saved workflow whose action slice aliases the
// catalog would let one household's edit rewrite the gallery for the next pick.
func TestInstantiateDoesNotAliasTheCatalog(t *testing.T) {
	p, _ := Find("overdue-bill-task")
	wf := p.Instantiate("wf-1", "Mine")
	wf.Actions[0].Title = "MUTATED"

	fresh, _ := Find("overdue-bill-task")
	if fresh.Actions[0].Title == "MUTATED" {
		t.Error("editing an instantiated workflow reached back into the catalog")
	}
}

// The price-change preset is the one that depends on a variable the condition
// surface only grew for it. Guard the coupling: if txn_vs_typical is ever
// renamed, this fails here rather than silently never firing in production.
func TestPriceChangePresetUsesTheBaselineVariable(t *testing.T) {
	p, ok := Find("subscription-price-change")
	if !ok {
		t.Fatal("the price-change preset is missing")
	}
	if !strings.Contains(p.Condition, "txn_vs_typical") {
		t.Errorf("condition = %q, want a txn_vs_typical comparison", p.Condition)
	}
	// The task body quotes the baseline, which is the second variable.
	if !strings.Contains(p.Actions[0].Notes, "{{txn_payee_typical}}") {
		t.Errorf("notes = %q, want the typical amount quoted", p.Actions[0].Notes)
	}
}

func TestActionKeysMatchActionsAndNonEmptyText(t *testing.T) {
	for _, p := range All() {
		if len(p.ActionKeys) == 0 {
			continue
		}
		if len(p.ActionKeys) != len(p.Actions) {
			t.Errorf("%s: len(ActionKeys)=%d, len(Actions)=%d", p.ID, len(p.ActionKeys), len(p.Actions))
			continue
		}
		for i, k := range p.ActionKeys {
			a := p.Actions[i]
			if k.TitleKey != "" && a.Title == "" {
				t.Errorf("%s[%d]: TitleKey=%q but Title is empty", p.ID, i, k.TitleKey)
			}
			if k.NotesKey != "" && a.Notes == "" {
				t.Errorf("%s[%d]: NotesKey=%q but Notes is empty", p.ID, i, k.NotesKey)
			}
			if k.MessageKey != "" && a.Message == "" {
				t.Errorf("%s[%d]: MessageKey=%q but Message is empty", p.ID, i, k.MessageKey)
			}
		}
	}
}

func TestBigChargePresetMatchesOnlyMoneyGoingOut(t *testing.T) {
	p, ok := Find("big-charge-review")
	if !ok {
		t.Fatal("big-charge-review preset is missing")
	}
	wf := p.Instantiate("wf-big", "Big charge")
	for name, tc := range map[string]struct {
		amount float64
		want   bool
	}{
		"income of 600 must not match":   {600, false},
		"bonus of 2500 must not match":   {2500, false},
		"payment of 400 must not match":  {-400, false},
		"payment of 500 must not match":  {-500, false},
		"payment of 600 must match":      {-600, true},
		"payment of 2500 must match":     {-2500, true},
	} {
		t.Run(name, func(t *testing.T) {
			abs := tc.amount
			if abs < 0 {
				abs = -abs
			}
			got, err := workflow.Eval(wf.Condition, workflow.Context{
				Vars: map[string]float64{"txn_amount": tc.amount, "txn_abs": abs},
			})
			if err != nil {
				t.Fatalf("Eval(%q): %v", wf.Condition, err)
			}
			if got != tc.want {
				t.Errorf("condition %q on amount %.2f = %v, want %v", wf.Condition, tc.amount, got, tc.want)
			}
		})
	}
}
