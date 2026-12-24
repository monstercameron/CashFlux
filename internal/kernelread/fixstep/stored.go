// SPDX-License-Identifier: MIT

package fixstep

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// PlanKey is where the Chosen plan is stored.
const PlanKey = "plan.framework"

// AnswerKey is where the answer to a step is stored. The two oldest questions keep their names.
func AnswerKey(step StepKind) string {
	if step == Deductibles {
		return "plan.q.deductible"
	}
	return "plan.q." + string(step)
}

// DayKey is where the day of an answer is stored. It stands beside the answer, which older versions
// read as one word.
func DayKey(step StepKind) string { return AnswerKey(step) + ".day" }

// reply is what somebody said about a step, and when.
type reply struct {
	answer Answer
	day    time.Time
}

// Said returns the answer to a step, Open when there is none.
func Said(r kernel.Reader, step StepKind) (Answer, error) {
	said, err := saved(r, step)
	return said.answer, err
}

// saved reads the answer to a step. One that the step does not offer counts as none, so that the step
// is asked instead of judged by a word nobody understands.
func saved(r kernel.Reader, step StepKind) (reply, error) {
	raw, _, err := kernel.Value(r, kernel.Values, AnswerKey(step))
	if err != nil || !slices.Contains(Offers(step), Answer(raw)) {
		return reply{}, err
	}
	out := reply{answer: Answer(raw)}
	day, _, err := kernel.Value(r, kernel.Values, DayKey(step))
	if err != nil {
		return reply{}, err
	}
	if given, err := time.Parse(time.DateOnly, day); err == nil {
		out.day = given
	}
	return out, nil
}

// Chosen returns the plan of the household.
func Chosen(r kernel.Reader) (PlanKind, error) {
	raw, _, err := kernel.Value(r, kernel.Values, PlanKey)
	if err != nil || len(StepsOf(PlanKind(raw))) == 0 {
		return OrderOfOperations, err
	}
	return PlanKind(raw), nil
}

// StepsOf returns the steps of a plan in their order, and none for a plan that does not exist.
func StepsOf(plan PlanKind) []StepKind {
	switch plan {
	case OrderOfOperations:
		return []StepKind{Deductibles, Match, ExpensiveDebt, Reserve, RothAndHealth, Limits, Quarter, Ahead, CheapDebt}
	case BabySteps:
		return []StepKind{Starter, AllDebts, Reserve, Fifteen, College, Home, Give}
	default:
		return nil
	}
}

// Offers returns the answers to a step that is asked, and none for any other.
func Offers(step StepKind) []Answer {
	switch step {
	case Deductibles, Match:
		return []Answer{Yes, No, Unsure, NotMine}
	case RothAndHealth, Limits, Quarter, Fifteen, Ahead, College:
		return []Answer{Yes, No, NotMine}
	default:
		return nil
	}
}
