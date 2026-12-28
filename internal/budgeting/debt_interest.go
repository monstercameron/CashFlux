// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Known is what a budget has to know about a household to tell what the payment of a bill was for.
type Known struct {
	Accounts []domain.Account
	// Categories have the names that tell the interest and fees of a card from what was bought with it.
	Categories []domain.Category
	// Earlier returns what counts from one day to before another in the periods before the one that is asked about, for a
	// budget whose interest on a debt can wait there for the bill. Without it nothing waits.
	Earlier func(start, end time.Time) []domain.Transaction
}

func (in ViewInput) known() Known { return Known{in.Accounts, in.Categories, in.periodTxns} }
func (in FlexInput) known() Known { return Known{Accounts: in.Accounts, Categories: in.Categories} }
func (in QuickFillInput) known() Known {
	return Known{Accounts: in.Accounts, Categories: in.Categories}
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
	interest := &debtInterest{left: map[string]int64{}, of: func(debtID string) (int64, error) {
		own, err := one.interestOf(byID[debtID], posted, known.Categories, start, end, code, rates)
		if err != nil {
			return 0, err
		}
		waiting, err := one.waiting(byID[debtID], recurrings, known, start, code, rates)
		if err != nil {
			return 0, err
		}
		return money.Add(own, waiting)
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
			if bill.paid, err = payBill(one.budget, recurrings, posted, claimed, known.Accounts, byID, r, start, end, code, rates); err != nil {
				return nil, nil, err
			}
			if bill.paid.interest, err = interest.from(bill.paid.debt.id, bill.paid.towards); err != nil {
				return nil, nil, err
			}
			bill.paid.byTransfer -= bill.paid.interest // it is a part of towards, and that is in byTransfer
		}
		out = append(out, bill)
	}
	return out, interest, nil
}

// debtInterest is the interest on debts, with their fees, that a budget has in what was spent already. The payment of a bill for such a debt
// covers it, so the bill counts that much less, or the same money would leave the budget twice. In a budget by the week
// that is also the interest of the weeks before, see billCounter.waiting. What was paid gives it back first, and then what
// is still open. See withInterest in CashFlux.BillParts.
type debtInterest struct {
	left map[string]int64
	of   func(debtID string) (int64, error)
}

// from takes the interest of a debt off an amount that goes to it, and returns how much that is.
func (d *debtInterest) from(debtID string, amount int64) (int64, error) {
	if debtID == "" || amount <= 0 {
		return 0, nil
	}
	left, seen := d.left[debtID]
	if !seen {
		var err error
		if left, err = d.of(debtID); err != nil {
			return 0, err
		}
	}
	taken := min(left, amount)
	d.left[debtID] = left - taken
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
			if spent, err = rates.Convert(spent, code); isRateErr(err) {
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
