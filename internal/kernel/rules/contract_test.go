// SPDX-License-Identifier: MIT

package rules_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
)

func dropReceipt(_ kernel.Receipt, err error) error { return err }

func TestEmptyHouseholdQueries(t *testing.T) {
	f := kerneltest.New(t)
	api := rules.New(f.Kernel)
	ctx := t.Context()

	p := page(t, api, rules.View{})
	if p.Standing.Case != rules.NoRules || p.Count != 0 || p.Matching != 0 || len(p.Rules) != 0 || len(p.Troubles) != 0 || len(p.Suggestions) != 0 || len(p.Categories) != 0 || !p.CanEdit {
		t.Errorf("empty page: %+v", p)
	}
	if _, err := api.Rule(ctx, "missing", 10); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Rule on empty: %v", err)
	}
	form := must[rules.Form](t)(api.Form(ctx, rules.Seed{}))
	if form.Draft.Currency != "USD" || len(form.Accounts) != 0 || len(form.Members) != 0 || len(form.Categories) != 0 || len(form.Merchants) != 0 {
		t.Errorf("empty form: %+v", form)
	}
	trial := must[rules.Trial](t)(api.Try(ctx, rules.Draft{Text: "Coffee"}))
	if trial.Fits != 0 || len(trial.Fitting) != 0 || trial.Above != "" || trial.Past.Changes != 0 {
		t.Errorf("empty try: %+v", trial)
	}
	past := must[rules.PastTrial](t)(api.TryPast(ctx, rules.Past{How: rules.Fill}))
	if past.Changes != 0 || past.Fillable != 0 || len(past.List) != 0 {
		t.Errorf("empty tryPast: %+v", past)
	}
	names := must[rules.Names](t)(api.Names(ctx, ""))
	if !names.CanEdit || names.Count != 0 || names.Matching != 0 || len(names.Names) != 0 {
		t.Errorf("empty names: %+v", names)
	}
	nameForm := must[rules.NameDetails](t)(api.Name(ctx, ""))
	if len(nameForm.Merchants) != 0 || len(nameForm.Earlier) != 0 {
		t.Errorf("empty name form: %+v", nameForm)
	}
	if _, err := api.Name(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Name on empty: %v", err)
	}
	if n := must[int](t)(api.TryName(ctx, rules.NameDraft{Raw: "Coffee", Shown: "Cafe"})); n != 0 {
		t.Errorf("empty tryName: %d", n)
	}
}

func TestEmptyHouseholdCommands(t *testing.T) {
	f := kerneltest.New(t)
	api := rules.New(f.Kernel)
	ctx := t.Context()

	for name, err := range map[string]error{
		"edit":       dropReceipt(api.Edit(ctx, rules.Draft{ID: "missing", Text: "Coffee", Tags: []string{"daily"}})),
		"remove":     dropReceipt(api.Remove(ctx, "missing")),
		"move":       dropReceipt(api.Move(ctx, "missing", "")),
		"accept":     dropReceipt(api.Accept(ctx, "coffee|food", "r1")),
		"removeName": dropReceipt(api.RemoveName(ctx, "missing")),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s on empty: got %v, want ErrNotFound", name, err)
		}
	}
	if rec := must[kernel.Receipt](t)(api.FilePast(ctx, rules.Past{How: rules.Fill})); rec.Changed() {
		t.Errorf("FilePast on empty changed something: %+v", rec)
	}
	for name, run := range map[string]func() (kernel.Receipt, error){
		"add": func() (kernel.Receipt, error) {
			return api.Add(ctx, rules.Draft{ID: "r1", Text: "Coffee", Tags: []string{"daily"}})
		},
		"dismiss": func() (kernel.Receipt, error) { return api.Dismiss(ctx, "coffee|food") },
		"saveName": func() (kernel.Receipt, error) {
			return api.SaveName(ctx, rules.NameDraft{ID: "n1", Raw: "COFFEE", Shown: "Coffee"})
		},
	} {
		before := f.Store.Dump()
		rec := must[kernel.Receipt](t)(run())
		if !rec.Changed() {
			t.Errorf("%s on empty did not change anything", name)
		}
		must[kernel.Receipt](t)(f.Undo(ctx, rec))
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%s undo on empty left changes behind", name)
		}
	}
}

func TestViewerQueries(t *testing.T) {
	f, api := ready(t)
	f.Identity.Become(domain.RoleViewer)
	ctx := t.Context()

	p := page(t, api, rules.View{})
	if p.CanEdit || p.Suggestions != nil || len(p.Rules) != 2 {
		t.Errorf("viewer Page: %+v", p)
	}
	if d := must[rules.Details](t)(api.Rule(ctx, "uber", 5)); d.ID != "uber" || d.Decided != 2 {
		t.Errorf("viewer Rule: %+v", d)
	}
	if form := must[rules.Form](t)(api.Form(ctx, rules.Seed{RuleID: "uber"})); form.Draft.ID != "uber" {
		t.Errorf("viewer Form: %+v", form.Draft)
	}
	if tr := must[rules.Trial](t)(api.Try(ctx, eats())); tr.Fits != 1 {
		t.Errorf("viewer Try: %+v", tr)
	}
	if pt := must[rules.PastTrial](t)(api.TryPast(ctx, rules.Past{How: rules.Fill})); pt.Fillable == 0 {
		t.Errorf("viewer TryPast: %+v", pt)
	}
	if names := must[rules.Names](t)(api.Names(ctx, "")); names.CanEdit || names.Count != 1 {
		t.Errorf("viewer Names: %+v", names)
	}
	if nd := must[rules.NameDetails](t)(api.Name(ctx, "n")); nd.Draft.ID != "n" {
		t.Errorf("viewer Name: %+v", nd)
	}
	if n := must[int](t)(api.TryName(ctx, rules.NameDraft{Raw: "Bean", Shown: "The Bean"})); n != 1 {
		t.Errorf("viewer TryName: %d", n)
	}
}
