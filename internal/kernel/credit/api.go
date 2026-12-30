// SPDX-License-Identifier: MIT

// Package credit holds the business logic of credit cards and credit use.
//
// It gives no score and no grade. A figure that CashFlux makes up must never look like the one of a
// credit bureau, so this package returns how much of the limits is used and which payments were
// found, and nothing that adds them up.
package credit

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what pages can read. There is nothing to change here: a payment is a transfer, and a limit
// or a payment day belongs to the account.
type API interface {
	// Page returns how the credit cards in use are used today. Archived cards are left out. Everybody
	// in the household may read it. A MemberID that no member has is kernel.ErrNotFound.
	Page(ctx context.Context, view View) (Page, error)
}

// View says whose cards to look at.
type View struct {
	// MemberID is a member, whose own cards count together with the shared ones, or "none" for
	// shared cards only. Empty is the whole household.
	MemberID string
}

// Page is what the page shows. Without credit cards Cards is empty, and only Today, CanEdit, CanPay
// and Member are filled in.
type Page struct {
	// Today is the household's day. Every balance is the one at the end of it: entries dated later
	// do not count.
	Today time.Time
	// CanEdit is false for a member who may not change accounts, CanPay for one who may not add
	// transactions.
	CanEdit, CanPay bool
	// Member is the name of the member of the View, or "" for everybody.
	Member string
	// SharedOnly is true when View.MemberID is "none" (shared cards only).
	SharedOnly bool
	Answer     Answer
	// Late are the payments on the cards of the page that are late, by the rule of Bills, the one that waits longest
	// first.
	Late []Late
	// Concerns are the cards above their limit, the furthest above first.
	Concerns []Concern
	// Cards are the counted ones first, most used first, then those that are not counted, by name.
	Cards    []Card
	Payments Payments
	History  History
}

// Case says which answer applies.
type Case string

// The cases, in the order in which they are tried.
const (
	// Unknown is a balance that cannot be worked out. A total without it would be wrong, so there is
	// none. Answer.Card is that card.
	Unknown Case = "unknown"
	// NeedsRate is that no card can be counted, and at least one only for want of an exchange rate.
	NeedsRate Case = "needsRate"
	// NoLimits is that no card has a limit, and something is owed.
	NoLimits Case = "noLimits"
	// Nothing is that no card owes anything, with a limit or without.
	Nothing Case = "nothing"
	// High is that at least one counted card is above the target.
	High Case = "high"
	// Low is that every counted card is within the target.
	Low Case = "low"
)

// Answer is about all the cards together. A card is counted when it has a limit above zero and an
// exchange rate to the base currency, for its balance and for its limit.
type Answer struct {
	Case Case
	// Percent is what the counted cards owe of their limits together, by the rule of Card.Percent. A
	// card that was paid too much counts as owing nothing. Only in High, Low and Nothing.
	Percent int
	// Owed is what all cards owe, those without a limit included, in the base currency.
	Owed kernel.Total
	// Pay is what brings every counted card down to the target, in the base currency. Only in High.
	Pay kernel.Total
	// PayExact is the same in the currency of the card when Above is 1, else zero.
	PayExact money.Money
	// Above is how many counted cards are above the target, and AboveCard the name of the only one.
	Above     int
	AboveCard string
	// NoLimit is how many cards have no limit, and NoLimitCard the name of the only one.
	NoLimit     int
	NoLimitCard string
	// Card is the card whose balance is Unknown.
	Card string
	// Missing are the currencies without an exchange rate, sorted. Cards in them are not counted.
	Missing []string
}

// ConcernKind says what needs a decision.
type ConcernKind string

// The kinds of concerns.
const (
	// OverLimit is a card that owes more than its limit. Amount is how much more, which is what solves it, and
	// Limit is the limit.
	OverLimit ConcernKind = "overLimit"
)

// Late is a payment that is late.
type Late = kernelread.Late

// Concern is one thing that needs a decision. Its amounts are in the currency of the card.
type Concern struct {
	Kind            ConcernKind
	AccountID, Name string
	Amount, Limit   money.Money
}

// State says how a card stands.
type State string

// The states of a card. Above and Over are about exact amounts, not about the rounded percentage.
const (
	// Within owes the target or less, nothing included.
	Within State = "within"
	// Above owes more than the target and no more than the limit.
	Above State = "above"
	// Over owes more than the limit.
	Over State = "over"
	// InFavor was paid more than was owed.
	InFavor State = "inFavor"
	// NoLimit has no limit, or one of zero.
	NoLimit State = "noLimit"
	// NoRate has its limit in another currency than its balance, without an exchange rate between them.
	NoRate State = "noRate"
	// Unbalanced has a balance that cannot be worked out. No amount is filled in.
	Unbalanced State = "unbalanced"
)

// Card is one credit card. Amounts are in the currency of the card and never negative.
type Card struct {
	AccountID, Name string
	State           State
	// Percent is Owed of Limit, rounded to the nearest whole. A card Above the target never reads the
	// target or less, one Over its limit never 100 or less, and one that owes something never 0. Zero
	// in the states that have no use to tell.
	Percent int
	// Target is the percentage that many lenders like to see, 30. A card at the target is Within.
	Target int
	// Owed is how far the balance is below zero, and Favor how far above it. One of them is zero.
	Owed, Favor money.Money
	Limit       money.Money
	// Excess is what is owed above the limit.
	Excess money.Money
	// Pay is the smallest payment after which the card is Within; zero when it is already.
	Pay money.Money
	// Closes is the next statement day, today included. Zero when it is not known.
	Closes time.Time
	// Late are its payments that are late.
	Late []Late
	// Due is the next payment day, today included, or a day that has passed while its payment is open
	// (matching Debt Plan and Bills). It is zero when nobody said on which day the card is
	// paid, and when nothing is owed, unless the app books a payment for that day by itself all the
	// same. It is the day of the bill that stands for the payment, when there is one.
	//
	// DuePaid says that it is done, as Bills and Home say it: somebody marked it as paid, or what the bill
	// or else the card asks for came in for it. PaidOn is the day by which that had come in, and zero when
	// somebody only marked it.
	Due     time.Time
	DuePaid bool
	PaidOn  time.Time
	// DueUnsure is money that came in for Due and that nothing explains: it may be the payment, and
	// it may be a refund. Empty when DuePaid.
	DueUnsure []Credit
	// DueLeast is what Bills asks for on Due: what is left of the bill, or else of the smallest payment
	// that is saved for the card, and never more than Owed. It is nil without a Due or when nobody said.
	DueLeast *money.Money
	// MissingMinimum is true when the card owes money and has a payment day but no saved minimum payment.
	MissingMinimum bool
	// Missing are the currencies without an exchange rate, for NoRate.
	Missing []string
}

// Payments is how many payments were on time. Every due date of every card in the last twelve months
// is judged, today's not yet. One is left out, neither paid nor missed, when the records cannot tell:
// nothing was owed, the entries of the card start later, or a payment may still be booked, for which
// there are five days. One with money that nothing explains is left out too, and counted in Unsure.
//
// A payment is money that came in on the card from another account of the household, or that Bills
// has as the payment of that due date. A purchase never is, and a refund neither. A refund is linked
// to its purchase, or comes from somebody the card had bought from for at least as much.
type Payments struct {
	// Months is how many months the judged due dates cover, twelve at most.
	Months int
	// Paid of Judged due dates have a payment, over all cards. Judged is zero when there is no due
	// date to judge.
	Paid, Judged int
	// Unsure is for how many due dates it cannot be told. They are neither in Paid nor in Judged.
	Unsure int
	// Cards are in the order of Page.Cards.
	Cards []CardPayments
}

// CardPayments is the same for one card.
type CardPayments struct {
	AccountID, Name string
	// HasDay is false for a card without a payment day, which has nothing to judge.
	HasDay       bool
	Paid, Judged int
	// Missed are the due dates without a payment, the latest first.
	Missed []Missed
	// After are the due dates in Paid whose payment was booked in the five days after them, the latest
	// first. Whether it was made in time is not known, so a page says when it was booked, and calls it
	// neither late nor on time.
	After []After
	// Unsure are the due dates that cannot be told, the latest first.
	Unsure []Unsure
}

// After is a due date whose first payment was booked some Days after it.
type After struct {
	Due, Booked time.Time
	Days        int
}

// Unsure is a due date without a payment, but with money that may be one. From and To are the days
// in which it was looked for, both included.
type Unsure struct {
	Due, From, To time.Time
	Credits       []Credit
}

// Credit is money that came in on a card and that nothing explains. Making it a transfer says that it
// is a payment, linking it to a purchase that it is a refund. Amount is in the currency of the card.
type Credit struct {
	// TransactionID is its entry, and Name who it is from or what somebody wrote about it, or "".
	TransactionID, Name string
	Day                 time.Time
	Amount              money.Money
}

// Credits is money of that kind, from one due date or several. Its methods need at least one.
type Credits []Credit

// Last returns the latest one.
func (c Credits) Last() Credit { return slices.MaxFunc(c, byDay) }

// Days returns the first and the last day on which any of it came in.
func (c Credits) Days() (first, last time.Time) { return slices.MinFunc(c, byDay).Day, c.Last().Day }

func byDay(x, y Credit) int { return x.Day.Compare(y.Day) }

// Missed is a due date for which no payment was found. From and To are the days in which one was
// looked for, both included.
type Missed struct {
	Due, From, To time.Time
}

// Way says how what is owed has changed.
type Way string

// The ways of a History.
const (
	Less Way = "less"
	More Way = "more"
	Same Way = "same"
)

// History is what the cards with a limit owed together, in the base currency.
type History struct {
	// Points are the ends of the last twelve months and today, oldest first. They start with the first
	// month in which one of the cards has a balance. Empty when nothing was owed in all that time.
	Points []Point
	// Change is the amount, never negative, by which today differs from the first point, on Since.
	Way    Way
	Change money.Money
	Since  time.Time
	// LeftOut is how many cards are not in it, for want of a limit or an exchange rate.
	LeftOut int
}

// Point is one day of a History. Target is 30% of the limits of today, the same on every day,
// because earlier limits are not kept.
type Point struct {
	Day          time.Time
	Owed, Target money.Money
}
