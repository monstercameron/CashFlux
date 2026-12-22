// SPDX-License-Identifier: MIT

package webui

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
)

// setupArea answers the setup page: the steps from the setup area, and what they add from the areas
// it belongs to.
type setupArea struct {
	setup.API
	accounts  accounts.API
	recurring recurring.API
	household household.API
}

// newSetupArea is nil until the areas the page cannot do without are there.
func newSetupArea(host *apphost.Host) setup.API {
	if host.Setup == nil || host.Accounts == nil || host.Recurring == nil {
		return nil
	}
	return setupArea{API: host.Setup, accounts: host.Accounts, recurring: host.Recurring, household: host.Household}
}

// Page leaves out the question about people for as long as nothing can add one.
func (a setupArea) Page(ctx context.Context, view setup.View) (setup.Page, error) {
	page, err := a.API.Page(ctx, view)
	if err != nil || a.household != nil {
		return page, err
	}
	page.Steps = slices.DeleteFunc(page.Steps, func(s setup.StepState) bool { return s.Step == setup.People })
	if page.Next == setup.People {
		page.Next = ""
	}
	return page, nil
}

func (a setupArea) Accounts(ctx context.Context) (accounts.Page, error) {
	return a.accounts.Page(ctx, accounts.View{By: accounts.ByKind})
}

func (a setupArea) AccountForm(ctx context.Context) (accounts.Form, error) {
	return a.accounts.Form(ctx, "")
}

// AddAccount refuses a minus: the page asks which side the amount is on, and both would turn it twice.
func (a setupArea) AddAccount(ctx context.Context, draft accounts.Draft) (kernel.Receipt, error) {
	if draft.Start != nil && draft.Start.Amount.IsNegative() {
		return kernel.Receipt{}, refused("opening", accounts.ProblemNegative)
	}
	return a.accounts.Add(ctx, draft)
}

func (a setupArea) AddPay(ctx context.Context, draft recurring.Draft) (kernel.Receipt, error) {
	if !draft.Amount.IsPositive() {
		return kernel.Receipt{}, refused("amount", recurring.ProblemAmount)
	}
	return a.recurring.Add(ctx, draft)
}

// AddBill stores a cost, which is below zero there. The form asks for it without a sign.
func (a setupArea) AddBill(ctx context.Context, draft recurring.Draft) (kernel.Receipt, error) {
	if !draft.Amount.IsPositive() {
		return kernel.Receipt{}, refused("amount", recurring.ProblemAmount)
	}
	draft.Amount = draft.Amount.Neg()
	return a.recurring.Add(ctx, draft)
}

// AddPerson adds somebody. The first name goes to the member every household starts with, if it is
// still there without one.
func (a setupArea) AddPerson(ctx context.Context, id, name string) (kernel.Receipt, error) {
	page, err := a.API.Page(ctx, setup.View{})
	if err != nil {
		return kernel.Receipt{}, err
	}
	form, err := a.household.PersonForm(ctx, page.Unnamed)
	if err != nil {
		return kernel.Receipt{}, err
	}
	form.Edit.Name = name
	if page.Unnamed != "" {
		return a.household.EditPerson(ctx, form.Edit)
	}
	form.Edit.ID = id
	return a.household.AddPerson(ctx, form.Edit.PersonDraft)
}

func refused(field, code string) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: code}}}
}
