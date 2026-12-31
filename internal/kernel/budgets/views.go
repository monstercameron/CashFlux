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
	Today    time.Time
	Base     string
	Phase    Phase
	Method   Method
	// CanEdit reports whether the person may change budgets.
	CanEdit bool
	// Members are the people whose budgets can be looked at. Under the flex method there is one amount for the whole
	// household, so there is nobody to choose.
	Members []Choice
	// MemberID and Member are the member of the view, empty for everyone. The figures are then those of the member's
	// own and the shared budgets, and what came in, what no budget counts and which bills a budget of theirs has are
	// what is the member's. The income of the household is shared out by the budgets of everybody, so Income,
	// CarriedIn and Unassigned are empty.
	MemberID, Member string
	// Opening is the answer at the top, Concerns what to do about it: at most three, the most
	// pressing first.
	Opening  Opening
	Concerns []Concern
	// Short is set when nothing in the accounts is free to spend. The budgets may have something left all the
	// same: they are about the plan.
	Short *CashShort
	// Budgets are sorted by standing: what needs a look first and the worst of it on top, then what
	// is on track, saving up, and without figures, each by name.
	Budgets []Line
	// StartsOn is the earliest start date of budgets that begin after this view when Budgets is
	// empty, or zero when no later budgets exist.
	StartsOn time.Time

	// Planned is what the spending budgets allow for the days in view, without raises and carried
	// money. Budgeted is Planned together with the saving budgets, without savings accounts. Spent
	// counts every transaction in them once, whatever number of budgets track it.
	Planned, Budgeted, Spent kernel.Total
	// Once is what was given to budgets for one period only, less what was taken from them so: raises, money
	// moved in and out, and amounts lowered. It is not in Planned or Unassigned, and it is in Whole. A period that is
	// only partly in view counts with its part. Moving money between two budgets of a month adds nothing.
	Once kernel.Total
	// Whole is all spending budgets together, and whether they last. It is nil when the view is not
	// Current, under the flex method, where Pool has the answer, and without a spending budget that
	// has figures.
	Whole *Whole
	// Unbudgeted is spending that no budget counts, and Untracked where it went.
	Unbudgeted kernel.Total
	Untracked  []Untracked

	// Income is what the plan counts on for the days in view, Received what came in during them.
	Income, Received kernel.Total
	// IncomeCategoriesGone lists deleted category ids still named by the by-source income basis.
	IncomeCategoriesGone []string
	// Corrected is how many times the balance of an account was set right in the days in view, which is
	// neither income nor spending, and CorrectedAmount what that added to the balances: negative when
	// they went down.
	Corrected       int
	CorrectedAmount kernel.Total
	// CarriedIn is last period's leftover when the household adds it to the income.
	CarriedIn kernel.Total
	// Savings are the savings accounts. Saved is what they and the savings budgets get in the
	// days in view, Funds what the sinking funds ask for, and Goals what active financial goals
	// still ask for this month beyond the saving that is planned for them and still to come.
	Savings             []SavingsAccount
	Saved, Funds, Goals kernel.Total
	// Waiting is saving that arrived this month and is set aside for no goal yet, so Goals still asks for
	// it.
	Waiting kernel.Total
	// Unassigned is income without a job: Income and CarriedIn less Planned and Saved. Negative
	// means that more was given out than comes in. It is nil when there is no income or when a
	// part of it is missing.
	Unassigned *money.Money
	// Pool is the flex method's picture; nil under other methods. Spending without an exchange
	// rate is not in it; Spent and Unbudgeted name the currencies.
	Pool *Pool
	// OverflowPool holds the household's synchronized shared overflow pool across currencies;
	// nil when no pool budgets or draws exist.
	OverflowPool *OverflowPool
}

// OverflowPool is the household's synchronized shared overflow pool across currencies.
type OverflowPool struct {
	Currencies   []OverflowPoolCurrency
	Contributors []Choice
	RecentDraws  []OverflowPoolDraw
}

// OverflowPoolCurrency is the exact signed pool state for one currency.
type OverflowPoolCurrency struct {
	Currency                                          string
	Contributed, Drawn, Balance, Available, Shortfall money.Money
	Missing                                           []string
	// CanCoverOver reports whether at least one spending budget in Currency is currently over its limit.
	CanCoverOver bool
}

// OverflowPoolDraw is one draw taken from the shared overflow pool into a budget period.
type OverflowPoolDraw struct {
	ID, BudgetID, BudgetName string
	PeriodStart, At          time.Time
	Amount                   money.Money
	// BudgetRemoved reports that the draw's destination budget was permanently deleted.
	BudgetRemoved bool
}

// Whole is all spending budgets as one, for the days in view. Limit - Spent = Left, which budgets
// that are over lower too: what one spent too much is gone for the others. Opening.Left leaves them
// out instead. Budgets without figures are left out, their currencies are Missing in Limit, and
// budgets that only track have no limit and do not count.
type Whole struct {
	// Limit is Planned with what was raised and what the first period in view carried in. A period
	// that is not whole in view counts with its share of the days. CushionBase is Limit without
	// carried-in and pool-covered money (zero when neither is present or any included currency lacks a rate).
	Limit       kernel.Total
	CushionBase money.Money
	// Spent counts every transaction of the days in view once, however many budgets track it, and of a
	// bill that is spread over months only the part of these days, as Line does.
	Spent kernel.Total
	Left  kernel.Total
	// Bills are still to be paid or to be set aside until Page.To. They are in Left.
	Bills kernel.Total
	// PaidByTransfer is the part of Left already paid by outgoing transfers for recurring bills in
	// this period. It is not in Spent, so PerDay leaves it out.
	PaidByTransfer money.Money
	// PerDay is what can be spent each day from today to Page.To so that the bills can be paid too.
	// It is zero when nothing is left after them.
	PerDay money.Money
	// The days are like those of a Line, for the days in view.
	Day, Days, DaysLeft, Elapsed int
	// Lasts reports that Left covers the bills and the other spending, if that goes on at the pace so
	// far, and EndsWith what is then left on the last day in view; negative when it is missing.
	Lasts    bool
	EndsWith money.Money
	// RunsOut is the first day on which more is spent than Limit allows at that pace, bills being paid
	// on their day; today when that has happened. It is zero when it Lasts, and when what is missing
	// is only what has to be set aside.
	RunsOut time.Time
	// TooEarly reports that too little of the days in view has passed to judge the pace.
	TooEarly bool
	// Standing and By say how all budgets together stand, using the same rules as Line.
	Standing Standing
	By       money.Money
}

// Line is one budget in its own period. Base + CarriedIn + Raised = Limit, and Limit - Spent = Left.
type Line struct {
	ID, Name, OwnerID string
	// Icon is the glyph name of the budget's first counted category, or empty if none.
	Icon string
	// OwnerName is empty for a budget everyone shares. OnlyOwner reports that the budget counts only
	// what its owner spent.
	OwnerName   string
	OnlyOwner   bool
	Stamp       kernel.Stamp
	CategoryIDs []string
	Tags        []string
	Saving      bool
	// TrackingOnly reports that the budget tracks spending without a limit.
	TrackingOnly bool
	Method       Method
	RolloverMode RolloverMode
	// From and To are the first and the last day of the budget's own period, which may be shorter
	// or longer than the view.
	Period   Period
	From, To time.Time
	// Day is today's place among the Days of the period, Elapsed the same in percent, and DaysLeft
	// how many follow today. All but Days are zero when today is not in the period.
	Day, Days, DaysLeft, Elapsed int

	// Standing is how the budget is doing in one word, and By the amount that goes with it: how far
	// over, short or from its goal it is. It is never negative, and zero in the other standings.
	Standing Standing
	By       money.Money

	Base, CarriedIn, Raised, PoolCovered, Limit, Spent, Left money.Money
	// CushionBase is Limit without carried-in and pool-covered money (zero when neither applies).
	// OtherRaised is Raised without PoolCovered.
	CushionBase, OtherRaised money.Money
	// FromGoals is the part of Spent that goals paid for.
	FromGoals money.Money
	State     State
	Percent   int
	// Missing lists the currencies without an exchange rate that leave the budget without figures.
	Missing []string
	// Unusable reports that this version cannot read the budget's period, history date or limit.
	Unusable bool

	// Bills are still to be paid in the period, BillsDue their sum, PaidByTransfer what was already
	// paid by outgoing transfer, and Free what is left after both. A bill without an exchange rate
	// is listed in its own currency.
	Bills          []Bill
	BillsDue       kernel.Total
	PaidByTransfer money.Money
	// SetAside is what a period that is over put aside for bills of later periods, which nobody can give out
	// again. While a period runs it is in BillsDue, and SetAside is zero.
	SetAside money.Money
	// Landings are the set-aside bills that landed, changed, or stopped in this period, explaining
	// why spent is lower than what went out (or negative).
	Landings []Landing
	Free     money.Money
	// PerDay is what can be spent each day until the period ends.
	PerDay money.Money
	// ProjectedOver is how far over the limit spending will go at this pace; zero when it will not.
	ProjectedOver money.Money
	// Previous is nil when the records do not have the whole period before this one.
	Previous *Previous

	// JustStarted reports that it is too early in the period to judge, Covered that money was
	// moved in, CarryStartAssumed that the first period carried over is a guess, and Ended that
	// the budget was removed after this month ended.
	JustStarted, Covered, CarryStartAssumed, Ended bool
	// CarryAssumedFrom and CarryAssumedTo bound the prior period that counts when CarryStartAssumed is true.
	CarryAssumedFrom, CarryAssumedTo time.Time
}

// Previous is how a budget's period before this one ended.
type Previous struct{ Limit, Spent money.Money }

// Bill is a repeating payment a budget still has to make in its period.
type Bill struct {
	RecurringID, Name string
	Amount            money.Money
	// Interest is what Amount has less than the bill, because the budget counts that much interest and fees on the debt as spent
	// already, and the payment of the bill covers it. It is zero for most bills, and below zero when the bank gave back a charge that was
	// paid: Amount is that much more then.
	Interest money.Money
	// Due is the first day that is still open. A set-aside can be due in a later period.
	Due time.Time
	// SetAside is a part of a bill that falls due in a later period.
	SetAside bool
	// Whole is the full amount of a bill whose period part is set aside in Amount.
	Whole money.Money
}

// Landing is a set-aside bill that landed, changed, or stopped in a period, explaining why
// spent is lower than what went out (or negative).
type Landing struct {
	RecurringID, Name string
	// SetAside is what had been set aside for the bill. When Freed is true and SetAside is
	// negative, money paid ahead now counts as spent.
	SetAside money.Money
	// Paid is what was paid toward the bill in this period, and HasPaid reports whether it is known.
	Paid    money.Money
	HasPaid bool
	// Freed is true when money came back because the bill stopped, changed, or was paused.
	Freed bool
	// Stop names why a freed bill stopped: "", "paused", "cancelled", or "removed".
	Stop string
}

// Untracked is spending in a category that no budget counts, whoever is in view.
type Untracked struct {
	CategoryID, Name string
	// Icon is the glyph name of the category, or empty.
	Icon  string
	Spent money.Money
	// Missing are the currencies without an exchange rate that keep a part out of Spent, in Pool.Everyday. For
	// Page.Untracked, Page.Unbudgeted names them.
	Missing []string
	// FromGoals is the part of Spent that goals paid for.
	FromGoals money.Money
	// PassedOver are the budgets for this category, and why each does not count the spending. It is
	// empty when the category has none.
	PassedOver []PassedOver
}

// PassedOver is a budget that does not count spending in its own category.
type PassedOver struct {
	BudgetID, Name string
	Why            WhyNot
	// OwnerName is whose spending an OwnersOnly budget counts, and From the first day of one that
	// StartsLater.
	OwnerName string
	From      time.Time
}

// WhyNot is why a budget does not count spending in its category.
type WhyNot string

// The reasons.
const (
	OwnersOnly  WhyNot = "owners-only"
	StartsLater WhyNot = "starts-later"
	SavesUp     WhyNot = "saves-up"
)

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
	// Missing are the currencies without an exchange rate that keep a part out of Spent and Left.
	Missing []string
	// Monthly is what is set for the month of the first day in view, and Usual the same without what was
	// set for that month only. Target is the part of the days in view.
	Monthly, Usual money.Money
	// OnlyNow reports that the amount was set for that month only.
	OnlyNow bool
	// NoRate names the currency of an amount from before the household changed its currency, when there
	// is no exchange rate for it any more. The amounts are zero then.
	NoRate string
	// Standing, By, Percent and the days are like those of a Line, for the days in view. Standing is
	// Unknown while no amount is set.
	Standing                     Standing
	By                           money.Money
	Percent                      int
	Day, Days, DaysLeft, Elapsed int
	// Everyday is where the day-to-day spending went, the most first. It adds up to Spent.
	Everyday []Untracked
	Fixed    []FixedCost
	SetAside []Irregular
}

// FixedCost is a category with bills that are the same every month.
type FixedCost struct {
	CategoryID, Name string
	Icon             string // the glyph name of the category, or empty
	// Expected is what is due in the days in view, and Paid what went out in them, also for other days.
	Expected, Paid money.Money
	// Done reports that nothing is left to pay of what is due, also when it was paid earlier.
	Done bool
	// Missing are the currencies without an exchange rate among its bills and payments.
	Missing []string
}

// Irregular is a category with costs that do not come every month.
type Irregular struct {
	CategoryID, Name string
	Icon             string // the glyph name of the category, or empty
	Monthly, Spent   money.Money
	// Missing are the currencies without an exchange rate among its costs.
	Missing []string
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
	// BillsPaidByTransfer means recurring bills paid by outgoing transfer pushed the budget over.
	BillsPaidByTransfer Reason = "paid-by-transfer"
	// SetAsideForLater means that what a period that is over put aside for later bills pushed the budget over.
	SetAsideForLater Reason = "set-aside"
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
	// TransferBills are recurring bills paid by outgoing transfer in this period, the largest first.
	TransferBills []Bill
	// Freed are the bills that stopped in this period, with what was put aside for them and is free again. Below zero it
	// was paid ahead and will not be put aside any more, so it counts as spent.
	Freed []Bill
	// TransactionIDs are the ids of what the budget counted, the newest first.
	TransactionIDs []string
	// HasTransactions reports whether any transaction or transfer contributed to the budget in
	// this period, including when offsetting purchase and refund pairs net to zero.
	HasTransactions bool

	// Form is the budget as its form shows it, with the amount of this period.
	Form Form
	// Counts names the categories and then the tags the budget counts.
	Counts []string
	// CountIDs holds the category id for each entry of Counts in the same order, empty for tags.
	CountIDs []string
	// CountIcons holds the glyph name for each entry of Counts in the same order, empty for tags.
	CountIcons []string
	// Earlier are the periods before this one, the newest first, back to the first spending or to
	// when the budget began, at most six. EarlierAverage is the average spent across them, or nil
	// when there are none. Usual is what the budget usually needs (dropping the highest of three
	// or more periods), matching Usual and the edit form. OfferUsual reports whether Usual is
	// worth offering as a new amount for the budget.
	Earlier        []PastPeriod
	EarlierAverage *money.Money
	Usual          *money.Money
	OfferUsual     bool
	// Goal is what the budget saves for, OpenTasks how many to-dos about it are not done.
	Goal      *Choice
	OpenTasks int
	// CanRelease reports that Release would lower the amount to what is spent.
	CanRelease bool
	// HasPastMonth reports that Remove will end the budget with last month (preserving history),
	// so RemoveWithHistory can be offered beside it. Ended reports that the budget was already ended.
	HasPastMonth, Ended bool
}

// PastPeriod is how one period of a budget ended.
type PastPeriod struct {
	From, To           time.Time
	Limit, Spent, Left money.Money
}

// Shop is what one shop or payee got.
type Shop struct {
	Name   string
	Amount money.Money
	Last   time.Time
	// IsTransfer reports that every contributing transaction behind this entry is a transfer.
	IsTransfer bool
	// TransactionID is set when this entry is backed by a single contributing transaction.
	TransactionID string
}

// Year is twelve months of budgets, in the household's currency. What was spent, up to today, counts bills
// that were paid by transfer.
type Year struct {
	Year int
	Base string
	// Ahead is the first month that has not begun, counted from 0; 12 when all have.
	Ahead   int
	Budgets []YearLine
	// Months are the totals of the spending budgets that have figures.
	Months         [12]Month
	Planned, Spent money.Money
	// Rest is what Planned has more than the plans of the Months together, because each of those is rounded. It is
	// negative when they have more.
	Rest money.Money
	// LeftOut names the budgets without figures, which are not in the totals.
	LeftOut []string
	// Missing are the currencies without an exchange rate in bills and goals ahead.
	Missing []string
}

// YearLine is one budget over a year. Planned is exact, see Year.Rest.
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
	Planned, Spent, Expected, PoolCovered money.Money
	Over                                  bool
	// By is how much more was spent than planned; zero when it is not over.
	By money.Money
}
