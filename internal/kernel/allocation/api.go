// SPDX-License-Identifier: MIT

// Package allocation decides where money goes that a household has left over: into a debt, an
// account or a goal. It ranks the places, splits an amount over them and gives the reasons.
//
// Goals gives each goal its part of the month. This area is about what is free beyond that, and
// both take "free" and "the part of the month" from the same functions.
package allocation

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with money that is left over.
//
// Queries are open to every member of the household. Commands need kernel.EditRecords. All of
// them can be undone, and undoing changes only the records the command changed.
type API interface {
	// Sources returns the accounts money can be shared out from: cash and savings accounts in use
	// that are not protected (Rules.NeverFromIDs) and belong to the member or to everybody. The one
	// with the most free money comes first. An empty memberID means the whole household.
	Sources(ctx context.Context, memberID string) ([]Source, error)
	// Plan ranks the places and, when Ask has an amount, splits it over them. It saves nothing.
	// It never refuses an amount because it is too large: Plan.Concern then says what is in the way.
	Plan(ctx context.Context, ask Ask) (Plan, error)
	// Trial returns a plan with everything the amount of one of its places could be. It saves nothing.
	// An amount for that place in Ask.Fixed does not count.
	Trial(ctx context.Context, ask Ask, placeID string) (Trial, error)
	// Rules returns how money is shared and what can be chosen instead.
	Rules(ctx context.Context) (RulesForm, error)

	// Share carries out the split that Plan returns for the same Ask. What goes to a goal is set
	// aside for it in the account the money is in, exactly as Goals does it. What goes to a debt or
	// another account becomes a Waiting transfer. What stays where it is changes nothing, and no
	// transaction is ever added. The same Share.ID twice changes nothing the second time.
	//
	// It reports kernel.ErrConflict when the split is no longer the one that was seen, and refuses
	// with ProblemAmount, ProblemFrom, ProblemFree, ProblemFixed or ProblemNothing.
	Share(ctx context.Context, share Share) (kernel.Receipt, error)
	// Transferred takes a transfer off the list because it was made. It adds no transaction. A
	// transfer to the same place that is added later, dated on or after Waiting.Since, does the same by
	// itself: for the one with exactly its amount in Waiting.Arrives, or else for the oldest ones as
	// long as its money lasts.
	Transferred(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error)
	// Forget takes a transfer off the list because it will not be made. The money is free again.
	Forget(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error)

	// LeaveOut keeps a place out of every plan until it is brought back with out false. It refuses
	// a place that does not exist with kernel.ErrNotFound.
	LeaveOut(ctx context.Context, placeID string, out bool) (kernel.Receipt, error)
	// SetRules replaces the rules of the household. It refuses with ProblemWeights, ProblemPoints,
	// ProblemMost, ProblemMix or ProblemFrom, and reports kernel.ErrConflict for an old stamp.
	SetRules(ctx context.Context, rules Rules) (kernel.Receipt, error)
	// AddMix saves weights under a name and chooses them. It refuses with ProblemMixName and
	// ProblemWeights. Mix.ID comes from kernel.NewID.
	AddMix(ctx context.Context, mix Mix) (kernel.Receipt, error)
	// RemoveMix deletes a mix of the household's own. When it was the chosen one, its weights stay
	// in use as Rules.Weights without a name. A built-in mix is refused with ProblemMix.
	RemoveMix(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error)
}

// Source is an account that holds money to share out.
type Source struct {
	AccountID, Name string
	// Free is the balance at the end of today, less what goals have set aside there, less what
	// still has to be transferred from it, less the account's bills until the end of the month. It
	// is in the currency of the account and never negative.
	Free money.Money
}

// Ask is what a person looks at.
type Ask struct {
	// Amount is what to share out, in the currency of the source. Nil only ranks the places. Zero
	// and less count as nil.
	Amount *money.Money
	// FromAccountID is where the money is. Empty, or an account that is no source, means the first
	// of Sources.
	FromAccountID string
	// MemberID leaves only the places and sources of this member and of everybody. Empty means the
	// whole household.
	MemberID string
	// Fixed are amounts the person chose, by place, in the currency of Amount. They count before
	// everything else. The other places share the rest. One for the source does not count when the
	// source is no place.
	Fixed map[string]money.Money
	// UseAvailable fills in Plan.Available when Amount is nil or not positive and Available is
	// positive, so callers do not have to ask for Plan twice on initial load.
	UseAvailable bool
}

// Share asks for a split to be carried out.
type Share struct {
	// ID comes from kernel.NewID when the person starts to check the split.
	ID  string
	Ask Ask
	// Stamp is Plan.Stamp of the split that was seen.
	Stamp kernel.Stamp
}

// Plan is where the money goes and why.
type Plan struct {
	// Today is the household's day, for writing dates.
	Today time.Time
	// Stamp changes whenever the split, a limit or a reason would come out differently.
	Stamp kernel.Stamp
	// CanEdit is false for a member who may only look. CanShare says that Share would accept this
	// plan: the member may edit, there is an amount, it is free, and a place takes some of it.
	CanEdit, CanShare bool
	Members           []Choice
	// Source is where the money is. It is nil when the household has no source.
	Source *Source
	// Sources are the accounts money can be shared out from for Ask.MemberID, the one with the
	// most free money first.
	Sources []Source
	// Amount is what is shared out; nil when the Ask had none.
	Amount *money.Money
	// Whole is how many of the smallest units make one whole unit of Amount in this household; zero without Amount.
	Whole int64
	// Available is what the page offers to fill in, in the currency of the source: Spendable, or
	// Source.Free when that is less.
	Available money.Money
	// Spendable is what Home says the household can spend, in the household's main currency, and zero
	// when that is below zero. It covers all accounts and members, whatever was asked.
	Spendable money.Money
	// Short says why Spendable is zero when something is missing. Nil when nothing is.
	Short *Short
	// Rest is what no place takes. The amounts of all Places and Rest add up to Amount exactly.
	Rest money.Money
	// Over is how much more the Fixed amounts are than Amount. Nil when they fit.
	Over    *money.Money
	Opening Opening
	// Step is the step of Fix my finances that money goes to first. It is nil with every mix but
	// MixPlan, and when all steps are done.
	Step *Step
	// Concern is the one thing to know before sharing out; nil when there is none.
	Concern *Concern
	// Places are the ones that can take money, first the one that comes first.
	Places []Place
	// Close is the difference in interest over a year between the first two places, when both have a
	// rate and it is so small that either is fine: at most 10 in the household's main currency. It
	// is worked out as in Compare. Nil otherwise, and without an amount.
	Close *money.Money
	// Compare is what the whole amount would earn or save in a year at each place with a rate, the
	// most first, then the places without one. A place that cannot take the whole amount counts with
	// what it can take. Empty without an amount.
	Compare []Yearly
	LeftOut []LeftOut
	// Waiting are the transfers still to be made, the newest first, whatever was asked. Only the
	// member filter applies.
	Waiting []Waiting
	// Rules says how the money is shared. Keep is the one amount of cash the household wants to keep
	// (it is changed in Bills); nil when it keeps none.
	Rules Rules
	// MixName is the name of a mix of the household's own; empty for a built-in one.
	MixName string
	Keep    *money.Money
	// UnlinkedGoals is what goals claim to hold without being linked to an account yet (saving.Loose).
	// Nil when zero.
	UnlinkedGoals *money.Money
}

// Trial is what amounts for one place would do to a plan.
type Trial struct {
	PlaceID string
	// Now is the index of the stop with what the place gets when nobody chose an amount for it.
	Now int
	// Stops go from nothing to the most the place can take beside the other amounts in Ask.Fixed, in
	// round steps. What it gets now is one of them. There are 53 at most, and none without an amount and
	// for a place that is unknown or can take nothing.
	Stops []Stop
}

// Stop is one amount for the place.
type Stop struct {
	Amount money.Money
	// Plan is API.Plan for the same Ask with Amount among Ask.Fixed, so that its Stamp is good for
	// Share.
	Plan Plan
}

// Short is what is missing, exactly as Home says it.
type Short struct {
	Kind ShortKind
	// Amount is above zero, in the household's main currency.
	Amount money.Money
}

// ShortKind says what the money is missing for. The first that applies is returned.
type ShortKind string

// What is missing.
const (
	// ShortBills means that the bills come to more than there is, with what is set aside for goals.
	ShortBills ShortKind = "bills"
	// ShortAside means that the bills can only be paid with money that is set aside for goals.
	ShortAside ShortKind = "aside"
	// ShortGoals means that bills are covered, but not all that goals still ask for this month and that
	// waits to be transferred.
	ShortGoals ShortKind = "goals"
	// ShortKeep means that bills and goals are covered, and less stays than the cash to keep.
	ShortKeep ShortKind = "keep"
)

// Step is a step of Fix my finances.
type Step struct {
	// Kind is a fixplan.StepKind. It stands in the addresses of that page.
	Kind string
	// Ask says that nobody knows yet whether the step is done, because its question has no answer. No
	// place is InPlan then, and the page can offer to answer it.
	Ask bool
	// OpenQuestion is the fixplan.StepKind of an earlier open question in Fix my finances that
	// could still come before Kind (such as deductibles while unanswered), empty when none does.
	OpenQuestion string
}

// Choice is somebody to filter by.
type Choice struct{ ID, Name string }

// Opening is what to say first. First and Second are the first two of Places, More is how many come
// after the ones the case names. Missing are the currencies that keep places out for want of an
// exchange rate, sorted.
type Opening struct {
	Case          Case
	First, Second *Place
	More          int
	Missing       []string
}

// Case says which answer applies.
type Case string

// The answers.
const (
	// CaseEmpty means that there is no place at all, not even one that is left out. The source alone is
	// none.
	CaseEmpty Case = "empty"
	// CaseLeftOut means that every place is left out.
	CaseLeftOut Case = "leftOut"
	// CaseNext means that there is no amount. First is the best place.
	CaseNext Case = "next"
	// CaseOne, CaseTwo and CaseMany count the places that get something. More is set for CaseMany:
	// how many get something besides First.
	CaseOne  Case = "one"
	CaseTwo  Case = "two"
	CaseMany Case = "many"
	// CaseNone means that no place can take any of the amount.
	CaseNone Case = "none"
)

// Concern is something in the way of sharing out this amount.
type Concern struct {
	Kind ConcernKind
	// Amount is what is missing, needed or left; see the kinds.
	Amount money.Money
	// Until is the last day that counts, for ConcernSpoken.
	Until time.Time
	// Savings is the part of Amount that only moves to the household's own savings, for ConcernSpoken. It
	// is more than can be spent, but nobody else needs it. Nil when that is nothing.
	Savings *money.Money
	// Use is the largest amount without any concern but ConcernGoals, in the currency of the source, or,
	// when there is none, the largest without this one. Nil when that is nothing, and for ConcernGoals.
	Use *money.Money
	// Anew says that Use is split by the rules alone, without the amounts in Ask.Fixed.
	Anew bool
}

// ConcernKind is why somebody may want to think again. The first that applies is returned.
type ConcernKind string

// The concerns, in the order they are looked for.
const (
	// ConcernShort means that Amount more was asked for than Source.Free. Only this one keeps
	// people from sharing out.
	ConcernShort ConcernKind = "short"
	// ConcernSpoken means that bills and goals need Amount of it until Until, less Savings: it is more than
	// Home says the household can spend. What goals get in the split of their part of this month is not
	// counted, because Home has taken that off already.
	ConcernSpoken ConcernKind = "spoken"
	// ConcernGoals means that goals still need Amount as their part of this month, and that the amount
	// to share out leaves it for them. It is there without an amount to share out, too.
	ConcernGoals ConcernKind = "goals"
	// ConcernKeep means that only Amount would stay after bills and goals, less than Plan.Keep. What
	// is set aside for a goal does not stay, nor what has to be transferred to a debt or an
	// investment. Amount is in the household's main currency.
	ConcernKeep ConcernKind = "keep"
)

// Place is somewhere money can go.
//
// A debt is one when something is owed on it and its interest rate is known and above zero. An
// account is one when it holds cash, savings or investments, is in use and not locked. The source is
// one only when it earns interest and comes first by the rules, or when Fix my finances wants savings and
// it earns interest or there is no other place for them; otherwise it is not in LeftOut either, and what
// no place takes is Rest. A goal is
// one when it is about money, not paused, finished or reached. A goal that pays off a debt is no place of
// its own: the debt is, with or without an interest rate, and names the goal in Goals.
type Place struct {
	// ID is "account:" or "goal:" and RecordID, the id of the account or goal.
	ID, RecordID, Name string
	Kind               Kind
	Does               Does
	// Rate is what a debt costs or an account earns in a year, 0.22 for 22%. Nil when it is not
	// known, and for goals. A savings account earns its yield, else its expected return.
	Rate *money.Rate
	// Highest says that no other place has a higher rate.
	Highest bool
	// Lacks is what a debt still owes or a goal still needs, in the currency of the place. It counts
	// what is set aside and what waits to be transferred. Nil for accounts.
	Lacks *money.Money
	// Overdrawn is what an account that holds money lacks to be at zero, in its currency, after the
	// transfers to it that are waiting. Nil for one that lacks nothing. It is why the account comes first when
	// it is InPlan, and that part of Gets earns nothing.
	Overdrawn *money.Money
	// Goals are the active goals that pay off this debt, in the order of the household's goals.
	Goals []Choice
	// Monthly is a goal's part of a month, as Goals has it, and Day the last day it has. Nil and
	// zero without a day. A debt has those of the first of Goals.
	Monthly *money.Money
	Day     time.Time
	// InPlan says that the place serves the step that Fix my finances stands on, and that this is why
	// it comes where it does. Only with MixPlan.
	InPlan bool
	// Gets is what it gets, in the currency of Plan.Amount, and Arrives the same in its own
	// currency. Both are nil without an amount.
	Gets, Arrives *money.Money
	// Most is the most it can take of this amount, in the currency of Plan.Amount. Nil without a
	// limit.
	Most *money.Money
	// Yearly is the interest that Gets saves or earns in a year, rounded to whole units. Nil when it
	// is less than one, without a rate and without an amount.
	Yearly *money.Money
	// Full says why it gets no more than it does; empty when it could take more.
	Full Full
	// Fixed says that a person chose the amount.
	Fixed bool
	// Score is what decides the order, from 0 to 100: the average of Lines, each counted with its
	// weight and rounded half up. The first place need not have the highest score when it is InPlan.
	Score int
	Lines []Line
}

// Kind is what sort of place it is.
type Kind string

// The kinds of places.
const (
	Debt       Kind = "debt"
	Cash       Kind = "cash" // cash and savings accounts
	Investment Kind = "investment"
	Goal       Kind = "goal"
)

// Does says what sharing out does with the part of a place.
type Does string

// What happens to the money.
const (
	// SetAside keeps it in the source, set aside for the goal.
	SetAside Does = "setAside"
	// Transfer leaves a Waiting transfer.
	Transfer Does = "transfer"
	// Stay means that the place is the source, where the money does the most by the rules or is the reserve.
	Stay Does = "stay"
)

// Full is a limit a place has reached.
type Full string

// The limits.
const (
	PaysOff   Full = "paysOff"
	Reaches   Full = "reaches"
	AtTheMost Full = "most" // Rules.Most
)

// Line is one criterion of a score. Points run from 0 to 100; Weight is in tenths, 10 for once.
type Line struct {
	By             Criterion
	Points, Weight int
}

// Criterion is something that counts for a place.
type Criterion string

// The criteria.
const (
	// ByInterest gives the highest rate among the places 100 points and the others in proportion. A
	// higher rate always has more points or, after rounding, still comes first.
	ByInterest Criterion = "interest"
	// BySafe and ByAccess are the Points of the kind.
	BySafe   Criterion = "safe"
	ByAccess Criterion = "access"
	// ByDebt gives a debt 100 points and everything else none.
	ByDebt Criterion = "debt"
	// ByGoal gives a goal the percentage it has reached, rounded down, a debt that of the first of its
	// Goals, and everything else none.
	ByGoal Criterion = "goal"
)

// Yearly is what an amount does at one place in a year.
type Yearly struct {
	PlaceID, Name string
	// Amount is in the currency of Plan.Amount and rounded to whole units; nil without a rate.
	Amount *money.Money
}

// LeftOut is a place that gets nothing in any plan. Debts that are paid off and goals that are
// reached are not mentioned.
type LeftOut struct {
	ID, RecordID, Name string
	Kind               Kind
	Why                Why
	// Until is the last day it is locked, Currency what has no exchange rate.
	Until    time.Time
	Currency string
	// DebtID and Debt are the account and the name of the debt, for MaybeDebt.
	DebtID, Debt string
}

// Why is the reason a place is left out. The first that applies is given.
type Why string

// The reasons.
const (
	Chosen       Why = "chosen" // LeaveOut
	NoRate       Why = "noRate" // no exchange rate
	Locked       Why = "locked"
	NoInterest   Why = "noInterest" // a debt whose interest rate nobody entered
	InterestFree Why = "interestFree"
	// MaybeDebt is a goal that looks like a debt, while nobody has said whether it is there to pay that
	// off. The debt can have the money, and the goal cannot, so it never goes to both. The page asks, and
	// goals.API.AnswerDebt keeps the answer.
	MaybeDebt Why = "maybeDebt"
)

// Waiting is a transfer somebody still has to make.
type Waiting struct {
	ID    string
	Stamp kernel.Stamp
	// AccountID and Name are where it goes. FromAccountID and From are empty for entries of older
	// versions, which did not know where the money is.
	AccountID, Name     string
	FromAccountID, From string
	// Amount is in the currency of the source and Arrives in the one of the place, at the rate of
	// the day it was shared out.
	Amount, Arrives money.Money
	Since           time.Time
}

// Rules is how a household shares out money.
type Rules struct {
	Stamp kernel.Stamp
	// MixID is one of the built-in mixes, the id of a mix of the household's own, or empty for
	// weights without a name. Weights counts only then. Until somebody chooses, it is MixPlan.
	MixID   string
	Weights Weights
	Split   Split
	// Most is what one place gets at the most, in the household's main currency. Nil sets no limit.
	Most *money.Money
	// NeverFromIDs are the accounts that no money may be taken from.
	NeverFromIDs []string
	// Points say how safe money is at each kind of place and how easy it is to get back. They have
	// one entry for each kind. At first: cash 100 and 100, investments 40 and 70, debts 100 and 0,
	// goals 80 and 60.
	Points []Points
}

// Points are the opinion about one kind of place, from 0 to 100.
type Points struct {
	Kind         Kind
	Safe, Access int
}

// Split says how an amount is spread over the places.
type Split string

// The ways to spread it. What a full place cannot take always goes to the others.
const (
	// Each gives every place a part in proportion to its score.
	Each Split = "each"
	// Order gives the first place all it can take, then the next.
	Order Split = "order"
)

// The built-in mixes.
const (
	// MixPlan fills the places first that serve the step Fix my finances stands on, in the order of
	// that plan, and treats what is left like MixBalanced. Debts among them follow the order of Debt.
	MixPlan     = "plan"
	MixBalanced = "balanced" // everything counts once
	MixReturns  = "returns"  // interest 3, safe 1, access 1, debt 1, goal 0
	MixSafety   = "safety"   // interest 1, safe 3, access 2, debt 1, goal 0
	MixDebt     = "debt"     // interest 1, safe 1, access 1, debt 4, goal 0
	MixGoals    = "goals"    // interest 1, safe 1, access 1, debt 1, goal 4
)

// Weights say how much each criterion counts, in tenths from 0 to 100: 25 is two and a half times.
type Weights struct{ Interest, Safe, Access, Debt, Goal int }

// Mix is a set of weights.
type Mix struct {
	ID string
	// Name is empty for a built-in mix, and so is Stamp.
	Name    string
	Stamp   kernel.Stamp
	Weights Weights
}

// RulesForm is everything a person needs to change the rules.
type RulesForm struct {
	Rules Rules
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// Mixes are the built-in ones in the order above, then the household's own by name.
	Mixes []Mix
	// Fits is the mix that suits the household, for one good reason; nil without one.
	Fits *Fit
	// Accounts are the cash and savings accounts in use, protected ones too, in the order of Accounts.
	Accounts []Choice
	// Currency is the household's main one, for Rules.Most.
	Currency string
	Keep     *money.Money
}

// Fit is a reason to choose a mix. The first of these applies: a debt of at least 10% a year, cash
// for fewer than three months, goals that are at least 80% reached.
type Fit struct {
	MixID string
	// Rate is the highest one, for MixDebt. Count is three for MixSafety, and for MixGoals how many
	// goals are nearly reached.
	Rate  *money.Rate
	Count int
}

// The problems the commands report.
const (
	ProblemAmount  = "allocation.problem.amount"  // nothing, or less, to share out
	ProblemFrom    = "allocation.problem.from"    // not a cash or savings account in use
	ProblemFree    = "allocation.problem.free"    // args: account, what is free
	ProblemFixed   = "allocation.problem.fixed"   // more than the amount, or than a place can take
	ProblemNothing = "allocation.problem.nothing" // no place takes any of it
	ProblemWeights = "allocation.problem.weights" // outside 0 to 100, or all zero
	ProblemPoints  = "allocation.problem.points"  // outside 0 to 100, or a kind missing or twice
	ProblemMost    = "allocation.problem.most"    // not above zero, or in another currency
	ProblemMix     = "allocation.problem.mix"     // unknown, or built in
	ProblemMixName = "allocation.problem.mixName" // empty, or taken
)
