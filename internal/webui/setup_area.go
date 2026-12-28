// SPDX-License-Identifier: MIT

package webui

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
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
	home      dashboard.API
	kernel    *kernel.Kernel
	kept      bool
}

// newSetupArea is nil until the areas the page cannot do without are there.
func newSetupArea(host *apphost.Host, kept bool) setup.API {
	if host.Setup == nil || host.Accounts == nil || host.Recurring == nil || host.Dashboard == nil || host.Kernel == nil {
		return nil
	}
	return setupArea{API: host.Setup, accounts: host.Accounts, recurring: host.Recurring, household: host.Household, home: host.Dashboard, kernel: host.Kernel, kept: kept}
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

// Kept reports whether this window saves the household.
func (a setupArea) Kept() bool { return a.kept }

// Spendable is the figure of Home, asked for the way Home asks.
func (a setupArea) Spendable(ctx context.Context) (dashboard.Spendable, error) {
	page, err := a.home.Page(ctx, dashboard.View{})
	return page.Spendable, err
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

// AddFirstAccount settles the currency before the account, because the account fixes it.
func (a setupArea) AddFirstAccount(ctx context.Context, week setup.WeekStart, draft accounts.Draft) (kernel.Receipt, error) {
	if draft.Start != nil && draft.Start.Amount.IsNegative() {
		return kernel.Receipt{}, refused("opening", accounts.ProblemNegative)
	}
	return a.together(ctx, "account", func(ctx context.Context) error {
		if _, err := a.SetCurrency(ctx, draft.Currency, week); err != nil {
			return err
		}
		_, err := a.accounts.Add(ctx, draft)
		return err
	})
}

// together makes one change of the currency and of what is first in it: when one is refused neither stays, and one
// Undo takes both back.
func (a setupArea) together(ctx context.Context, what string, do func(context.Context) error) (kernel.Receipt, error) {
	return a.kernel.Together(ctx, kernel.Command{Name: "setup." + what, Needs: kernel.EditRecords},
		func(ctx context.Context, _ *kernel.Tx) error { return do(ctx) })
}

// add adds a repeating payment in the currency of the household, which it settles when it is the first amount.
func (a setupArea) add(ctx context.Context, what string, draft recurring.Draft) (kernel.Receipt, error) {
	return a.together(ctx, what, func(ctx context.Context) error {
		if err := a.settle(ctx, draft); err != nil {
			return err
		}
		_, err := a.recurring.Add(ctx, draft)
		return err
	})
}

// settle makes the currency of a first amount the one of the household, as the first account does.
// Afterwards an amount that belongs to no account has to be in it.
func (a setupArea) settle(ctx context.Context, draft recurring.Draft) error {
	page, err := a.API.Page(ctx, setup.View{Languages: device.PreferredLanguages(ctx)})
	if err != nil {
		return err
	}
	switch {
	case !page.CurrencyFixed:
		_, err = a.SetCurrency(ctx, draft.Amount.Currency, page.WeekStart)
	case draft.AccountID == "" && draft.Amount.Currency != page.Currency:
		err = refused("currency", setup.ProblemCurrencyFixed)
	}
	return err
}

func (a setupArea) AddPay(ctx context.Context, draft recurring.Draft) (kernel.Receipt, error) {
	if !draft.Amount.IsPositive() {
		return kernel.Receipt{}, refused("amount", recurring.ProblemAmount)
	}
	return a.add(ctx, "pay", draft)
}

// AddBill stores a cost, which is below zero there. The form asks for it without a sign.
func (a setupArea) AddBill(ctx context.Context, draft recurring.Draft) (kernel.Receipt, error) {
	if !draft.Amount.IsPositive() {
		return kernel.Receipt{}, refused("amount", recurring.ProblemAmount)
	}
	draft.Amount = draft.Amount.Neg()
	return a.add(ctx, "bill", draft)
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
