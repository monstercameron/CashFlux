// SPDX-License-Identifier: MIT

package kernelread

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Late is a payment whose day has passed and that somebody has to make, by the rule of Bills. A payment that can
// still be booked, or of which a part came in, is not late, and neither is one of a debt for which no payment was
// ever entered.
type Late struct {
	// BillID names the bill as in bills.Bill: "recurring:" and the id of an item, or the id of a debt.
	BillID string
	// ToDebt means that BillID is the debt, and a transfer to it pays the bill.
	ToDebt bool
	// DebtID is the debt that it pays, and empty when it pays none.
	DebtID, Name string
	Day          time.Time
	// Amount is what is still to be paid, above zero.
	Amount money.Money
}

// Unpaid returns the payments that are late and those that nobody has made up to and including until, each with
// what is still to be paid, soonest first. The accounts and items are all of the household's.
func Unpaid(payable repay.Household, accounts []domain.Account, items []domain.Recurring, today, until time.Time, rates currency.Rates) ([]bills.Bill, error) {
	unpaid, err := bills.Outstanding(accounts, items, payable.Settled, today, until, rates)
	if err != nil {
		return nil, err
	}
	if unpaid, err = bills.Left(unpaid, payable.Rest); err != nil {
		return nil, err
	}
	return bills.WithBehind(unpaid, accounts, payable.Behind)
}

// LateOf returns the payments that are late, the one that waits longest first. The accounts and items are all of
// the household's.
func LateOf(payable repay.Household, accounts []domain.Account, items []domain.Recurring, today time.Time, rates currency.Rates) ([]Late, error) {
	unpaid, err := Unpaid(payable, accounts, items, today, today, rates)
	if err != nil {
		return nil, err
	}
	var out []Late
	for _, bill := range unpaid {
		if bill.DueDate.Before(today) && !bill.Waiting {
			out = append(out, Late{BillID: bill.AccountID, ToDebt: bills.OfDebt(bill.AccountID), DebtID: debtOf(bill, payable, items), Name: bill.Name, Day: bill.DueDate, Amount: bill.Amount})
		}
	}
	return out, nil
}

// Late returns the payments of the household that are late, as LateOf.
func (d *Debts) Late() ([]Late, error) { return LateOf(d.bills, d.accounts, d.items, d.Today, d.Rates) }

// LateOn returns those of some late payments that are for a debt.
func LateOn(late []Late, debtID string) []Late {
	var out []Late
	for _, l := range late {
		if l.DebtID == debtID {
			out = append(out, l)
		}
	}
	return out
}

// debtOf returns the debt that a bill pays, also when another bill stands for its payment and this one is extra.
func debtOf(bill bills.Bill, payable repay.Household, items []domain.Recurring) string {
	itemID, repeats := bills.RecurringIDFromAccount(bill.AccountID)
	if !repeats {
		return bill.AccountID
	}
	if debt, ok := payable.Debt(bill.AccountID); ok {
		return cmp.Or(bill.AnchorAccountID, debt.ID)
	}
	pays := ""
	if at := slices.IndexFunc(items, func(item domain.Recurring) bool { return item.ID == itemID }); at >= 0 {
		pays = items[at].PaysAccountID
	}
	return cmp.Or(bill.AnchorAccountID, pays)
}
