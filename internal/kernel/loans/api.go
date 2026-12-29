// SPDX-License-Identifier: MIT

// Package loans holds the business logic of loan schedules and interest.
//
// A loan is an account of the type loan, personal loan or mortgage that is not archived. Cards and
// lines of credit are not loans: they have no end of their own.
//
// Every date and amount of the future follows one schedule. It starts with what is owed at the end of
// today, as Accounts has it, and leaves entries dated later out. Each month the interest is the balance
// times a twelfth of the yearly rate, rounded half away from zero to the smallest unit of the
// currency. What is left of the payment lowers the balance, and the last payment is only as large as
// needed. A part of the payment that goes to taxes and insurance (Facts.Includes) pays neither
// interest nor loan. Payments fall on the payment day, else on the day of the first payment, else on
// the day of today, and in a shorter month on its last day. The first one of the schedule is the first
// such day after today. Rate and payment stay the same until the end.
//
// The rules to prove: the principal of all payments adds up to what is owed; the balance never rises
// and ends at zero; paying more never ends later and never costs more interest.
package loans

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// API is everything a page can do with loans.
type API interface {
	// Page returns the loans, and one of them in full. It changes nothing: an extra amount is only
	// tried. Every member may read it.
	Page(ctx context.Context, view View) (Page, error)
	// Form returns the details of a loan as saved. It fails with kernel.ErrNotFound when the account
	// is gone, archived or not a loan.
	Form(ctx context.Context, accountID string) (Form, error)
	// PreviewTerms says how many already-booked months SetTerms would change and by how much what is
	// owed would change. It saves nothing and fails with kernel.ErrNotFound like Form.
	PreviewTerms(ctx context.Context, terms Terms) (TermsPreview, error)
	// SetTerms saves the details of a loan in one step and leaves everything else about the account as
	// it is. It needs kernel.EditRecords. It fails with kernel.ErrNotFound like Form, with
	// kernel.ErrConflict when the account changed since the form was read, and with a
	// kernel.InvalidError that lists every field with a problem below. When the loan has booked
	// interest and the rate changes, RateKind must say whether the old rate was wrong or the rate
	// changed on RateFrom.
	SetTerms(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// UseEstimate restores the app's estimated interest for the calendar month of month: a corrected
	// entry returns to the estimate, and a deleted one is booked again when a payment is still on
	// record for that month. Later app-booked months recalculate from the resulting balance. Entries
	// matched with a statement or turned into a transfer stay as they are. It needs
	// kernel.EditRecords and fails with kernel.ErrNotFound like Form.
	UseEstimate(ctx context.Context, accountID string, month time.Time) (kernel.Receipt, error)
}

// View is what the person is looking at.
type View struct {
	// MemberID limits the list to the loans of one member and the shared ones. "none" is only the
	// shared ones, and empty the whole household. It does not hide the loan that AccountID names.
	MemberID string
	// AccountID is the loan to return in full, or empty for the list.
	AccountID string
	// Extra is an amount to pay on top each month, as it stands in the address: "100" or "51.67", in
	// the currency of that loan. What is not an amount above zero in that currency counts as nothing.
	// More than what is owed counts as what is owed.
	Extra string
}

// Page is what the view of the loans shows.
type Page struct {
	// Today is the household's day.
	Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// CanPay says that the person may book a payment and that there is an account in use to pay from.
	CanPay bool
	// Member is the name of the member the list is limited to, or empty.
	Member string
	// SharedOnly is true when View.MemberID is "none" (shared loans only).
	SharedOnly bool
	// Answer is about Loan when there is one, else about the list.
	Answer Answer
	// Concerns are what needs a decision, worst first: about Loan when there is one, else about all
	// loans in Loans. They are there for members who may only look as well.
	Concerns []Concern
	// Late are the payments on Loan, or else on all of Loans, that are late by the rule of Bills, the one that waits
	// longest first. Each is with its loan too.
	Late []Late
	// Loans are the loans on which something is owed or whose balance is not known. Those without an
	// end come first (NeverEnds, NeedsRate, NeedsPayment, Unknown), then the others by the day they
	// end, both by name where they are equal.
	Loans []Row
	// PaidOff are the loans with nothing left to pay, by name.
	PaidOff []Row
	// Owed is what is owed on Loans in the household's currency, without those that are LeftOut or
	// Unknown. Currencies without an exchange rate are in Missing and not in the amount.
	Owed kernel.Total
	// Loan is the one that AccountID names. Without an AccountID it is the only loan, when Loans and
	// PaidOff hold exactly one together. It is nil otherwise.
	Loan *Loan
	// Gone says that AccountID names no loan. Loan is nil then, and the list is there all the same.
	Gone bool
}

// Case says which answer there is.
type Case string

// The answers about one loan.
const (
	Ends         Case = "ends"         // Loan is paid off on Last and costs Interest until then
	NeverEnds    Case = "neverEnds"    // Payment does not pay it off within 1200 payments; MonthInterest is why
	NeedsRate    Case = "needsRate"    // nobody said what the interest is; 0 % is an answer
	NeedsPayment Case = "needsPayment" // there is no payment, and none can be worked out
	PaidOff      Case = "paidOff"      // nothing is owed
	NotStarted   Case = "notStarted"   // owes nothing yet and its first payment date is after today
	InFavor      Case = "inFavor"      // Favor was paid too much
	Unknown      Case = "unknown"      // the balance cannot be worked out
)

// The answers about the list. They leave out loans that are paid off, and those that are LeftOut.
const (
	AllEnd     Case = "allEnd"     // all Count loans end, the last one on Last, and cost Interest
	SomeEnd    Case = "someEnd"    // the same for Known of the Count loans; Known is at least 1
	NoneEnd    Case = "noneEnd"    // Known is 0
	AllPaidOff Case = "allPaidOff" // there are loans, and nothing is owed on any
)

// Answer is what the view says first. Its Case is empty when there is nothing to say: there is no
// loan, or all of them are LeftOut. Fields that the comment of the case does not name are zero.
type Answer struct {
	Case Case
	// Loan is the name of the loan, for the answers about one.
	Loan string
	// Last is the day of the last payment.
	Last time.Time
	// Interest is all interest from now to Last. About one loan it is in the loan's currency; about the
	// list it is in the household's, at today's exchange rates. Loans in a currency without one count
	// in Known, Count and Last, and their currency is in Missing.
	Interest kernel.Total
	// Payment is what is paid each month, taxes and insurance included.
	Payment money.Money
	// MonthInterest is the interest of the next month. When Payment covers that, and no longer the interest
	// at a rate that begins later, it is the interest of the payment on Short, which is zero otherwise.
	MonthInterest money.Money
	Short         time.Time
	// Next is a new rate that is known already, for a loan that Ends or NeverEnds. Last and Interest count
	// with it.
	Next *NextRate
	// Favor is what was paid too much, above zero.
	Favor money.Money
	// Known of Count loans have an end.
	Known, Count int
}

// NextRate is a rate for a year that begins after today, on From.
type NextRate struct {
	Rate money.Rate
	From time.Time
	// Payment is what is paid each month from then on, taxes and insurance included. It is nil when the
	// payment stays as it is, because somebody entered it.
	Payment *money.Money
}

// Row is one loan in the list.
type Row struct {
	AccountID string
	Name      string
	// State is one of the cases about one loan.
	State Case
	// Owed is what is owed today, in the loan's currency, and never below zero. It is nil when State
	// is Unknown.
	Owed *money.Money
	// Ends is the day of the last payment, Interest what is still to come in interest. Both are only
	// there when State is Ends.
	Ends     time.Time
	Interest money.Money
	// Payment is what is paid each month, taxes and insurance included, as saved or worked out. It is
	// zero when neither is possible.
	Payment money.Money
	// Favor is what was paid too much. It is only there when State is InFavor.
	Favor money.Money
	// Checked is the day the balance was last confirmed, or zero when it never was. Old says that this
	// is too long ago. Both follow the rule of Accounts.
	Checked time.Time
	Old     bool
	// LeftOut says that somebody chose not to count the account in the household's totals.
	LeftOut bool
	// Late are its payments that are late.
	Late []Late
}

// Late is a payment that is late.
type Late = kernelread.Late

// ConcernKind says what needs a decision.
type ConcernKind string

// The concerns, worst first. A loan has at most one of WrongBalance and OldBalance, and at most one of
// the others.
const (
	// StaysOpen: Payment never pays the loan off. It is only in the list; about one loan the answer
	// says it.
	StaysOpen ConcernKind = "staysOpen"
	// WrongBalance: payments booked since the balance was last confirmed lowered it by their interest
	// too (#561), so what is owed is higher than it says. Amount is that interest by the rules of the
	// schedule. Nothing is corrected before the person enters the balance the lender gives.
	WrongBalance ConcernKind = "wrongBalance"
	// LeftAtTerm: the term ends on Day, and Amount is still to pay after that day's payment. Only with
	// a number of payments, a first payment and a payment that somebody entered.
	LeftAtTerm ConcernKind = "leftAtTerm"
	// EndsEarly: a mortgage ends more than a year before its term, by Early, and nobody said how much
	// of Payment is taxes and insurance.
	EndsEarly ConcernKind = "endsEarly"
	// OldBalance: the balance was last confirmed on Day, or never when Day is zero, and that is too
	// long ago by the rule of Accounts.
	OldBalance ConcernKind = "oldBalance"
)

// Concern is one thing that needs a decision about one loan. Fields that the comment of its kind does
// not name are zero.
type Concern struct {
	Kind      ConcernKind
	AccountID string
	Loan      string
	Amount    money.Money
	Payment   money.Money
	Day       time.Time
	Early     Span
}

// Span is a time in whole calendar months, from the month of the earlier day to that of the later one.
// Months is less than 12.
type Span struct{ Years, Months int }

// Loan is one loan in full.
type Loan struct {
	Row
	Facts Facts
	// Next is the next payment as things stand, without Chosen. It is nil unless State is Ends or
	// NeverEnds. Its Day has passed when that payment is late or can still be booked. When the payment is less than the interest, Principal is below zero and Left is more
	// than what is owed today.
	Next *Month
	// Stops are amounts to try, from nothing extra upwards: round ones up to about one payment, 12 at
	// most. The first one is what happens now. They are empty unless State is Ends or NeverEnds.
	Stops []Stop
	// Chosen is what the extra amount of the view does, whether it is one of Stops or not. It is nil
	// without one.
	Chosen *Stop
	// Place is the index in Stops of the largest one that is not above Chosen, and 0 without Chosen.
	Place int
	// TwoWeeks is what paying half every two weeks does. It is nil when that saves no interest or when
	// the loan does not end.
	TwoWeeks *TwoWeeks
	// Balances is what is owed today and after each payment as things stand. A schedule of more than
	// 120 payments is given after every twelfth of them, and after the last. Empty when that schedule
	// does not end.
	Balances []DayAmount
	// Years are all payments by calendar year, with Chosen when there is one. They are empty when that
	// schedule does not end.
	Years []Year
}

// Effect says what an extra amount changes.
type Effect string

// The effects of an extra amount.
const (
	Sooner  Effect = "sooner"  // the loan ends in an earlier month, and may save interest
	Cheaper Effect = "cheaper" // it ends in the same month, and Saves is zero or above
	EndsNow Effect = "endsNow" // it ends, and would not without the extra
	Still   Effect = "still"   // it does not end with the extra either
)

// Stop is what one extra amount does.
type Stop struct {
	// Extra is paid on top each month. Pays is what that makes each month in all, taxes and insurance
	// included.
	Extra, Pays money.Money
	Effect      Effect
	// Ends is the day of the last payment, and Interest all interest until then. Both are zero when
	// Effect is Still.
	Ends     time.Time
	Interest money.Money
	// Sooner and Saves compare with nothing extra. They are zero for EndsNow and Still.
	Sooner Span
	Saves  money.Money
	// Balances is what is owed with the extra, on the days by the rule of Loan.Balances. Empty when
	// Effect is Still.
	Balances []DayAmount
}

// TwoWeeks is paying half every two weeks, which makes 26 halves a year instead of 24. It is worked out
// as Extra on top of each monthly payment.
type TwoWeeks struct {
	// Half is half of what pays interest and loan each month, rounded up.
	Half money.Money
	// MoreAYear is 26 halves less twelve payments, and Extra a twelfth of it, rounded half away from
	// zero.
	MoreAYear, Extra money.Money
	// Sooner and Saves compare with nothing extra.
	Sooner Span
	Saves  money.Money
}

// DayAmount is what is owed after the payments of a day.
type DayAmount struct {
	Day    time.Time
	Amount money.Money
}

// Year is one calendar year of the schedule.
type Year struct {
	Year int
	// Interest is the sum of the interest of Months, and Left what is owed after the last of them.
	Interest, Left money.Money
	Months         []Month
}

// Month is one payment. Payment is Interest and Principal together, without taxes and insurance. For the next
// payment Includes is what is booked for those, so that Payment and Includes are what is left to pay by Day. It is
// zero in the months of a schedule.
type Month struct {
	Day                                          time.Time
	Payment, Includes, Interest, Principal, Left money.Money
}

// ToPay is all that is left to pay by Day, with taxes and insurance.
func (m Month) ToPay() money.Money {
	return money.New(m.Payment.Amount+m.Includes.Amount, m.Payment.Currency)
}

// Passed reports that the day of the payment is behind today.
func (m Month) Passed(today time.Time) bool { return m.Day.Before(today) }

// InterestTakes says what interest does to a payment.
type InterestTakes string

// What interest does to a payment.
const (
	// TakesUnclear is a payment that cannot be told apart into interest and the rest: more interest than payment,
	// less than nothing, or none while taxes and insurance are paid with it.
	TakesUnclear InterestTakes = ""
	TakesNothing InterestTakes = "nothing" // all of the payment comes off the loan
	TakesPart    InterestTakes = "part"
)

// InterestTakes says what interest does to this payment.
func (m Month) InterestTakes() InterestTakes {
	switch {
	case m.Interest.IsNegative(), m.Interest.IsZero() && m.Includes.IsPositive(), m.Interest.Amount > m.Payment.Amount:
		return TakesUnclear
	case m.Interest.IsZero():
		return TakesNothing
	}
	return TakesPart
}

// LastReason says why the last payment of a loan is not the same as the others.
type LastReason string

// The reasons.
const (
	LastSame     LastReason = ""         // it is the same, or there is none
	LastLeft     LastReason = "left"     // somebody entered the payment, and the last one is what is left
	LastRounding LastReason = "rounding" // the payment is worked out, and rounding it left a little more or less
	// LastUneven: the payment is worked out, but the loan is so small or its term so long that payments
	// in whole cents end it before the term, or leave more for the last one than rounding explains.
	LastUneven LastReason = "uneven"
)

// Facts are the details of a loan and what follows from them.
type Facts struct {
	// Type is loan, personal loan or mortgage.
	Type domain.AccountType
	// Lender is the name of the institution, or empty.
	Lender string
	// Rate is the interest for a year: 74/1000 for 7.4 %. It is nil when nobody said, and zero when
	// there is no interest.
	Rate *money.Rate
	// Next is the rate that comes after it, or nil.
	Next *NextRate
	// Payment is what is paid each month, taxes and insurance included, or nil. WorkedOut says that
	// nobody entered it. It is then the payment that clears what is owed today, with interest, by the end
	// of the term, rounded to the nearest cent as a lender does it: with as many payments as TermCount
	// less those that fell due up to today. The last one takes the rest. That needs a rate, a number of
	// payments and a first payment, and at least one payment left.
	Payment   *money.Money
	WorkedOut bool
	// Bill is the name of the bill that pays the loan, when Payment comes from it because it pays more than
	// what is saved for the loan.
	Bill string
	// Includes is the part of Payment for taxes and insurance, or nil when nobody said.
	Includes *money.Money
	// DueDay is the payment day from 1 to 31, or 0.
	DueDay int
	// Left is how many payments are to come, LastPayment the last of them, and Total all of them
	// together, without taxes and insurance. They are zero unless State is Ends. LastWhy says why
	// LastPayment is not the same as the others.
	Left        int
	LastPayment money.Money
	LastWhy     LastReason
	Total       money.Money
	// First is the day of the first payment and TermCount how many were agreed, both zero when nobody
	// said. TermEnds is the day of the last one agreed, and zero without both.
	First     time.Time
	TermCount int
	TermEnds  time.Time
}

// RateKind says why a loan's interest rate is being changed when interest has already been booked.
// No default is chosen silently: when booked interest exists and the rate changes, the caller must
// say which applies.
type RateKind string

// The reasons a loan's rate can change.
const (
	// RateUnchosen means nobody has said whether the old rate was wrong or the rate changed.
	RateUnchosen RateKind = ""
	// RateWasWrong means the recorded rate was a mistake, so every booked month that a person did
	// not correct or clear is recalculated at the new rate.
	RateWasWrong RateKind = "wrong"
	// RateChanged means the lender changed the rate starting on RateFrom, leaving booked interest
	// before that day as it is.
	RateChanged RateKind = "changed"
)

// Terms are the details of a loan that a person can change here. Everything may be empty.
type Terms struct {
	AccountID string
	// Rate is the interest for a year: 74/1000 for 7.4 %. Nil means that nobody said, zero that there
	// is none.
	Rate *money.Rate
	// RateKind says whether a changed rate replaces a mistaken one or took effect on RateFrom.
	// Required when the loan has booked interest and Rate differs from the saved rate.
	RateKind RateKind
	// RateFrom is the first day of the new rate when RateKind is RateChanged. Zero defaults to
	// today.
	RateFrom time.Time
	// Payment is what is paid each month, and Includes the part of it for taxes and insurance, both in
	// the loan's currency. A nil Includes means that nobody said, zero that there is none.
	Payment, Includes *money.Money
	// DueDay is the payment day. In a shorter month it is the last one.
	DueDay *int
	// First is the day of the first payment of the loan, and Count how many were agreed.
	First time.Time
	Count *int
}

// TermsPreview says what saving loan terms would change in already-booked interest and escrow.
type TermsPreview struct {
	// NeedsRateChoice is true when the loan has booked interest and the rate changed, so the person
	// must choose whether the old rate was wrong or the rate changed on a day.
	NeedsRateChoice bool
	// Months is how many already-booked months would change or be removed.
	Months int
	// OwedChange is how much what is owed would change, in the loan's currency: positive means more
	// is owed, negative means less is owed, zero means what is owed stays the same.
	OwedChange money.Money
}

// Edit is a changed loan. Stamp is the one the form was opened with.
type Edit struct {
	Terms
	Stamp kernel.Stamp
}

// Form is what the form for the details of a loan shows.
type Form struct {
	Edit
	Name     string
	Currency string
	// Today is the household's day, used as the starting day when a rate changes.
	Today time.Time
	// PastInterest says whether another rate asks since when it counts.
	repay.PastInterest
	// Next is a rate that is saved and begins after today, or nil. Rate is the one that holds until then.
	Next *NextRate
	// Mortgage says that taxes and insurance are often part of the payment.
	Mortgage bool
	// CanEdit is false for a member who may only look.
	CanEdit bool
}

// RateDiffers reports whether a rate is another one than the loan has now. No rate is not a rate of zero.
func (f Form) RateDiffers(rate *money.Rate) bool {
	if rate == nil || f.Rate == nil {
		return rate != f.Rate
	}
	return rate.Cmp(*f.Rate) != 0
}

// The problems that SetTerms reports, with the field each belongs to.
const (
	ProblemRate     = "loans.problem.rate"     // rate: below 0 or above 100 %
	ProblemRateKind = "loans.problem.rateKind" // rateKind: not chosen when booked interest exists and rate changes
	ProblemPayment  = "loans.problem.payment"  // payment: not above zero
	ProblemIncludes = "loans.problem.includes" // includes: below zero, not below the payment, or without one
	ProblemTooLarge = "loans.problem.tooLarge" // payment, includes: exceeds money.MaxMinor
	ProblemCurrency = "loans.problem.currency" // payment, includes: not in the loan's currency, which is the argument
	ProblemDueDay   = "loans.problem.dueDay"   // dueDay: not from 1 to 31
	ProblemCount    = "loans.problem.count"    // count: not from 1 to 1200
)
