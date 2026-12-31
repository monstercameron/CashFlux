// SPDX-License-Identifier: MIT

package dues

import (
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringview"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Regular is an amount that comes back, by month and by year.
type Regular struct{ Month, Year kernel.Total }

// Regular returns what the items in use bring in and what they and the minimum payments cost, both
// above zero. Each yearly total is the sum of the items' yearly amounts, and each monthly total is
// a twelfth of that yearly sum, rounded once at the end (docs/adr/0002-money.md, rule 3).
func (b Book) Regular() (in, out Regular, err error) {
	var years []Due
	add := func(amount money.Money, cadence domain.RecurringCadence) error {
		_, year, err := b.Worth(amount, cadence)
		years = append(years, Due{Amount: amount, Value: year})
		return err
	}
	for _, item := range b.Items {
		if waits, err := b.Waits(item); err != nil {
			return in, out, err
		} else if !item.Active() || waits != "" {
			continue
		}
		if err := add(item.Amount, item.Cadence); err != nil {
			return in, out, err
		}
	}
	minimums, err := b.Minimums()
	if err != nil {
		return in, out, err
	}
	for _, d := range minimums {
		if err := add(d.Amount, domain.CadenceMonthly); err != nil {
			return in, out, err
		}
	}
	if in.Year, out.Year, err = b.Sums(years); err != nil {
		return in, out, err
	}
	if in, err = regular(in.Year); err != nil {
		return in, out, err
	}
	out, err = regular(out.Year)
	return in, out, err
}

func regular(year kernel.Total) (Regular, error) {
	month, err := recurringview.Monthly(year.Amount)
	return Regular{Month: kernel.Total{Amount: month, Missing: year.Missing}, Year: year}, err
}

// Worth returns what an amount that comes back comes to by month and by year in the household's
// currency, with its sign. The year is rounded once and the month is a twelfth of it. Both are nil
// without an exchange rate.
func (b Book) Worth(amount money.Money, cadence domain.RecurringCadence) (month, year *money.Money, err error) {
	exact, err := recurringview.Yearly(amount, cadence)
	if err != nil {
		return nil, nil, err
	}
	if year, err = b.Value(exact); err != nil || year == nil {
		return nil, nil, err
	}
	twelfth, err := recurringview.Monthly(*year)
	return &twelfth, year, err
}

// Wait says why nothing is due of an item that is in use.
type Wait string

// The reasons.
const (
	WaitsPaidOff  Wait = "paidOff"  // nothing is owed on the debt that it pays
	WaitsArchived Wait = "archived" // that debt is archived
	WaitsEnds     Wait = "ends"     // the other bills of that debt pay it off before
)

// Waits reports why an item has nothing to pay at the moment, and is empty for one that has. Such an item is no
// regular payment until that changes.
func (b Book) Waits(item domain.Recurring) (Wait, error) {
	if txnclassify.PaysArchived(item, b.Accounts) {
		return WaitsArchived, nil
	}
	billID := bills.RecurringBill(item.ID)
	if over, err := b.payable.OwesNothing(billID); err != nil || over {
		return WaitsPaidOff, err
	}
	if item.NextDue.IsZero() || !item.Active() {
		return "", nil
	}
	if ends, err := b.payable.NothingLeft(billID, item.NextDue); err != nil || ends {
		return WaitsEnds, err
	}
	return "", nil
}

// Minimums returns the first open minimum payment of every debt that has one, owes something and has no item that
// pays it. It has the whole minimum: what is left of this month's payment is not what the debt costs by month. One
// that was paid ahead is in it all the same, however far away its next day is.
func (b Book) Minimums() ([]Due, error) {
	var out []Due
	for _, account := range b.Accounts {
		bill, ok, err := b.minimum(account)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		state := Open
		if bill.DueDate.Before(b.Today) {
			state = stateOf(bill)
		}
		d, err := b.bill(bill, state)
		if err != nil {
			return nil, err
		}
		if d.Amount, err = absMoney(account.MinPayment).NegChecked(); err != nil {
			return nil, err
		}
		if d.Value, err = b.Value(d.Amount); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	byDay(out)
	return out, nil
}

// paidAhead bounds how many due dates in a row are looked at for one that is open.
const paidAhead = 600

// minimum returns the first open payment of a debt by itself, and false when it has none.
func (b Book) minimum(account domain.Account) (bills.Bill, bool, error) {
	if account.Archived || !account.IsLiability() || account.Type == domain.TypeUtilities || account.DueDayOfMonth <= 0 || account.MinPayment.IsZero() || b.payable.PaidByItem(account) {
		return bills.Bill{}, false, nil
	}
	if behind, ok := b.behind[account.ID]; ok {
		return behind, true, nil
	}
	from := b.Today
	if begins := dateutil.CalendarDayUTC(account.OriginationDate); !account.OriginationDate.IsZero() && begins.After(from) {
		from = begins
	}
	due := bills.NextDue(account.DueDayOfMonth, from)
	for range paidAhead {
		if nothing, err := b.payable.NothingLeft(account.ID, due); err != nil || nothing {
			return bills.Bill{}, false, err
		}
		done, err := b.Settled(account.ID, due)
		if err != nil {
			return bills.Bill{}, false, err
		}
		if !done {
			break
		}
		due = bills.NextDue(account.DueDayOfMonth, due.AddDate(0, 0, 1))
	}
	return bills.Bill{AccountID: account.ID, Name: account.Name, Amount: absMoney(account.PaymentOn(due)), DueDate: due}, true, nil
}
