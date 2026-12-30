// SPDX-License-Identifier: MIT

package engineenv

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// DebtVarFields are the per-debt metric suffixes exposed on the surface. Shared with the
// widget/formula catalog so the picker matches the surface.
var DebtVarFields = []string{"balance", "apr", "min_payment", "limit", "available", "utilization", "carry", "statement_day", "due_day"}

// DebtVarBase pairs a liability account with the disambiguated variable prefix its values
// are keyed under ("debt_<slug>_"). Single source of truth for per-debt variable naming —
// both the surface builder (addDebtVars) and the discoverability catalog build from it.
type DebtVarBase struct {
	Account domain.Account
	Prefix  string // e.g. "debt_visa_"
}

// DebtVarBases returns one entry per non-archived liability account, in stable order, with
// same-name debts disambiguated by a numeric suffix. Accounts that are archived, not a
// liability, or whose name yields no slug are skipped. An explicit VarName wins over the
// display name (stable across renames).
func DebtVarBases(accounts []domain.Account) []DebtVarBase {
	named := names{}
	out := make([]DebtVarBase, 0)
	for _, a := range accounts {
		if a.Archived || a.Class != domain.ClassLiability {
			continue
		}
		slug := named.next(cmp.Or(a.VarName, a.Name))
		if slug == "" {
			continue
		}
		out = append(out, DebtVarBase{Account: a, Prefix: "debt_" + slug + "_"})
	}
	return out
}

// addDebtVars exposes each liability (a debt) as its own named variables, so a formula or
// widget can reference a specific debt — e.g. debt_visa_utilization or debt_car_loan_apr.
// Debts are the non-archived liability accounts; each contributes, keyed by a slug of its
// name (or explicit VarName), the debt-specific figures that the generic account_<slug>_*
// surface does not carry (APR, minimum payment, credit limit, utilization):
//
//   - debt_<slug>_balance      the amount currently owed (positive magnitude, base currency)
//   - debt_<slug>_apr          the interest rate as an annual percentage (as-entered, e.g. 19.99)
//   - debt_<slug>_min_payment  the required minimum monthly payment (major units, base currency)
//   - debt_<slug>_limit        the credit limit (major units, base currency; 0 when not a line of credit)
//   - debt_<slug>_available    remaining credit = max(0, limit − balance) (0 when no limit)
//   - debt_<slug>_utilization  balance ÷ limit × 100 (0 when there is no limit)
//
// Money amounts are FX-converted to the base currency so debts in different currencies
// compare on one scale. Name collisions are disambiguated with a numeric suffix in stable
// account order (same scheme as accounts/goals).
func addDebtVars(out map[string]float64, d Data, major func(int64) float64, rates currency.Rates, bals map[string]money.Money) {
	carryTotal := 0.0
	carryTotalErr := false
	for _, base := range DebtVarBases(d.Accounts) {
		a := base.Account
		balanceMinor, balanceErr := int64(0), error(nil)
		if bal, ok := bals[a.ID]; ok {
			owed, err := owedOn(a, bal)
			if err == nil {
				var converted money.Money
				converted, err = rates.ToBase(owed)
				balanceMinor = converted.Amount
			}
			balanceErr = err
		} else {
			balanceErr = errors.New("debt balance unavailable")
		}
		balance := major(balanceMinor)
		if balanceErr == nil {
			out[base.Prefix+"balance"] = balance
		}
		apr := a.RateAPROnOrZero(d.Now)
		out[base.Prefix+"apr"] = apr
		if payment, err := rates.ToBase(a.MinPayment); err == nil {
			out[base.Prefix+"min_payment"] = major(payment.Amount)
		}
		limitMinor := int64(0)
		var limitErr error
		if a.Type == domain.TypeCreditCard {
			var converted money.Money
			converted, limitErr = rates.ToBase(a.CreditLimit)
			limitMinor = converted.Amount
		}
		if limitErr == nil {
			limit := major(limitMinor)
			out[base.Prefix+"limit"] = limit
			if balanceErr == nil {
				availableMinor, err := money.Sub(limitMinor, balanceMinor)
				if err == nil {
					if availableMinor < 0 {
						availableMinor = 0
					}
					out[base.Prefix+"available"] = major(availableMinor)
					if limitMinor > 0 {
						utilization := float64(balanceMinor) / float64(limitMinor) * 100
						if !math.IsInf(utilization, 0) && !math.IsNaN(utilization) {
							out[base.Prefix+"utilization"] = utilization
						}
					} else {
						out[base.Prefix+"utilization"] = 0
					}
				}
			}
		}
		// Carrying cost is meaningful only when both balance and APR are valid.
		carryKnown := false
		if balanceErr == nil && !math.IsNaN(apr) && !math.IsInf(apr, 0) {
			carry := balance * (apr / 100) / 12
			if !math.IsNaN(carry) && !math.IsInf(carry, 0) {
				out[base.Prefix+"carry"] = carry
				if next := carryTotal + carry; !math.IsNaN(next) && !math.IsInf(next, 0) {
					carryTotal = next
					carryKnown = true
				}
			}
		}
		if !carryKnown {
			carryTotalErr = true
		}
		out[base.Prefix+"statement_day"] = float64(a.StatementDay)
		out[base.Prefix+"due_day"] = float64(a.DueDayOfMonth)
	}
	if !carryTotalErr {
		out["interest_drag_monthly"] = carryTotal
	} else {
		delete(out, "interest_drag_monthly")
	}
}

// owedOn returns what is owed on a debt with this balance, whichever sign it is stored with. An
// overpaid debt owes nothing.
func owedOn(a domain.Account, balance money.Money) (money.Money, error) {
	if a.InflowSign() > 0 {
		var err error
		if balance, err = balance.NegChecked(); err != nil {
			return money.Money{}, err
		}
	}
	balance.Amount = max(balance.Amount, 0)
	return balance, nil
}

// CardUse is how much of the limits of all credit cards is used, in percent.
type CardUse struct {
	Percent int
	// Limited says that a card has a limit. Without one nothing is used.
	Limited bool
	// Missing are the currencies, sorted, that are left out because they have no exchange rate.
	Missing []string
}

// CardsUsed works out how much of the limits of the credit cards is used, as Credit and Health do. The rates are
// those the household has, for the ones of a reading may stand in for a missing one.
func (r *Reading) CardsUsed(rates currency.Rates) (CardUse, error) {
	balances, _ := r.balances()
	var out CardUse
	used := carduse.Total{Rates: rates}
	for _, a := range r.data.Accounts {
		if a.Archived || a.Type != domain.TypeCreditCard {
			continue
		}
		balance, ok := balances[a.ID]
		if !ok {
			return CardUse{}, fmt.Errorf("engineenv: the balance of card %q is not known", a.ID)
		}
		owed, err := owedOn(a, balance)
		if err != nil {
			return CardUse{}, err
		}
		for _, amount := range []money.Money{owed, a.CreditLimit} {
			if !amount.IsZero() && !rates.Has(amount.Currency) {
				out.Missing = append(out.Missing, amount.Currency)
			}
		}
		if _, err := used.Add(owed, a.CreditLimit); err != nil {
			return CardUse{}, err
		}
	}
	slices.Sort(out.Missing)
	out.Missing = slices.Compact(out.Missing)
	var err error
	out.Percent, out.Limited, err = used.Percent()
	return out, err
}
