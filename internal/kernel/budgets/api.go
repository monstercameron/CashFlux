// SPDX-License-Identifier: MIT

// Package budgets holds the business logic of budgets, their periods, rollover and funding.
//
// api.go holds the interface and the types of its commands, views.go those of what a page shows.
// page.go works out the budgets of a view, totals.go everything around them, why.go one budget's
// story and the year. forms.go turns what a form holds into a
// record and back, service.go saves single budgets, amounts.go changes amounts, covers.go moves
// money between budgets, savings.go holds the household's side of the plan, leftover.go moves what a
// month left over to a goal. choices.go says what a form offers, closing.go what a month end asks and
// what a change to all amounts would do, rules.go how the household budgets, and proposal.go works out a plan.
package budgets

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// EverydayID is the id that every page and every address uses for the everyday amount of the flex method.
const EverydayID = budgeting.EverydayID

// API is everything a page can do with budgets.
//
// A day picks a period: each budget's own week, month or year that contains it. The zero time
// means today.
type API interface {
	// Page returns everything the page shows for a stretch of time.
	Page(ctx context.Context, view View) (Page, error)
	// Why explains how a budget came to where it is.
	Why(ctx context.Context, id string, day time.Time) (Why, error)
	// Year returns twelve months of the budgets of a member, or of everyone.
	Year(ctx context.Context, year int, memberID string) (Year, error)
	// Forms returns every budget as its form shows it, with the amounts of the period of day.
	Forms(ctx context.Context, day time.Time) ([]Form, error)
	// Form returns one budget the same way.
	Form(ctx context.Context, id string, day time.Time) (Form, error)

	// Choices returns what the form for a budget offers.
	Choices(ctx context.Context) (Choices, error)
	// Usual returns what is spent in a period as a rule, without spikes; nil when that is not known.
	Usual(ctx context.Context, ask UsualAsk) (*money.Money, error)

	// Add creates a budget, and its category when the draft names a new one.
	Add(ctx context.Context, draft Draft) (Added, error)
	// Edit replaces a budget's details. A changed amount counts from the draft's day on; earlier
	// periods keep theirs and amounts planned for later periods are replaced.
	Edit(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// Remove ends a budget with last month when past months still count it, or deletes it when
	// no month is over yet. Transactions stay.
	Remove(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error)
	// RemoveWithHistory deletes a budget together with its past months. Transactions stay.
	RemoveWithHistory(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error)

	// Proposal works out a plan for a month. Its Plan is ready for SavePlan.
	Proposal(ctx context.Context, ask PlanAsk) (Proposal, error)
	// SavePlan creates and changes several budgets at once, all or none: a plan for next month,
	// budgets built from past spending, a starter plan.
	SavePlan(ctx context.Context, plan Plan) (kernel.Receipt, error)
	// StartNow moves budgets whose start date lies after Day so they begin in Day's period instead.
	// It changes nothing when no budget starts later, all in one commit that can be undone.
	StartNow(ctx context.Context, day time.Time) (kernel.Receipt, error)
	// AdjustPreview returns what AdjustAll would do.
	AdjustPreview(ctx context.Context, adjustment Adjustment) (AdjustPreview, error)
	// AdjustAll changes every budget of a member by a percentage.
	AdjustAll(ctx context.Context, adjustment Adjustment) (Adjusted, error)
	// Raise gives a budget more money that does not come from another budget.
	Raise(ctx context.Context, raise Raise) (kernel.Receipt, error)
	// Release lowers a period's amount to what is already spent.
	Release(ctx context.Context, id string, stamp kernel.Stamp, day time.Time) (kernel.Receipt, error)
	// CopyRaises repeats the raises of some budgets, those of the last period that ended in the month of a day, in the
	// period after it. One that already has a raise there keeps it.
	CopyRaises(ctx context.Context, day time.Time, ids []string) (kernel.Receipt, error)

	// CoverOffer works out where the money for budgets that need some could come from. Its moves are
	// ready for Cover.
	CoverOffer(ctx context.Context, ask CoverAsk) (CoverOffer, error)
	// Cover moves money between budgets, or from a budget's own next period. All moves happen or
	// none does.
	Cover(ctx context.Context, cover Cover) (kernel.Receipt, error)
	// ApplyStandingCovers does the covers that repeat every period and have not been done in the
	// current one. One that cannot be done is reported as a notice and tried again next time. One
	// that somebody undid is not done again by itself in that period. Cover still moves money.
	ApplyStandingCovers(ctx context.Context) (kernel.Receipt, error)
	// StopStandingCover ends a cover that repeats every period. Money already moved stays.
	StopStandingCover(ctx context.Context, id string) (kernel.Receipt, error)

	// PauseTarget stops asking for a budget's target for one month, or resumes it.
	PauseTarget(ctx context.Context, id string, paused bool) (kernel.Receipt, error)
	// StartCarryOver sets the first period from which a budget carries money over.
	StartCarryOver(ctx context.Context, id string, day time.Time) (kernel.Receipt, error)

	// Closing returns what there is to decide at the end of the month of day.
	Closing(ctx context.Context, day time.Time, memberID string) (Closing, error)
	// Leftover returns what the month that ended last left in the budgets of a member, or of
	// everyone, and where the household wants it to go.
	Leftover(ctx context.Context, memberID string) (Leftover, error)
	// SetLeftoverRule says which budgets give their leftover to which goal.
	SetLeftoverRule(ctx context.Context, rule LeftoverRule) (kernel.Receipt, error)
	// MoveLeftover sets the leftover aside for the goal, once per month and budget.
	MoveLeftover(ctx context.Context, move MoveLeftover) (kernel.Receipt, error)
	// SkipLeftover stops offering a month's leftover to a member.
	SkipLeftover(ctx context.Context, memberID string, month time.Time) (kernel.Receipt, error)

	// Rules returns how the household budgets.
	Rules(ctx context.Context) (Rules, error)
	// SetIncome changes what income a plan counts on.
	SetIncome(ctx context.Context, income Income) (kernel.Receipt, error)
	// RemoveIncome takes out the monthly amount that was typed for FixedIncome, also when the plan
	// counts on something else and only keeps it. A plan that counted on it counts on all income of the
	// last month from then on. Without such an amount nothing changes.
	RemoveIncome(ctx context.Context) (kernel.Receipt, error)
	// SetPoolLeftover says whether what a month left is added to the income of the next one.
	SetPoolLeftover(ctx context.Context, on bool) (kernel.Receipt, error)
	// SetMethod changes the household's budgeting method.
	SetMethod(ctx context.Context, method Method) (kernel.Receipt, error)
	// SetFlexAmount sets what the flex method allows a month for everyday spending. Months before the
	// one of Day keep what they had.
	SetFlexAmount(ctx context.Context, amount FlexAmount) (kernel.Receipt, error)
	// Classes returns how the flex method treats each spending category.
	Classes(ctx context.Context) ([]CategoryClass, error)
	// Classify sorts categories for the flex method.
	Classify(ctx context.Context, classes map[string]Class) (kernel.Receipt, error)
	// SetMonthlySavings sets what the household plans to put into an account each month.
	SetMonthlySavings(ctx context.Context, accountID string, amount money.Money) (kernel.Receipt, error)
	// SpreadSavings divides an amount equally over accounts, on top of what they already get.
	SpreadSavings(ctx context.Context, spread Spread) (kernel.Receipt, error)
	// MatchGoal sets a goal's planned monthly contribution to what its account gets.
	MatchGoal(ctx context.Context, goalID string, amount money.Money) (kernel.Receipt, error)
}

// Period is how long a budget runs before it starts again.
type Period string

// The periods a budget can have.
const (
	Weekly        Period = "weekly"
	EveryTwoWeeks Period = "biweekly"
	TwiceAMonth   Period = "semimonthly"
	Monthly       Period = "monthly"
	Quarterly     Period = "quarterly"
	Yearly        Period = "yearly"
)

// Method is a way of budgeting. A budget without one follows the household's.
type Method string

// The budgeting methods. Flex is a choice for the household only.
const (
	Simple    Method = "simple"
	ZeroBased Method = "zero-based"
	Envelope  Method = "envelope"
	Flex      Method = "flex"
)

// RolloverMode controls what a budget does with unused money at the end of a period.
type RolloverMode string

// The rollover modes a budget can have. RolloverInherit keeps legacy or Envelope behavior.
const (
	RolloverInherit  RolloverMode = ""
	RolloverReset    RolloverMode = "reset"
	RolloverCategory RolloverMode = "category"
	RolloverPool     RolloverMode = "pool"
)

// Class says how the flex method treats a category.
type Class string

// The classes a category can have.
const (
	Flexible   Class = "flex"
	Fixed      Class = "fixed"
	NonMonthly Class = "non-monthly"
)

// TargetKind is what a budget works towards besides its amount.
type TargetKind string

// The kinds of target.
const (
	NoTarget TargetKind = ""
	RefillTo TargetKind = "refill-up-to"
	SetAside TargetKind = "set-aside"
	ByDate   TargetKind = "by-date"
)

// Shared is the owner of a budget that belongs to the whole household.
const Shared = "group"

// Draft is a budget as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	// Name may be left empty: the budget is then called like its main category.
	Name string
	// FormulaName is what formulas call the budget. Empty means that they use Name.
	FormulaName string
	// OwnerID is a member's id or Shared.
	OwnerID string
	// CategoryIDs are the ids of what the budget counts, the main one first.
	CategoryIDs []string
	// NewCategory names a main category to create with the budget. An existing spending category
	// with that name is used instead. Edit ignores it.
	NewCategory string
	Tags        []string
	Period      Period
	// Amount applies from the period of Day on. Its currency cannot change later.
	Amount money.Money
	Day    time.Time
	// Saving makes the amount something to reach instead of a limit.
	Saving bool
	Method Method
	// RolloverMode chooses what happens to unused money at period end. Empty inherits legacy
	// CarryOver or the Envelope method.
	RolloverMode RolloverMode
	// CarryOver takes what is left, or overspent, into the next period. CarryPeriods limits what
	// is left over to that many periods' amounts; zero means no limit.
	CarryOver    bool
	CarryPeriods int
	Target       Target
	Note         string
	// Custom holds the values of the household's own fields, by key.
	Custom map[string]any
}

// Target is an amount a budget works towards.
type Target struct {
	Kind   TargetKind
	Amount money.Money
	// Date and GoalID belong to ByDate. A goal decides the pace by itself.
	Date   time.Time
	GoalID string
}

// Edit is a changed budget. Stamp is the one the form was opened with.
type Edit struct {
	Draft
	Stamp kernel.Stamp
}

// Form is a budget as its form shows it.
type Form struct {
	Draft
	Stamp kernel.Stamp
	// CountsFrom is the day from which another amount would count. It is Day, or later when the week with it
	// began in the month before, which keeps its figures.
	CountsFrom time.Time
	// CarriesFrom is the first day from which the budget takes money over; zero when it does not, or when
	// nobody said since when.
	CarriesFrom time.Time
	// PausedUntil is when a paused target resumes; zero when it is not paused.
	PausedUntil time.Time
	// StandingCover reports that other budgets give money to this one every period.
	StandingCover bool
}

// FlexAmount is an amount a month for everyday spending. Zero clears it.
type FlexAmount struct {
	// Day is any day of the month from which it counts. A zero day means today.
	Day    time.Time
	Amount money.Money
	// ForGood makes it the usual amount from that month on, otherwise it is for that month only. A later
	// month with an amount of its own keeps that.
	ForGood bool
}

// Added is the outcome of adding a budget.
type Added struct {
	kernel.Receipt
	// Category is the name of the category that was created, if any.
	Category string
}

// Plan is a set of changes that belong together. Every amount counts from the period of Day on.
type Plan struct {
	Day time.Time
	// New budgets take their day from the plan. Their formula names need not be unique.
	New     []Draft
	Changes []Change
	// Needs records category need/want marks changed while planning the month.
	Needs []NeedChange
}

// NeedChange updates whether a spending category is a need or a want in a 50/30/20 plan.
type NeedChange struct {
	CategoryID string
	Stamp      kernel.Stamp
	Part       PlanPart
}

// Change is a new amount for a budget, which may be zero for a period without money.
type Change struct {
	ID     string
	Stamp  kernel.Stamp
	Amount money.Money
	// AlsoCountIDs are ids of categories the budget will count as well. With them, and without any amount, the
	// budget keeps the amounts it has.
	AlsoCountIDs []string
}

// Adjustment is a percentage change to every budget.
type Adjustment struct {
	Day time.Time
	// MemberID limits it to one member's budgets and the shared ones.
	MemberID string
	// Hundredths of a percent: -1000 lowers by 10%.
	Hundredths int
	// ForGood changes the amounts from now on, otherwise only those of this period.
	ForGood bool
	// Stamps are those of the budgets the person was shown, by id. Any other budget that would
	// change, and any that changed since, is a conflict.
	Stamps map[string]kernel.Stamp
}

// Adjusted is the outcome of AdjustAll.
type Adjusted struct {
	kernel.Receipt
	Budgets int
}

// Raise is more money for one budget.
type Raise struct {
	ID     string
	Stamp  kernel.Stamp
	Day    time.Time
	Amount money.Money
	// ForGood raises every period from this one on.
	ForGood bool
}

// Cover is a set of moves between budgets in the period of Day.
type Cover struct {
	Day   time.Time
	Moves []Move
	// ForGood changes the amounts of every period from this one on.
	ForGood bool
	// PoolStamps guards shared overflow-pool draws by currency ledger stamp.
	PoolStamps map[string]kernel.Stamp
}

// Move brings money into a budget.
type Move struct {
	ToID  string
	Stamp kernel.Stamp
	// From is what each budget gives, by id. Bills it still has to pay are kept back.
	From map[string]money.Money
	// FromPool takes the money from the shared overflow pool in the budget's currency.
	FromPool money.Money
	// FromNext takes the money from the budget's own next period instead.
	FromNext money.Money
}

// CoverAsk says which budgets need money in the period of Day, and where from.
type CoverAsk struct {
	Day time.Time
	// MemberID limits the budgets to one member's and the shared ones.
	MemberID string
	// To is what each budget needs, by id. An amount without a currency means what it is over or
	// short for its bills. Nil means every budget that is over.
	To map[string]money.Money
	// FromIDs are the ids of the budgets to take from. Nil lets the kernel choose: as few as
	// possible, those with the most to spare first, and none that needs a look itself.
	FromIDs []string
	// FromNext takes the money from each budget's own next period instead.
	FromNext bool
	// UsePool draws from the shared overflow pool first before taking from other budgets.
	UsePool bool
	// PoolOnly draws only from the shared overflow pool without proposing donor moves.
	PoolOnly bool
}

// OverflowPoolDrawSummary summarizes proposed draws from one currency's overflow pool.
type OverflowPoolDrawSummary struct {
	Currency                    string
	Drawn, Available, Remaining money.Money
}

// CoverOffer is a proposal for a cover. Total is what the moves bring and Short what is still
// missing, both in the currency of the budgets when they share one, otherwise in the household's.
type CoverOffer struct {
	// Sources are the budgets that have something, those with the most to spare first.
	Sources      []Source
	Moves        []Move
	Total, Short kernel.Total
	// Lacking is what the budgets miss after the moves: of what was asked for, and never less than what
	// they stay over or short for their bills.
	Lacking kernel.Total
	// Pool lists the household's shared overflow pool state per currency, PoolStamps holds each
	// currency ledger stamp, PoolUsed totals what the proposed moves draw from the pool, and
	// PoolDraws gives the exact per-currency drawn, available, and remaining breakdown.
	Pool       []OverflowPoolCurrency
	PoolStamps map[string]kernel.Stamp
	PoolUsed   kernel.Total
	PoolDraws  []OverflowPoolDrawSummary
	// NextGives reports whether FromNext can be asked for: not when a budget keeps what it has left or misses, nor
	// while the income of a month gets what the one before left, because the next period then has it anyway.
	NextGives bool
}

// Source is a budget that can give money. Those chosen share the amount by what they have to spare.
type Source struct {
	ID, Name string
	Chosen   bool
	// Free is the most it can give, and Kept what it holds back for its bills. After is what it has left once it gave,
	// with what it keeps for its bills, as Page says it. That is more than Free less Gives when it keeps something for
	// bills, or the smallest unit without which it would have no limit.
	Free, Kept, Gives, After money.Money
}

// KeepsLast reports whether it gives all it can and has the smallest unit left, only because a budget needs a limit.
func (s Source) KeepsLast() bool {
	return s.Gives.IsPositive() && s.Gives == s.Free && s.Kept.IsZero() && s.After.Amount == 1
}

// Spread is an amount in the base currency for several savings accounts.
type Spread struct {
	Amount money.Money
	// Accounts are the accounts with what each gets now, as shown to the person.
	Accounts []MonthlySavings
}

// MonthlySavings is what an account gets each month.
type MonthlySavings struct {
	AccountID string
	Amount    money.Money
}

// LeftoverRule says what happens with money that budgets have left at the end of a month.
type LeftoverRule struct {
	On        bool
	BudgetIDs []string
	GoalID    string
}

// Leftover is what a month left in the budgets.
type Leftover struct {
	Rule LeftoverRule
	// Month is the first day of the month that ended last.
	Month time.Time
	// Due reports that there is something to move and that it has not been moved or skipped. There is
	// nothing for a month that the records do not have from its first day on.
	Due bool
	// Found is what the budgets of the rule have left together, but not more than Closing.Goes: what
	// another budget is over is gone. Amount is the part that can be set aside; it is less
	// when the goal's account does not hold enough, and zero when the goal can take nothing.
	Found, Amount money.Money
	// CarriedAsPool reports that the household already adds leftover to the next month's income.
	CarriedAsPool bool
	// Incomplete reports that the records do not cover Month from its first day on, so what is left
	// of the month is not known. When RecordsFrom is non-zero, it is the first day recorded.
	// RecordsInMonth reports that RecordsFrom falls within Month itself.
	Incomplete     bool
	RecordsFrom    time.Time
	RecordsInMonth bool
	// Moved reports that the leftover of Month was already moved to a goal.
	Moved *LeftoverMoved
	// Skipped reports that the user chose to leave the leftover of Month where it is.
	Skipped bool
	// Budgets and Goals are the choices for the rule. A budget's Amount is what it has left by itself.
	Budgets []LeftoverBudget
	Goals   []Choice
}

// LeftoverMoved names the goal and amount when a month's leftover was already moved.
type LeftoverMoved struct {
	GoalID, GoalName string
	Amount           money.Money
}

// LeftoverBudget is a budget that may give its leftover.
type LeftoverBudget struct {
	ID, Name string
	Amount   money.Money
	// Excluded says why it cannot take part: one of the Excluded codes, or empty.
	Excluded string
}

// Choice is something that can be picked by name.
type Choice struct{ ID, Name string }

// MoveLeftover is the leftover as the person was shown it.
type MoveLeftover struct {
	MemberID string
	Month    time.Time
	Amount   money.Money
}

// Why a budget's leftover cannot be moved.
const (
	ExcludedSaving    = "budgets.notice.leftoverSaving"
	ExcludedCarryOver = "budgets.notice.leftoverCarryOver"
	ExcludedPeriod    = "budgets.notice.leftoverPeriod"
	ExcludedEnvelope  = "budgets.notice.leftoverEnvelope"
	ExcludedPool      = "budgets.notice.leftoverPool"
)

// The problems commands report.
const (
	ProblemName           = "budgets.problem.name"
	ProblemOwner          = "budgets.problem.owner"
	ProblemCounts         = "budgets.problem.counts"
	ProblemCategory       = "budgets.problem.category"
	ProblemIncomeCategory = "budgets.problem.incomeCategory"
	ProblemDuplicate      = "budgets.problem.duplicate"
	ProblemStartsLater    = "budgets.problem.startsLater"
	ProblemNotBegun       = "budgets.problem.notBegun"
	ProblemFormulaName    = "budgets.problem.formulaName"
	ProblemPeriod         = "budgets.problem.period"
	ProblemMethod         = "budgets.problem.method"
	ProblemClass          = "budgets.problem.class"
	ProblemAmount         = "budgets.problem.amount"
	ProblemAmountOrZero   = "budgets.problem.amountOrZero"
	ProblemTooLarge       = "budgets.problem.tooLarge"
	ProblemTooSmall       = "budgets.problem.tooSmall"
	ProblemCurrency       = "budgets.problem.currency"
	ProblemCarryPeriods   = "budgets.problem.carryPeriods"
	ProblemRolloverMode   = "budgets.problem.rolloverMode"
	ProblemPoolShort      = "budgets.problem.poolShort"
	ProblemPoolPermanent  = "budgets.problem.poolPermanent"
	ProblemPoolIncomplete = "budgets.problem.poolIncomplete"
	ProblemPoolUsed       = "budgets.problem.poolUsed"
	ProblemTarget         = "budgets.problem.target"
	ProblemTargetAmount   = "budgets.problem.targetAmount"
	ProblemTargetDate     = "budgets.problem.targetDate"
	ProblemGoal           = "budgets.problem.goal"
	ProblemCustom         = "budgets.problem.custom"
	ProblemPercent        = "budgets.problem.percent"
	ProblemNothingLeft    = "budgets.problem.nothingLeft"
	ProblemSource         = "budgets.problem.source"
	ProblemSourceShort    = "budgets.problem.sourceShort"
	ProblemNextShort      = "budgets.problem.nextShort"
	ProblemFromNext       = "budgets.problem.fromNext"
	ProblemUnavailable    = "budgets.problem.unavailable"
	ProblemRate           = "budgets.problem.rate"
	ProblemNoRoom         = "budgets.problem.noRoom"
	ProblemLeftoverRate   = "budgets.problem.leftoverRate"
	ProblemIncome         = "budgets.problem.income"
	ProblemMonths         = "budgets.problem.months"
	ProblemFutureDay      = "budgets.problem.futureDay"
)

// The notices commands give.
const (
	// NoticeStandingCover names a budget whose repeating cover could not be done.
	NoticeStandingCover = "budgets.notice.standingCover"
	// NoticeLeftOut names an account that got nothing for want of an exchange rate.
	NoticeLeftOut = "budgets.notice.leftOut"
	// NoticeTooSmall names an account that got nothing because its share was smaller than its currency's smallest unit.
	NoticeTooSmall = "budgets.notice.tooSmall"
)
