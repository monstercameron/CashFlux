// SPDX-License-Identifier: MIT

// Package networth holds the business logic of net worth and its history.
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

// API is what pages can read and do.
type API interface {
	// Page returns everything the page shows. The short and the full view read the same figures,
	// so they cannot disagree.
	Page(ctx context.Context, view View) (Page, error)
	// Choice returns how the page was last left.
	Choice(ctx context.Context) (Choice, error)
	// Choose remembers how the page is left.
	Choose(ctx context.Context, choice Choice) (kernel.Receipt, error)
}

// AllTime is the window that opens with the first transaction.
const AllTime = 0

// Windows are the lengths a window can have, in calendar months with the current one included.
func Windows() []int { return []int{1, 6, 12, 24, AllTime} }

// ProblemWindow is the problem code of a window length the page does not offer.
const ProblemWindow = "networth.problem.window"

// View says what to show.
type View struct {
	// Months is the length of the window, one of Windows.
	Months int
	// Adjustment is the description the app gives to balance corrections, in the person's language.
	Adjustment string
}

// Choice is what the page remembers.
type Choice struct {
	Months int
	// Full is the numbered document instead of the overview.
	Full bool
}

// Page is the household's balance sheet at the end of today and how it got there. Debts are
// positive amounts owed. An account without an exchange rate is part of no figure but is listed.
type Page struct {
	Today time.Time
	// Empty means there is no account in use, and nothing below is filled in.
	Empty  bool
	Window Window

	Net, Assets, Debts kernel.Total
	// NoRate and ByChoice name the accounts that are not in the figures.
	NoRate, ByChoice []string

	// Bridge splits the change over the window into steps that add up to it exactly.
	Bridge attribution.Bridge
	// Cause is the largest step, nil when nothing moved.
	Cause *Cause
	// Points is the balance sheet at the start of each month of the window, and at the end of today.
	Points []balancesheet.Point
	// Pace tells which round figures were reached, how fast, and what else is worth marking.
	Pace balancesheet.Pace

	Own, Owe Side
	// Movers are the accounts in the figures whose balance changed over the window, most first. What
	// they moved adds up to the change of net worth.
	Movers []Account

	Health balancesheet.Health
	// Cash is what can be spent at once.
	Cash    money.Money
	Typical Typical
	// Quality is what the figures rest on.
	Quality balancesheet.Quality
}

// Window is the time the page covers: From up to and including To.
type Window struct {
	Months int
	// Span is the number of calendar months covered, also when Months is AllTime.
	Span     int
	From, To time.Time
}

// Cause is the step that did most.
type Cause struct {
	Leg attribution.LegKind
	// Percent is its part of everything that moved, up or down.
	Percent int64
}

// Side is everything owned or everything owed.
type Side struct {
	Total money.Money
	// Parts leaves out kinds without an amount. Percentages add up to 100.
	Parts []Part
	// Accounts are all accounts of the side, largest first; those not in the figure come last.
	Accounts []Account
}

// Part is one kind of possession or debt.
type Part struct {
	Bucket  balancesheet.Bucket
	Amount  money.Money
	Percent int64
}

// Account is one account on the balance sheet. Everything except Balance is in the base currency.
type Account struct {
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

// Typical is the spending of an average month, taken from up to three whole months.
type Typical struct {
	Spending kernel.Total
	// Months is how many months it is the average of. Without any it is unknown.
	Months int
}
