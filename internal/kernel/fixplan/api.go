// SPDX-License-Identifier: MIT

// Package fixplan holds the business logic of the Fix My Finances plan: which step of a known plan
// comes first for this household, and what it takes to finish it.
//
// It names the step and judges nobody. How healthy the finances are is the business of health, and in
// what order debts are paid is that of debt.
package fixplan

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is what pages can read and do. The plan is always about the whole household and about today:
// transactions dated after today count in nothing here, and neither do archived accounts and accounts
// left out of the household's totals.
type API interface {
	// Page returns the chosen plan with every step judged. Every member may read it.
	Page(ctx context.Context) (Page, error)

	// Answer keeps what a person says about a step that is asked, with today as its day. Open takes
	// the answer back. The step may belong to the plan that is not chosen, because answers outlive a
	// change of plan. Giving the same answer again changes nothing, its day neither. It needs
	// kernel.EditRecords. A step that is not asked is ProblemStep, and an answer that the step does
	// not offer in Step.Answers is ProblemAnswer.
	Answer(ctx context.Context, step StepKind, answer Answer) (kernel.Receipt, error)
	// Choose sets the plan of the household. It keeps all answers. It needs kernel.EditRecords. An
	// unknown plan is ProblemPlan.
	Choose(ctx context.Context, plan PlanKind) (kernel.Receipt, error)
}

// The problems the commands report, at the fields "step", "answer" and "plan".
const (
	ProblemStep   = "fixplan.problem.step"
	ProblemAnswer = "fixplan.problem.answer"
	ProblemPlan   = "fixplan.problem.plan"
)

// Page is the plan as it stands today.
type Page struct {
	Today time.Time
	// Empty means that there is no account in use. Then only Today and CanEdit are filled in.
	Empty bool
	// CanEdit is false for a member who may only look.
	CanEdit bool

	// Plan is the chosen plan, OrderOfOperations when nobody chose one.
	Plan PlanKind
	// Plans are all plans, in the order of the constants, each with what it would begin with.
	Plans []PlanChoice

	// Steps are all steps of Plan in its order.
	Steps []Step
	// Now is the index in Steps of the first step that is not Done. It is len(Steps) when all are.
	Now int
	// Done is how many of Steps are Done, those after Now included.
	Done int
	// Questions is how many steps in a row are in state Ask, counted from Now. It is zero when the
	// step at Now is not asked.
	Questions int

	// Old is a balance that needs confirming, by the same rule as on Accounts, and that the step at
	// Now rests on: one of its Debts, or an account in Savings.Cash. With several it is the one checked
	// longest ago, and one that was never checked comes before all others. It is nil without one.
	Old *OldBalance
}

// PlanKind is one of the known plans.
type PlanKind string

const (
	// OrderOfOperations is the Financial Order of Operations of The Money Guy: Deductibles, Match,
	// ExpensiveDebt, Reserve, RothAndHealth, Limits, Quarter, Ahead, CheapDebt.
	OrderOfOperations PlanKind = "foo"
	// BabySteps are the Baby Steps of Dave Ramsey: Starter, AllDebts, Reserve, Fifteen, College, Home,
	// Give.
	BabySteps PlanKind = "ramsey"
)

// PlanChoice is a plan to choose.
type PlanChoice struct {
	Plan PlanKind
	// First is the first step of the plan that is not Done, judged as if the plan were chosen. It is
	// nil when all are.
	First *Step
}

// OldBalance is an account whose balance needs confirming.
type OldBalance struct {
	AccountID, Name string
	// Checked is the day somebody last confirmed the balance, zero when nobody ever did.
	Checked time.Time
}

// StepKind names a step. Its value is stable: it stands in addresses and saved answers.
type StepKind string

// The steps that are judged from the records. Nobody can mark them as done.
const (
	// ExpensiveDebt is done when no debt has a yearly rate of 6% or more and no account is overdrawn.
	ExpensiveDebt StepKind = "debt"
	// AllDebts is done when nothing is owed but on mortgages.
	AllDebts StepKind = "debts"
	// CheapDebt is done when no other debt is left than those of ExpensiveDebt, mortgages included.
	CheapDebt StepKind = "cheap"
	// Home is done when nothing is owed on a mortgage.
	Home StepKind = "home"
	// Starter is done when Savings.Cash is at least 1,000 US dollars.
	Starter StepKind = "starter"
	// Reserve is done when Savings.Cash is at least three times Savings.Month.
	Reserve StepKind = "reserve"
)

// The steps that are asked, because no record can tell. Yes and NotMine finish them.
const (
	// Deductibles asks whether savings would pay the insurance deductibles. Without any cash and
	// savings a Yes no longer holds, and the step is asked again.
	Deductibles StepKind = "deductibles"
	// Match asks whether the household gets all the money an employer adds for retirement.
	Match StepKind = "match"
	// RothAndHealth asks about paying into a Roth IRA or a health savings account.
	RothAndHealth StepKind = "roth"
	// Limits asks about paying in as much as the law allows this year.
	Limits StepKind = "limits"
	// Quarter asks about saving a quarter of what is earned.
	Quarter StepKind = "quarter"
	// Fifteen asks about investing 15% of what is earned for retirement.
	Fifteen StepKind = "fifteen"
	// Ahead asks about saving for large expenses that can be foreseen.
	Ahead StepKind = "ahead"
	// College asks about saving for the education of children.
	College StepKind = "college"
)

// Give is the last of the BabySteps. It has no end and is not asked.
const Give StepKind = "give"

// State says where a step stands.
type State string

const (
	// Done is finished, by the records or by the answer Yes or NotMine.
	Done State = "done"
	// ToDo is not finished, by the records or by the answer No.
	ToDo State = "todo"
	// Ask is a step that nobody has answered yet.
	Ask State = "ask"
	// FindOut is a step that somebody answered with Unsure.
	FindOut State = "find"
	// Unknown is a step that the records cannot judge. Step.Lack says why.
	Unknown State = "unknown"
	// NoEnd is Give.
	NoEnd State = "noEnd"
)

// Answer is what a person says about a step.
type Answer string

const (
	// Open is no answer.
	Open Answer = ""
	// Yes means that the step is done.
	Yes Answer = "yes"
	// No means that it is not, or not yet.
	No Answer = "no"
	// Unsure means that somebody has to look it up.
	Unsure Answer = "unsure"
	// NotMine means that the step does not apply, such as Match without an employer who adds money.
	NotMine Answer = "none"
)

// Step is one step of a plan.
type Step struct {
	Kind StepKind
	// Number is its place in the plan, from 1.
	Number int
	State  State

	// Answers are the ones a person can give, in the order to show them: Yes, No, Unsure and NotMine
	// for Deductibles and Match, Yes, No and NotMine for the others that are asked. Steps judged from
	// the records and Give have none.
	Answers []Answer
	// Answer is the one that holds today, and Answered the day it was given. Answered is zero for
	// Open, and for answers saved before days were kept.
	Answer   Answer
	Answered time.Time

	// Lack is what is missing. It is there exactly when State is Unknown.
	Lack *Lack

	// Debts are what the step still has to pay off, the one to pay off first at the head. Only
	// ExpensiveDebt, AllDebts, CheapDebt and Home have any, whatever their State.
	//
	// A debt is money owed today by the balance and not by the kind of account, by the same rule as on
	// Debt: a card that is paid off is none, an overdrawn account is one. Utilities are bills and never
	// a debt. A debt that somebody took out of the plan on Debt is left out here too. A mortgage stands
	// in CheapDebt and Home until somebody takes it out, although on Debt it starts outside the plan.
	//
	// Overdrawn accounts come first, largest first. The others are in the order somebody chose on
	// Debt. Until then the highest rate is first under OrderOfOperations and the smallest debt under
	// BabySteps, with the rules of Debt for equal ones. Debts are compared in the base currency; one
	// without an exchange rate comes last, and one without an interest rate after those that have one
	// where rates decide.
	//
	// A debt without an interest rate stands in ExpensiveDebt, because it may be expensive, and not in
	// CheapDebt. When no other debt there is known to be expensive, ExpensiveDebt is Unknown and that
	// debt is the first one. CheapDebt is Unknown when only such debts are left.
	Debts []Debt

	// Savings is there for Starter, Reserve and Deductibles, unless Cash cannot be worked out.
	Savings *Savings
	// Kept is how much of the income of an average month is kept, in hundredths of a percent and by
	// the rules of Health. It is a fact beside Quarter and Fifteen, and decides nothing. It is nil for
	// other steps, without a whole month or income, when more goes out than comes in, and when an amount
	// has no exchange rate.
	Kept *int
	// Limits is there for the step Limits, when this year's are known and the base currency is USD.
	Limits *YearLimits
}

// Debt is money owed on one account.
type Debt struct {
	AccountID, Name string
	// Owed is above zero, in the currency of the account.
	Owed money.Money
	// Rate is the yearly rate as a fraction: 0.2499 for 24.99%. Nil means that nobody entered one,
	// which is not the same as zero. An overdrawn account has none and does not lack it.
	Rate *money.Rate
	// Overdrawn means an account that should hold money.
	Overdrawn bool
	// Card is true for a credit card or a line of credit, which some people pay off every month.
	Card bool
}

// Savings compares cash and savings with what a step asks for. All amounts are in the base currency.
type Savings struct {
	// Cash is what can be spent now: checking, debit, savings and cash accounts in use, by the same
	// rule as on Health and Accounts. Its Missing names the currencies without an exchange rate. They
	// decide nothing unnoticed: a step whose Cash is enough without them is Done, and one whose Cash is
	// not enough is Unknown.
	Cash kernel.Total
	// Month is what has to be paid in an average month, by the one rule for months covered: spending
	// and loan payments of the last three whole months, or as many as there are. Zero for all steps
	// but Reserve, and while Reserve lacks it.
	Month money.Money
	// Tenths is how long Cash lasts in tenths of a month, rounded down so that it reaches 30 no earlier
	// than the step is Done. Zero when Month is.
	Tenths int64
	// Target is what the step asks for: 1,000 US dollars in the base currency for Starter, three times
	// Month for Reserve. It is nil for Deductibles, and while it is not known.
	Target *money.Money
	// Short is Target less Cash, nil when Target is reached or not known.
	Short *money.Money
	// Percent is Cash as a part of Target, rounded down, from 0 to 100. Zero without Target.
	Percent int
	// GoalID is the goal in use that is the household's emergency fund, the oldest of several. It is
	// empty without one.
	GoalID string
}

// Lack says what a step that is Unknown is waiting for. When several things are missing it is the
// first of them in the order of the constants.
type Lack struct {
	Kind LackKind
	// AccountID and Name are the account, for Balance and InterestRate.
	AccountID, Name string
	// Currencies are the ones without an exchange rate, for ExchangeRate, sorted.
	Currencies []string
	// From is the first day after a whole month of records, for Month.
	From time.Time
}

// LackKind says what is missing.
type LackKind string

const (
	// Balance means that the balance of an account cannot be worked out from its records.
	Balance LackKind = "balance"
	// InterestRate means that nobody entered the rate of a debt.
	InterestRate LackKind = "interest"
	// ExchangeRate means that an amount has no exchange rate: spending, cash that could decide the
	// step, or the US dollar for Starter.
	ExchangeRate LackKind = "exchange"
	// Month means that there is no whole calendar month of records yet, for Reserve.
	Month LackKind = "month"
	// Spending means that nothing had to be paid in those months, for Reserve.
	Spending LackKind = "spending"
)

// YearLimits are the most a person may pay into retirement and health accounts in one year under US
// law, before the additions for older people, as recorded with their official source.
type YearLimits struct {
	Year int
	// Workplace is for all workplace plans such as a 401(k) together, without what an employer adds.
	Workplace money.Money
	// IRA is for all traditional and Roth IRAs together.
	IRA money.Money
	// Health and HealthFamily are for a health savings account that covers one person or a family.
	Health, HealthFamily money.Money
	// From these ages on, reached during the year, a person may pay in more.
	CatchUpAge, HealthCatchUpAge int
}
