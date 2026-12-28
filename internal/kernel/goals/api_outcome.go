// SPDX-License-Identifier: MIT

package goals

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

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
