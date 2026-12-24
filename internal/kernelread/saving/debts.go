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
	var rows []domain.Transaction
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
		if rows == nil {
			rows = b.usuallyRows()
		}
		paid, err := b.usuallyFrom(rows, func(t domain.Transaction) bool {
			from, _ := b.Account(t.AccountID)
			return t.TransferAccountID == debt.ID && !from.IsLiability()
		})
		if err != nil {
			return total, err
		}
		paid.Amount = min(paid.Amount, most.Amount)
		if loan {
			interest, err := b.usuallyFrom(rows, func(t domain.Transaction) bool { return t.AccountID == debt.ID && !t.IsTransfer() })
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

// usuallyRows returns the negative transactions within the whole months of the usual month,
// scanned once in work() so repeated debt checks avoid repeated calendar-day conversions.
func (b Book) usuallyRows() []domain.Transaction {
	if b.usualRead {
		return b.usual
	}
	return b.computeUsuallyRows()
}

func (b Book) computeUsuallyRows() []domain.Transaction {
	from, to := b.Month.Flows[0].From, b.Month.Flows[len(b.Month.Flows)-1].To
	out := make([]domain.Transaction, 0)
	for i := range b.netted {
		t := &b.netted[i]
		if !t.Amount.IsNegative() {
			continue
		}
		day := dateutil.CalendarDayUTC(t.Date)
		if day.Before(from) || day.After(to) {
			continue
		}
		out = append(out, *t)
	}
	return out
}

func (b Book) usuallyFrom(rows []domain.Transaction, counts func(domain.Transaction) bool) (money.Money, error) {
	total, err := b.sumUsuallyFrom(rows, counts)
	if err != nil {
		return total, err
	}
	return money.New(total.Amount/int64(b.Month.Months), total.Currency), nil
}

func (b Book) sumUsuallyFrom(rows []domain.Transaction, counts func(domain.Transaction) bool) (money.Money, error) {
	total := money.Zero(b.Rates.Base)
	for i := range rows {
		t := &rows[i]
		if !counts(*t) {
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
	return total, nil
}

// DebtGoalOverlap returns the part of the usual month's loan payments beyond their monthly bills that
// active payoff goals ask for as well, in the household's currency. Planning takes it off Pace.Debts so
// that a voluntary loan payment is not counted once in Debts and again in Goals (#852).
func (b Book) DebtGoalOverlap() (money.Money, error) {
	zero := money.Zero(b.Rates.Base)
	if !b.Month.Known() {
		return zero, nil
	}
	asked, err := b.debtGoalAsks()
	if err != nil || len(asked) == 0 {
		return zero, err
	}
	rows := b.usuallyRows()
	months := int64(b.Month.Months)
	overlap := int64(0)
	for _, debt := range b.Accounts {
		want := asked[debt.ID]
		if want <= 0 || accountkind.OfType(debt.Type) != accountkind.Loans {
			continue
		}
		paid, err := b.sumUsuallyFrom(rows, func(t domain.Transaction) bool {
			from, _ := b.Account(t.AccountID)
			return t.TransferAccountID == debt.ID && accountkind.OfType(from.Type) != accountkind.Loans
		})
		if err != nil {
			return zero, err
		}
		if !paid.IsPositive() {
			continue
		}
		interest, err := b.sumUsuallyFrom(rows, func(t domain.Transaction) bool { return t.AccountID == debt.ID && !t.IsTransfer() })
		if err != nil {
			return zero, err
		}
		bill := int64(0)
		if each := b.owed.Each[debt.ID]; each.IsPositive() {
			converted, err := b.Rates.Convert(each, zero.Currency)
			if err != nil && !noRate(err) {
				return zero, err
			}
			if err == nil {
				bill = capMul(converted.Amount, months, paid.Amount)
			}
		}
		extra := max(paid.Amount-max(bill, interest.Amount), 0)
		if overlap, err = money.Add(overlap, capMul(want, months, extra)); err != nil {
			return zero, err
		}
	}
	return money.New(overlap, zero.Currency).MulDiv(1, months, money.RoundHalfAwayFromZero)
}

func (b Book) debtGoalAsks() (map[string]int64, error) {
	asked := map[string]int64{}
	for _, g := range b.Goals {
		if g.DebtID == "" || g.Archived || g.Reached() || !g.Known() || g.Part == nil {
			continue
		}
		each, err := b.Value(*g.Next())
		if err != nil {
			return nil, err
		}
		if each == nil || !each.IsPositive() {
			continue
		}
		if asked[g.DebtID], err = money.Add(asked[g.DebtID], each.Amount); err != nil {
			return nil, err
		}
	}
	return asked, nil
}

// capMul returns min(a*n, limit) without overflowing when a, n > 0 and limit >= 0.
func capMul(a, n, limit int64) int64 {
	if a <= 0 || limit <= 0 {
		return 0
	}
	if a > limit/n {
		return limit
	}
	return a * n
}
