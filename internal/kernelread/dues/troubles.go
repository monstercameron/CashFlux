// SPDX-License-Identifier: MIT

package dues

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// TroubleKind says what is wrong with the money of an account.
type TroubleKind int

// The kinds, worst first.
const (
	// Overdrawn: the account is Amount below zero today.
	Overdrawn TroubleKind = iota + 1
	// RunningShort: the account is expected to be Amount below zero at the end of Day.
	RunningShort
	// OverLimit: the card owes Amount more than its limit.
	OverLimit
)

// Trouble is an account that lacks money. Amount is above zero and in the currency of the account.
type Trouble struct {
	Kind    TroubleKind
	Account domain.Account
	Amount  money.Money
	// Day is today, or the first day that ends below zero.
	Day time.Time
	// Cause names the largest payment of that day when the account runs short.
	Cause string
	// Pays means that a payment from an overdrawn account is known, up to the day that was asked for.
	Pays bool
}

// Troubles lists the accounts in use that lack money today, or that will up to a day. It is the one answer for every page
// that warns about an account, and an account is in it once. Overdrawn ones come first, then those that run short, the
// soonest first, then cards over their limit; of several the one that lacks the most.
func (b Book) Troubles(to time.Time) ([]Trouble, error) {
	balances, _ := b.today() // those that could not be worked out are missing, and Accounts says so
	var out []Trouble
	for _, account := range b.Accounts {
		balance, ok := balances[account.ID]
		if !ok || account.Archived {
			continue
		}
		if err := kernel.Turn(b.r); err != nil {
			return nil, err
		}
		stated := money.New(reconcile.Stated(balance.Amount, reconcile.ConventionFor(account)), account.Currency)
		if by, below := accountkind.Overdrawn(account, stated); below {
			pays, err := b.pays(account.ID, to)
			if err != nil {
				return nil, err
			}
			out = append(out, Trouble{Kind: Overdrawn, Account: account, Amount: by, Day: b.Today, Pays: pays})
			continue
		}
		if by, over := accountkind.OverLimit(account, stated, b.Today); over {
			out = append(out, Trouble{Kind: OverLimit, Account: account, Amount: by, Day: b.Today})
			continue
		}
		short, runs, err := b.RunsShort(account.ID, to)
		if err != nil {
			return nil, err
		}
		if runs {
			out = append(out, Trouble{Kind: RunningShort, Account: account, Amount: short.Amount, Day: short.Day, Cause: short.Cause})
		}
	}
	slices.SortStableFunc(out, func(x, y Trouble) int {
		return cmp.Or(cmp.Compare(x.Kind, y.Kind), x.Day.Compare(y.Day), b.Rates.LargerFirst(x.Amount, y.Amount), cmp.Compare(x.Account.ID, y.Account.ID))
	})
	return out, nil
}

// pays reports whether money is known to leave an account up to a day.
func (b Book) pays(id string, to time.Time) (bool, error) {
	all, err := b.Ahead(to)
	return slices.ContainsFunc(all, func(d Due) bool { return d.AccountID == id && d.Amount.IsNegative() }), err
}
