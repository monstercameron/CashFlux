// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Known is what a budget has to know about a household to tell what the payment of a bill was for.
type Known struct {
	Accounts []domain.Account
	// Categories have the names that tell the interest and fees of a card from what was bought with it.
	Categories []domain.Category
	// Earlier has the periods before the one that is asked about, for a budget whose interest on a debt can wait there for the
	// bill. Without it nothing waits.
	Earlier Earlier
	// Given says what every transfer to a debt paid. Without it only the entries of a period are known, so a card gets no
	// more than what its bill asks for in that time.
	Given Given
}

// Earlier returns what counts from start to before end, and only what keep says yes to when it is not nil.
type Earlier func(start, end time.Time, keep func(*domain.Transaction) bool) []domain.Transaction

// EarlierIn is Earlier for a list.
func EarlierIn(all []domain.Transaction) Earlier {
	return func(start, end time.Time, keep func(*domain.Transaction) bool) []domain.Transaction {
		return keptInPeriod(all, start, end, keep)
	}
}

// Given returns what each transfer to a debt did for bills, by the id of its entry: see repay.Household.Given.
type Given func() (map[string]repay.Given, error)

// told is what Given says, and nothing without it.
func (k Known) told() (map[string]repay.Given, error) {
	if k.Given == nil {
		return nil, nil
	}
	return k.Given()
}

// Known returns what the sums over several budgets have to know besides the entries of their days.
func (in ViewInput) Known() Known {
	if in.Ledger != nil {
		in.Transactions, in.PeriodIndex = *in.Ledger, nil
	}
	return in.known()
}

func (in ViewInput) known() Known {
	earlier := in.Earlier
	if earlier == nil {
		earlier = func(start, end time.Time, keep func(*domain.Transaction) bool) []domain.Transaction {
			return keptInPeriod(in.Transactions, start, CountedUntil(start, end, in.Period.Now), keep)
		}
	}
	return Known{in.Accounts, in.Categories, earlier, in.Given}
}
func (in FlexInput) known() Known {
	return Known{in.Accounts, in.Categories, in.Earlier, in.Given}
}
func (in QuickFillInput) known() Known {
	return Known{Accounts: in.Accounts, Categories: in.Categories, Given: in.Given}
}

// countedBill is a bill that a budget counts, with what was paid for it. Nothing is worked out for one that is spread over
// months: it is paid from what was put aside.
type countedBill struct {
	domain.Recurring
	paid billPaid
}

// pay finds what was paid from start to before end for the bills that the budget counts, in the currency code. interest is
// what the open payments of those bills still have to give back: see debtInterest.
func (one billCounter) pay(recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, code string, rates currency.Rates) ([]countedBill, *debtInterest, error) {
	claimed := make([]bool, len(posted))
	byID := make(map[string]domain.Account, len(known.Accounts))
	for _, account := range known.Accounts {
		byID[account.ID] = account
	}
	interest := &debtInterest{left: map[string]openInterest{}, atEnd: map[string]openInterest{}, of: func(debtID string) (all, atEnd openInterest, several bool, err error) {
		charged, err := one.interestToCover(byID[debtID], recurrings, posted, known, start, end, code, rates)
		if err != nil {
			return all, atEnd, false, err
		}
		waiting, err := one.waiting(byID[debtID], recurrings, known, byID, start, code, rates)
		if err == nil {
			all, err = waiting.and(charged)
		}
		if err == nil && charged != (openInterest{}) {
			atEnd, several, err = one.openAtEnd(byID[debtID], waiting, start, end, recurrings, known, byID, code, rates)
		}
		return all, atEnd, several, err
	}}
	var out []countedBill
	for _, r := range recurrings {
		if !one.counts(r) || r.Amount.IsZero() {
			continue
		}
		if _, err := r.Amount.AbsChecked(); err != nil {
			return nil, nil, fmt.Errorf("recurring %q magnitude: %w", r.ID, err)
		}
		bill := countedBill{Recurring: r}
		if !r.Smooths() {
			var err error
			if bill.paid, err = one.paidIn(r, recurrings, posted, claimed, known, byID, start, end, code, rates); err != nil {
				return nil, nil, err
			}
			if bill.paid.interest, err = interest.from(bill.paid.debt.id, bill.paid.towards, bill.paid.beyond); err != nil {
				return nil, nil, err
			}
			bill.paid.byTransfer -= bill.paid.interest // it is a part of towards, and that is in byTransfer
		}
		out = append(out, bill)
	}
	interest.open = true
	return out, interest, nil
}

// debtInterest is the interest on debts, with their fees, that a budget has in what was spent already. The payment of a bill for such a debt
// covers it, so the bill counts that much less, or the same money would leave the budget twice. In a budget by the week
// that is also the interest of the weeks before, see billCounter.waiting. What was paid gives it back first, and then what
// is still open. See withInterest in CashFlux.BillParts.
type debtInterest struct {
	left map[string]openInterest
	// atEnd is the part that no payment gives back, in days that are several periods of the budget: see billCounter.openAtEnd. It is
	// for what is open, once that is asked about.
	atEnd map[string]openInterest
	open  bool
	// of returns all of the interest and atEnd, and whether there are several periods.
	of func(debtID string) (all, atEnd openInterest, several bool, err error)
}

// openInterest is interest on a debt that no payment has given back yet: what the bills have to cover, and what the debt asks
// for itself covers beside them. A budget counts that payment only for a loan, so nothing is for it on a card.
type openInterest struct{ bills, itself int64 }

func (o openInterest) and(more openInterest) (openInterest, error) {
	bills, err := money.Add(o.bills, more.bills)
	if err != nil {
		return openInterest{}, err
	}
	itself, err := money.Add(o.itself, more.itself)
	return openInterest{bills, itself}, err
}

// cover gives back what an amount covers, of which so much is for no due date of a bill, and returns how much that is. See
// loanCounts in CashFlux.BillParts.
func (o *openInterest) cover(amount, beyond int64) int64 {
	itself := min(o.itself, beyond, amount)
	bills := min(o.bills, amount-itself)
	o.itself, o.bills = o.itself-itself, o.bills-bills
	return itself + bills
}

// from takes the interest of a debt off an amount that goes to it, of which so much is beyond the due dates of its bills, and returns
// how much that is.
func (d *debtInterest) from(debtID string, amount, beyond int64) (int64, error) {
	if debtID == "" || amount <= 0 {
		return 0, nil
	}
	left, seen := d.left[debtID]
	if !seen {
		all, atEnd, several, err := d.of(debtID)
		if err != nil {
			return 0, err
		}
		if left = all; several {
			left, d.atEnd[debtID] = openInterest{max(all.bills-atEnd.bills, 0), max(all.itself-atEnd.itself, 0)}, atEnd
		}
	}
	if atEnd, several := d.atEnd[debtID]; several && d.open {
		left = atEnd
		delete(d.atEnd, debtID)
	}
	taken := left.cover(amount, beyond)
	d.left[debtID] = left
	return taken, nil
}

// interestOf adds up what the budget counts as spent of the interest and fees on a debt, less what was given back. The taxes
// and insurance of a loan are in it: see lookback.PaidWithDebt.
func (one billCounter) interestOf(debt domain.Account, posted []domain.Transaction, categories []domain.Category, start, end time.Time, code string, rates currency.Rates) (int64, error) {
	total := int64(0)
	for _, t := range posted {
		if t.AccountID != debt.ID || !dateutil.InRange(t.Date, start, end) || !lookback.PaidWithDebt(debt, t, nameOf(categories, t.CategoryID)) {
			continue
		}
		spent, counts, err := one.spends(t)
		if err == nil && counts {
			if spent, err = rates.Convert(spent, code); currency.NoRate(err) {
				continue // it is not in what was spent either
			}
			if err == nil {
				total, err = money.Add(total, spent.Amount)
			}
		}
		if err != nil {
			return 0, fmt.Errorf("interest on debt %q: %w", debt.ID, err)
		}
	}
	return max(total, 0), nil
}

// interestToCover is the interest that the bills for a debt have to cover, and what it asks for itself beside them. That covers the
// interest first: of $400.00 with $120.00 of interest nothing is left for a bill of $100.00 on top, which counts in full.
// See interestForBills in CashFlux.BillParts.
func (one billCounter) interestToCover(debt domain.Account, recurrings []domain.Recurring, posted []domain.Transaction, known Known, start, end time.Time, code string, rates currency.Rates) (openInterest, error) {
	charged, err := one.interestOf(debt, posted, known.Categories, start, end, code, rates)
	if err != nil || charged == 0 {
		return openInterest{}, err
	}
	payers, left := bills.PayersOf(known.Accounts, recurrings, rates), int64(0)
	for month := dateutil.MonthStart(start); month.Before(end); month = dateutil.AddMonths(month, 1) {
		asks, beside := payers.BesideIn(debt, month)
		if !beside {
			asks = money.Zero(code)
		}
		if asks, err = rates.Convert(asks, code); err != nil {
			return openInterest{}, fmt.Errorf("what debt %q asks for itself: %w", debt.ID, err)
		}
		more, err := one.beyondAsks(debt, asks.Amount, posted, known, month, start, end, code, rates)
		if err == nil {
			left, err = money.Add(left, more)
		}
		if err != nil {
			return openInterest{}, err
		}
	}
	left = min(max(left, 0), charged)
	if accountkind.OfType(debt.Type) == accountkind.Cards {
		return openInterest{bills: left}, nil
	}
	return openInterest{bills: left, itself: charged - left}, nil
}

// beyondAsks is the interest of a month, as far as it is charged from start to before end, that is more than what the debt asks for
// itself in that month. What was charged in the month before start took its part of that already, so the interest is
// the same however a month is cut into periods: see cut_anywhere in CashFlux.BillParts.
func (one billCounter) beyondAsks(debt domain.Account, asks int64, posted []domain.Transaction, known Known, month, start, end time.Time, code string, rates currency.Rates) (int64, error) {
	before := int64(0)
	if month.Before(start) && known.Earlier != nil {
		rows := known.Earlier(month, start, func(t *domain.Transaction) bool { return t.AccountID == debt.ID && !t.IsTransfer() })
		var err error
		if before, err = one.interestOf(debt, rows, known.Categories, month, start, code, rates); err != nil {
			return 0, err
		}
	}
	now, err := one.interestOf(debt, posted, known.Categories, latest(start, month), earliest(end, dateutil.AddMonths(month, 1)), code, rates)
	if err != nil {
		return 0, err
	}
	whole, err := money.Add(before, now)
	return max(whole-asks, 0) - max(before-asks, 0), err
}

func nameOf(categories []domain.Category, id string) string {
	i := slices.IndexFunc(categories, func(c domain.Category) bool { return c.ID == id })
	if i < 0 {
		return ""
	}
	return categories[i].Name
}

// without is an amount that a bill counts less, and nothing at all when it is zero.
func without(interest int64, code string) money.Money {
	if interest == 0 {
		return money.Money{}
	}
	return money.New(interest, code)
}

// less takes interest off the open payments of a bill, the first ones first, and leaves out those of which nothing is left.
func less(open []OpenPayment, interest int64) []OpenPayment {
	var out []OpenPayment
	for _, payment := range open {
		taken := min(interest, payment.Amount.Amount)
		interest -= taken
		if payment.Amount.Amount -= taken; payment.Amount.IsPositive() {
			out = append(out, payment)
		}
	}
	return out
}

// withoutArchived leaves out the bills for debts that are put away.
func (one billCounter) withoutArchived(accounts []domain.Account) billCounter {
	counts := one.counts
	one.counts = func(bill domain.Recurring) bool { return counts(bill) && !txnclassify.PaysArchived(bill, accounts) }
	return one
}
