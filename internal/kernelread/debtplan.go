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
	// Ahead was already paid toward the next payment, in the account's currency.
	Ahead int64
	// Own is the debt as payoff plans it: in its own currency, with what that is worth in the base currency. A page
	// that names an amount of the plan for this debt takes it from there, so that it is the one that Loans has.
	Own payoff.Debt
	// InBase is the debt in the base currency, for sums of several debts. Both are only filled in for a debt in the
	// plan.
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
		debt.Terms, err = d.Terms(account)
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
	// What a first payment that is not enough for the taxes and insurance in it adds to the debt takes no money from it.
	debt.Ahead = min(debt.Terms.Ahead, debt.Terms.Payment)
	adds := debt.Terms.Ahead - debt.Ahead
	debt.Own = payoff.Debt{ID: account.ID, Name: account.Name, AprPercent: debt.Terms.APR, Term: debt.Terms.Term(), Later: debt.Terms.Later, MoreMonths: debt.Terms.MoreMonths,
		Balance: debt.Terms.Owed, MinPayment: debt.Terms.Payment, Ahead: debt.Ahead, Adds: adds, Restated: debt.Terms.Restated}
	debt.InBase = debt.Own
	for _, amount := range []struct {
		from int64
		to   *int64
	}{{debt.Terms.Owed, &debt.InBase.Balance}, {debt.Terms.Payment, &debt.InBase.MinPayment}, {debt.Ahead, &debt.InBase.Ahead}, {adds, &debt.InBase.Adds}, {debt.Terms.Restated, &debt.InBase.Restated}} {
		converted, err := d.Rates.Convert(money.New(amount.from, account.Currency), d.Rates.Base)
		if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
			debt.Outside, debt.Own, debt.InBase = NoExchange, payoff.Debt{}, payoff.Debt{}
			return debt, nil
		}
		if err != nil {
			return PlannedDebt{}, err
		}
		*amount.to = converted.Amount
	}
	// What is left of a debt after rounding to another currency may be nothing, but it is still owed.
	debt.InBase.Balance, debt.InBase.MinPayment = max(1, debt.InBase.Balance), max(1, debt.InBase.MinPayment)
	var err error
	if account.Currency != d.Rates.Base {
		debt.Own.Worth, err = d.Rates.Worth(account.Currency, d.Rates.Base)
	}
	return debt, err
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
