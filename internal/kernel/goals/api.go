// SPDX-License-Identifier: MIT

// Package goals holds what a household saves for: how much each goal has and where that money is,
// what every goal needs this month, and whether it will be reached in time.
//
// The words below mean the same in every type of the package.
//
// Set aside. Money of a goal is set aside in an account of the household, where it is then no longer
// free, or it is not tied to an account. What older versions called "saved" is not tied to an
// account until the person says where it is. Nothing else adds to a goal: no contribution without an
// account is made up, and nothing is credited by the calendar (#585).
//
// Have. What is set aside for a goal in all places together, in the goal's currency, converted at
// today's rates and rounded once at the end. When a place has no rate, Have is unknown and the
// goal's Standing is Unknown. Missing amounts are never counted at face value or as zero.
//
// Pays off a debt. A goal whose account is a debt has what was paid off since the day it was added, worked
// out from the entries of that account, so that a payment counts once and Goals, Home and Debt payoff
// agree. Nothing is set aside for it, and it never lacks more than is owed. What the bills and the
// transfers decided on Allocate pay to the debt this month, it does not ask for again. A goal that looks
// like a debt and names none asks: see Row.Asks (#734).
//
// Active. A goal that is about money and is not finished, reached or paused. Reached means that Have
// is at least the target. Paused means that the day it starts again on is later than today.
//
// Free. What an account can still give goals: its balance from the transactions up to and including
// today, less everything set aside there for any goal of anybody, less what the household's one list
// of dues takes out of it from now until the last day of this month, both included, with what is
// overdue, less the transfers that were decided on Allocate and are still to be made. A transfer that
// pays a debt and the bill for the same debt count once. Income that is still to come does not count.
// It is never below zero. Accounts that can hold money for goals are checking, debit, savings and cash
// accounts that are in use. What is free in the household, or for one member, is what Home says can be
// spent there, before the goals get their part. Bills that name no account count there, so it can be less than the accounts
// together.
//
// The month's part. With an amount a month of its own a goal gets that. Otherwise, with a day, it is
// the least amount that, set aside in every month left, brings what it had at the start of the month to
// the target: what was missing divided by the months, rounded up to the smallest unit, and less when
// the goal names a growth. This month counts, and every later month whose first day comes before the
// goal's day. A day in this month or before it leaves one month. Never more than what was missing. The
// month in which a goal is reached is worked out from the same months and the same growth, so a goal
// that gets its part every month is reached before its day. A goal with neither has no part.
// What is still to be set aside this month is the part, less what was set aside since the first of the
// month, plus what was taken out since, and never below zero. Money that a purchase spent does not change
// it before next month. Home and Budgets read it from the same function.
//
// Left in a month. What the household keeps in its usual month, as on Planning, Home and Net worth, less
// what bills paid to debts in it. It is given out to the active goals in their order, each up to its part.
// A goal that pays off a debt has what the bills for it bring already, and asks only for the rest of its
// part. Without a usual month nothing is judged.
//
// The order of goals is the one a person saved. Goals without a place in it follow, by the priority
// older versions kept, then by day, those without a day last, then by name.
//
// Money of the household is in its main currency. A sum over several currencies is a kernel.Total
// and names the currencies it leaves out. Days are midnight UTC and included. Every member can read
// everything here; every command needs kernel.EditRecords.
package goals

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with goals. Commands fail with kernel.ErrNotFound when a goal, an
// account or an entry they name is gone. Sending one that has an ID again changes nothing.
type API interface {
	// Page returns the goals of a view.
	Page(ctx context.Context, view View) (Page, error)
	// Goal returns one goal, also a finished one.
	Goal(ctx context.Context, goalID string) (Goal, error)

	// Proposal works out what to set aside now: for each active goal what it still needs this month,
	// in the order of the goals. It never takes more from an account than is free there, and never
	// more than a goal lacks, unless the person typed the amount.
	Proposal(ctx context.Context, ask ProposalAsk) (Proposal, error)
	// SetAsideAll sets aside everything in a plan, or nothing. It fails with kernel.ErrConflict when
	// a goal, an account or the round-ups in it changed since the proposal.
	SetAsideAll(ctx context.Context, plan Plan) (kernel.Receipt, error)
	// SetAside sets money aside for one goal. With FromID it books a transfer first, in the same
	// commit, which moves money between accounts and leaves net worth as it is.
	SetAside(ctx context.Context, aside SetAside) (Aside, error)
	// PreviewSetAside returns the balances of the two accounts before and after a transfer, the one
	// that gives first. Nil without FromID, while a field is empty, or without an exchange rate.
	PreviewSetAside(ctx context.Context, aside SetAside) ([]AccountAfter, error)
	// TakeOut makes money of a goal free again. No transaction is booked.
	TakeOut(ctx context.Context, out TakeOut) (kernel.Receipt, error)
	// Locate says in which account money is that was not tied to one. The goal keeps what it has.
	Locate(ctx context.Context, where Locate) (kernel.Receipt, error)
	// TakeBack takes back one entry of a goal, with the transfer that was booked for it. It is
	// refused with ProblemUsed when less than the entry is still set aside in that place.
	TakeBack(ctx context.Context, goalID, entryID string) (kernel.Receipt, error)

	// Choices returns what the form for a goal offers.
	Choices(ctx context.Context) (Choices, error)
	// Outcome works out what a change would do, without making it.
	Outcome(ctx context.Context, ask OutcomeAsk) (Outcome, error)
	// Trial works out what each amount a month would do for one active goal, and for the others that
	// share what is left in a month with it. Nothing is saved.
	Trial(ctx context.Context, goalID string) (Trial, error)
	// Add creates a goal. It has nothing set aside yet, and comes last in the order.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Edit replaces what the form shows. What is set aside, the order and the photo stay. The goal of
	// a bill is refused with ProblemBill.
	Edit(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// Remove deletes a goal and frees its money. Transactions, to-dos and budgets stay and no longer
	// name it. The goal of a bill is refused with ProblemBill.
	Remove(ctx context.Context, goalID string) (Freed, error)

	// AnswerDebt answers Row.Asks: whether a goal is there to pay off a debt. With yes the goal has from
	// then on what is paid off, and what was set aside for it is free again, because the debt is paid from
	// it and not the goal. That is one step to undo. No is remembered, and the pair is not asked about
	// again. It is refused with ProblemNoDebt for an account that is no debt, and with ProblemDebtTaken
	// when another goal pays it off.
	AnswerDebt(ctx context.Context, goalID, accountID string, yes bool) (Freed, error)

	// SetPlan sets what a goal gets each month, in its currency. Nil goes back to what its day asks
	// for. Refused for the goal of a bill, and for one that is not about money.
	SetPlan(ctx context.Context, goalID string, monthly *money.Money) (kernel.Receipt, error)
	// SetDay moves the day of a goal, to today or later. The zero time takes the day away. The goal
	// of a bill is refused with ProblemBill.
	SetDay(ctx context.Context, goalID string, day time.Time) (kernel.Receipt, error)
	// Pause lets a goal wait until a day after today, the first on which it asks for money again.
	Pause(ctx context.Context, goalID string, until time.Time) (kernel.Receipt, error)
	// Resume ends a pause today.
	Resume(ctx context.Context, goalID string) (kernel.Receipt, error)
	// Finish puts a goal away, reached or not, and frees its money.
	Finish(ctx context.Context, goalID string) (Freed, error)
	// Reopen brings a finished goal back. Money that became free is not set aside again.
	Reopen(ctx context.Context, goalID string) (kernel.Receipt, error)
	// SetDone marks a goal that is measured Once as done or not.
	SetDone(ctx context.Context, goalID string, done bool) (kernel.Receipt, error)
	// CheckIn records a check-in today for a goal measured by Checks. A second one on the same day
	// changes nothing.
	CheckIn(ctx context.Context, goalID string) (kernel.Receipt, error)
	// AddPhoto keeps a picture in Files and shows it with a goal, in place of the one before, which stays
	// in Files. One Undo takes both back. The same FileID twice changes nothing the second time. It
	// refuses with ProblemPhoto, ProblemPhotoLarge or ProblemPhotoNoRoom.
	AddPhoto(ctx context.Context, goalID string, photo Photo) (kernel.Receipt, error)
	// SetPhoto shows a picture that is in Files already. An empty id takes the photo off; the file itself
	// stays. Another picture starts without words. It refuses with ProblemPhoto or ProblemPhotoLarge.
	SetPhoto(ctx context.Context, goalID, fileID string) (kernel.Receipt, error)
	// SetPhotoText says what is in the photo, or takes the words off when they are empty.
	SetPhotoText(ctx context.Context, goalID, text string) (kernel.Receipt, error)

	// Order returns the active goals in an order with what each means for the others. Nil is the
	// order of today. Ids that are not active goals are left out, active goals that are not named
	// follow in the order of today.
	Order(ctx context.Context, goalIDs []string) ([]Ordered, error)
	// SetOrder saves an order. Goals that are not named follow in the order they had.
	SetOrder(ctx context.Context, goalIDs []string) (kernel.Receipt, error)

	// RoundUps returns the rule for rounding up and what came together.
	RoundUps(ctx context.Context) (RoundUps, error)
	// SetRoundUps changes the rule. Turning it on starts with the purchases of today. Turning it off
	// drops what came together.
	SetRoundUps(ctx context.Context, rule RoundUpRule) (kernel.Receipt, error)
}

// Household is the member id of a View for the goals that belong to nobody in particular.
const Household = "none"

// Shared is the owner of a goal that belongs to the whole household.
const Shared = "group"

// ProposalAsk is what the person changed in a proposal.
type ProposalAsk struct {
	// ID comes from kernel.NewID when the drawer opens and becomes the id of the plan.
	ID string
	// MemberID is that of View.
	MemberID string
	// Amounts are the ones that were typed, by goal and in the currency of the row. Nil is an empty
	// field and sets nothing aside. A typed amount stays as it is; what is left goes to the others.
	Amounts map[string]*money.Money
	// WithoutRoundUps leaves the round-ups where they are.
	WithoutRoundUps bool
}

// ProposalCase says which sentence stands above a proposal. The first that applies counts.
type ProposalCase string

// The cases of a proposal.
const (
	// ProposalNoAccount means that no account can hold money for goals.
	ProposalNoAccount ProposalCase = "noAccount"
	// ProposalNothing means that no goal needs anything more this month, or only for a debt, for which
	// nothing is set aside.
	ProposalNothing ProposalCase = "nothing"
	// ProposalNoneFree means that nothing is free.
	ProposalNoneFree ProposalCase = "noneFree"
	// ProposalLacking means that at least one goal gets less than it needs.
	ProposalLacking ProposalCase = "lacking"
	// ProposalFree means that there is enough.
	ProposalFree ProposalCase = "free"
)

// Proposal is what could be set aside now.
type Proposal struct {
	Case ProposalCase
	// Free is what is free for the members asked for, as on Home, Lacking what the goals need beyond it, and Total
	// what the plan sets aside, round-ups included.
	Free, Lacking, Total kernel.Total
	// Debts is the part of what the goals need that goes to a debt, as in Opening.Debts. Lacking counts it
	// too, and Total never does.
	Debts kernel.Total
	// Rows are the active goals of the view in their order.
	Rows []Proposed
	// RoundUp is what came together, or nil when there is nothing or it is not free.
	RoundUp *RoundUp
	// Plan is ready for SetAsideAll. Problems says why it would be refused, with the goal's id as the
	// field.
	Plan     Plan
	Problems []kernel.Problem
}

// Proposed is one goal in a proposal, with one account: its usual one, else the one that has most of
// it, else the one with most free.
type Proposed struct {
	GoalID, Goal       string
	AccountID, Account string
	// Currency is the one of the account, and of Amount.
	Currency string
	// Amount is nil when nothing is proposed or the field was emptied.
	Amount *money.Money
	// ToGo is what the goal lacks in all, in its own currency.
	ToGo *money.Money
	// Less reports that it gets less than it needs this month, because nothing more is free there.
	// Never for an amount that was typed.
	Less bool
	// Pays is the debt it pays off. Nothing is set aside for it: it grows when the debt is paid. Asks is
	// the debt it looks like. Nothing is proposed before somebody has said whether it is that one. Both
	// have a row without an account, and are nil for other goals.
	Pays, Asks *Debt
}

// Plan is what SetAsideAll does. A page hands it back as it is.
type Plan struct {
	// ID names the plan. The ids of its entries come from it and the goals' ids.
	ID    string
	Parts []PlanPart
	// RoundUp is what came together, or nil when it stays where it is.
	RoundUp *money.Money
	// Stamps are those of the goals and accounts it counts on, by id.
	Stamps map[string]kernel.Stamp
}

// PlanPart is an amount for one goal in one account, in the account's currency.
type PlanPart struct {
	GoalID, AccountID string
	Amount            money.Money
}

// SetAside is money for one goal.
type SetAside struct {
	// ID comes from kernel.NewID when the form opens.
	ID, GoalID string
	// AccountID is where the money is, one of Goal.Holders. Empty means that it is not in CashFlux.
	AccountID string
	// Amount is in the currency of that account, or without one in the goal's. It may be more than
	// the goal lacks and more than is free after bills, but with ProblemTooMuch never more than the
	// account holds beyond what is set aside there, after the transfer.
	Amount *money.Money
	// FromID is an account the money is still in. What leaves it is worked out at today's rate, and
	// may not be more than it holds beyond what is set aside there.
	FromID string
	// Day is today or before.
	Day time.Time
}

// Aside is the outcome of SetAside.
type Aside struct {
	kernel.Receipt
	// Reached reports that this reached the goal.
	Reached bool
}

// AccountAfter is an account before and after a transfer.
type AccountAfter struct {
	Name          string
	Before, After money.Money
}

// TakeOut is money a goal gives up.
type TakeOut struct {
	ID, GoalID string
	// AccountID is one of Goal.Places; empty is what is not tied to an account.
	AccountID string
	// Amount is in the currency of that place, and not more than the goal has there.
	Amount *money.Money
}

// Locate ties money of a goal to an account.
type Locate struct {
	ID, GoalID, AccountID string
	// Amount is in the goal's currency, and not more than Goal.Loose. The account has to hold as
	// much beyond what is set aside there.
	Amount *money.Money
}

// Freed is the outcome of putting a goal away.
type Freed struct {
	kernel.Receipt
	// Amount is what is free again in accounts, or nil when nothing was set aside in one.
	Amount *kernel.Total
}

// Rhythm is how often a check-in is due.
type Rhythm string

// The rhythms of check-ins.
const (
	Weekly        Rhythm = "weekly"
	EveryTwoWeeks Rhythm = "biweekly"
	Monthly       Rhythm = "monthly"
	Quarterly     Rhythm = "quarterly"
	Yearly        Rhythm = "yearly"
)

// Draft is a goal as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID      string
	Name    string
	Measure Measure
	// Currency is that of the amounts. It cannot change later.
	Currency string
	// Target and Monthly belong to Money. A nil Monthly means what the day asks for.
	Target, Monthly *money.Money
	// Count and Rhythm belong to Checks.
	Count  *int
	Rhythm Rhythm
	// Day is the last day it can be reached in time. Zero is a goal without one.
	Day time.Time
	// AccountID is where its money usually goes, or a debt it pays off, or empty.
	AccountID string
	// OwnerID is a member's id or Shared.
	OwnerID string
	// Growth is what the money earns a year, in hundredths of a percent. Nil counts none.
	Growth *int
	// CategoryID is a spending category whose purchases are paid with the money of the goal, as for
	// car repairs. The goal then asks for that money again. Empty is none.
	CategoryID string
	Note       string
	// Custom holds the values of the household's own fields, by key.
	Custom map[string]any
	// Idea is the idea the goal began with. Only IdeaEmergency is kept, to go on offering Basics.
	Idea IdeaKind
}

// Edit is a changed goal. Stamp is the one the form was opened with.
type Edit struct {
	Draft
	Stamp kernel.Stamp
}

// Form is a goal as its form shows it.
type Form struct {
	Draft
	Stamp kernel.Stamp
}

// Choices is what the form for a goal offers.
type Choices struct {
	Today time.Time
	// Currency is the household's, for a new goal. Currencies are that one and those with a rate.
	Currency   string
	Currencies []string
	// Members, Accounts and Categories are by name. Accounts are those that can hold money for
	// goals; Categories are for spending, a subcategory named with its parent.
	Members, Accounts, Categories []Choice
	// Debts are the debts that a goal about money can pay off, by name. No other goal does.
	Debts  []Choice
	Fields []customfields.Def
	// Ideas fill in a new goal.
	Ideas []Idea
}

// IdeaKind is something many people save for. Its name is the page's to write.
type IdeaKind string

// The ideas, in the order they are offered.
const (
	IdeaEmergency IdeaKind = "emergency"
	IdeaTrip      IdeaKind = "trip"
	IdeaBill      IdeaKind = "bill"
	IdeaCar       IdeaKind = "car"
	IdeaRepairs   IdeaKind = "repairs"
	IdeaWedding   IdeaKind = "wedding"
	IdeaBaby      IdeaKind = "baby"
	IdeaHome      IdeaKind = "home"
	IdeaMoving    IdeaKind = "move"
)

// Idea is a start for a new goal.
type Idea struct {
	Kind IdeaKind
	// Day is a usual day for it, the last of a month; zero when it has none.
	Day time.Time
	// CategoryID is the household's category for it, if it has one.
	CategoryID string
}

// OutcomeAsk is a change to try. Exactly one of Draft and GoalID is set.
type OutcomeAsk struct {
	// Draft is a form as it stands, also for a goal that is there already.
	Draft *Draft
	// GoalID is an active goal, tried with an amount a month, in its currency, or with a pause.
	// Extra is an amount a month on top of what bills already pay toward a debt goal; when set,
	// Outcome adds the goal's monthly bills to Extra and returns the combined amount in Outcome.Total.
	GoalID  string
	Monthly *money.Money
	Extra   *money.Money
	// ToSave refuses the Monthly that SetPlan refuses, which is nothing a month. Without it nothing is an answer
	// like any other: the goal is never reached.
	ToSave bool
	// PausedUntil is the first day it asks for money again.
	PausedUntil time.Time
}

// OutcomeKind says which sentence stands under a trial.
type OutcomeKind string

// The kinds of outcome.
const (
	// NoOutcome means that nothing can be said yet, for example because a field is empty.
	NoOutcome OutcomeKind = ""
	// ReachedIn means that it is reached in Finish, and there is nothing to compare that with.
	ReachedIn OutcomeKind = "month"
	// Sooner and Later are by Months, compared with Before.
	Sooner OutcomeKind = "sooner"
	Later  OutcomeKind = "later"
	// Same means that it is reached in the same month as now.
	Same OutcomeKind = "same"
	// Never means that the amount does not reach the target within 100 years.
	Never OutcomeKind = "never"
)

// Outcome is what a change would do.
type Outcome struct {
	Kind OutcomeKind
	// Monthly is the part a month of a draft with a target and a day, or nil. Flat is what it would be
	// without the growth of the draft, or nil when that names none. Total is the combined monthly
	// payment tried when OutcomeAsk.Extra was set.
	Monthly, Flat, Total *money.Money
	// GrowthRisky means that a draft names growth and has a day less than three years from today. What
	// grows can also lose, and over so short a time it may not come back. The draft is as good as any.
	GrowthRisky bool
	// Finish and Before are the first days of the months it is reached in with the change and now, as
	// in Row.Finish. With TooMuch, and for a goal that would be paused, both say when it would be
	// reached if it got all of its part each month.
	Finish, Before time.Time
	// Months is how many months lie between them, never negative.
	Months int
	// TooMuch is how much more the amount is than what is left in a month after the goals before it.
	// Nil when it fits or there is no usual month.
	TooMuch *money.Money
	// Basics is there for a draft whose Idea is IdeaEmergency, when the household has a usual month.
	Basics *Basics
}

// Trial is what amounts a month would do for a goal.
type Trial struct {
	GoalID string
	// Stops go from nothing to twice what the goal needs, or to all it lacks when that is less, in
	// round steps of its currency. Today's part is one of them. There are 60 at most, and none when
	// nothing can be tried: the goal is finished, reached or paused, belongs to a bill, is not about
	// money, or has an amount without an exchange rate.
	Stops []Stop
	// Now is the index of the stop of today's part; zero for a goal without one.
	Now int
}

// Stop is one amount a month.
type Stop struct {
	Monthly money.Money
	// Outcome is what API.Outcome says about the amount.
	Outcome Outcome
	// Ends is Row.Finish of every active goal with that amount, by id. One that is never reached is
	// missing. A picture uses this for all goals; when Outcome has TooMuch, Outcome.Finish is earlier,
	// because it takes for granted that the money is found.
	Ends map[string]time.Time
	// Moved are the other active goals that would be reached in another month than with today's part,
	// in the order of the goals.
	Moved []Moved
}

// Moved is a goal that another one takes money from or leaves money to. Was and Finish are Row.Finish
// today and with the change, zero when it is never reached.
type Moved struct {
	GoalID, Goal string
	Was, Finish  time.Time
}

// Basics is what a household spends on bills and food in a usual month, and that times three and
// six, each rounded up to a whole unit, in the currency of the draft.
type Basics struct{ Month, Three, Six money.Money }

// Ordered is an active goal in an order that is tried.
type Ordered struct {
	GoalID, Goal string
	// ToGo is what it lacks, Monthly its part a month; nil when that is not known or it has none.
	ToGo, Monthly *money.Money
	// Finish is the first day of the month it is reached in when what is left in a month goes to the
	// goals in this order, each up to its part, and what one no longer needs goes to the next. Zero
	// when that is never or not known.
	Finish time.Time
	// Changed reports that Finish is another month than in the order of today, which is Was. Was is
	// zero when that was never.
	Changed bool
	Was     time.Time
}

// The problems commands report.
const (
	// ProblemName means that the name is empty.
	ProblemName = "goals.problem.name"
	// ProblemTarget means that the target is empty or not more than zero.
	ProblemTarget = "goals.problem.target"
	// ProblemMonthly means that the amount a month is not more than zero.
	ProblemMonthly = "goals.problem.monthly"
	// ProblemCurrency means that the currency is not known, or that it changed on a goal that is
	// there already.
	ProblemCurrency = "goals.problem.currency"
	// ProblemMeasure means that the measure is unknown, or that it changed while money is set aside.
	ProblemMeasure = "goals.problem.measure"
	// ProblemCount means that the number of check-ins is empty or not between 1 and 1000.
	ProblemCount = "goals.problem.count"
	// ProblemRhythm means that the rhythm is unknown.
	ProblemRhythm = "goals.problem.rhythm"
	// ProblemPast means that a day is before today where it has to be today or later.
	ProblemPast = "goals.problem.past"
	// ProblemFuture means that a day is after today where it has to be today or earlier.
	ProblemFuture = "goals.problem.future"
	// ProblemPause means that a pause does not end after today.
	ProblemPause = "goals.problem.pause"
	// ProblemOwner means that the owner is not a member.
	ProblemOwner = "goals.problem.owner"
	// ProblemGrowth means that the growth is not between 0 and 30 percent a year.
	ProblemGrowth = "goals.problem.growth"
	// ProblemCategory means that the category is not one for spending.
	ProblemCategory = "goals.problem.category"
	// ProblemCustom means that one of the household's own fields is not valid. The field is
	// "custom.<key>" and the argument its label.
	ProblemCustom = "goals.problem.custom"
	// ProblemPhoto means that a file is no picture that every browser can draw: PNG, JPEG, GIF, WebP and
	// AVIF are. ProblemPhotoLarge has the most megabytes as its argument. ProblemPhotoNoRoom means that
	// the device is full. Their field is "photo".
	ProblemPhoto       = "goals.problem.photo"
	ProblemPhotoLarge  = "goals.problem.photoLarge"
	ProblemPhotoNoRoom = "goals.problem.photoNoRoom"
	// ProblemEmpty means that the amount is empty or not more than zero.
	ProblemEmpty = "goals.problem.empty"
	// ProblemAccount means that the account cannot hold money for goals. The argument is its name.
	ProblemAccount = "goals.problem.account"
	// ProblemNoDebt means that the account is no debt. The argument is its name.
	ProblemNoDebt = "goals.problem.noDebt"
	// ProblemDebtTaken means that another goal pays the debt off. The arguments are the names of the debt
	// and of that goal.
	ProblemDebtTaken = "goals.problem.debtTaken"
	// ProblemPaysDebt means that the goal pays off a debt, so nothing is set aside for it. The arguments
	// are the names of the goal and of the debt.
	ProblemPaysDebt = "goals.problem.paysDebt"
	// ProblemFreeFirst means that money is set aside for the goal, which has to be taken out before it can
	// pay off a debt. The argument is the name of the goal.
	ProblemFreeFirst = "goals.problem.freeFirst"
	// ProblemSame means that the money would come from the account it goes to.
	ProblemSame = "goals.problem.same"
	// ProblemTooMuch means that an account does not hold that much beyond what is set aside there.
	// The arguments are its name and what it could give.
	ProblemTooMuch = "goals.problem.tooMuch"
	// ProblemTooLarge means that an amount is larger than CashFlux can hold.
	ProblemTooLarge = "goals.problem.tooLarge"
	// ProblemHasLess means that the goal has less than that in the place. The argument is what it has.
	ProblemHasLess = "goals.problem.hasLess"
	// ProblemUsed means that part of an entry is no longer set aside. The argument is what is left.
	ProblemUsed = "goals.problem.used"
	// ProblemRate means that there is no exchange rate for a currency, its argument.
	ProblemRate = "goals.problem.rate"
	// ProblemKind means that the goal is not measured in a way the command is for. The argument is
	// its name.
	ProblemKind = "goals.problem.kind"
	// ProblemFinished means that the goal is finished. The argument is its name.
	ProblemFinished = "goals.problem.finished"
	// ProblemBill means that a recurring payment made the goal, so it changes there. The argument is
	// its name.
	ProblemBill = "goals.problem.bill"
	// ProblemRoundUpGoal means that rounding up is on without an active goal to round up for.
	ProblemRoundUpGoal = "goals.problem.roundUpGoal"
	// ProblemRoundUpTwice means that a workflow already moves the round-ups of the month (#519).
	ProblemRoundUpTwice = rounding.ProblemInWorkflows
	// RuleOnePayer means that two goals would pay off one debt, so that a payment counts for both. The
	// arguments are the names of the goals and of the debt.
	RuleOnePayer = "goals.rule.onePayer"
	// RuleRoundUpOnce means that rounding up would be on here and in a workflow.
	RuleRoundUpOnce = rounding.RuleOnce
)
