// SPDX-License-Identifier: MIT

package budgets

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// View is what a page looks at: the days From to To, both included, for a member's own and the
// shared budgets, or for all of them. Without days it is the current month.
type View struct {
	From, To time.Time
	MemberID string
}

// Phase says where a view lies in time.
type Phase string

// The phases of a view.
const (
	Past    Phase = "past"
	Current Phase = "current"
	Future  Phase = "future"
)

// State is how a budget is doing.
type State string

// The states of a budget.
const (
	OnTrack State = "on-track"
	Near    State = "near"
	// Over means spent more than the limit, or for a savings budget that it fell short.
	Over State = "over"
	// Unavailable means that there are no figures. Missing says why.
	Unavailable State = "unavailable"
)

// Page is everything the page shows. Totals are in the household's currency, Base. From is the first
// day in view and To the last.
type Page struct {
	From, To time.Time
	Base     string
	Phase    Phase
	Method   Method
	// Budgets are sorted: over the limit first, then those that will be, then by share used.
	Budgets []Line

	// Planned is what the spending budgets allow for the days in view, without raises and carried
	// money. Spent counts every transaction in them once, whatever number of budgets track it.
	Planned, Spent kernel.Total
	// Unbudgeted is spending that no budget counts, and Untracked where it went.
	Unbudgeted kernel.Total
	Untracked  []Untracked

	// Income is what the plan counts on for the days in view, Received what came in during them.
	Income, Received kernel.Total
	// CarriedIn is last period's leftover when the household adds it to the income.
	CarriedIn kernel.Total
	// Savings are the savings accounts. Saved is what they and the savings budgets get in the
	// days in view, Funds what the sinking funds ask for.
	Savings      []SavingsAccount
	Saved, Funds kernel.Total
	// Unassigned is income without a job: Income and CarriedIn less Planned and Saved. Negative
	// means that more was given out than comes in. It is nil when there is no income or when a
	// part of it is missing.
	Unassigned *money.Money
	// Pool is the flex method's picture; nil under other methods. Spending without an exchange
	// rate is not in it; Spent and Unbudgeted name the currencies.
	Pool *Pool
}

// Line is one budget in its own period. Base + CarriedIn + Raised = Limit, and Limit - Spent = Left.
type Line struct {
	ID, Name, OwnerID string
	CategoryIDs       []string
	Tags              []string
	Saving            bool
	Method            Method
	// From and To are the first and the last day of the budget's own period, which may be shorter
	// or longer than the view.
	Period   Period
	From, To time.Time

	Base, CarriedIn, Raised, Limit, Spent, Left money.Money
	State                                       State
	Percent                                     int
	// Missing lists the currencies without an exchange rate that leave the budget without figures.
	Missing []string

	// Bills are still to be paid in the period, BillsDue their sum and Free what is left after
	// them. A bill without an exchange rate is listed in its own currency.
	Bills    []Bill
	BillsDue kernel.Total
	Free     money.Money
	// PerDay is what can be spent each day until the period ends.
	PerDay money.Money
	// ProjectedOver is how far over the limit spending will go at this pace; zero when it will not.
	ProjectedOver money.Money
	// Envelope is what the envelope holds; nil under other methods.
	Envelope *money.Money
	Previous *Previous

	// JustStarted reports that it is too early in the period to judge, Covered that money was
	// moved in, and CarryStartAssumed that the first period carried over is a guess.
	JustStarted, Covered, CarryStartAssumed bool
}

// Previous is how a budget's period before this one ended.
type Previous struct{ Limit, Spent money.Money }

// Bill is a repeating payment a budget still has to make in its period.
type Bill struct {
	RecurringID, Name string
	Amount            money.Money
	// SetAside is a part of a bill that falls due in a later period.
	SetAside bool
}

// Untracked is spending in a category that no budget counts.
type Untracked struct {
	CategoryID, Name string
	Spent            money.Money
}

// SavingsAccount is an account the household saves into.
type SavingsAccount struct {
	ID, Name, Type string
	Monthly        money.Money
	// GoalID is the goal the account pays for, if any.
	GoalID, GoalName string
	GoalReached      bool
	// Match is the goal's contribution that fits Monthly, for MatchGoal; nil when there is nothing
	// to match. Matched reports that the goal already has it.
	Match   *money.Money
	Matched bool
}

// Pool is the flex method's picture: one amount for all day-to-day spending, bills to tick off and
// money set aside for costs that do not come every month.
type Pool struct {
	Target, Spent, Left money.Money
	Fixed               []FixedCost
	SetAside            []Irregular
}

// FixedCost is a category with bills that are the same every month.
type FixedCost struct {
	CategoryID, Name string
	Expected, Paid   money.Money
	Done             bool
}

// Irregular is a category with costs that do not come every month.
type Irregular struct {
	CategoryID, Name string
	Monthly, Spent   money.Money
}

// Reason is the main cause of a budget going over.
type Reason string

// The reasons.
const (
	NoReason Reason = ""
	// OneShop means that most of the overspending is one shop's.
	OneShop Reason = "one-shop"
	// MoreOften and Pricier compare with the period before.
	MoreOften Reason = "more-often"
	Pricier   Reason = "pricier"
	// TooFast means not over yet, but it will be at this pace.
	TooFast Reason = "too-fast"
	// NoSingleCause means that it is spread over many payments.
	NoSingleCause Reason = "no-single-cause"
)

// Why explains a budget's spending.
type Why struct {
	Line   Line
	Reason Reason
	// By is how far it is over, or will be when the reason is TooFast.
	By money.Money
	// Payments and Average describe this period, the others the one before.
	Payments, PreviousPayments int
	Average, PreviousAverage   money.Money
	// Shops are where the money went, the most first.
	Shops []Shop
	// TransactionIDs are the ids of what the budget counted, the newest first.
	TransactionIDs []string
}

// Shop is what one shop or payee got.
type Shop struct {
	Name   string
	Amount money.Money
	Last   time.Time
}

// Year is twelve months of budgets, in the household's currency.
type Year struct {
	Year int
	Base string
	// Ahead is the first month that has not begun, counted from 0; 12 when all have.
	Ahead   int
	Budgets []YearLine
	// Months are the totals of the spending budgets that have figures.
	Months         [12]Month
	Planned, Spent money.Money
	// LeftOut names the budgets without figures, which are not in the totals.
	LeftOut []string
	// Missing are the currencies without an exchange rate in bills and goals ahead.
	Missing []string
}

// YearLine is one budget over a year.
type YearLine struct {
	ID, Name       string
	Saving         bool
	Months         [12]Month
	Planned, Spent money.Money
	// Missing says which currencies leave the budget without figures.
	Missing []string
}

// Month is one budget, or all, in one month. Expected is what bills and goals will ask for in a
// month that has not begun.
type Month struct {
	Planned, Spent, Expected money.Money
	Over                     bool
}
