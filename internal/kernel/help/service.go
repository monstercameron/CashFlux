// SPDX-License-Identifier: MIT

package help

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/setup"
)

// What other areas store and this one reads: that the sample household is loaded, and that somebody
// put the first steps away on Home.
const (
	keySample = "cashflux:sampleActive"
	keyHidden = "cashflux:onboard-dismissed"
	set       = "1"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the help area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Page(ctx context.Context) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		hidden, _, err := kernel.Value(r, kernel.SettingValues, keyHidden)
		if err != nil {
			return Page{}, err
		}
		page := Page{Hidden: hidden == set}
		sample, _, err := kernel.Value(r, kernel.Values, keySample)
		if err != nil || sample == set || !s.k.Allows(kernel.EditRecords) {
			return page, err
		}
		steps, archived, err := firstSteps(r, s.k.Today())
		if err != nil {
			return Page{}, err
		}
		page.AllArchived = archived
		for _, step := range steps {
			page.Steps = append(page.Steps, Step{ID: StepID(step.ID), Done: step.Done})
			if step.Done {
				page.Taken++
			} else if page.Next == "" {
				page.Next = StepID(step.ID)
			}
		}
		if page.Next == "" {
			return Page{Hidden: page.Hidden}, nil
		}
		return page, nil
	})
}

// firstSteps returns the first steps, and whether every account is archived.
func firstSteps(r kernel.Reader, today time.Time) ([]setup.FirstState, bool, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, false, err
	}
	txnCount := 0
	err = kernel.Each(r, kernel.Transactions, func(domain.Transaction) error {
		txnCount++
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	budgets, err := kernel.List(r, kernel.Budgets)
	if err != nil {
		return nil, false, err
	}
	inForce, err := kernelread.BudgetsInForce(r, len(budgets), today)
	if err != nil {
		return nil, false, err
	}
	goals, err := kernel.List(r, kernel.Goals)
	return setup.FirstSteps(accounts, txnCount, inForce, len(goals)), setup.AllArchived(accounts), err
}
