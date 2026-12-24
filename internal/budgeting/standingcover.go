// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// CoverFormulas evaluates the formulas of a standing cover for one budget.
type CoverFormulas interface {
	AmountMinor(expr string, b domain.Budget) (int64, error)
	Weight(expr string, b domain.Budget) (int, error)
}

// StandingCoverShares returns what each source gives to b this period under its standing cover.
// It is empty when nothing is needed, and an error when the sources cannot give all of it.
func StandingCoverShares(b domain.Budget, budgets []domain.Budget, in ViewInput, formulas CoverFormulas) (map[string]money.Money, error) {
	cover := b.RecurringCover
	if cover == nil {
		return nil, fmt.Errorf("budget %q has no recurring cover", b.ID)
	}
	b = b.WithBaseCurrency(in.Base)
	amount := cover.AmountMinor
	if strings.TrimSpace(cover.AmountFormula) != "" {
		var err error
		if amount, err = formulas.AmountMinor(cover.AmountFormula, b); err != nil {
			return nil, fmt.Errorf("recurring cover amount: %w", err)
		}
	}
	shares := make(map[string]money.Money)
	if amount <= 0 {
		return shares, nil
	}
	byID := make(map[string]domain.Budget, len(budgets))
	for _, other := range budgets {
		byID[other.ID] = other
	}
	inputs := make([]CoverSplitInput, 0, len(cover.Sources))
	seen := map[string]bool{b.ID: true}
	for _, source := range cover.Sources {
		from, ok := byID[source.BudgetID]
		if !ok || seen[source.BudgetID] {
			return nil, fmt.Errorf("missing, duplicate or self recurring cover source %q", source.BudgetID)
		}
		seen[source.BudgetID] = true
		from = from.WithBaseCurrency(in.Base)
		if from.Limit.Currency != b.Limit.Currency {
			return nil, ErrTransferCurrency
		}
		funds, err := CoverSourceFunds(from, in)
		if err != nil {
			return nil, err
		}
		weight := source.Weight
		if strings.TrimSpace(source.WeightFormula) != "" {
			if weight, err = formulas.Weight(source.WeightFormula, from); err != nil {
				return nil, fmt.Errorf("recurring cover weight: %w", err)
			}
		}
		inputs = append(inputs, CoverSplitInput{ID: from.ID, Cap: funds.Free.Amount, Weight: weight})
	}
	split, short := CoverSplit(amount, inputs)
	if short > 0 {
		return nil, fmt.Errorf("%w: recurring cover short by %d minor units", ErrInsufficientSource, short)
	}
	for id, share := range split {
		if share > 0 {
			shares[id] = money.New(share, b.Limit.Currency)
		}
	}
	return shares, nil
}
