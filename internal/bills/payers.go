// SPDX-License-Identifier: MIT

package bills

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Payers says which bills pay which debts, and which debts need no line of their own because of it.
//
// A loan or card asks for its minimum payment every month, and a bill of the household may be what pays
// it. When the bills of a debt that come at least once a month are meant to be that payment, they stand for
// it: the debt is not listed on top of them, on whatever day and with whatever amount they pay it. They are when they
// cover it (Covers), or did when they were saved: neither an exchange rate nor a payment that goes up makes something
// extra of them. Bills that come to clearly less, or that come less often, are extra, and the debt still asks for its own.
//
// A bill that is only guessed to pay a debt says which one, and replaces nothing here: DedupeObligations
// takes it for the payment of the debt when day and amount are the same. Its link is saved with its first
// payment.
//
// formal/lean/CashFlux/BillDebt.lean proves that such a debt is counted once, and that a bill never takes
// the place of a debt that it does not pay.
type Payers struct {
	// debts are the debts by the id of the bill that pays them.
	debts map[string]domain.Account
	// covers has the debts that their bills stand for.
	covers map[string]cover
	// linked has the bills that are linked to a debt and come at least once a month, by the id of the debt.
	linked map[string][]domain.Recurring
	// past works the same out for months from before an amount or an exchange rate changed. It is nil when none did.
	past *pastPayers
}

type cover struct {
	// from is the first month in which a bill of the debt is still to be paid.
	from time.Time
	// items are the bills, by id.
	items []domain.Recurring
}

// PayersOf works that out for the accounts and bills of a household. What each bill pays is the answer of
// txnclassify.DebtPaidBy. A bill in another currency than its debt is compared by rates; without a rate for
// it, it is taken to reach the payment, because nobody would link it otherwise.
//
// It is about the amounts and exchange rates of now. In has those of another month.
func PayersOf(accounts []domain.Account, items []domain.Recurring, rates currency.Rates) Payers {
	p := payersOf(accounts, items, func(debt domain.Account, items []domain.Recurring) bool {
		return reaches(items, debt.MinPayment, rates) || meant(items, debt, rates)
	})
	p.past = pastOf(p, accounts, items, rates)
	return p
}

func payersOf(accounts []domain.Account, items []domain.Recurring, stand func(debt domain.Account, items []domain.Recurring) bool) Payers {
	p := Payers{debts: map[string]domain.Account{}, covers: map[string]cover{}}
	paying := map[string][]domain.Recurring{}
	for _, item := range items {
		debt, ok := txnclassify.DebtPaidBy(item, accounts)
		if !ok {
			continue
		}
		p.debts[item.ID] = debt
		if item.PaysAccountID != "" && item.Active() && item.Label != "" && !item.NextDue.IsZero() && item.Cadence.Months() <= 1 {
			paying[debt.ID] = append(paying[debt.ID], item)
		}
	}
	p.linked = paying
	for id, items := range paying {
		if !stand(p.debts[items[0].ID], items) {
			continue
		}
		slices.SortFunc(items, func(a, b domain.Recurring) int { return a.NextDue.Compare(b.NextDue) })
		p.covers[id] = cover{from: dateutil.MonthStart(dateutil.CalendarDayUTC(items[0].NextDue)), items: items}
	}
	return p
}

// usualPayments is how many payments a debt is taken to have left when nobody knows it: Covers then lets a bill be one
// percent short.
const usualPayments = 100

// Covers reports whether an amount that is paid regularly is meant to be a payment: it is as much, or so little less
// that paying it takes at most one payment more in the end, as when somebody rounded it. left is how many payments
// are left, or zero when nobody knows. formal/lean/CashFlux/BillDebt.lean has the rule.
func Covers(paid, payment int64, left int) bool {
	if paid >= payment {
		return true
	}
	if left <= 0 {
		left = usualPayments
	}
	short, err := money.Mul(payment-max(0, paid), int64(left))
	return err == nil && short < payment
}

// meant reports whether bills covered the payment of a debt on the day on which the last of them, or the payment, was
// saved. A payment that more than doubled since says that they are something else by now. When nobody knows the day of
// a bill, any of the exchange rates and payments that there were will do.
func meant(items []domain.Recurring, debt domain.Account, rates currency.Rates) bool {
	saved, known := time.Time{}, true
	for _, item := range items {
		since := dateutil.CalendarDayUTC(item.CreatedAt)
		if n := len(item.PastAmounts); n > 0 {
			since = dateutil.CalendarDayUTC(item.PastAmounts[n-1].Until).AddDate(0, 0, 1)
		} else if item.CreatedAt.IsZero() {
			known = false
		}
		if since.After(saved) {
			saved = since
		}
	}
	did := func(payment money.Money, tables []currency.Rates) bool {
		doubled, err := money.Mul(absMoney(payment).Amount, 2)
		return err == nil && absMoney(debt.MinPayment).Amount <= doubled && slices.ContainsFunc(tables, func(rates currency.Rates) bool {
			return !unrated(items, payment.Currency, rates) && reaches(items, payment, rates)
		})
	}
	if known {
		if did(debt.PaymentOn(saved), rates.On(saved)) {
			return true
		}
		n := len(debt.PastPayments)
		if n == 0 {
			return false
		}
		raised := dateutil.CalendarDayUTC(debt.PastPayments[n-1].Until).AddDate(0, 0, 1)
		return raised.After(saved) && did(debt.MinPayment, rates.On(raised))
	}
	var tables []currency.Rates
	for _, past := range rates.Past {
		tables = append(tables, rates.On(past.Until)...)
	}
	payments := []money.Money{debt.MinPayment}
	for _, past := range debt.PastPayments {
		payments, tables = append(payments, past.Amount), append(tables, rates)
	}
	return slices.ContainsFunc(payments, func(payment money.Money) bool { return did(payment, tables) })
}

// unrated reports whether a bill has no exchange rate to a currency.
func unrated(items []domain.Recurring, code string, rates currency.Rates) bool {
	return slices.ContainsFunc(items, func(item domain.Recurring) bool {
		_, err := rates.Convert(item.Amount, code)
		return err != nil
	})
}

// reaches reports whether bills cover a payment by the year, or one of them has no exchange rate.
func reaches(items []domain.Recurring, least money.Money, rates currency.Rates) bool {
	year := int64(0)
	for _, item := range items {
		size, err := rates.Convert(item.Amount, least.Currency)
		if err != nil {
			return true // there is no rate, or it is more than any amount
		}
		each, err := money.Abs(size.Amount)
		if err == nil {
			each, err = money.Mul(each, item.Cadence.TimesAYear())
		}
		if err == nil {
			year, err = money.Add(year, each)
		}
		if err != nil {
			return true // more than any minimum
		}
	}
	size, err := money.Abs(least.Amount)
	if err == nil {
		size, err = money.Mul(size, 12)
	}
	return err == nil && Covers(year, size, 0)
}

// Debt returns the debt that a bill pays.
func (p Payers) Debt(itemID string) (domain.Account, bool) {
	debt, ok := p.debts[itemID]
	return debt, ok
}

// Covered reports whether bills stand for the payment of a debt at all.
func (p Payers) Covered(accountID string) bool {
	_, ok := p.covers[accountID]
	return ok
}

// Covering returns the bills that stand for the payment of a debt, the next one first.
func (p Payers) Covering(accountID string) []domain.Recurring { return p.covers[accountID].items }

// EachMonth is what the bills that stand for the payment of a debt come to in a month, in a currency. It is
// zero without such a bill, and an error without an exchange rate for one of them.
func (p Payers) EachMonth(accountID, code string, rates currency.Rates) (money.Money, error) {
	year := money.Zero(code)
	for _, item := range p.Covering(accountID) {
		size, err := item.Amount.AbsChecked()
		if err == nil {
			size, err = rates.Convert(size, code)
		}
		if err == nil {
			size, err = size.MulDiv(item.Cadence.TimesAYear(), 1, money.RoundTowardZero)
		}
		if err == nil {
			year, err = year.Add(size)
		}
		if err != nil {
			return money.Zero(code), err
		}
	}
	return year.MulDiv(1, 12, money.RoundTowardZero)
}

// Only returns the bill that is linked to a debt when there is one, and it comes once a month. It is the StandIn in
// the months in which it reaches the payment of the debt.
func (p Payers) Only(accountID string) (domain.Recurring, bool) {
	item, found := domain.Recurring{}, false
	for _, other := range p.linked[accountID] {
		if found {
			return domain.Recurring{}, false
		}
		item, found = other, true
	}
	return item, found && item.Cadence.Months() == 1
}

// StandIn returns the bill that is the payment of a debt by itself: the only one that covers it, once a
// month. Its due dates are those of the debt, month by month.
func (p Payers) StandIn(accountID string) (domain.Recurring, bool) {
	c, ok := p.covers[accountID]
	if !ok || len(c.items) != 1 || c.items[0].Cadence.Months() != 1 {
		return domain.Recurring{}, false
	}
	return c.items[0], true
}

// Merge puts the lines of debts and bills together: a debt that its bills stand for loses its own line in
// the months in which they pay it, and a bill says which debt it pays.
func (p Payers) Merge(list []Bill) []Bill {
	if len(p.debts) == 0 {
		return list
	}
	type month struct {
		debt string
		from time.Time
	}
	paid := map[month]bool{}
	out := make([]Bill, 0, len(list))
	for _, bill := range list {
		if id, ok := RecurringIDFromAccount(bill.AccountID); ok {
			p := p.In(bill.Named())
			if debt, ok := p.debts[id]; ok {
				bill.TransferAccountID, bill.TransferAccountName = debt.ID, debt.Name
				if p.Covered(debt.ID) && slices.ContainsFunc(p.covers[debt.ID].items, func(r domain.Recurring) bool { return r.ID == id }) {
					paid[month{debt.ID, dateutil.MonthStart(bill.Named())}] = true
					if item, ok := p.StandIn(debt.ID); ok && item.ID == id && asks(debt) {
						bill.AnchorAccountID = debt.ID
					}
				}
			}
		}
		out = append(out, bill)
	}
	return slices.DeleteFunc(out, func(bill Bill) bool {
		if _, isItem := RecurringIDFromAccount(bill.AccountID); isItem {
			return false
		}
		in := dateutil.MonthStart(bill.DueDate)
		c, ok := p.In(bill.DueDate).covers[bill.AccountID]
		return ok && (!in.Before(c.from) || paid[month{bill.AccountID, in}])
	})
}

// Beside is what a debt asks for itself each month beside its bills, and false when it asks for nothing or bills
// stand for its payment.
func (p Payers) Beside(debt domain.Account) (money.Money, bool) {
	if !asks(debt) || p.Covered(debt.ID) {
		return money.Money{}, false
	}
	return absMoney(debt.MinPayment), true
}

// BesideIn is Beside for the month of a day, with the amounts that held then.
func (p Payers) BesideIn(debt domain.Account, day time.Time) (money.Money, bool) {
	debt.MinPayment = debt.PaymentOn(dueIn(dateutil.MonthStart(dateutil.CalendarDayUTC(day)), debt.DueDayOfMonth))
	return p.In(day).Beside(debt)
}

// asks reports whether a debt has a payment of its own to list.
func asks(debt domain.Account) bool { return debt.DueDayOfMonth > 0 && debt.MinPayment.Amount != 0 }
