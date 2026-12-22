// SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/pricecreep"
)

// PriceCreepBudgetImpact previews what accepting a new recurring price does to the
// affected budget (XC5): the before/after usage the accept-flow modal renders as
// two short lines, plus the limit bump that keeps the budget whole. newMinor is
// the new per-cadence amount as a positive magnitude in the recurring's currency.
func (a *App) PriceCreepBudgetImpact(recurringID string, newMinor int64) pricecreep.BudgetImpact {
	impact, err := a.PriceCreepBudgetImpactChecked(recurringID, newMinor)
	if err != nil {
		a.log.Error("price creep budget impact", "recurring", recurringID, "err", err)
		return pricecreep.BudgetImpact{}
	}
	return impact
}

// PriceCreepBudgetImpactChecked previews the price change using the same
// effective budget view as the Budgets screen. Currency conversion failures are
// returned so the caller can explain why a preview is unavailable.
func (a *App) PriceCreepBudgetImpactChecked(recurringID string, newMinor int64) (pricecreep.BudgetImpact, error) {
	impact, _, err := a.PriceCreepBudgetImpactTarget(recurringID, newMinor)
	return impact, err
}

// PriceCreepBudgetImpactTarget returns the preview and the exact budget ID the
// preview describes. The accept flow carries this ID into its write so the
// budget cannot silently change between the card and the user's choice.
func (a *App) PriceCreepBudgetImpactTarget(recurringID string, newMinor int64) (pricecreep.BudgetImpact, string, error) {
	r, ok := a.findRecurring(recurringID)
	if !ok {
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("recurring %q not found", recurringID)
	}
	base := a.baseCurrency()
	rates := currency.Rates{Base: base, Rates: a.Settings().FXRates}

	oldMonthly, err := recurringMonthlyEquivalentChecked(r)
	if err != nil {
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("calculate current monthly price: %w", err)
	}
	newAmount, err := money.New(newMinor, r.Amount.Currency).AbsChecked()
	if err != nil {
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("normalize new recurring price: %w", err)
	}
	newRecurring := r
	newRecurring.Amount = newAmount
	newMonthly, err := recurringMonthlyEquivalentChecked(newRecurring)
	if err != nil {
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("calculate new monthly price: %w", err)
	}
	delta, err := newMonthly.Sub(oldMonthly)
	if err != nil {
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("calculate monthly price change: %w", err)
	}
	delta, err = rates.Convert(delta, base)
	if err != nil {
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("convert monthly price change: %w", err)
	}

	b, found := pricecreep.BudgetFor(r, a.Accounts(), a.Categories(), a.Budgets())
	if !found {
		return pricecreep.Preview("", base, 0, 0, delta.Amount, false), "", nil
	}
	now := a.clock()
	in, err := a.BudgetViewInput(now)
	if err != nil {
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("build budget view input: %w", err)
	}
	v := budgeting.EvaluateViewBudget(b, in)
	if !v.Valid {
		if v.Error != nil {
			return pricecreep.BudgetImpact{}, "", fmt.Errorf("evaluate budget %q: %w", b.ID, v.Error)
		}
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("evaluate budget %q: unavailable", b.ID)
	}
	limit, err := rates.Convert(v.Status.Limit, base)
	if err != nil {
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("convert effective budget limit: %w", err)
	}
	spent, err := rates.Convert(v.Status.Spent, base)
	if err != nil {
		return pricecreep.BudgetImpact{}, "", fmt.Errorf("convert budget spending: %w", err)
	}
	return pricecreep.Preview(b.Name, base, limit.Amount, spent.Amount, delta.Amount, true), b.ID, nil
}

func recurringMonthlyEquivalentChecked(r domain.Recurring) (money.Money, error) {
	a, err := r.Amount.AbsChecked()
	if err != nil {
		return money.Money{}, err
	}
	switch r.Cadence {
	case domain.CadenceWeekly:
		return a.MulDiv(52, 12, money.RoundTowardZero)
	case domain.CadenceBiweekly:
		return a.MulDiv(26, 12, money.RoundTowardZero)
	case domain.CadenceSemimonthly:
		return a.Mul(2)
	case domain.CadenceQuarterly:
		return a.MulDiv(1, 3, money.RoundTowardZero)
	case domain.CadenceYearly:
		return a.MulDiv(1, 12, money.RoundTowardZero)
	default:
		return a, nil
	}
}

func (a *App) baseCurrency() string {
	if base := a.Settings().BaseCurrency; base != "" {
		return base
	}
	return "USD"
}

// convertMinor is retained for legacy appstate callers. New code should use
// Rates.Convert directly and handle the conversion error.
func convertMinor(minor int64, from, to string, rates currency.Rates) int64 {
	if from == "" || from == to {
		return minor
	}
	converted, err := currency.ConvertBetween(minor, from, to, rates)
	if err != nil {
		return minor
	}
	return converted
}
