// SPDX-License-Identifier: MIT

package household_test

import (
	"context"
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func dropReceipt(_ kernel.Receipt, err error) error { return err }

func bareHousehold(t *testing.T) (*kerneltest.Fixture, household.API) {
	t.Helper()
	f := kerneltest.New(t)
	return f, household.New(f.Kernel, &device{}, func(context.Context, string) {})
}

func TestEmptyHouseholdQueries(t *testing.T) {
	_, api := bareHousehold(t)
	ctx := t.Context()

	p, err := api.Page(ctx, household.View{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Opening.Case != household.Nobody || len(p.People) != 0 || len(p.Payments) != 0 || len(p.Balances) != 0 || len(p.History) != 0 || p.Course != nil || p.Unassigned != nil || p.CanSplit || !p.CanEdit || !p.CanManage {
		t.Errorf("empty page: %+v", p)
	}
	if _, err := api.Open(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Open on empty: %v", err)
	}
	cf, err := api.CostForm(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "empty cost form currencies", cf.Currencies, []string{"USD"})
	if cf.Edit.Currency != "USD" || cf.Edit.How != household.Equally || cf.Edit.PayerID != "" || len(cf.People) != 0 {
		t.Errorf("empty cost form: %+v", cf)
	}
	if _, err := api.Parts(ctx, household.CostDraft{}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("Parts on empty: %v", err)
	}
	file, err := api.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "empty export", string(file.Data), csvsafe.Mark+"Day,Kind,What for,Paid by,For,Amount,Currency\n")
	pf, err := api.PersonForm(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if pf.Edit.Role != domain.RoleOwner || len(pf.Accounts) != 0 || len(pf.Fields) != 0 || len(pf.DateStyles) == 0 {
		t.Errorf("empty person form: %+v", pf)
	}
	if _, err := api.Leaving(ctx, "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("Leaving on empty: %v", err)
	}
	u, err := api.Using(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u.PersonID != "" || len(u.People) != 0 || u.Locked {
		t.Errorf("empty using: %+v", u)
	}
}

func TestEmptyHouseholdCommands(t *testing.T) {
	f, api := bareHousehold(t)
	ctx := t.Context()

	if _, err := api.Split(ctx, household.CostDraft{}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("Split on empty: %v", err)
	}
	refused(t, dropReceipt(api.Pay(ctx, household.PaymentDraft{DebtID: "missing"})), "debtId debtChanged")
	for name, err := range map[string]error{
		"editCost":     dropReceipt(api.EditCost(ctx, household.CostEdit{CostDraft: household.CostDraft{ID: "missing"}})),
		"removeEntry":  dropReceipt(api.RemoveEntry(ctx, "missing")),
		"editPerson":   dropReceipt(api.EditPerson(ctx, household.PersonEdit{PersonDraft: household.PersonDraft{ID: "missing"}})),
		"useForNew":    dropReceipt(api.UseForNew(ctx, "missing")),
		"removePerson": dropReceipt(api.RemovePerson(ctx, "missing", "")),
		"use":          api.Use(ctx, "missing", ""),
		"setPIN":       api.SetPIN(ctx, "missing", "", "4711"),
		"clearPIN":     api.ClearPIN(ctx, "missing", ""),
	} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s on empty: got %v, want ErrNotFound", name, err)
		}
	}
	before := f.Store.Dump()
	rec, err := api.AddPerson(ctx, person("ana", "Ana", domain.RoleOwner))
	if err != nil || !rec.Changed() {
		t.Fatalf("AddPerson on empty: %+v, %v", rec, err)
	}
	if _, err := f.Undo(ctx, rec); err != nil {
		t.Fatal(err)
	}
	same(t, "AddPerson undo on empty", f.Store.Dump(), before)
}

func checkCommandUndo(t *testing.T, h *home, run func() (kernel.Receipt, error)) {
	t.Helper()
	before := h.Store.Dump()
	h.Store.FailCommits(errors.New("disk full"))
	if _, err := run(); err == nil {
		t.Errorf("a failed commit was hidden")
	}
	same(t, "after failed commit", h.Store.Dump(), before)
	h.Store.FailCommits(nil)

	rec, err := run()
	if err != nil || !rec.Changed() {
		t.Fatalf("command failed: %+v, %v", rec, err)
	}
	if _, err := h.Undo(t.Context(), rec); err != nil {
		t.Fatalf("undo failed: %v", err)
	}
	same(t, "after undo", h.Store.Dump(), before)
}

func TestEveryRecordCommandUndoAndError(t *testing.T) {
	cases := map[string]func(t *testing.T) (*home, func() (kernel.Receipt, error)){
		"split": func(t *testing.T) (*home, func() (kernel.Receipt, error)) {
			h := open(t)
			return h, func() (kernel.Receipt, error) { return h.Split(t.Context(), cost("c", usd(100), "ana", "ana", "ben")) }
		},
		"editCost": func(t *testing.T) (*home, func() (kernel.Receipt, error)) {
			h := open(t)
			h.split(t, cost("c", usd(100), "ana", "ana", "ben"))
			form, err := h.CostForm(t.Context(), "c")
			h.must(t, err)
			form.Edit.What = "Dinner"
			return h, func() (kernel.Receipt, error) { return h.EditCost(t.Context(), form.Edit) }
		},
		"pay": func(t *testing.T) (*home, func() (kernel.Receipt, error)) {
			h := open(t)
			h.split(t, cost("c", usd(100), "ana", "ana", "ben"))
			debtID := h.page(t).Payments[0].ID
			return h, func() (kernel.Receipt, error) { return h.Pay(t.Context(), household.PaymentDraft{DebtID: debtID}) }
		},
		"removeCost": func(t *testing.T) (*home, func() (kernel.Receipt, error)) {
			h := open(t)
			h.split(t, cost("c", usd(100), "ana", "ana", "ben"))
			return h, func() (kernel.Receipt, error) { return h.RemoveEntry(t.Context(), "c") }
		},
		"removePayment": func(t *testing.T) (*home, func() (kernel.Receipt, error)) {
			h := open(t)
			h.split(t, cost("c", usd(100), "ana", "ana", "ben"))
			debtID := h.page(t).Payments[0].ID
			_, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: debtID})
			h.must(t, err)
			return h, func() (kernel.Receipt, error) { return h.RemoveEntry(t.Context(), "paid-"+debtID) }
		},
		"addPerson": func(t *testing.T) (*home, func() (kernel.Receipt, error)) {
			h := open(t)
			return h, func() (kernel.Receipt, error) {
				return h.AddPerson(t.Context(), person("dan", "Dan", domain.RoleAdmin))
			}
		},
		"editPerson": func(t *testing.T) (*home, func() (kernel.Receipt, error)) {
			h := open(t)
			form, err := h.PersonForm(t.Context(), "ben")
			h.must(t, err)
			form.Edit.Name = "Benjamin"
			return h, func() (kernel.Receipt, error) { return h.EditPerson(t.Context(), form.Edit) }
		},
		"useForNew": func(t *testing.T) (*home, func() (kernel.Receipt, error)) {
			h := open(t)
			return h, func() (kernel.Receipt, error) { return h.UseForNew(t.Context(), "ben") }
		},
		"removePersonWithLeftName": func(t *testing.T) (*home, func() (kernel.Receipt, error)) {
			h := open(t)
			h.split(t, cost("c", usd(100), "ana", "ana", "ben"))
			debtID := h.page(t).Payments[0].ID
			_, err := h.Pay(t.Context(), household.PaymentDraft{DebtID: debtID})
			h.must(t, err)
			return h, func() (kernel.Receipt, error) { return h.RemovePerson(t.Context(), "ben", "") }
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			h, run := setup(t)
			checkCommandUndo(t, h, run)
		})
	}
}

func TestViewerQueriesAndPINs(t *testing.T) {
	h := open(t)
	h.split(t, cost("c", usd(100), "ana", "ana", "ben"))
	ctx := t.Context()
	h.must(t, h.Use(ctx, "cleo", ""))
	h.Identity.Become(domain.RoleViewer)

	if p := h.page(t); p.CanEdit || p.CanManage || p.CanSplit {
		t.Errorf("viewer page flags: %+v", p)
	}
	cleo, err := h.Open(ctx, "cleo")
	h.must(t, err)
	if cleo.Person == nil || !cleo.Person.CanSetPIN {
		t.Errorf("viewer open self: %+v", cleo)
	}
	ana, err := h.Open(ctx, "ana")
	h.must(t, err)
	if ana.Person == nil || ana.Person.CanSetPIN {
		t.Errorf("viewer open other: %+v", ana)
	}
	c, err := h.Open(ctx, "c")
	h.must(t, err)
	if c.Cost == nil || c.Cost.ID != "c" {
		t.Errorf("viewer open cost: %+v", c)
	}
	cf, err := h.CostForm(ctx, "c")
	h.must(t, err)
	if cf.Edit.ID != "c" {
		t.Errorf("viewer CostForm: %+v", cf)
	}
	ps, err := h.Parts(ctx, cost("c2", usd(100), "ana", "ana", "ben"))
	h.must(t, err)
	if len(ps) != 2 {
		t.Errorf("viewer Parts: %+v", ps)
	}
	file, err := h.Export(ctx)
	h.must(t, err)
	if file.Name != "shared-costs.csv" {
		t.Errorf("viewer Export: %+v", file.Name)
	}
	pf, err := h.PersonForm(ctx, "cleo")
	h.must(t, err)
	if pf.Edit.ID != "cleo" {
		t.Errorf("viewer PersonForm: %+v", pf)
	}
	lv, err := h.Leaving(ctx, "cleo")
	h.must(t, err)
	if lv.ID != "cleo" {
		t.Errorf("viewer Leaving: %+v", lv)
	}
	same(t, "viewer Using", h.using(t).PersonID, "cleo")

	h.must(t, h.SetPIN(ctx, "cleo", "", "4711"))
	if err := h.SetPIN(ctx, "ana", "", "4711"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer SetPIN other: %v", err)
	}
	if err := h.ClearPIN(ctx, "ana", ""); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer ClearPIN other: %v", err)
	}
	if err := h.ClearPIN(ctx, "eve", ""); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("ClearPIN stranger: %v", err)
	}
	broken := errors.New("broken")
	h.device.keep = broken
	if err := h.ClearPIN(ctx, "cleo", "4711"); !errors.Is(err, broken) {
		t.Errorf("ClearPIN keep fail: %v", err)
	}
	h.device.keep = nil
	h.device.pins = broken
	if err := h.ClearPIN(ctx, "cleo", "4711"); !errors.Is(err, broken) {
		t.Errorf("ClearPIN pins fail: %v", err)
	}
	h.device.pins = nil
	h.must(t, h.ClearPIN(ctx, "cleo", "4711"))
	h.must(t, h.Use(ctx, "ben", ""))
}
