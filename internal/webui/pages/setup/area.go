// SPDX-License-Identifier: MIT

package setup

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
)

// Area is what the page works with: the steps, and from other areas what adds the thing a step asks
// for. An account is added here with the same command as on its own page.
type Area interface {
	setup.API
	// Accounts returns the accounts by kind, with the sentence about them.
	Accounts(ctx context.Context) (accounts.Page, error)
	// AccountForm returns what a new account starts with.
	AccountForm(ctx context.Context) (accounts.Form, error)
	AddAccount(ctx context.Context, draft accounts.Draft) (kernel.Receipt, error)
	// AddPay and AddBill take the amount above zero. Which way the money goes is in the name.
	AddPay(ctx context.Context, draft recurring.Draft) (kernel.Receipt, error)
	AddBill(ctx context.Context, draft recurring.Draft) (kernel.Receipt, error)
	AddPerson(ctx context.Context, id, name string) (kernel.Receipt, error)
}
