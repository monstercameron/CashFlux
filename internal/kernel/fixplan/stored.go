// SPDX-License-Identifier: MIT

package fixplan

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// planKey is where the chosen plan is stored.
const planKey = "plan.framework"

// answerKey is where the answer to a step is stored. The two oldest questions keep their names.
func answerKey(step StepKind) string {
	if step == Deductibles {
		return "plan.q.deductible"
	}
	return "plan.q." + string(step)
}

// dayKey is where the day of an answer is stored. It stands beside the answer, which older versions
// read as one word.
func dayKey(step StepKind) string { return answerKey(step) + ".day" }

// reply is what somebody said about a step, and when.
type reply struct {
	answer Answer
	day    time.Time
}

// saved reads the answer to a step. One that the step does not offer counts as none, so that the step
// is asked instead of judged by a word nobody understands.
func saved(r kernel.Reader, step StepKind) (reply, error) {
	raw, _, err := kernel.Value(r, kernel.Values, answerKey(step))
	if err != nil || !slices.Contains(offers(step), Answer(raw)) {
		return reply{}, err
	}
	out := reply{answer: Answer(raw)}
	day, _, err := kernel.Value(r, kernel.Values, dayKey(step))
	if err != nil {
		return reply{}, err
	}
	if given, err := time.Parse(time.DateOnly, day); err == nil {
		out.day = given
	}
	return out, nil
}

// chosen returns the plan of the household.
func chosen(r kernel.Reader) (PlanKind, error) {
	raw, _, err := kernel.Value(r, kernel.Values, planKey)
	if err != nil || len(stepsOf(PlanKind(raw))) == 0 {
		return OrderOfOperations, err
	}
	return PlanKind(raw), nil
}

// stepsOf returns the steps of a plan in their order, and none for a plan that does not exist.
func stepsOf(plan PlanKind) []StepKind {
	switch plan {
	case OrderOfOperations:
		return []StepKind{Deductibles, Match, ExpensiveDebt, Reserve, RothAndHealth, Limits, Quarter, Ahead, CheapDebt}
	case BabySteps:
		return []StepKind{Starter, AllDebts, Reserve, Fifteen, College, Home, Give}
	default:
		return nil
	}
}

// offers returns the answers to a step that is asked, and none for any other.
func offers(step StepKind) []Answer {
	switch step {
	case Deductibles, Match:
		return []Answer{Yes, No, Unsure, NotMine}
	case RothAndHealth, Limits, Quarter, Fifteen, Ahead, College:
		return []Answer{Yes, No, NotMine}
	default:
		return nil
	}
}
