// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the fixplan area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Page(ctx context.Context) (Page, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		h, err := read(r, now)
		if err != nil {
			return Page{}, err
		}
		page := Page{Today: h.today, CanEdit: s.k.Allows(kernel.EditRecords)}
		if page.Empty = h.empty; page.Empty {
			return page, nil
		}
		err = h.fill(&page)
		return page, err
	})
}

func (s service) Answer(ctx context.Context, step StepKind, answer Answer) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "fixplan.answer", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		var problems kernel.Problems
		offered := offers(step)
		if len(offered) == 0 {
			problems.Add("step", ProblemStep)
			return problems.Err()
		}
		if answer != Open && !slices.Contains(offered, answer) {
			problems.Add("answer", ProblemAnswer)
			return problems.Err()
		}
		before, err := saved(tx, step)
		if err != nil || before.answer == answer {
			return err
		}
		if answer == Open {
			if err := kernel.ClearValue(tx, kernel.Values, answerKey(step)); err != nil {
				return err
			}
			return kernel.ClearValue(tx, kernel.Values, dayKey(step))
		}
		if err := kernel.SetValue(tx, kernel.Values, answerKey(step), string(answer)); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, dayKey(step), tx.Today().Format(time.DateOnly))
	}})
}

func (s service) Choose(ctx context.Context, plan PlanKind) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "fixplan.choose", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if len(stepsOf(plan)) == 0 {
			var problems kernel.Problems
			problems.Add("plan", ProblemPlan)
			return problems.Err()
		}
		before, err := chosen(tx)
		if err != nil || before == plan {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, planKey, string(plan))
	}})
}
