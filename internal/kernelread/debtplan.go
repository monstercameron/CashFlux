// SPDX-License-Identifier: MIT

package kernelread

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Outside is why a debt is not in the household's plan. When several apply, the first of them is given.
type Outside string

// The reasons.
const (
	InPlan         Outside = ""
	LeftOut        Outside = "leftOut"
	Overdrawn      Outside = "overdrawn"
	Damaged        Outside = "damaged"
	Chosen         Outside = "chosen"
	Mortgage       Outside = "mortgage"
	NoRateNorLeast Outside = "both"
	NoRate         Outside = "rate"
	NoLeast        Outside = "minimum"
	NoExchange     Outside = "exchange"
)

// PlannedDebt is an account that owes something, and how it goes into the plan.
type PlannedDebt struct {
	Account domain.Account
	Outside Outside
	// Known is false when the balance cannot be worked out. Nothing else is filled in then.
	Known bool
	// Terms are those of the debt by itself, in the account's currency. Its Payment is the minimum.
	Terms repay.Terms
	// Ahead was already paid toward the next payment day, in the account's currency.
	Ahead int64
	// InBase is the debt in the base currency. It is only filled in for a debt in the plan.
	InBase payoff.Debt
}

// PlannedDebts returns every account that owes something, by name, and says which are in the plan. The
// pages that name an order of debts or a day on which all is paid ask here, and then payoff.
func (d *Debts) PlannedDebts() ([]PlannedDebt, error) {
	var out []PlannedDebt
	for _, account := range d.InUse {
		stated, known := d.Stated(account)
		if known && stated >= 0 || !known && !account.IsLiability() {
			continue
		}
		debt, err := d.plan(account, known)
		if err != nil {
			return nil, err
		}
		out = append(out, debt)
	}
	return out, nil
}

func (d *Debts) plan(account domain.Account, known bool) (PlannedDebt, error) {
	debt := PlannedDebt{Account: account, Known: known}
	if known {
		var err error
		if debt.Terms, err = d.Terms(account); err == nil && account.DueDayOfMonth > 0 {
			// A month that was paid before it began is charged later, so the plan begins with it and what was paid for
			// it. One that was paid in the month itself is charged already, and the plan begins with the one after. So it does
			// when more than one was paid ahead: they are charged together with the next payment, as they are booked.
			var next coming
			if next, err = d.coming(account); err == nil && next.done {
				if next.months > 0 && next.before == 0 {
					stated, _ := d.Stated(account)
					debt.Terms, _, err = repay.PassedSummary(d.asPaid(account), stated, Includes(account), next.last, next.day, 0)
				} else {
					debt.Terms, err = d.Coming(account)
				}
			}
		}
		if err != nil {
			return PlannedDebt{}, fmt.Errorf("account %s: %w", account.ID, err)
		}
	}
	noRate, noLeast := !debt.Terms.HasRate, debt.Terms.Payment <= 0
	switch {
	case account.ExcludeFromNetWorth:
		debt.Outside = LeftOut
	case known && !account.IsLiability():
		debt.Outside = Overdrawn
	case !known:
		debt.Outside = Damaged
	case account.IncludeInPayoff != nil && !*account.IncludeInPayoff:
		debt.Outside = Chosen
	case !account.IncludedInPayoff():
		debt.Outside = Mortgage
	case noRate && noLeast:
		debt.Outside = NoRateNorLeast
	case noRate:
		debt.Outside = NoRate
	case noLeast:
		debt.Outside = NoLeast
	}
	if debt.Outside != InPlan {
		return debt, nil
	}
	if account.DueDayOfMonth > 0 {
		var err error
		if debt.Ahead, err = d.ahead(account, debt.Terms); err != nil {
			return PlannedDebt{}, err
		}
	}
	debt.InBase = payoff.Debt{ID: account.ID, Name: account.Name, AprPercent: debt.Terms.APR, Term: debt.Terms.Term(), Later: debt.Terms.Later}
	for _, amount := range []struct {
		from int64
		to   *int64
	}{{debt.Terms.Owed, &debt.InBase.Balance}, {debt.Terms.Payment, &debt.InBase.MinPayment}, {debt.Ahead, &debt.InBase.Ahead}, {debt.Terms.Passed, &debt.InBase.Passed}} {
		converted, err := d.Rates.Convert(money.New(amount.from, account.Currency), d.Rates.Base)
		if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
			debt.Outside, debt.InBase = NoExchange, payoff.Debt{}
			return debt, nil
		}
		if err != nil {
			return PlannedDebt{}, err
		}
		*amount.to = converted.Amount
	}
	// What is left of a debt after rounding to another currency may be nothing, but it is still owed.
	debt.InBase.Balance, debt.InBase.MinPayment = max(1, debt.InBase.Balance), max(1, debt.InBase.MinPayment)
	return debt, nil
}

// ahead is what was paid toward the first payment, so that what is left of it is still to be paid: nothing
// when that payment day is done, however it was dealt with, and all of it when the app will book it.
func (d *Debts) ahead(account domain.Account, terms repay.Terms) (int64, error) {
	payments, err := d.Payments(account)
	if err != nil {
		return 0, err
	}
	given, err := payments.PaidFor(terms.First)
	if err != nil {
		return 0, err
	}
	// There is a rate when they are in two currencies: without one the debt is counted in its own.
	inDebt, err := d.Rates.Convert(given, account.Currency)
	if err != nil {
		return 0, err
	}
	paid := inDebt.Amount
	done, err := d.Done(account, terms.First)
	if err != nil {
		return 0, err
	}
	includes := Includes(account)
	toward := paid - includes
	switch {
	case done:
		return max(toward, terms.Payment), nil
	case toward >= terms.Payment:
		return 0, nil
	}
	return max(0, toward), nil
}

// DebtPlan is the money beyond the minimums and which debt it goes to.
type DebtPlan struct {
	// Extra is in the base currency.
	Extra    int64
	Strategy payoff.Strategy
}

// ReadDebtPlan returns the saved plan. Without one there is no extra, and the highest rate comes first. An
// extra in a currency that is no longer the base currency is converted.
func ReadDebtPlan(r kernel.Reader) (DebtPlan, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return DebtPlan{}, err
	}
	var plan DebtPlan
	if plan.Strategy, _, err = DebtOrder(r); err != nil {
		return DebtPlan{}, err
	}
	raw, _, err := kernel.Value(r, kernel.Values, DebtPlanKey)
	if err != nil || raw == "" {
		return plan, err
	}
	var saved struct {
		Extra int64 `json:"defaultExtraMinor"`
		// Currency is empty on a plan that the old page saved; its extra was in the base currency.
		Currency string `json:"extraCurrency"`
	}
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return DebtPlan{}, fmt.Errorf("read the plan for debts: %w", err)
	}
	plan.Extra = max(0, saved.Extra)
	if rates := Rates(household); plan.Extra > 0 && saved.Currency != "" && saved.Currency != rates.Base {
		converted, err := rates.Convert(money.New(plan.Extra, saved.Currency), rates.Base)
		if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
			plan.Extra = 0
			return plan, nil
		}
		if err != nil {
			return DebtPlan{}, err
		}
		plan.Extra = converted.Amount
	}
	return plan, nil
}

// SaveDebtPlan keeps a plan and leaves the other settings under the same key as they are.
func SaveDebtPlan(tx *kernel.Tx, plan DebtPlan) error {
	household, err := kernel.Settings(tx)
	if err != nil {
		return err
	}
	raw, _, err := kernel.Value(tx, kernel.Values, DebtPlanKey)
	if err != nil {
		return err
	}
	all := map[string]any{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &all); err != nil {
			return fmt.Errorf("read the plan for debts: %w", err)
		}
	}
	all["defaultStrategy"], all["defaultExtraMinor"], all["extraCurrency"] = "avalanche", plan.Extra, household.BaseCurrency
	if plan.Strategy == payoff.Snowball {
		all["defaultStrategy"] = "snowball"
	}
	out, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, DebtPlanKey, string(out))
}
