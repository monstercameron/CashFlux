// SPDX-License-Identifier: MIT

// Package debt holds the business logic of paying off debt: strategies, schedules and payments.
package debt

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what pages can read and do. It is always about the whole household. "Owed" is the size of a
// balance below zero at the end of today, by the same rule as on Accounts and Net worth: an overpaid
// card is no debt, an overdrawn account is one, and transactions dated after today do not count.
//
// The plan is a fixed amount of money each month: the minimum payments of all debts in it, and the
// extra. The minimum of a debt that is gone goes to the others, so the amount never shrinks before the
// last month. Month k is the k-th payment of each debt after today, on its own payment day. In each
// month interest is added first, the yearly rate over twelve on what is still owed, rounded half away
// from zero to the minor unit. Then every debt gets its minimum, or what is left of it, and all other
// money goes to one debt after the other in the chosen Order. What has already been paid toward the
// next payment day counts as paid. Rates and minimums stay as they are today and nothing new is
// borrowed. The part of a payment that is taxes and insurance is in no amount here but Next.Includes.
type API interface {
	// Frame returns what the page needs around whichever of its views is open.
	Frame(ctx context.Context) (Frame, error)
	// Page returns the plan, the saved one or one that is tried. Trying changes nothing.
	Page(ctx context.Context, view View) (Page, error)
	// Detail returns one debt and its part in that same plan. An id that does not belong to a debt
	// or card in use gives Gone and no error.
	Detail(ctx context.Context, accountID string, view View) (Detail, error)

	// SetPlan keeps an extra amount and an order for the household. It needs kernel.EditRecords. A
	// negative extra, or one in another currency than the base currency, is ProblemExtra.
	SetPlan(ctx context.Context, edit PlanEdit) (kernel.Receipt, error)
	// SetInPlan puts a debt into the plan or takes it out, which from then on wins over the rule that
	// mortgages start outside. It needs kernel.EditRecords. A debt that lacks a rate may be put in: it
	// waits outside with that reason until the rate is there. An account that is no debt or card is
	// ProblemNotDebt, one left out of the household's totals is ProblemLeftOut.
	SetInPlan(ctx context.Context, accountID string, in bool) (kernel.Receipt, error)

	// Combine compares the saved plan with the same plan after some of its debts are replaced by one
	// new loan. It saves nothing.
	Combine(ctx context.Context, offer Offer) (Combined, error)
	// Estimate works out a debt that is not in the app. It saves nothing.
	Estimate(ctx context.Context, single Single) (Estimate, error)
}

// The problems commands and queries report. ProblemRate, ProblemCount, ProblemFee, ProblemOwed and
// ProblemPayment name the fields "rate", "count", "fee", "owed" and "payment".
const (
	ProblemExtra   = "debt.problem.extra"
	ProblemNotDebt = "debt.problem.notDebt"
	ProblemLeftOut = "debt.problem.leftOut"
	// ProblemRate is a yearly rate below 0% or above 1,000%.
	ProblemRate = "debt.problem.rate"
	// ProblemCount is a number of payments outside 1 to 600.
	ProblemCount = "debt.problem.count"
	// ProblemFee is a negative fee.
	ProblemFee = "debt.problem.fee"
	// ProblemOwed and ProblemPayment are amounts that are not above zero.
	ProblemOwed    = "debt.problem.owed"
	ProblemPayment = "debt.problem.payment"
)

// Order says which debt gets the money beyond the minimums.
type Order string

// The orders. Equal rates put the smaller debt first, equal debts the higher rate, and then the id
// decides. Debts are compared in the base currency.
const (
	ByRate    Order = "rate"    // the highest rate first
	ByBalance Order = "balance" // the smallest debt first
)

// View names the plan to work out.
type View struct {
	// Extra is an amount a month in the base currency, written as in the address: "250" or "51.67".
	// Empty means the saved one, and so does anything that is not such an amount.
	Extra string
	// By is empty for the saved order. An unknown one counts as empty.
	By Order
}

// Frame is what the page needs around its views.
type Frame struct {
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// HasDebts reports that there is a card or loan in use, whatever is owed on it, or that an
	// account is overdrawn. HasLoans and HasCards do so for one kind.
	HasDebts, HasLoans, HasCards bool
	// Planned are the debts in the saved plan, in its order, for choosing which to combine.
	Planned []Planned
	// Members are the household's members in use, in its order.
	Members []Member
	// Currency is the base currency.
	Currency string
}

// Planned is a debt that can be combined with others.
type Planned struct {
	AccountID, Name string
	// Card is true for a credit card or a line of credit.
	Card bool
}

// Member is one member of the household.
type Member struct{ ID, Name string }

// Page is the plan. All amounts are in the base currency unless they say otherwise.
type Page struct {
	Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// CanPay is true when the member may edit and there is a non-liability account in use to pay from.
	CanPay bool
	// CanMove is true when the member may edit and at least two accounts in use can transfer.
	CanMove bool
	// Trying is true when the view names another extra or order than the saved ones. Everything but
	// Answer and Concerns is then about the plan that is tried.
	Trying bool
	// Answer is always about the saved plan.
	Answer Answer
	// Concerns are what needs a decision, worst first and three at most.
	Concerns []Concern
	// Late are the payments on the debts of the page that are late, by the rule of Bills, the one that waits longest
	// first. Each is with its debt too.
	Late []Late
	// Plan is nil when no debt can be planned.
	Plan *Plan
	// Planned are the debts in the plan, in the order in which the extra reaches them.
	Planned Group
	// Outside are the other debts something is owed on, largest first and those without an exchange
	// rate last. Together the two groups are all the household owes, except debts left out of its
	// totals: those are listed with their reason and are in no total.
	Outside Group
	Trend   Trend
}

// Case is which answer applies.
type Case string

// The cases.
const (
	// Nothing means that nothing is owed.
	Nothing Case = "nothing"
	// Pay means that the next payment goes beyond the minimum of one debt.
	Pay Case = "pay"
	// PayOff is Pay when that payment clears the debt.
	PayOff Case = "payOff"
	// Minimums means that there is no extra and nothing else to hand on.
	Minimums Case = "minimums"
	// One means that a single debt is in the plan.
	One Case = "one"
	// Never means that the money of a month does not clear the debts in either order, or not within
	// 100 years.
	Never Case = "never"
	// NeedsRate and NeedsMinimum mean that no debt can be planned, and that the only one which is not
	// outside by choice lacks that. NeedsDetails is the same for several, or for both at once.
	NeedsRate    Case = "needsRate"
	NeedsMinimum Case = "needsMinimum"
	NeedsDetails Case = "needsDetails"
	// NonePlanned means that every debt is outside by choice or by the rule for mortgages.
	NonePlanned Case = "nonePlanned"
	// Unknown means that the balance of a debt cannot be worked out.
	Unknown Case = "unknown"
)

// Answer is what to say first.
type Answer struct {
	Case Case
	// Next is the payment to name, for Pay, PayOff and One.
	Next Next
	// Debt is the name of the debt a case is about: the one of NeedsRate, NeedsMinimum and Unknown,
	// and of Never when the plan holds a single debt. Otherwise it is empty.
	Debt string
	// Owed is all that is owed, for NonePlanned.
	Owed kernel.Total
	// Monthly is the money of a month: the minimums and the extra.
	Monthly money.Money
	// Needed is the highest amount a month that still never clears the debts, for Never.
	Needed money.Money
	// Done is a day in the month of the last payment when Monthly is paid until the end: what a debt that
	// is gone no longer takes goes to the next one. It is zero for Never.
	Done time.Time
	// MinimumsOnly is the other way: each debt gets its own minimum until it is gone, and nothing else.
	MinimumsOnly End
	// Count is how many debts are in the plan, and Others whether something is owed outside it.
	Count  int
	Others bool
}

// End is whether a way of paying clears the debts, and a day in the month of its last payment.
type End struct {
	Ends bool
	Done time.Time
}

// Next is the next payment on a debt.
type Next struct {
	AccountID, Name string
	// Amount is in the currency of the debt, less what was already paid toward Day. Includes is what is paid on
	// top of it for taxes and insurance.
	Amount, Includes money.Money
	// Day is zero when the account has no payment day.
	Day time.Time
}

// ToPay is all of the payment, with the taxes and insurance on top of it.
func (n Next) ToPay() money.Money {
	return money.New(n.Amount.Amount+n.Includes.Amount, n.Amount.Currency)
}

// Passed reports that the day of the payment is behind today. Without a payment day there is none to pass.
func (n Next) Passed(today time.Time) bool { return !n.Day.IsZero() && n.Day.Before(today) }

// ConcernKind says what is wrong.
type ConcernKind string

// The concerns, worst first.
const (
	// Grows is a debt in the plan whose minimum is not above its interest of a month.
	Grows ConcernKind = "grows"
	// WrongBalance: payments on a loan since its balance was last confirmed lowered it by their
	// interest too, so more is owed than it says. Only what the lender says puts it right.
	WrongBalance ConcernKind = "wrongBalance"
	// NoRate, NoMinimum and NoExchange keep a debt out of the plan that nobody took out.
	NoRate     ConcernKind = "noRate"
	NoMinimum  ConcernKind = "noMinimum"
	NoExchange ConcernKind = "noExchange"
)

// Concern is one thing that needs a decision. A debt that lacks a rate and a minimum is NoRate.
type Concern struct {
	Kind            ConcernKind
	AccountID, Debt string
	// Currency is the one without an exchange rate, for NoExchange.
	Currency string
	// Minimum and Interest are a month's, in the currency of the debt, for Grows.
	Minimum, Interest money.Money
	// Amount is about how much more is owed, in the currency of the debt, for WrongBalance.
	Amount money.Money
}

// Plan is one way to pay the debts off.
type Plan struct {
	// Minimums are the minimum payments of a month, and Monthly the same with the extra.
	Minimums, Monthly money.Money
	// Interest is how much of the first month's money is interest.
	Interest money.Money
	// Stops are the extra amounts to offer, smallest first: zero, round amounts up to about half the
	// minimums, and the saved extra. Twelve at most, all in the order that is shown.
	Stops []Stop
	// Chosen is the extra that is shown. At is the last of the Stops that is not above it.
	Chosen Stop
	At     int
	// Orders compares the two orders at that extra. It is empty with fewer than two debts.
	Orders []OrderResult
	// Edit is the plan that is shown, ready for SetPlan.
	Edit PlanEdit
}

// Effect says what an extra amount does, compared with paying each debt by itself at today's minimum
// until it is gone, without handing anything on.
type Effect string

// The effects.
const (
	Sooner  Effect = "sooner"  // done in an earlier month
	Cheaper Effect = "cheaper" // done in the same month, with less interest
	Same    Effect = "same"    // no difference
	Ends    Effect = "ends"    // done at all, which the minimums alone are not
	Still   Effect = "still"   // never done, even so
)

// Stop is an extra amount and what it does.
type Stop struct {
	Extra  money.Money
	Effect Effect
	// Done is a day in the month of the last payment; zero for Still.
	Done time.Time
	// By is how much sooner, for Sooner.
	By Span
	// Saves is the interest it saves; zero for Same, Ends and Still, and when no debt has interest.
	Saves money.Money
	// Sooner and Less compare with the same plan without any extra, where the payment of a debt that is
	// gone goes to the next one: the months and the interest that the extra itself saves. Both are zero
	// without an extra. Rescues says that the plan ends with the extra and would not without it; they are
	// zero then too.
	Sooner  Span
	Less    money.Money
	Rescues bool
	// Road is how the debts melt away with this extra, in the order that is shown.
	Road Road
}

// GoneFirst are the debts that are gone in the month in which the first one is. There are none when the plan does
// not end.
func (s Stop) GoneFirst() []RoadDebt {
	debts := s.Road.Debts
	if s.Effect == Still || len(debts) == 0 {
		return nil
	}
	later := func(d RoadDebt) bool { return dateutil.MonthStart(d.Done) != dateutil.MonthStart(debts[0].Done) }
	if at := slices.IndexFunc(debts, later); at >= 0 {
		return debts[:at]
	}
	return debts
}

// Road is what is left of each debt over time, in the base currency.
type Road struct {
	// Days are today and then the last payment day of each month of the plan. Beyond about 60 only some
	// months are given, but always those in which a debt is gone. Of a plan that never ends they are the
	// first ten years, so that a debt can be seen to grow.
	Days []time.Time
	// Left is what is left of all debts together on each of Days.
	Left []money.Money
	// Debts are in the order in which they are gone, and those that are not gone within Days last.
	Debts []RoadDebt
}

// RoadDebt is one debt on a Road.
type RoadDebt struct {
	AccountID, Name string
	// Left is what is owed on each of Days.
	Left []money.Money
	// Done is the day of its last payment, or zero when it is not gone within Days.
	Done time.Time
}

// Span is a length of time in whole years and the months beyond them.
type Span struct{ Years, Months int }

// OrderResult is what an order leads to.
type OrderResult struct {
	By Order
	// Ends is false when the debts are never paid off in this order. Done and Interest are then zero.
	Ends bool
	Done time.Time
	// Interest is all interest from today on.
	Interest money.Money
	Chosen   bool
}

// PlanEdit is a plan to keep. Stamp is the one the page came with.
type PlanEdit struct {
	Extra money.Money
	By    Order
	Stamp kernel.Stamp
}

// Group is a part of the debts.
type Group struct {
	Total kernel.Total
	Rows  []Row
}

// Row is one debt.
type Row struct {
	AccountID, Name string
	// Owed is in the currency of the account. It is nil when the balance cannot be worked out.
	Owed *money.Money
	// Next is the next payment of a debt in the plan. Its day has passed when that payment is late, and also
	// when it can still be booked or a part of it came in.
	Next Next
	// Late are its payments that are late, also when the debt is outside the plan.
	Late []Late
	// Rate is the yearly rate as a fraction: 0.2499 for 24.99%. Nil means that nobody entered one,
	// which is not the same as zero.
	Rate *money.Rate
	// NextRate begins after today on RateFrom, and Done counts with it. It is nil when Rate stays.
	NextRate *money.Rate
	RateFrom time.Time
	// Done is a day in the month of the last payment, or zero for a debt that is never paid off.
	Done time.Time
	// More is what a debt in the plan gets on top of its minimum once others are gone. It is nil when no
	// other debt hands anything on to it, when it gets the extra from the first month on, and in a plan
	// that never ends.
	More *Handover
	// Reason is why a debt is outside the plan, and empty for one in it. Currency is the one without
	// an exchange rate, for ExchangeMissing.
	Reason   Reason
	Currency string
	// WrongBalance is about how much more is owed on a loan than its balance says when payments lowered
	// it by their interest too. Unlike Page.Concerns (capped at three), every affected row carries it.
	WrongBalance *money.Money
}

// Late is a payment that is late.
type Late = kernelread.Late

// Handover says from when on a debt gets more than its minimum, and thanks to whom.
type Handover struct {
	// From is a day in the first month in which it does.
	From time.Time
	// Of are the names of the debts that are gone by then, in the order in which they are gone.
	Of []string
}

// Reason is why a debt is outside the plan.
type Reason string

// The reasons. When several apply, the first of them in this list is given.
const (
	LeftOut   Reason = "leftOut"   // left out of the household's totals; always outside
	Overdrawn Reason = "overdrawn" // an account that is no card and no loan, below zero
	Damaged   Reason = "damaged"   // its balance cannot be worked out
	Chosen    Reason = "chosen"    // somebody took it out
	Mortgage  Reason = "mortgage"  // a mortgage nobody has put in
	// BothMissing is a missing rate and a missing minimum. A loan without a minimum takes the payment
	// that follows from its term, by the rule of Loans, when that is known.
	BothMissing     Reason = "both"
	RateMissing     Reason = "rate"
	MinimumMissing  Reason = "minimum"
	ExchangeMissing Reason = "exchange"
)

// Trend is what was and will be owed on the debts in the plan that is shown.
type Trend struct {
	// Past is what was owed on them at the end of each of the last twelve months and today, at
	// today's exchange rates. It starts later when the records do.
	Past []DayAmount
	// Ahead is what is left after each month of the plan, and Minimum when each debt is paid by itself
	// at today's minimum. Both end with zero, and are empty when that is never reached. Beyond 60
	// points only some months are given, the last one always.
	Ahead, Minimum []DayAmount
	// Way compares today with Since, the first day of Past. Amount is the difference, never negative.
	// Since is zero when there is no earlier day.
	Way    Way
	Amount money.Money
	Since  time.Time
}

// DayAmount is what is owed at the end of a day.
type DayAmount struct {
	Day    time.Time
	Amount money.Money
}

// Way compares two amounts or two plans.
type Way string

// The ways.
const (
	Less  Way = "less"
	Equal Way = "equal"
	More  Way = "more"
)

// State is what can be said about one debt.
type State string

// The states of a debt.
const (
	InPlan     State = "inPlan"     // the plan clears it
	Endless    State = "endless"    // it is in the plan, and the plan never clears it
	OutOfPlan  State = "outOfPlan"  // Reason says why
	PaidOff    State = "paidOff"    // nothing is owed
	NotStarted State = "notStarted" // owes nothing yet and its start day is after today
	InFavor    State = "inFavor"    // too much was paid
)

// Detail is one debt. Its amounts are in the currency of the account.
type Detail struct {
	Row
	Today time.Time
	State State
	Gone  bool
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// CanPay is true when the member may edit and another account in use can fund a payment or move.
	CanPay bool
	// CanPlan says whether SetInPlan would be accepted.
	CanPlan bool
	// IsLoan and IsCard say which other view knows more about it.
	IsLoan, IsCard bool
	// HasBill reports that a bill in use pays this account.
	HasBill bool
	// Favor is what was paid too much, for InFavor.
	Favor money.Money
	// Interest is all interest until the debt is gone with the plan, for InPlan.
	Interest money.Money
	// Minimum is a month's minimum payment. Nil means that nobody entered one.
	Minimum *money.Money
	// NextInterest is how much of the next payment is interest.
	NextInterest money.Money
	// Own is a day in the month a loan ends by its own terms, by the rule of Loans. It is zero for
	// other accounts and when that is not known.
	Own time.Time
	// Concerns are those of this debt.
	Concerns []Concern
	// Years are the payments of the plan, for InPlan.
	Years []Year
}

// Year is a calendar year of payments.
type Year struct {
	Year int
	// Paid and Interest are the sums of its months; Left is what is owed at its end.
	Paid, Interest, Left money.Money
	Months               []Month
}

// Month is one payment.
type Month struct {
	Day                  time.Time
	Paid, Interest, Left money.Money
}

// Offer is one new loan in place of some debts. Nil means that a field is still empty.
type Offer struct {
	// AccountIDs are debts of the saved plan. Others are ignored.
	AccountIDs []string
	// Rate is yearly, as a fraction.
	Rate *money.Rate
	// Count is the number of monthly payments, which are equal except for the last.
	Count *int
	// Fee is borrowed on top, in the base currency. Nil counts as none.
	Fee *money.Money
}

// Combined is what the new loan changes, in the base currency. The money of a month stays that of the
// saved plan, or becomes the sum of the minimums when the new payment makes that higher.
type Combined struct {
	// Ready is false until there are two debts, a rate and a count. Nothing else is filled in then.
	Ready bool
	// Names are the debts that are replaced, in the order of the plan.
	Names []string
	// Cost compares all interest from today on, the fee included, with that of the saved plan.
	// Difference is never negative.
	Cost       Way
	Difference money.Money
	// Borrowed is what the debts add up to, with the fee. Payment is the new loan's of a month, and
	// Now what the debts it replaces take in minimums.
	Borrowed, Payment, Now money.Money
	// Above is how much more than the saved plan the household would pay each month, usually zero.
	Above money.Money
	// Time compares when all debts are gone, and By is the difference. Done is a day in that month.
	Time Way
	By   Span
	Done time.Time
	// Ends is false when the debts are never paid off with the new loan, and SavedEnds when they are
	// not with the saved plan. Cost and Time say nothing unless both are true.
	Ends, SavedEnds bool
}

// Single is a debt that is not in the app, in the base currency. Nil means that a field is empty.
type Single struct {
	Owed, Payment *money.Money
	// Rate is yearly, as a fraction.
	Rate *money.Rate
}

// Estimate is when such a debt is paid off, with the first payment a month from today.
type Estimate struct {
	// Ready is false until all three fields are filled in.
	Ready bool
	// Ends is false when the payment is not above the first month's interest. Needed is that interest.
	Ends     bool
	Needed   money.Money
	Done     time.Time
	Interest money.Money
	// Count is how many payments it takes, the last one included.
	Count int
}
