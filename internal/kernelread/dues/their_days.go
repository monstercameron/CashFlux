// SPDX-License-Identifier: MIT

package dues

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// onTheirDays is a list with the bills of debts lowered to what is left of them when their day comes, without those that ask
// for nothing then: moves, and what is entered for a later day, pay some of them before. Which one a transfer pays is decided
// by repay, as for what is booked: nothing here has a rule of its own.
func (b Book) onTheirDays(list []Due, moves []move) ([]Due, error) {
	added := map[string][]domain.Transaction{}
	for _, i := range b.future {
		row := b.Transactions[i]
		for _, id := range []string{row.AccountID, row.BillAccountID} {
			if b.accounts[id].IsLiability() {
				added[id] = nil // its rows have what is entered
			}
		}
	}
	for _, m := range moves {
		if b.accounts[m.to].IsLiability() {
			added[m.to] = append(added[m.to], m.rows...)
		}
	}
	for _, item := range b.Items {
		if item.Active() && item.Autopost {
			if debt, ok := b.payable.Owing(bills.RecurringBill(item.ID)); ok {
				if _, known := added[debt.ID]; !known {
					added[debt.ID] = nil // what somebody sent does not count for a due date that the app books
				}
			}
		}
	}
	if len(added) == 0 {
		return list, nil
	}
	list = slices.Clone(list)
	for id, rows := range added {
		if err := b.lower(list, id, rows); err != nil {
			return nil, err
		}
	}
	return slices.DeleteFunc(list, func(d Due) bool { return d.Amount.IsZero() && b.DebtOf(d) != "" }), nil
}

// RestOnItsDay is Rest of a bill that is open, as Ahead lists it: what is left of it when its day comes. What the app books
// for a debt before that day can leave money that is for this bill.
func (b Book) RestOnItsDay(bill bills.Bill) (money.Money, error) {
	rest, err := b.Rest(bill)
	if err != nil || !rest.IsPositive() || bill.DueDate.Before(b.Today) {
		return rest, err
	}
	if _, pays := b.payable.Owing(bill.AccountID); !pays {
		return rest, nil
	}
	to := dateutil.AddMonths(dateutil.MonthStart(b.Today), 2) // the same list for every bill that a page asks about
	if bill.DueDate.After(to) {
		to = bill.DueDate
	}
	ahead, err := b.Ahead(to)
	if err != nil {
		return rest, err
	}
	for _, d := range ahead {
		if d.BillID == bill.AccountID && d.Named().Equal(bill.Named()) && d.Amount.Currency == rest.Currency {
			rest.Amount = min(rest.Amount, -d.Amount.Amount)
			return rest, nil
		}
	}
	return money.Zero(rest.Currency), nil
}

// DebtOf returns the id of the debt that a due date of a bill pays, and nothing when it pays none. DebtID of a due date is
// empty for a debt without a monthly payment, because what is paid on that one counts for no bill.
func (b Book) DebtOf(d Due) string {
	switch {
	case d.BillID == "":
		return ""
	case d.DebtID != "":
		return d.DebtID
	}
	debt, _ := b.payable.Owing(d.BillID)
	return debt.ID
}

// lower is onTheirDays for the bills of one debt.
func (b Book) lower(list []Due, debtID string, added []domain.Transaction) error {
	var places []int
	var open []bills.Bill
	for i, d := range list {
		if b.DebtOf(d) == debtID {
			places, open = append(places, i), append(open, b.whole(d))
		}
	}
	if len(open) == 0 {
		return nil
	}
	left, err := b.payable.OnTheirDays(b.accounts[debtID], open, added)
	if err != nil {
		return err
	}
	for k, i := range places {
		d := &list[i]
		if d.Amount.Currency == left[k].Currency {
			d.Amount.Amount = max(d.Amount.Amount, -left[k].Amount)
		}
		if d.Value, err = b.Value(d.Amount); err != nil {
			return err
		}
	}
	return nil
}

// whole is the bill of an open due date, with all that it asks for whatever was paid.
func (b Book) whole(d Due) bills.Bill {
	bill := bills.Bill{AccountID: d.BillID, AnchorAccountID: d.DebtID, Name: d.Name, DueDate: d.Day, Scheduled: d.MovedFrom, Amount: absMoney(b.accounts[d.DebtID].PaymentOn(d.Named()))}
	if item, ok := b.items[d.ItemID]; ok {
		bill.Amount = absMoney(item.AmountOn(d.Named()))
	}
	return bill
}
