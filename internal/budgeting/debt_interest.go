// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/smoothing"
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
	// Weeks says how days fall into the weeks of a budget that has none of its own.
	Weeks Grid
	// Given says what every transfer to a debt paid. Without it only the entries of a period are known, so a card gets no
	// more than what its bill asks for in that time.
	Given Given
	// Matched says which due date of a bill each payment belongs to, from bill-match links and
	// booked recurring payments: see bills.MatchesOf.
	Matched bills.Matches
	// trails has the interest that was followed already. Nil follows it each time.
	trails *trails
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
	in = in.follows()
	earlier := in.Earlier
	if earlier == nil {
		earlier = func(start, end time.Time, keep func(*domain.Transaction) bool) []domain.Transaction {
			return keptInPeriod(in.Transactions, start, CountedUntil(start, end, in.Period.Now), keep)
		}
	}
	known := knownOf(in.Accounts, in.Categories, earlier, Grid{WeekStart: in.Period.WeekStart, Payday: in.Period.PayCycleAnchor}, in.Given)
	known.Matched = in.Matched
	known.trails = &in.Followed.trails
	return known
}
func (in FlexInput) known() Known {
	known := knownOf(in.Accounts, in.Categories, in.Earlier, Grid{}, in.Given) // it counts by the month
	known.Matched = in.Matched
	return known
}
func (in QuickFillInput) known() Known {
	known := knownOf(in.Accounts, in.Categories, nil, Grid{WeekStart: in.WeekStart, Payday: in.PayAnchor}, in.Given)
	known.Matched = in.Matched
	return known
}

func knownOf(accounts []domain.Account, categories []domain.Category, earlier Earlier, weeks Grid, given Given) Known {
	return Known{Accounts: accounts, Categories: categories, Earlier: earlier, Weeks: weeks, Given: given, trails: &trails{byKey: map[string]*interestTrail{}}}
}

// countedBill is a bill that a budget counts, with what was paid for it. Nothing is worked out for one that is spread over
// months: it is paid from what was put aside.
type countedBill struct {
	domain.Recurring
	// spread says that money was put aside for it at the time. Its paid has only what was more than that.
	spread bool
	paid   billPaid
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
		trail, err := one.trailOf(byID[debtID], recurrings, known, byID, code, rates)
		if err != nil {
			return all, atEnd, false, err
		}
		open, err := trail.before(start)
		if err != nil {
			return all, atEnd, false, err
		}
		charged, err := trail.charged(posted, start, end)
		if err == nil {
			all, err = open.openInterest.and(charged)
		}
		if err == nil && charged != (openInterest{}) {
			atEnd, several, err = trail.after(open, start, end)
		}
		return all, atEnd, several, err
	}}
	var out []countedBill
	var err error
	var payments map[string][]spreadPayment
	for _, r := range recurrings {
		if !one.countsEver(r) {
			continue
		}
		var fund smoothing.Fund
		if r.EverSpread() {
			if payments == nil {
				payments = spreadPayments(posted, known, start, end)
			}
			if len(payments[r.ID]) > 0 {
				fund, err = known.fundOf(r, end, code, rates)
			}
			if err != nil {
				return nil, nil, err
			}
		}
		others := withoutTransfers(posted, payments[r.ID])
		for _, then := range billTimes(r, start, end) {
			bill := countedBill{Recurring: then.bill, spread: then.spread}
			bill.paid.start, bill.paid.end = then.start, then.end
			booked, fromFund := int64(0), int64(0) // by transfers of which nobody has to guess the bill
			if r.EverSpread() {
				booked, fromFund, err = one.transfersOfSpread(r, fund, payments[r.ID], posted, then.start, then.end, code, rates)
				if err != nil {
					return nil, nil, fmt.Errorf("transfer-paid smoothed recurring %q: %w", r.ID, err)
				}
			}
			if !then.spread && one.counts(then.bill) && !then.bill.Amount.IsZero() {
				if _, err := then.bill.Amount.AbsChecked(); err != nil {
					return nil, nil, fmt.Errorf("recurring %q magnitude: %w", r.ID, err)
				}
				if bill.paid, err = one.paidIn(then.bill, recurrings, others, claimed, known, byID, then.start, then.end, code, rates); err != nil {
					return nil, nil, err
				}
				if bill.paid.towards, err = money.Add(bill.paid.towards, booked); err != nil {
					return nil, nil, err
				}
				if bill.paid.interest, err = interest.from(bill.paid.debt.id, bill.paid.towards, bill.paid.beyond); err != nil {
					return nil, nil, err
				}
				bill.paid.byTransfer -= bill.paid.interest // it is a part of towards, and that is in byTransfer
				bill.paid.settled = func(day time.Time) bool {
					_, aside := r.Versions().OwnerOf(r.ScheduledOn(day))
					return aside
				}
			} else if booked == 0 {
				continue
			}
			bill.paid.byTransfer = max(bill.paid.byTransfer+booked-fromFund, 0)
			out = append(out, bill)
		}
	}
	interest.open = true
	return out, interest, nil
}

// debtInterest is the interest on debts, with their fees, that a budget has in what was spent already. The payment of a bill for such a debt
// covers it, so the bill counts that much less, or the same money would leave the budget twice. In a budget by the week
// that is also the interest of the weeks before, see interestTrail. What was paid gives it back first, and then what
// is still open. See withInterest in CashFlux.BillParts.
type debtInterest struct {
	left map[string]openInterest
	// atEnd is the part that no payment gives back, in days that are several periods of the budget: see interestTrail.after. It is
	// for what is open, once that is asked about.
	atEnd map[string]openInterest
	open  bool
	// of returns all of the interest and atEnd, and whether there are several periods.
	of func(debtID string) (all, atEnd openInterest, several bool, err error)
}

// openInterest is interest on a debt that no payment has given back yet: what the bills have to cover, and what the debt asks
// for itself covers beside them. A budget counts that payment only for a loan, so nothing is for it on a card. Below zero, the bank gave
// back what a payment had covered: that is taken off what was spent, so the next payment counts that much more.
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
	if amount <= 0 {
		return 0
	}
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
			left, d.atEnd[debtID] = openInterest{all.bills - atEnd.bills, all.itself - atEnd.itself}, atEnd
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

// interestOf adds up what the budget counts as spent of the interest and fees on a debt, less what was given back, also when that is more. The taxes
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
	return total, nil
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

// less takes interest off the open payments of a bill, or adds it below zero, the first ones first, and leaves out those of which nothing is left.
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
