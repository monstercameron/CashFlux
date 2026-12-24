// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// OldAPI is what the screen that the new page replaces reads. It goes away with that screen.
type OldAPI interface {
	// OldPage returns everything that screen shows.
	OldPage(ctx context.Context, view View) (OldPage, error)
}

// NewOld returns the queries of the old screen on k.
func NewOld(k *kernel.Kernel) OldAPI { return service{k} }

// OldPage is the household's balance sheet at the end of today and how it got there. Debts are
// positive amounts owed. An account without an exchange rate is part of no figure but is listed.
type OldPage struct {
	Today time.Time
	// Empty means there is no account in use, and nothing below is filled in.
	Empty  bool
	Window OldWindow

	Net, Assets, Debts kernel.Total
	// NoRate and ByChoice name the accounts that are not in the figures.
	NoRate, ByChoice []string

	// Bridge splits the change over the window into steps that add up to it exactly.
	Bridge attribution.Bridge
	// Cause is the largest step, nil when nothing moved.
	Cause *OldCause
	// Points is the balance sheet at the start of each month of the window, and at the end of today.
	Points []balancesheet.Point
	// Pace tells which round figures were reached, how fast, and what else is worth marking.
	Pace balancesheet.Pace

	Own, Owe OldSide
	// Movers are the accounts in the figures whose balance changed over the window, most first. What
	// they moved adds up to the change of net worth.
	Movers []OldAccount

	Health balancesheet.Health
	// Cash is what can be spent at once.
	Cash    money.Money
	Typical OldTypical
	// Quality is what the figures rest on.
	Quality balancesheet.Quality
}

// OldWindow is the time the page covers: From up to and including To.
type OldWindow struct {
	Months int
	// Span is the number of calendar months covered, also when Months is AllTime.
	Span     int
	From, To time.Time
}

// OldCause is the step that did most.
type OldCause struct {
	Leg attribution.LegKind
	// Percent is its part of everything that moved, up or down.
	Percent int64
}

// OldSide is everything owned or everything owed.
type OldSide struct {
	Total money.Money
	// Parts leaves out kinds without an amount. Percentages add up to 100.
	Parts []OldPart
	// Accounts are all accounts of the side, largest first; those not in the figure come last.
	Accounts []OldAccount
}

// OldPart is one kind of possession or debt.
type OldPart struct {
	Bucket  balancesheet.Bucket
	Amount  money.Money
	Percent int64
}

// OldAccount is one account on the balance sheet. Everything except Balance is in the base currency.
type OldAccount struct {
	domain.Account
	// Balance is what the account adds to net worth, in its own currency. Debts are negative.
	Balance money.Money
	// Rated is false without an exchange rate. Only Balance is known then.
	Rated bool
	// Counted is false for an account that is not part of the figures.
	Counted bool
	// Worth is the balance as an amount of its side: what is owned, or what is owed.
	Worth   money.Money
	Percent int64
	// Start and End are what it added to net worth around the window, and Move the difference.
	// Flow is the money that moved, Adjusted the changes that somebody stated.
	Start, End, Move, Flow, Adjusted money.Money
	// Stated reports that the balance is somebody's word and not the sum of transactions.
	Stated bool
}

// OldTypical is the spending of an average month, taken from up to three whole months.
type OldTypical struct {
	Spending kernel.Total
	// Months is how many months it is the average of. Without any it is unknown.
	Months int
}
