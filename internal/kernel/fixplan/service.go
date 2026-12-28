// SPDX-License-Identifier: MIT

package fixplan

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the fixplan area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Page(ctx context.Context) (Page, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		book, err := fixstep.Read(r, now)
		if err != nil {
			return Page{}, err
		}
		page := Page{Today: book.Today, Empty: book.Empty, CanEdit: s.k.Allows(kernel.EditRecords), Plan: book.Plan, Plans: book.Plans,
			Steps: book.Steps, Now: book.Now, Done: book.Done, Questions: book.Questions, Old: book.Old}
		if page.Empty {
			return page, nil
		}
		return page, page.urgent(r, now)
	})
}

// urgent fills in what cannot wait for a step.
func (p *Page) urgent(r kernel.Reader, now time.Time) error {
	book, err := dues.Read(r, now)
	if err != nil {
		return err
	}
	troubles, err := book.Troubles(book.Today)
	if err != nil {
		return err
	}
	for _, t := range troubles {
		if t.Kind == dues.Overdrawn {
			p.Overdrawn = append(p.Overdrawn, Overdrawn{AccountID: t.Account.ID, Name: t.Account.Name, By: t.Amount})
		}
	}
	if p.Late, err = book.Late(); err != nil {
		return err
	}
	sum, err := kernel.NewSummer(r)
	if err != nil {
		return err
	}
	for _, late := range p.Late {
		if err := sum.Add(late.Amount); err != nil {
			return err
		}
	}
	p.LateTotal = sum.Total()
	return nil
}

func (s service) Answer(ctx context.Context, step StepKind, answer Answer) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "fixplan.answer", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		var problems kernel.Problems
		offered := fixstep.Offers(step)
		if len(offered) == 0 {
			problems.Add("step", ProblemStep)
			return problems.Err()
		}
		if answer != Open && !slices.Contains(offered, answer) {
			problems.Add("answer", ProblemAnswer)
			return problems.Err()
		}
		before, err := fixstep.Said(tx, step)
		if err != nil || before == answer {
			return err
		}
		if answer == Open {
			return errors.Join(kernel.ClearValue(tx, kernel.Values, fixstep.AnswerKey(step)),
				kernel.ClearValue(tx, kernel.Values, fixstep.DayKey(step)))
		}
		return errors.Join(kernel.SetValue(tx, kernel.Values, fixstep.AnswerKey(step), string(answer)),
			kernel.SetValue(tx, kernel.Values, fixstep.DayKey(step), tx.Today().Format(time.DateOnly)))
	}})
}

func (s service) Choose(ctx context.Context, plan PlanKind) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "fixplan.choose", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if len(fixstep.StepsOf(plan)) == 0 {
			var problems kernel.Problems
			problems.Add("plan", ProblemPlan)
			return problems.Err()
		}
		before, err := fixstep.Chosen(tx)
		if err != nil || before == plan {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, fixstep.PlanKey, string(plan))
	}})
}
