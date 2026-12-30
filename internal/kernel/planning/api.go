// SPDX-License-Identifier: MIT

// Package planning answers what would happen: how long the cash lasts, whether a purchase fits, where
// net worth leads, what a plan ends with and how long savings last after work. Every figure that lies
// ahead is an estimate.
//
// The words below mean the same in every type of the package.
//
// Money is in the household's main currency, amounts that lie ahead are rounded once, half away from
// zero, and a sum that leaves out amounts for want of an exchange rate names their currencies. Nothing
// is counted as zero or at face value because a rate is missing. Accounts in use count, archived ones
// and those a household leaves out of its totals do not. Figures are about the whole household.
//
// Days are midnight UTC and included. A month is named by its first day, and the balance of a month is
// the one at the end of its last day. Percentages are hundredths of a percent: 425 is 4.25%.
//
// Usual month. The average of the last three whole calendar months, or of as many as there are. A
// month is whole when it is over and records began on or before its first day. Kept is income less
// spending as Reports counts them: linked refunds lower spending, transfers are neither, and
// transactions dated after today do not count. Without a whole month there is no usual month and
// nothing is judged by one. Home, Goals and Net worth read it from the same function.
//
// Amount to keep. The least cash a household wants to have at any time. It is one setting for
// Planning, Home and Bills, and is changed with recurring.API.SetKeep.
package planning

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what pages can read and do. Every member may read all of it and try amounts; every command
// needs kernel.EditRecords.
//
// An amount to try comes as the address of the page has it: a decimal number in the household's
// currency with a point, such as "1234.5". One that is empty, cannot be read or is not above zero
// tries nothing, so that an old link still shows the page.
type API interface {
	// Cash plays what is due against the cash there is, from today until so many days from now. It
	// takes 30, 60 or 90 days; every other number is 60.
	Cash(ctx context.Context, days int) (Cash, error)
	// Purchase says whether something can be paid for, now or by the end of a later month.
	Purchase(ctx context.Context, try PurchaseTry) (Purchase, error)
	// Year goes on with the usual month for twelve months, and once more when this much less is spent in
	// each of them.
	Year(ctx context.Context, less string) (Year, error)
	// Retirement works out what the savings for retirement become, with the saved assumptions, or with
	// others that are tried and not saved. Assumptions that cannot be worked with fail as in SetRetirement.
	Retirement(ctx context.Context, try *Assumptions) (Retirement, error)

	// Plan returns one plan, and fails with kernel.ErrNotFound when it is gone.
	Plan(ctx context.Context, planID string) (Plan, error)
	// PlanForm returns a plan as its form shows it. An empty id gives the form of a new one, without an
	// ID, that starts with what the household has, in the coming month and for a year. The form of an
	// Undated plan proposes this month as the first one and as many months as the plan has.
	PlanForm(ctx context.Context, planID string) (PlanForm, error)
	// AddPlan saves a new plan. Sending one with the same ID and contents again changes nothing.
	AddPlan(ctx context.Context, draft PlanDraft) (kernel.Receipt, error)
	// EditPlan replaces a plan. It fails with kernel.ErrConflict when the plan changed since the stamp.
	EditPlan(ctx context.Context, edit PlanEdit) (kernel.Receipt, error)
	// RemovePlan deletes a plan. Nothing else depends on one.
	RemovePlan(ctx context.Context, planID string) (kernel.Receipt, error)
	// SetRetirement saves the assumptions. Inflation goes to the household's one setting for it, which
	// Year uses too. It fails with kernel.ErrConflict when either changed since the stamp.
	SetRetirement(ctx context.Context, assumptions Assumptions) (kernel.Receipt, error)
}

// DayAmount is an amount at the end of a day.
type DayAmount struct {
	Day    time.Time
	Amount money.Money
}

// CashState says what there is to say about the cash ahead.
type CashState string

const (
	// CashNoAccount means that no account in use holds cash, or that none that does has an exchange
	// rate (dues.Forecast.Known), which Missing then says. Only Today, CanEdit and Missing are filled in, and End is zero.
	CashNoAccount CashState = "noAccount"
	// CashNothingDue means that nothing is due in the days asked for, so there is nothing to work out.
	// Then Start is there and the days are not.
	CashNothingDue CashState = "nothingDue"
	// CashRunsOut means that some day ends below zero.
	CashRunsOut CashState = "runsOut"
	// CashBelowKeep means that some day ends below the amount to keep, and none below zero.
	CashBelowKeep CashState = "belowKeep"
	// CashLasts means neither.
	CashLasts CashState = "lasts"
)

// Cash is what the checking, debit, savings and cash accounts in use hold on the days ahead: what they
// hold at the end of today, and then everything on the household's one list of dues and every
// transaction already entered for a later day, each on its day. What is overdue counts today. A transfer
// between two of these accounts changes only what its two sides differ by. It is the forecast of Bills and of Home. Spending that
// nobody entered is not in it.
type Cash struct {
	Today   time.Time
	CanEdit bool
	State   CashState
	// Span is how many days after today are looked at, 30, 60 or 90, and To is the last of them.
	Span int
	To   time.Time
	// Start is what there is now. Start and what comes In, less what goes Out, is End. In and Out are
	// not below zero.
	Start, In, Out kernel.Total
	End            money.Money
	// Tonight is what there is at the end of today, after DueToday: everything that is due by today and
	// not settled yet, late items included, below zero when more goes out. Start and DueToday add up to
	// Tonight, which is the first of Days.
	DueToday, Tonight money.Money
	// Days are the ends of the days, from today to To.
	Days []DayAmount
	// Low is the first of the days with the lowest amount.
	Low DayAmount
	// Trouble is the first day in the state CashRunsOut or CashBelowKeep. Its amount is what is missing,
	// above zero, or what is left. It is empty in the other states.
	Trouble DayAmount
	// Moves are all amounts of In and Out in the order in which they count: what is overdue first, and
	// then day by day.
	Moves []CashMove
	// Grouped are the up to five largest payments, with all payments of one item that have the same amount
	// as one of the five, so that a paycheck that comes four times leaves room for the others.
	Grouped []CashGroup
	// Others are the Moves that are not in Grouped. Grouped and Others add up to In and Out.
	Others CashOthers
	// Payday is the next day that income is expected on, and what there is at the end of the day before.
	// Nil without one in reach. Daily is there exactly when Payday is.
	Payday *DayAmount
	Daily  *Daily
	// Keep is the amount to keep, nil when it is zero or was never set.
	Keep *money.Money
	// Everyday is the spending of the usual month that was not for something on the list of dues. Nil
	// without a usual month.
	Everyday *money.Money
	// WithEveryday is what is left at the end of To when Everyday is spent as well, on each of the Span
	// days alike. Twelve usual months are 365 days for that, so 30 days are a little less than a month. It
	// may be below zero, and is nil without Everyday or Days.
	WithEveryday *money.Money
	// DaysWithEveryday are Days with Everyday spent as well, from the day after today on. The last of them
	// is WithEveryday, and they are nil without it.
	DaysWithEveryday []DayAmount
	// LowWithEveryday is the first of the days of DaysWithEveryday with the lowest amount. Nil without
	// DaysWithEveryday.
	LowWithEveryday *DayAmount
	// EverydayRunsOut is the first day of DaysWithEveryday that ends below zero when the scheduled-only
	// forecast stays at or above zero (State is CashLasts or CashBelowKeep). Its amount is what is
	// missing, above zero, like Trouble in CashRunsOut. Nil otherwise.
	EverydayRunsOut *DayAmount
	// Missing are all currencies left out, sorted and without repeats.
	Missing []string
}

// Daily is what can be spent every day until Cash.Payday, besides what is due. Home says the same, by the
// same function.
type (
	Daily      = saving.Daily
	DailyState = saving.DailyState
)

// The states of Daily.
const (
	DailyFree  = saving.DailyFree
	DailyShort = saving.DailyShort
	DailyGoals = saving.DailyGoals
	DailyNone  = saving.DailyNone
)

// CashMove is money that comes in, above zero, or goes out, below zero.
type CashMove struct {
	// ItemID is what recurring.API.Item takes: an item, or the debt whose minimum payment it is. It is
	// empty for a transaction entered for a later day.
	ItemID, TransactionID, Name string
	// Day is when it is due. It can have passed: Overdue means that the payment is late, by the rule of Bills, and
	// without it the payment may still be booked.
	Day     time.Time
	Overdue bool
	Amount  money.Money
}

// CashGroup is the money of one item that comes in or goes out with the same amount each time.
type CashGroup struct {
	// ItemID, TransactionID and Name are as in CashMove. A transaction entered for a later day stands alone.
	ItemID, TransactionID, Name string
	// Amount is that of one payment, and Days are all days it is due on, in order.
	Amount money.Money
	Days   []time.Time
	// Overdue means that the first of Days is of a payment that is late, as in CashMove.
	Overdue bool
}

// CashOthers are the payments besides the largest. What comes in and what goes out are never taken together.
type CashOthers struct {
	// In and Out are nil when no payment of that kind is left over.
	In, Out *CashSum
}

// CashSum is how many payments there are and what they add up to, with the sign of CashMove.Amount.
type CashSum struct {
	Count  int
	Amount money.Money
}

// PurchaseTry is what somebody thinks of buying.
type PurchaseTry struct {
	// Price is an amount to try.
	Price string
	// Month is any day of the month it is for. The zero time and every month that is not one of
	// Purchase.Months mean now.
	Month time.Time
}

// PurchaseState is the answer.
type PurchaseState string

const (
	// PurchaseNoAccount is CashNoAccount. Only Today, CanEdit, Price and Missing are filled in.
	PurchaseNoAccount PurchaseState = "noAccount"
	// PurchaseNoPrice means that there is no price yet. Free and Pace are there.
	PurchaseNoPrice PurchaseState = "noPrice"
	// PurchaseFits means that the price can be paid at the time asked for. Left is there.
	PurchaseFits PurchaseState = "fits"
	// PurchaseLater means that it does not fit then, and will at the usual pace. Short and By are there.
	PurchaseLater PurchaseState = "later"
	// PurchaseNever means that it does not fit then and the usual pace never gets there. Short and
	// Stuck are there.
	PurchaseNever PurchaseState = "never"
	// PurchaseNotNow means that it does not fit now, and that there is no usual month to say when it
	// will. Short and Ready are there.
	PurchaseNotNow PurchaseState = "notNow"
	// PurchaseNoPace means that a later month was asked for and there is no usual month. Ready is there.
	PurchaseNoPace PurchaseState = "noPace"
)

// Stuck says why the usual pace leads nowhere.
type Stuck string

const (
	// StuckOverspent means that more goes out than comes in, by Pace.Kept.
	StuckOverspent Stuck = "overspent"
	// StuckEven means that as much goes out as comes in.
	StuckEven Stuck = "even"
	// StuckGoals means that it would fit in time if the goals did not ask for a part of what is kept.
	StuckGoals Stuck = "goals"
	// StuckLong means that it would take more than fifty years.
	StuckLong Stuck = "long"
)

// Purchase says whether a price can be paid.
//
// What there is to spend in a later month is what there is now, and for every whole month after this
// one, up to and including that month, what a usual month keeps, less what the goals ask for in it.
// What is missing of the amount to keep comes first.
type Purchase struct {
	Today   time.Time
	CanEdit bool
	State   PurchaseState
	// Price is nil while nobody has said one.
	Price *money.Money
	// Month is the first day of the month asked for, zero for now.
	Month time.Time
	// Until is the last day of this month, until which Free has to do. Free is what Home says can be
	// spent, by the same function: the amount to keep is off it already. It may be below zero; Overspent
	// is then what is missing, above zero.
	Until     time.Time
	Free      kernel.Total
	Overspent *money.Money
	// Left is what there is to spend after the purchase, and Short what is missing. Neither is below zero.
	Left, Short money.Money
	// By is the first month in which it fits, from the one asked for on.
	By time.Time
	// Sooner is there when it does not fit in the month asked for, but does before.
	Sooner *Sooner
	// Stuck says why it never does.
	Stuck Stuck
	// Ready is the first day on which there is a usual month.
	Ready time.Time
	// Months are the ones that can be asked for: the 24 after this one.
	Months []time.Time
	// Lines add up to the last of them, which is LineLeft or LineMissing. There are none without a price
	// and in the state PurchaseNoPace.
	Lines []Line
	// Pace is nil without a usual month.
	Pace *Pace
	// Ahead is what the purchase does to the next 60 days. Nil without a price and for a later month.
	Ahead *Ahead
	// Missing are all currencies left out, sorted and without repeats.
	Missing []string
}

// Sooner is the first month in which a price fits, zero for now, and what there is to spend after it then.
type Sooner struct {
	Month time.Time
	Left  money.Money
}

// Line is one step on the way from what there is to spend to what is left. Amount is added when it is
// above zero and taken off when it is below. LineHave is a subtotal and LineLeft the result; neither is
// added. LineMissing is the result when it is below zero, written above zero.
type Line struct {
	Kind LineKind
	// Months is how many months LineUsual, LineDebts and LineGoals are for.
	Months int
	Amount money.Money
}

// LineKind says what a line is about.
type LineKind string

// The lines, in their order. One whose amount is zero is left out, except LineFree, LinePrice and the
// result. LineHave is only there for a later month.
const (
	LineFree LineKind = "free"
	// LineUsual is Pace.Before and LineDebts Pace.Debts for the months.
	LineUsual LineKind = "usual"
	LineDebts LineKind = "debts"
	LineGoals LineKind = "goals"
	// LineKeep is what is missing of the amount to keep. What stays of it is not in LineFree.
	LineKeep    LineKind = "keep"
	LineHave    LineKind = "have"
	LinePrice   LineKind = "price"
	LineLeft    LineKind = "left"
	LineMissing LineKind = "missing"
)

// Pace is the usual month that an estimate goes on with.
type Pace struct {
	// Before is what is left of Income after spending. Below zero, more goes out than comes in. It is the
	// same amount for a purchase and for net worth.
	Before, Income money.Money
	// Debts is what payments to debts take out of Before in the pace of a purchase, because that money
	// cannot be spent. Interest that was booked as spending is off Before already and not in it, so it can
	// be below zero: when nobody paid, and when Goals has the payment with its interest. Of a card, only what
	// was paid beyond what was bought with it is in it. Nil when it is nothing, and for net worth, which
	// payments to debts do not change.
	Debts *money.Money
	// Kept is Before less Debts.
	Kept money.Money
	// Months are the one to three whole months behind it, oldest first, with what each of them kept in the
	// terms of Before.
	Months []DayAmount
	// Goals is what the goals ask for in the coming month, nil when that is nothing. It is a part of Kept.
	Goals *money.Money
	// Missing are the currencies left out, sorted and without repeats.
	Missing []string
}

// YearState says where the usual month leads.
type YearState string

const (
	// YearNoAccount means that no account counts toward net worth, or that none that does has an
	// exchange rate, which Missing then says. Plans are still there.
	YearNoAccount YearState = "noAccount"
	// YearNoPace means that there is no usual month. Now, Past, Ready and Plans are there.
	YearNoPace YearState = "noPace"
	// YearBelowZero means that net worth is not below zero today and that a month of the year ends below
	// it. BelowFrom is the first one.
	YearBelowZero YearState = "belowZero"
	// YearUp means that the end is above today.
	YearUp YearState = "up"
	// YearDown means that the end is below today.
	YearDown YearState = "down"
	// YearSame means that the end is what there is today.
	YearSame YearState = "same"
)

// Year is net worth for the twelve months after this one, when every month keeps what the usual month
// keeps and prices, rates and balances of investments stay as they are.
type Year struct {
	Today   time.Time
	CanEdit bool
	State   YearState
	// Now is net worth today, by the definition of Net worth.
	Now kernel.Total
	// End is the last month. Change is how much more or less that is than Now, never below zero.
	End    DayAmount
	Change money.Money
	// BelowFrom is the first month that ends below zero.
	BelowFrom time.Time
	// Ready is the first day on which there is a usual month.
	Ready time.Time
	// Past is net worth at the end of the last twelve months that have records, oldest first, and today.
	// Usual are the twelve months after this one.
	Past, Usual []DayAmount
	// Tried is nil when nothing is tried or there is no usual month.
	Tried *Tried
	// Real is End, or the end of Tried when there is one, in today's money, with prices rising by
	// Inflation each year. Nil when prices do not rise.
	Real      *money.Money
	Inflation int
	// Plans are ordered with those that run out soonest first, then unknown ones, then the rest by name.
	Plans []PlanRow
	// Pace is nil without a usual month.
	Pace *Pace
	// Missing are all currencies left out, sorted and without repeats.
	Missing []string
}

// Tried is the year with less spending.
type Tried struct {
	// Less is what is not spent each month. Most is set when more was tried than a usual month spends:
	// it is that spending, and Less is the same.
	Less money.Money
	Most *money.Money
	// End is the last month, and More how much more that is than at the usual pace.
	End  DayAmount
	More money.Money
	Days []DayAmount
}

// PlanState says how a plan goes.
type PlanState string

const (
	// PlanLasts means that no month ends below zero.
	PlanLasts PlanState = "lasts"
	// PlanShort means that the last month ends below zero. RunsOut and Short are there.
	PlanShort PlanState = "short"
	// PlanDips means that some month ends below zero, and the last one does not. RunsOut is there.
	PlanDips PlanState = "dips"
	// PlanUnknown means that the amounts or percentages cannot be worked with, so only its form helps.
	PlanUnknown PlanState = "unknown"
)

// PlanRow is a saved plan and how it goes.
type PlanRow struct {
	ID, Name string
	State    PlanState
	// End is the last month of the plan. Short is how far that is below zero, above zero.
	End   DayAmount
	Short *money.Money
	// RunsOut is the first month that ends below zero.
	RunsOut time.Time
}

// Plan is one plan in full.
//
// A month begins with the balance of the month before. When that is above zero the money first earns
// what gives the yearly Return when it is earned twelve times. Then the monthly amount is added, and then what happens
// once in that month. The monthly amount changes by Growth each time a year of the plan has passed. Each
// month is rounded once. A plan of the Household starts with net worth today and gets what a usual month
// keeps as well, in every month after this one. Months of it that are over are as they really were, and
// what happens once on a day that has passed is in net worth already.
type Plan struct {
	PlanRow
	Today   time.Time
	CanEdit bool
	Stamp   kernel.Stamp
	// Household plans are changes to what the household does; the others stand on their own.
	Household bool
	// Undated plans were saved before plans had a first month. They start in the current month, so their
	// end keeps moving. Nothing is changed about them until somebody saves a first month.
	Undated bool
	// Start is what the plan begins with, on the first day of its first month.
	Start DayAmount
	// Monthly is above zero for more money each month, and Once are the single amounts in the order of
	// their days, above zero when they come in.
	Monthly money.Money
	Once    []PlanMove
	// Growth and Return are yearly.
	Growth, Return int
	// Days are the months of the plan. Usual is the same time at the usual pace, and Compared says how
	// far apart the ends are. Both are only there for a plan of the Household with a usual month.
	Days, Usual []DayAmount
	Compared    *Compared
	// Missing are all currencies left out, sorted and without repeats.
	Missing []string
}

// PlanMove is a single amount of a plan.
type PlanMove struct {
	ID, Name string
	Day      time.Time
	Amount   money.Money
}

// Compared is the end of a plan next to the usual pace. By is never below zero.
type Compared struct {
	Way Way
	By  money.Money
}

// Way says which of two amounts is larger.
type Way string

// The ways an amount compares with another.
const (
	More Way = "more"
	Less Way = "less"
	Same Way = "same"
)

// StartsWith says what a plan begins with. Besides the two words it can be the id of an account.
const (
	StartHousehold = "household"
	StartAmount    = "amount"
)

// PlanDraft is a plan as filled in on a form.
type PlanDraft struct {
	// ID comes from kernel.NewID when the form opens.
	ID   string
	Name string
	// StartsWith is StartHousehold, StartAmount or the id of an account from Starts. The balance of an
	// account is converted once, when the plan is saved, and from then on is an amount like any other.
	// It keeps its sign: money owed starts below zero.
	StartsWith string
	// Amount is what the plan begins with under StartAmount, of either sign. It is ignored otherwise.
	Amount *money.Money
	// From and To are any day of the first and the last month, at most 600 months.
	From, To time.Time
	// Monthly is not below zero, and Spends says that it goes out. Nil is nothing.
	Monthly *money.Money
	Spends  bool
	Once    []Once
	// Growth and Return are yearly, above -100% and up to 100%. Nil is none.
	Growth, Return *int
}

// Once is a single amount on a form.
type Once struct {
	ID, Name string
	// Amount is above zero, and GoesOut says that it is spent.
	Amount  *money.Money
	GoesOut bool
	// Day is within the months of the plan.
	Day time.Time
}

// PlanEdit is a changed plan with the stamp the form was opened with.
type PlanEdit struct {
	PlanDraft
	Stamp kernel.Stamp
}

// PlanForm is a plan as its form shows it, and what the form offers.
type PlanForm struct {
	PlanEdit
	// Currency is the household's.
	Currency string
	// Starts are the cash accounts in use, by name.
	Starts []Start
}

// Start is an account a plan can begin with.
type Start struct {
	AccountID, Name string
	// Balance is in the account's own currency.
	Balance money.Money
}

// The problems of the commands, and of Retirement when it tries something. The field is the name of the
// draft's field with a small first letter; those of Once are "once.<ID>.<field>".
const (
	ProblemName       = "planning.problem.name"       // empty
	ProblemStart      = "planning.problem.start"      // unknown, or an account that is no longer in use
	ProblemRate       = "planning.problem.rate"       // args: the currency of the account
	ProblemAmount     = "planning.problem.amount"     // missing, zero or below zero where that makes no sense
	ProblemAmountZero = "planning.problem.amountZero" // zero or below zero where a positive amount is required
	ProblemCurrency   = "planning.problem.currency"   // args: the household's currency
	ProblemMonth      = "planning.problem.month"      // missing or out of reach
	ProblemOrder      = "planning.problem.order"      // the last month is before the first
	ProblemLong       = "planning.problem.long"       // args: the most months a plan can have
	ProblemOutside    = "planning.problem.outside"    // the day is not in the months of the plan
	ProblemEmpty      = "planning.problem.empty"      // neither a monthly nor a single amount
	ProblemPercent    = "planning.problem.percent"    // args: the lowest and the highest percentage, as people write them
	ProblemYear       = "planning.problem.year"       // args: the first and the last year
	ProblemTooLarge   = "planning.problem.tooLarge"   // the amounts cannot be worked with
)
