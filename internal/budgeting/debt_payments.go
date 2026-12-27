// SPDX-License-Identifier: MIT

package budgeting

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// StillDue says what is still to be paid of one payment of a bill, in the currency of the bill, by the one
// rule that Bills and Home have too: repay.Household. It is what a budget still has to hold back.
type StillDue func(bill domain.Recurring, payment domain.Payment) (money.Money, error)

// debtBill is a bill as the payment of a debt.
type debtBill struct {
	// id is the debt, or empty for a bill that pays none.
	id string
	// card is true for a debt that things are bought with. What is paid to it beyond the bill pays for
	// those, and they were spent when they were bought.
	card bool
	// payers are all bills that pay it, this one too, the largest first.
	payers []domain.Recurring
}

func payingDebt(r domain.Recurring, all []domain.Recurring, accounts []domain.Account, rates currency.Rates) debtBill {
	debt, ok := debtOf(r, all, accounts, rates)
	if !ok {
		return debtBill{}
	}
	out := debtBill{id: debt.ID, card: accountkind.OfType(debt.Type) == accountkind.Cards}
	for _, other := range all {
		if !other.Active() || !other.Amount.IsNegative() || other.Smooths() {
			continue // what is spread over months is paid from what was set aside
		}
		if to, ok := debtOf(other, all, accounts, rates); ok && to.ID == debt.ID {
			out.payers = append(out.payers, other)
		}
	}
	slices.SortFunc(out.payers, func(a, b domain.Recurring) int {
		return cmp.Or(cmp.Compare(a.Amount.Amount, b.Amount.Amount), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// debtOf returns the debt that a bill pays: the one it is linked to or that its name tells, or else the one
// whose own payment it is, on the same day and for the same amount, which Bills shows as one with it.
func debtOf(r domain.Recurring, all []domain.Recurring, accounts []domain.Account, rates currency.Rates) (domain.Account, bool) {
	if debt, ok := txnclassify.DebtPaidBy(r, accounts); ok || r.PaysNoDebt || r.PaysAccountID != "" || r.Cadence != domain.CadenceMonthly {
		return debt, ok
	}
	for _, account := range accounts {
		if !account.IsLiability() || account.Archived || account.MinPayment.Abs() != r.Amount.Abs() {
			continue
		}
		if item, ok := (repay.Household{Accounts: accounts, Items: all, Rates: rates}).Item(account); ok && item.ID == r.ID {
			return account, true
		}
	}
	return domain.Account{}, false
}

// paidTo adds up the transfers from start to before end that pay a bill of a debt, in one currency. Every
// transfer to the debt pays exactly one of its bills, so parts of a payment add up to the same as the whole,
// and nothing is counted twice or lost. A transfer goes to the bill that it fits and that is not paid yet,
// else to the largest one that something is missing for, and else, as more than was asked for, to the
// largest. owed is what this bill asks for in these days: a card gets no more than that. See
// CashFlux.BillParts in formal/lean.
func (d debtBill) paidTo(budget domain.Budget, bill domain.Recurring, owed int64, posted []domain.Transaction, start, end time.Time, code string, rates currency.Rates) (int64, error) {
	if len(smoothing.OccurrencesIn(bill, start.AddDate(0, -1, 0), end.AddDate(0, 1, 0))) == 0 {
		return 0, nil // the bill is not paid at this time
	}
	missing := make([]int64, len(d.payers))
	for i, payer := range d.payers {
		size, err := payer.Amount.AbsChecked()
		if err == nil {
			missing[i], err = money.Mul(size.Amount, int64(len(smoothing.OccurrencesIn(payer, start, end))))
		}
		if err != nil {
			return 0, fmt.Errorf("recurring %q in a period: %w", payer.ID, err)
		}
	}
	var transfers []domain.Transaction
	for _, t := range posted {
		if t.IsTransfer() && t.TransferAccountID == d.id && t.Amount.IsNegative() && t.CountsInReports() && dateutil.InRange(t.Date, start, end) {
			transfers = append(transfers, t)
		}
	}
	slices.SortStableFunc(transfers, func(a, b domain.Transaction) int { return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(a.ID, b.ID)) })
	total := int64(0)
	for _, t := range transfers {
		full, err := transferWorth(t, posted, code, rates)
		if err != nil {
			return 0, fmt.Errorf("transfer-paid recurring %q: %w", bill.ID, err)
		}
		to, err := d.payerOf(full, missing, rates)
		if err != nil {
			return 0, err
		}
		if d.payers[to].ID != bill.ID || !ownsTransactionScope(budget, t) {
			continue
		}
		converted, err := rates.Convert(full, code)
		if err != nil {
			return 0, fmt.Errorf("convert transfer-paid recurring %q to %s: %w", bill.ID, code, err)
		}
		if total, err = money.Add(total, converted.Amount); err != nil {
			return 0, fmt.Errorf("sum transfer-paid recurring %q: %w", bill.ID, err)
		}
	}
	if d.card {
		total = min(total, owed)
	}
	return total, nil
}

// payerOf returns the index of the bill that a transfer pays and takes it off what is missing for that one.
func (d debtBill) payerOf(full money.Money, missing []int64, rates currency.Rates) (int, error) {
	fits, open := -1, -1
	for i, payer := range d.payers {
		if missing[i] <= 0 {
			continue
		}
		if open < 0 {
			open = i
		}
		size := payer.Amount.Abs().Amount
		if fits < 0 && missing[i] >= size && withinBillTolerance(payer, full, size, amountTolerance(size), rates) {
			fits = i
		}
	}
	to := max(open, 0)
	if fits >= 0 {
		to = fits
	}
	paid, known, err := inCurrencyOf(d.payers[to], full, rates)
	if err == nil && known {
		missing[to], err = money.Sub(missing[to], paid.Amount)
	}
	return to, err
}

// billPaid is what the payments from one day to before another did for a bill, and what it asks for.
type billPaid struct {
	debt     debtBill
	payments []domain.Payment
	// count is how many of payments were paid at once, and byTransfer what went out by transfer in all.
	// towards is the part of it that went to the debt of the bill, in parts or at once.
	count               int
	byTransfer, towards int64
	start               time.Time
}

// payBill finds what was paid for a bill from start to before end. mag is its amount without a sign, and code
// the currency of the result.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func payBill(budget domain.Budget, bills []domain.Recurring, posted []domain.Transaction, claimed []bool, accounts []domain.Account, byID map[string]domain.Account, r domain.Recurring, mag int64, start, end time.Time, code string, rates currency.Rates) (billPaid, error) {
	out := billPaid{debt: payingDebt(r, bills, accounts, rates), start: start}
	if end.After(start) {
		out.payments = r.Payments(start, end.Add(-1))
	}
	var err error
	if out.count, out.byTransfer, err = claimPostedMatchesWithRates(budget, posted, claimed, byID, out.debt, r, mag, len(out.payments), start, end, code, rates); err != nil || out.debt.id == "" {
		return out, err
	}
	owed, err := money.Mul(mag, int64(len(out.payments)-out.count))
	if err != nil {
		return out, fmt.Errorf("recurring %q in a period: %w", r.ID, err)
	}
	if out.debt.card {
		var whole money.Money
		if whole, err = rates.Convert(money.New(owed, r.Amount.Currency), code); err != nil {
			return out, fmt.Errorf("convert recurring %q to %s: %w", r.ID, code, err)
		}
		owed = whole.Amount
	}
	if out.towards, err = out.debt.paidTo(budget, r, owed, posted, start, end, code, rates); err != nil {
		return out, err
	}
	if out.byTransfer, err = money.Add(out.byTransfer, out.towards); err != nil {
		return out, fmt.Errorf("sum transfer-paid recurring %q: %w", r.ID, err)
	}
	return out, nil
}

// item names the bill behind what was paid by transfer.
func (p billPaid) item(r domain.Recurring, code string) CommittedItem {
	due := p.start
	if len(p.payments) > 0 {
		due = p.payments[0].Day
	}
	return CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: money.New(p.byTransfer, code), Due: due}
}

// open returns what is still to be paid of the bill in these days, and the first day on which something is.
// size is one payment of it in the currency of the result. The answer of ask counts for the payment of a debt,
// because it knows also what was paid early or late. For other bills it knows what somebody has marked, and the
// payments that were found here say the rest.
func (p billPaid) open(r domain.Recurring, bills []domain.Recurring, accounts []domain.Account, size int64, code string, rates currency.Rates, ask StillDue) (int64, time.Time, error) {
	own, err := money.Mul(size, int64(len(p.payments)-p.count))
	if err == nil {
		own, err = money.Sub(own, p.towards)
	}
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("scale recurring %q commitment: %w", r.ID, err)
	}
	day := time.Time{}
	if p.count < len(p.payments) {
		day = p.payments[p.count].Day
	}
	if p.towards > 0 && own <= amountTolerance(size) {
		own = 0
	}
	own = max(own, 0)
	if ask == nil {
		return own, day, nil
	}
	total, first := int64(0), time.Time{}
	for _, payment := range p.payments {
		rest, err := ask(r, payment)
		if err == nil {
			rest, err = rates.Convert(rest, code)
		}
		if err == nil {
			total, err = money.Add(total, rest.Amount)
		}
		if err != nil {
			return 0, time.Time{}, fmt.Errorf("still to pay of recurring %q: %w", r.ID, err)
		}
		if first.IsZero() && rest.IsPositive() {
			first = payment.Day
		}
	}
	if own < total && !p.debt.standsFor(r, bills, accounts, rates) {
		return own, day, nil
	}
	return total, first, nil
}

// standsFor reports whether Bills shows the bill as the payment of the debt, so that StillDue knows all that
// was paid for it.
func (d debtBill) standsFor(r domain.Recurring, bills []domain.Recurring, accounts []domain.Account, rates currency.Rates) bool {
	debt, ok := domain.AccountByID(accounts, d.id)
	if d.id == "" || !ok {
		return false
	}
	item, ok := (repay.Household{Accounts: accounts, Items: bills, Rates: rates}).Item(debt)
	return ok && item.ID == r.ID
}
