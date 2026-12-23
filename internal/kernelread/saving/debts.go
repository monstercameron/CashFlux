// SPDX-License-Identifier: MIT

package saving

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smoothing"
)

// Debt returns the debt that a goal pays off. Its account is that of the goal, and nothing is set aside
// for such a goal: it has what was paid off.
func (b Book) Debt(goal domain.Goal) (domain.Account, bool) { return goalplan.DebtOf(goal, b.Accounts) }

// Owed is what is owed on a debt at the end of today, and below zero when more was paid than that.
func (b Book) Owed(debt domain.Account) (money.Money, error) {
	return goalplan.Owed(debt, b.balances[debt.ID])
}

// AsksFor returns the debt that a goal looks like, while nobody has said whether it pays that debt off.
// Until then the two may be one and the same money, so no page suggests money for both: the debt can have
// it, and the goal waits for the answer (#734).
func (b Book) AsksFor(goal domain.Goal) (domain.Account, bool) {
	debt, ok := b.asks[goal.ID]
	return debt, ok
}

// questions finds the goals that look like a debt.
func (b *Book) questions() error {
	b.asks = map[string]domain.Account{}
	var debts []domain.Account
	for _, a := range b.Accounts {
		if !a.IsLiability() || a.Archived || a.Type == domain.TypeUtilities {
			continue
		}
		owed, err := b.Owed(a)
		if err != nil {
			return err
		}
		if owed.IsPositive() {
			debts = append(debts, a)
		}
	}
	for _, g := range b.Goals {
		if _, pays := b.Debt(g.Goal); pays || g.Archived || g.Reached() || smoothing.SmoothingRecurringID(g.Goal) != "" {
			continue
		}
		left := slices.DeleteFunc(slices.Clone(debts), func(a domain.Account) bool { return slices.Contains(g.NotDebts, a.ID) })
		if debt, ok := goalplan.SeemsToPay(g.Goal, left); ok {
			b.asks[g.ID] = debt
		}
	}
	return nil
}
