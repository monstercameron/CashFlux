// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"context"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

// timeQuestions puts a clock around the questions a page asks the kernel. A page that is measured
// gets a type like timedReports here. Without one its share of the kernel is only in the profile.
func timeQuestions(host *apphost.Host) {
	host.Accounts, host.Reports = timedAccounts{host.Accounts}, timedReports{host.Reports}
	host.Budgets = timedBudgets{host.Budgets}
}

func now() float64 { return js.Global().Get("performance").Call("now").Float() }

// took notes a question that began at start. It is deferred: defer took("Page", now()).
func took(name string, start float64) {
	js.Global().Get("speedCalls").Call("push", map[string]any{"name": name, "start": start, "time": now() - start})
}

type timedAccounts struct{ accounts.API }

func (a timedAccounts) Page(ctx context.Context, view accounts.View) (accounts.Page, error) {
	defer took("Page", now())
	return a.API.Page(ctx, view)
}

func (a timedAccounts) DebtRepairs(ctx context.Context, query accounts.DebtQuery) (accounts.DebtRepairs, error) {
	defer took("DebtRepairs", now())
	return a.API.DebtRepairs(ctx, query)
}

func (a timedAccounts) Checks(ctx context.Context) (accounts.Checks, error) {
	defer took("Checks", now())
	return a.API.Checks(ctx)
}

func (a timedAccounts) Details(ctx context.Context, accountID string, more int) (accounts.Details, error) {
	defer took("Details", now())
	return a.API.Details(ctx, accountID, more)
}

func (a timedAccounts) TransferForm(ctx context.Context, from, to string) (accounts.TransferForm, error) {
	defer took("TransferForm", now())
	return a.API.TransferForm(ctx, from, to)
}

func (a timedAccounts) RemindOfRenewals(ctx context.Context, task accounts.RenewalTask) (kernel.Receipt, error) {
	defer took("RemindOfRenewals", now())
	return a.API.RemindOfRenewals(ctx, task)
}

type timedReports struct{ reports.API }

func (r timedReports) Page(ctx context.Context, view reports.View) (reports.Page, error) {
	defer took("Page", now())
	return r.API.Page(ctx, view)
}

func (r timedReports) Choose(ctx context.Context, time reports.Time, against reports.Against) (kernel.Receipt, error) {
	defer took("Choose", now())
	return r.API.Choose(ctx, time, against)
}

type timedBudgets struct{ budgets.API }

func (b timedBudgets) Page(ctx context.Context, view budgets.View) (budgets.Page, error) {
	defer took("Page", now())
	return b.API.Page(ctx, view)
}

func (b timedBudgets) Why(ctx context.Context, id string, day time.Time) (budgets.Why, error) {
	defer took("Why", now())
	return b.API.Why(ctx, id, day)
}

func (b timedBudgets) Year(ctx context.Context, year int, memberID string) (budgets.Year, error) {
	defer took("Year", now())
	return b.API.Year(ctx, year, memberID)
}

func (b timedBudgets) Forms(ctx context.Context, day time.Time) ([]budgets.Form, error) {
	defer took("Forms", now())
	return b.API.Forms(ctx, day)
}

func (b timedBudgets) Form(ctx context.Context, id string, day time.Time) (budgets.Form, error) {
	defer took("Form", now())
	return b.API.Form(ctx, id, day)
}

func (b timedBudgets) Choices(ctx context.Context) (budgets.Choices, error) {
	defer took("Choices", now())
	return b.API.Choices(ctx)
}

func (b timedBudgets) Leftover(ctx context.Context, memberID string) (budgets.Leftover, error) {
	defer took("Leftover", now())
	return b.API.Leftover(ctx, memberID)
}

func (b timedBudgets) Rules(ctx context.Context) (budgets.Rules, error) {
	defer took("Rules", now())
	return b.API.Rules(ctx)
}

func (b timedBudgets) CoverOffer(ctx context.Context, ask budgets.CoverAsk) (budgets.CoverOffer, error) {
	defer took("CoverOffer", now())
	return b.API.CoverOffer(ctx, ask)
}

func (b timedBudgets) Closing(ctx context.Context, day time.Time, memberID string) (budgets.Closing, error) {
	defer took("Closing", now())
	return b.API.Closing(ctx, day, memberID)
}

func (b timedBudgets) Proposal(ctx context.Context, ask budgets.PlanAsk) (budgets.Proposal, error) {
	defer took("Proposal", now())
	return b.API.Proposal(ctx, ask)
}

func (b timedBudgets) Edit(ctx context.Context, edit budgets.Edit) (kernel.Receipt, error) {
	defer took("Edit", now())
	return b.API.Edit(ctx, edit)
}

func (b timedBudgets) ApplyStandingCovers(ctx context.Context) (kernel.Receipt, error) {
	defer took("ApplyStandingCovers", now())
	return b.API.ApplyStandingCovers(ctx)
}
