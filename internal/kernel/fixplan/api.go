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
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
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

	// Overdrawn and Late are what cannot wait for any step: the accounts below zero, the one that lacks the most
	// first, and the bills whose day has passed, the one that waits longest first. They are those that Home and
	// Bills name. They change nothing about the order of the steps.
	Overdrawn []Overdrawn
	Late      []Late
	// LateTotal is what all of Late come to.
	LateTotal kernel.Total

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

// The model of a plan is that of internal/kernelread/fixstep, which judges the steps for this area and for
// Allocate. The names are the same, and what each of them means is written there.
type (
	// PlanKind is one of the known plans.
	PlanKind = fixstep.PlanKind
	// PlanChoice is a plan to choose, with the first step that is not done.
	PlanChoice = fixstep.PlanChoice
	// OldBalance is an account whose balance needs confirming.
	OldBalance = fixstep.OldBalance
	// StepKind names a step. Its value is stable: it stands in addresses and saved answers.
	StepKind = fixstep.StepKind
	// State says where a step stands.
	State = fixstep.State
	// Answer is what a person says about a step.
	Answer = fixstep.Answer
	// Step is one step of a plan.
	Step = fixstep.Step
	// Debt is money owed on one account.
	Debt = fixstep.Debt
	// Savings compares cash and savings with what a step asks for, in the base currency.
	Savings = fixstep.Savings
	// Lack says what a step that is Unknown is waiting for.
	Lack = fixstep.Lack
	// LackKind says what is missing.
	LackKind = fixstep.LackKind
	// YearLimits are the most a person may pay into retirement and health accounts in one year.
	YearLimits = fixstep.YearLimits
)

// Overdrawn is an account below zero, by which amount.
type Overdrawn struct {
	AccountID, Name string
	By              money.Money
}

// Late is a payment that is late.
type Late = kernelread.Late

// The plans.
const (
	OrderOfOperations = fixstep.OrderOfOperations
	BabySteps         = fixstep.BabySteps
)

// The steps that are judged from the records.
const (
	ExpensiveDebt = fixstep.ExpensiveDebt
	AllDebts      = fixstep.AllDebts
	CheapDebt     = fixstep.CheapDebt
	Home          = fixstep.Home
	Starter       = fixstep.Starter
	Reserve       = fixstep.Reserve
)

// The steps that are asked.
const (
	Deductibles   = fixstep.Deductibles
	Match         = fixstep.Match
	RothAndHealth = fixstep.RothAndHealth
	Limits        = fixstep.Limits
	Quarter       = fixstep.Quarter
	Fifteen       = fixstep.Fifteen
	Ahead         = fixstep.Ahead
	College       = fixstep.College
)

// Give is the last of the BabySteps. It has no end and is not asked.
const Give = fixstep.Give

// The states of a step.
const (
	Done    = fixstep.Done
	ToDo    = fixstep.ToDo
	Ask     = fixstep.Ask
	FindOut = fixstep.FindOut
	Unknown = fixstep.Unknown
	NoEnd   = fixstep.NoEnd
)

// The answers.
const (
	Open    = fixstep.Open
	Yes     = fixstep.Yes
	No      = fixstep.No
	Unsure  = fixstep.Unsure
	NotMine = fixstep.NotMine
)

// What a step can lack.
const (
	Balance      = fixstep.Balance
	InterestRate = fixstep.InterestRate
	ExchangeRate = fixstep.ExchangeRate
	Month        = fixstep.Month
	Spending     = fixstep.Spending
)
