// SPDX-License-Identifier: MIT

package saving

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/dateutil"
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

// left is what is left in the usual month, nil when there is none.
func (b Book) left() (*money.Money, error) {
	if !b.Month.Known() {
		return nil, nil
	}
	left, err := b.Month.Income.Sub(b.Month.Spending)
	if err != nil {
		return nil, err
	}
	bills, err := b.debtBills()
	if err != nil {
		return nil, err
	}
	left, err = left.Sub(bills)
	return &left, err
}

// debtBills is what the usual month paid to debts because a bill asks for it. That is a transfer and no
// spending, and still nobody can give it to a goal (#780). Of what went to a debt no more counts than its
// bills come to in a month: the rest was a choice, and can be another one next month. A bill that was
// booked as spending is taken off with the spending, and does not count here. Nor does the interest that
// was added to a loan, which is spending already and paid with the bill. What was bought with a card is
// spending as well, so the bill of a card counts only while a goal pays off what is owed on it.
func (b Book) debtBills() (money.Money, error) {
	total := money.Zero(b.Rates.Base)
	for _, debt := range b.Accounts {
		each := b.owed.Each[debt.ID]
		loan := accountkind.OfType(debt.Type) == accountkind.Loans
		if !each.IsPositive() || !loan && !b.paysOff(debt) {
			continue
		}
		most, err := b.Rates.Convert(each, total.Currency)
		if noRate(err) {
			continue // Nobody can say how much its bills come to.
		}
		if err != nil {
			return total, err
		}
		paid, err := b.usually(func(t domain.Transaction) bool {
			from, _ := b.Account(t.AccountID)
			return t.TransferAccountID == debt.ID && !from.IsLiability()
		})
		if err != nil {
			return total, err
		}
		paid.Amount = min(paid.Amount, most.Amount)
		if loan {
			interest, err := b.usually(func(t domain.Transaction) bool { return t.AccountID == debt.ID && !t.IsTransfer() })
			if err != nil {
				return total, err
			}
			paid.Amount = max(paid.Amount-interest.Amount, 0) // neither is below zero
		}
		if total, err = total.Add(paid); err != nil {
			return total, err
		}
	}
	return total, nil
}

// paysOff reports whether a goal is there to pay off a debt and has not done it.
func (b Book) paysOff(debt domain.Account) bool {
	return slices.ContainsFunc(b.Goals, func(g goalplan.Goal) bool {
		to, pays := b.Debt(g.Goal)
		return pays && to.ID == debt.ID && !g.Reached()
	})
}

// usually is what some transactions took out of their accounts in an average month of the usual one, in the
// household's currency and rounded down.
func (b Book) usually(counts func(domain.Transaction) bool) (money.Money, error) {
	total := money.Zero(b.Rates.Base)
	from, to := b.Month.Flows[0].From, b.Month.Flows[len(b.Month.Flows)-1].To
	for _, t := range b.netted {
		day := dateutil.CalendarDayUTC(t.Date)
		if !t.Amount.IsNegative() || day.Before(from) || day.After(to) || !counts(t) {
			continue
		}
		amount, err := b.Rates.Convert(t.Amount, total.Currency)
		if noRate(err) {
			continue
		}
		if err == nil {
			total, err = total.Sub(amount)
		}
		if err != nil {
			return total, err
		}
	}
	return money.New(total.Amount/int64(b.Month.Months), total.Currency), nil
}
