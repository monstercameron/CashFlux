// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"context"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

// timeQuestions puts a clock around the questions a page asks the kernel. A page that is measured
// gets a type like timedReports here. Without one its share of the kernel is only in the profile.
func timeQuestions(host *apphost.Host) {
	host.Accounts, host.Reports = timedAccounts{host.Accounts}, timedReports{host.Reports}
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
