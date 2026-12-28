// SPDX-License-Identifier: MIT

package saving

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/lookback"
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
// booked as spending is taken off with the spending, and does not count here. Nor do the interest and
// fees that were added to a debt, which is spending already and paid with the bill. What was bought with a card is
// spending as well, so the bill of a card counts with what was paid beyond that.
//
// What a goal asks for to pay off a debt has the interest in it that the bills do not pay. So that part of the
// spending comes back here, below zero, or the goal would find it a second time. For a card see chargedOn.
func (b Book) debtBills() (money.Money, error) {
	total := money.Zero(b.Rates.Base)
	asked, err := b.debtGoalAsks()
	if err != nil {
		return total, err
	}
	var rows []domain.Transaction
	for _, debt := range b.Accounts {
		loan := accountkind.OfType(debt.Type) == accountkind.Loans
		most, known, err := b.billsOf(debt)
		if err != nil {
			return total, err
		}
		if !known || most.IsZero() && asked[debt.ID] == 0 {
			continue
		}
		if !loan {
			interest, err := b.chargedOn(debt)
			if err != nil {
				return total, err
			}
			if asked[debt.ID] > 0 && !b.paysInterest(debt) {
				interest = 0 // the goal asks for it once it is entered
			}
			credited, err := b.creditedTo(debt)
			if err != nil {
				return total, err
			}
			months := int64(b.Month.Months)
			interest /= months
			beyond := min((b.Month.PaidOff.Cards[debt.ID].Amount+credited)/months+interest, most.Amount) - interest
			if asked[debt.ID] == 0 {
				beyond = max(beyond, 0)
			}
			if total, err = total.Add(money.New(beyond, total.Currency)); err != nil {
				return total, err
			}
			continue
		}
		if rows == nil {
			rows = b.usuallyRows()
		}
		paid, err := b.usuallyFrom(rows, func(t domain.Transaction) bool {
			from, _ := b.Account(t.AccountID)
			return t.TransferAccountID == debt.ID && t.Amount.IsNegative() && !from.IsLiability()
		})
		if err != nil {
			return total, err
		}
		interest, err := b.chargedOn(debt)
		if err != nil {
			return total, err
		}
		paid.Amount = min(paid.Amount, most.Amount) - interest/int64(b.Month.Months) // neither is below zero
		if asked[debt.ID] == 0 {
			paid.Amount = max(paid.Amount, 0)
		}
		if total, err = total.Add(paid); err != nil {
			return total, err
		}
	}
	return total, nil
}

// billsOf is what the bills for a debt come to in a month, in the household's currency. known is false when
// nobody can say that for want of an exchange rate.
func (b Book) billsOf(debt domain.Account) (each money.Money, known bool, err error) {
	each = b.owed.Each[debt.ID]
	if !each.IsPositive() {
		return money.Zero(b.Rates.Base), true, nil
	}
	each, err = b.Rates.Convert(each, b.Rates.Base)
	if noRate(err) {
		return money.Zero(b.Rates.Base), false, nil
	}
	return each, err == nil, err
}

// usuallyRows returns the transactions within the whole months of the usual month,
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
		if day := dateutil.CalendarDayUTC(t.Date); !day.Before(from) && !day.After(to) {
			out = append(out, *t)
		}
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

// DebtGoalOverlap returns the part of what the usual month pays to debts beyond their monthly bills that
// active payoff goals ask for as well, in the household's currency. Planning takes it off Pace.Debts so
// that a voluntary payment is not counted once in Debts and again in Goals (#852). All of what was paid beyond
// the bills counts, also what went to the interest of a loan, its taxes and its insurance: a goal asks for those
// as well. They are spending already, so Pace.Debts can be below zero afterwards and gives them back. The interest
// of a card is such spending too, see chargedOn.
func (b Book) DebtGoalOverlap() (money.Money, error) {
	zero := money.Zero(b.Rates.Base)
	if !b.Month.Known() {
		return zero, nil
	}
	asked, err := b.debtGoalAsks()
	if err != nil || len(asked) == 0 {
		return zero, err
	}
	months, overlap := int64(b.Month.Months), int64(0)
	for _, debt := range b.Accounts {
		want := asked[debt.ID]
		if want <= 0 {
			continue
		}
		paid, err := b.paidTo(debt)
		if err != nil {
			return zero, err
		}
		bill, _, err := b.billsOf(debt)
		if err != nil {
			return zero, err
		}
		extra := max(paid-capMul(bill.Amount, months, paid), 0)
		if overlap, err = money.Add(overlap, capMul(want, months, extra)); err != nil {
			return zero, err
		}
	}
	return money.New(overlap, zero.Currency).MulDiv(1, months, money.RoundHalfAwayFromZero)
}

// paidTo returns what the months of the usual month paid to a debt together, as TypicalMonth.Cost counts it.
// A card has only what was paid beyond what was bought, and the interest that a goal for it pays.
func (b Book) paidTo(debt domain.Account) (int64, error) {
	if accountkind.OfType(debt.Type) != accountkind.Loans {
		if !b.paysInterest(debt) {
			return b.Month.PaidOff.Cards[debt.ID].Amount, nil
		}
		interest, err := b.chargedOn(debt)
		if err != nil {
			return 0, err
		}
		return money.Add(b.Month.PaidOff.Cards[debt.ID].Amount, interest)
	}
	paid, err := b.sumUsuallyFrom(b.usuallyRows(), func(t domain.Transaction) bool {
		from, _ := b.Account(t.AccountID)
		return t.TransferAccountID == debt.ID && t.Amount.IsNegative() && accountkind.OfType(from.Type) != accountkind.Loans
	})
	return paid.Amount, err
}

// chargedOn is what the months of the usual month spent together on the interest and fees of a debt, less what the bank gave
// back of them, in the household's currency. The bank charges it, and somebody enters it as spending. A payment on the debt
// covers it, so whatever counts such a payment, a bill or the part of a goal, gives this back.
func (b Book) chargedOn(debt domain.Account) (int64, error) {
	spent, err := b.sumUsuallyFrom(b.usuallyRows(), func(t domain.Transaction) bool {
		return t.AccountID == debt.ID && t.CountsInReports() && lookback.PaidWithDebt(debt, t, b.categories[t.CategoryID])
	})
	return max(spent.Amount, 0), err
}

// creditedTo is what the months of the usual month had together as income on a card, as cash back that the bank takes off what
// is owed, in the household's currency. It is in the income, and it paid a part of the card, so no goal can have it.
func (b Book) creditedTo(card domain.Account) (int64, error) {
	credits, err := b.sumUsuallyFrom(b.usuallyRows(), func(t domain.Transaction) bool {
		return t.AccountID == card.ID && t.Amount.IsPositive() && !t.IsTransfer() && !t.IsBalanceCheckpoint() && !t.IsMoneyBack() && t.CountsInReports()
	})
	return -credits.Amount, err
}

// chargedBeyondBills is what the usual month spent on the interest and fees of debts beyond the bills that pay them, in the
// household's currency. A goal for the debt pays all of them. See interest_once in CashFlux.BillParts.
func (b Book) chargedBeyondBills() (money.Money, error) {
	total := money.Zero(b.Rates.Base)
	asked, err := b.debtGoalAsks()
	for i := 0; err == nil && i < len(b.Accounts); i++ {
		debt := b.Accounts[i]
		bill, known, billErr := b.billsOf(debt)
		if err = billErr; err != nil || !known || !bill.IsPositive() || asked[debt.ID] > 0 {
			continue
		}
		charged, chargedErr := b.chargedOn(debt)
		if err = chargedErr; err == nil {
			total, err = total.Add(money.New(max(charged/int64(b.Month.Months)-bill.Amount, 0), total.Currency))
		}
	}
	return total, err
}

// paysInterest reports whether a goal that pays off a card asks for the interest of the months to come as well: it counts on
// the rate of the card, or somebody said what it gets a month, and the interest is a part of that. A goal with a
// day for a card without a rate asks for the interest once it is entered, and for none before.
func (b Book) paysInterest(debt domain.Account) bool {
	return slices.ContainsFunc(b.Goals, func(g goalplan.Goal) bool {
		return g.DebtID == debt.ID && asksForDebt(g) && (g.DebtAPR > 0 || g.MonthlyContribution.IsPositive())
	})
}

// asksForDebt reports whether a goal pays off a debt and has a part of each month.
func asksForDebt(g goalplan.Goal) bool {
	return g.DebtID != "" && !g.Archived && !g.Reached() && g.Known() && g.Part != nil
}

func (b Book) debtGoalAsks() (map[string]int64, error) {
	asked := map[string]int64{}
	for _, g := range b.Goals {
		if !asksForDebt(g) {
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
