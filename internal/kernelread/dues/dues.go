// SPDX-License-Identifier: MIT

// Package dues is the one list of what falls due, and how cash moves when it is paid. Bills, Accounts,
// Home and Planning ask it, so that all of them count the same.
//
// The list knows which due dates are dealt with, leaves out what is paused or was cancelled, merges a
// debt's minimum payment with the item that pays it, and has what is entered for a later day. book.go
// makes the list and forecast.go plays it against the cash there is.
package dues

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// State says what is known about a due date.
type State string

// The states of a due date.
const (
	// Open is today or later and not paid.
	Open State = "open"
	// Overdue has passed, and somebody has to act.
	Overdue State = "overdue"
	// Waiting is the payment of a debt that has passed and is not late: nobody has entered it yet and it can
	// still be booked, or only a part of it came in. Its money is held back like that of an open one.
	Waiting State = "waiting"
	// Settled is paid: marked by somebody, booked by the app or matched to a transaction.
	Settled State = "settled"
	// Skipped is left out by somebody: nothing is paid for it, and the next one comes as always.
	Skipped State = "skipped"
	// Unconfirmed has passed without a payment that the app knows of, and nobody has to act: the
	// biller collects it, it is the payment of a debt and the records do not say that one is missing, or
	// it is from before the first due date that somebody is asked about.
	Unconfirmed State = "unconfirmed"
	// Nothing has nothing to pay: the debt that it pays is paid off, or is by then with what is due before.
	Nothing State = "nothing"
	// Entered is no due date but a transaction that is already entered for a later day.
	Entered State = "entered"
	// Planned is no due date either, but one side of a transfer that the app makes by itself on that day. Only the
	// course of an account and what is free in it have those.
	Planned State = "planned"
)

// Due is one due date of an item or of the minimum payment of a debt, or a transaction that is
// entered for a later day.
type Due struct {
	// BillID names a bill: "recurring:" and the id of an item, or the id of an account with a minimum
	// payment. It is empty for income and for what is entered.
	BillID string
	// ItemID is empty for a minimum payment without an item, and DebtID for what pays no debt.
	ItemID, DebtID string
	Name           string
	// Day is when it is due. MovedFrom is the day the rhythm of the item has for it, when somebody put
	// it on another one, and zero otherwise.
	Day, MovedFrom time.Time
	State          State
	// Amount is negative for what is paid, and only what is left when a part of it was. Value is the same in the household's currency; nil
	// without an exchange rate.
	Amount money.Money
	Value  *money.Money
	// AccountID is the account it moves; empty when nobody has said which.
	AccountID string
	// OutsideCash is set when that is not one of the household's cash accounts: a subscription charged
	// to a card moves the card on its day, and cash when the card is paid.
	OutsideCash bool
	// Whole is what was asked for, above zero, when a part of the payment of a debt came in after its day
	// had passed; nil otherwise.
	Whole *money.Money
	// Missed counts later due dates that have passed and are open too. Only the first one is listed.
	Missed int
	// TransactionID is the payment, when one is matched, Paid its amount and PaidOn its day. A
	// transaction that is entered for a later day has its own id.
	TransactionID string
	Paid          *money.Money
	PaidOn        time.Time

	PostsItself, PaidByBiller bool
}

// Named returns the day that names the payment: MovedFrom, or Day when nobody moved it. What is paid,
// skipped or matched is stored under it.
func (d Due) Named() time.Time {
	if d.MovedFrom.IsZero() {
		return d.Day
	}
	return d.MovedFrom
}

// Whose returns the account that says whose it is, empty for what is the household's: see bills.Whose.
func (d Due) Whose() string { return bills.Whose(d.AccountID, d.DebtID) }

// Short is an account that is expected to run out.
type Short struct {
	AccountID, Account string
	// Day is the first one that ends below zero, by Amount, which is above zero.
	Day    time.Time
	Amount money.Money
	// Cause names the largest payment of that day.
	Cause string
}

// Forecast is how cash moves from today to the end of a stretch of time if everything that is
// known to be due is paid on its day. Start - Overdrawn + In - Out = End, and End is the last of Days.
type Forecast struct {
	// To is the last day.
	To time.Time
	// Start is the household's cash and savings, and Overdrawn what accounts of that kind are below
	// zero. All four are above zero. What is missing in them is left out of the forecast.
	Start, Overdrawn, In, Out kernel.Total
	// Known is false when nothing can be said about the cash (see Book.CashKnown). Then the amounts are
	// no answer to anything, and Start and Overdrawn name the currencies without an exchange rate.
	Known bool
	End   money.Money
	// Events are what is counted, by day. What is overdue is counted today, once for each item.
	Events []Due
	// OutsideCash are the dues that move other accounts, such as cards, and are not counted.
	OutsideCash []Due
	// Days is the balance at the end of every day, starting with today.
	Days []Balance
	// Low is the first of the days with the lowest balance.
	Low Balance
	// Tight says whether Low is something to worry about.
	Tight Tightness
	// NextIncome is the first income in reach, zero when there is none.
	NextIncome time.Time
}

// Largest names the largest payment that a forecast counts on a day, empty when there is none. What is
// overdue counts on the first day.
func (f Forecast) Largest(day time.Time) string {
	name, most := "", int64(0)
	for _, d := range f.Events {
		when := d.Day
		if when.Before(f.Days[0].Day) {
			when = f.Days[0].Day
		}
		if d.Value != nil && when.Equal(day) && d.Value.Amount < most {
			name, most = d.Name, d.Value.Amount
		}
	}
	return name
}

// Balance is the cash at the end of a day.
type Balance struct {
	Day    time.Time
	Amount money.Money
}

// Tightness says how close a forecast comes to running out.
type Tightness string

// The degrees of tightness, from the worst.
const (
	RunsOut Tightness = "runs-out"
	// BelowKeep is less than the household wants to keep at all times.
	BelowKeep Tightness = "below-keep"
	// Tight means that at least a quarter of the cash is used up at the lowest point.
	Tight Tightness = "tight"
	Calm  Tightness = "calm"
)
