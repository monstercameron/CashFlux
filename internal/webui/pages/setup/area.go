// SPDX-License-Identifier: MIT

package setup

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
)

// Area is what the page works with: the steps, and from other areas what adds the thing a step asks
// for. An account is added here with the same command as on its own page.
type Area interface {
	setup.API
	// Kept reports that what is entered is still there after the page was closed.
	Kept() bool
	// Spendable is what can be spent, as Home says it. The page never works out a figure like it.
	Spendable(ctx context.Context) (dashboard.Spendable, error)
	// Accounts returns the accounts by kind, with the sentence about them.
	Accounts(ctx context.Context) (accounts.Page, error)
	// AccountForm returns what a new account starts with.
	AccountForm(ctx context.Context) (accounts.Form, error)
	AddAccount(ctx context.Context, draft accounts.Draft) (kernel.Receipt, error)
	// AddFirstAccount also makes the currency of the draft the one of the household, and week the first
	// day of its week. It is for as long as Page.CurrencyFixed is not set.
	AddFirstAccount(ctx context.Context, week setup.WeekStart, draft accounts.Draft) (kernel.Receipt, error)
	// AddPay and AddBill take the amount above zero. Which way the money goes is in the name. For as
	// long as Page.CurrencyFixed is not set, the currency of the amount becomes the one of the household.
	AddPay(ctx context.Context, draft recurring.Draft) (kernel.Receipt, error)
	AddBill(ctx context.Context, draft recurring.Draft) (kernel.Receipt, error)
	AddPerson(ctx context.Context, id, name string) (kernel.Receipt, error)
}
