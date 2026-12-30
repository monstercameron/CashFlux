// SPDX-License-Identifier: MIT

package fixstep

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
)

// expensivePercent is the yearly rate from which a debt is expensive.
const expensivePercent = 6

// owing is money owed on an account, or that may be owed when the balance is not known.
type owing struct {
	Debt
	account   domain.Account
	mortgage  bool
	expensive bool
	unread    bool
	base      int64
	rated     bool
}

// debts returns what the household owes and wants to pay off.
func (h *household) debts() ([]owing, error) {
	var out []owing
	for _, account := range h.accounts {
		if account.Type == domain.TypeUtilities || account.IncludeInPayoff != nil && !*account.IncludeInPayoff {
			continue
		}
		stated, ok := h.stated[account.ID]
		if ok && !stated.IsNegative() {
			continue
		}
		debt := owing{account: account, unread: !ok, mortgage: account.Type == domain.TypeMortgage}
		debt.AccountID, debt.Name = account.ID, account.Name
		debt.Card, debt.Overdrawn = accountkind.OfType(account.Type) == accountkind.Cards, !account.IsLiability()
		if debt.Overdrawn {
			debt.expensive = true
		} else if err := debt.readRate(h.today); err != nil {
			return nil, err
		}
		if !ok {
			out = append(out, debt)
			continue
		}
		var err error
		if debt.Owed, err = stated.NegChecked(); err != nil {
			return nil, err
		}
		if debt.rated = h.rates.Has(debt.Owed.Currency); debt.rated {
			base, err := h.rates.Convert(debt.Owed, h.rates.Base)
			if err != nil {
				return nil, err
			}
			debt.base = max(base.Amount, 1) // A cent is still a debt when it converts to nothing.
		}
		out = append(out, debt)
	}
	return out, nil
}

// readRate takes over the yearly rate. One that cannot be a rate counts as not entered.
func (d *owing) readRate(today time.Time) error {
	percent, known := d.account.RateAPROn(today)
	if !known {
		return nil
	}
	rate, err := money.Percent(percent)
	if err != nil || rate.Sign() < 0 {
		return nil
	}
	below, err := money.NewRate(-expensivePercent, 100)
	if err != nil {
		return err
	}
	d.Rate, d.expensive = &rate, rate.Add(below).Sign() >= 0
	return nil
}

// belongs reports whether a step has to pay off a debt.
func (d owing) belongs(step StepKind) bool {
	switch step {
	case ExpensiveDebt:
		return !d.mortgage && (d.expensive || d.Rate == nil)
	case AllDebts:
		return !d.mortgage
	case CheapDebt:
		return d.mortgage || d.Rate != nil && !d.expensive
	default:
		return d.mortgage
	}
}

func (h *household) judgeDebts(plan PlanKind, step *Step) error {
	all, err := h.debts()
	if err != nil {
		return err
	}
	var listed, unrated []owing
	var unread *owing
	certain := false
	for _, debt := range all {
		open := !debt.Overdrawn && !debt.mortgage && debt.Rate == nil
		belongs := debt.belongs(step.Kind)
		switch {
		case debt.unread:
			if unread == nil && (belongs || step.Kind == CheapDebt && open) {
				unread = &debt
			}
			continue
		case belongs:
			listed = append(listed, debt)
			certain = certain || step.Kind != ExpensiveDebt || !open
		}
		if open {
			unrated = append(unrated, debt)
		}
	}
	listed, unrated = h.sorted(plan, listed), h.sorted(plan, unrated)
	for _, debt := range listed {
		step.Debts = append(step.Debts, debt.Debt)
	}
	switch rateMatters := step.Kind == ExpensiveDebt || step.Kind == CheapDebt; {
	case certain:
		step.State = ToDo
	case unread != nil:
		step.State, step.Lack = Unknown, &Lack{Kind: Balance, AccountID: unread.AccountID, Name: unread.Name}
	case rateMatters && len(unrated) > 0:
		step.State, step.Lack = Unknown, &Lack{Kind: InterestRate, AccountID: unrated[0].AccountID, Name: unrated[0].Name}
	default:
		step.State = Done
	}
	return nil
}

// sorted puts the debts in the order to pay them off: overdrawn accounts, then the others in the order
// picked on Debt or that of the plan. Debts without an exchange rate cannot be compared and come last.
func (h *household) sorted(plan PlanKind, debts []owing) []owing {
	order := h.order
	if !h.picked {
		if order = payoff.Avalanche; plan == BabySteps {
			order = payoff.Snowball
		}
	}
	byID := map[string]owing{}
	groups := make([][]payoff.Debt, 2)
	var overdrawn, apart []owing
	for _, debt := range debts {
		byID[debt.AccountID] = debt
		item := payoff.Debt{ID: debt.AccountID, Balance: debt.base}
		if debt.Rate != nil {
			item.AprPercent = debt.account.RateAPROnOrZero(h.today)
		}
		switch {
		case debt.Overdrawn:
			overdrawn = append(overdrawn, debt)
		case !debt.rated:
			apart = append(apart, debt)
		case debt.Rate == nil && order == payoff.Avalanche:
			groups[1] = append(groups[1], item)
		default:
			groups[0] = append(groups[0], item)
		}
	}
	slices.SortStableFunc(overdrawn, func(a, b owing) int { return cmp.Compare(b.base, a.base) })
	out := overdrawn
	for _, group := range groups {
		for _, debt := range payoff.Focus(group, order) {
			out = append(out, byID[debt.ID])
		}
	}
	return append(out, apart...)
}
