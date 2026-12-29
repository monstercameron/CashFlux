// SPDX-License-Identifier: MIT

package budgeting

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// Asks says whether a payment of a bill is one: it is not before the bill began, and not once somebody skipped it.
type Asks func(bill domain.Recurring, payment domain.Payment) (bool, error)

// StillDue says what is still to be paid of a bill from one day to before another, by the one rule that Bills and
// Home have too: repay.Household. It is what a budget still has to hold back. A payment that is entered for a later
// day counts on that day, also when it is for a due date outside of these days.
type StillDue func(bill domain.Recurring, from, until time.Time) ([]OpenPayment, error)

// OpenPayment is one payment of a bill that has not been made, above zero.
type OpenPayment struct {
	Day    time.Time
	Amount money.Money
}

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

// payingDebt returns the debt that a bill paid from start to before end, with all bills that paid it, each with
// its amount of that time.
func payingDebt(r domain.Recurring, all []domain.Recurring, accounts []domain.Account, start, end time.Time, rates currency.Rates) debtBill {
	debt, ok := debtOf(asOf(r, start, end), all, accounts, start, end, rates)
	if !ok {
		return debtBill{}
	}
	out := debtBill{id: debt.ID, card: accountkind.OfType(debt.Type) == accountkind.Cards}
	for _, other := range all {
		if !other.Amount.IsNegative() || other.Smooths() {
			continue // what is spread over months is paid from what was set aside
		}
		other = asOf(other, start, end)
		if to, ok := debtOf(other, all, accounts, start, end, rates); ok && to.ID == debt.ID {
			out.payers = append(out.payers, other)
		}
	}
	slices.SortFunc(out.payers, func(a, b domain.Recurring) int {
		return cmp.Or(cmp.Compare(a.Amount.Amount, b.Amount.Amount), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// debtOf returns the debt that a bill pays: the one it is linked to or that its name tells, or else the one
// whose own payment it was from start to before end, on the same day and for the same amount, which Bills shows
// as one with it. r has the amount of that time.
func debtOf(r domain.Recurring, all []domain.Recurring, accounts []domain.Account, start, end time.Time, rates currency.Rates) (domain.Account, bool) {
	if debt, ok := txnclassify.DebtPaidBy(r, accounts); ok || r.PaysNoDebt || r.PaysAccountID != "" || r.Cadence != domain.CadenceMonthly {
		return debt, ok
	}
	due := start
	if days := smoothing.OccurrencesIn(r, start, end); len(days) > 0 {
		due = days[0]
	}
	for _, account := range accounts {
		if !account.IsLiability() || account.Archived || account.PaymentOn(due).Abs() != r.Amount.Abs() {
			continue
		}
		if item, ok := (repay.Household{Accounts: accounts, Items: all, Rates: rates}).ItemIn(account, due); ok && item.ID == r.ID {
			return account, true
		}
	}
	return domain.Account{}, false
}

// paidTo adds up the transfers from start to before end that pay a bill of a debt, in one currency. What given says of a
// transfer counts: it knows the due dates outside of these days as well. Every other
// transfer to the debt pays exactly one of its bills, so parts of a payment add up to the same as the whole,
// and nothing is counted twice or lost. A transfer goes to the bill that it fits and that is not paid yet,
// else to the largest one that something is missing for, and else, as more than was asked for, to the
// largest. owed is what this bill asks for in these days: a card gets no more than that. See CashFlux.BillParts in
// formal/lean. beyond is the part of it that is for no due date of the bill (repay.Given.Beyond), or, on a loan, of which nobody knows that.
func (d debtBill) paidTo(budget domain.Budget, bill domain.Recurring, owed int64, posted []domain.Transaction, given map[string]repay.Given, start, end time.Time, code string, rates currency.Rates) (paid, beyond int64, err error) {
	told, beyond, err := givenTo(budget, bill, posted, given, start, end, code, rates)
	if err != nil || (d.card || len(d.payers) != 1) && len(smoothing.OccurrencesIn(bill, start.AddDate(0, -1, 0), end.AddDate(0, 1, 0))) == 0 {
		return told, beyond, err // any other transfer is for a bill that is paid at this time
	}
	missing := make([]int64, len(d.payers))
	for i, payer := range d.payers {
		for _, at := range byAmount(payer, start, end) {
			asked, err := at.asks(len(at.payments))
			if err == nil {
				missing[i], err = money.Add(missing[i], asked)
			}
			if err != nil {
				return 0, 0, err
			}
		}
	}
	var transfers []domain.Transaction
	for _, t := range posted {
		if _, told := given[t.ID]; !told && t.IsTransfer() && t.TransferAccountID == d.id && t.Amount.IsNegative() && t.CountsInReports() && dateutil.InRange(t.Date, start, end) {
			transfers = append(transfers, t)
		}
	}
	slices.SortStableFunc(transfers, func(a, b domain.Transaction) int { return cmp.Or(a.Date.Compare(b.Date), cmp.Compare(a.ID, b.ID)) })
	total := int64(0)
	for _, t := range transfers {
		full, err := transferWorth(t, posted, code, rates)
		if err != nil {
			return 0, 0, fmt.Errorf("transfer-paid recurring %q: %w", bill.ID, err)
		}
		to, err := d.payerOf(full, t.Date, missing, rates)
		if err != nil {
			return 0, 0, err
		}
		if to < 0 || d.payers[to].ID != bill.ID || !ownsTransactionScope(budget, t) {
			continue
		}
		converted, err := rates.Convert(full, code)
		if err != nil {
			return 0, 0, fmt.Errorf("convert transfer-paid recurring %q to %s: %w", bill.ID, code, err)
		}
		if total, err = money.Add(total, converted.Amount); err != nil {
			return 0, 0, fmt.Errorf("sum transfer-paid recurring %q: %w", bill.ID, err)
		}
	}
	if d.card {
		total = min(total, max(owed-told, 0))
	} else if beyond, err = money.Add(beyond, total); err != nil {
		return 0, 0, fmt.Errorf("sum transfer-paid recurring %q: %w", bill.ID, err)
	}
	paid, err = money.Add(total, told)
	return paid, beyond, err
}

// partOf is a part of what arrived with an outgoing transfer, as what left for it in the currency code.
func partOf(t domain.Transaction, part, came int64, posted []domain.Transaction, code string, rates currency.Rates) (int64, error) {
	full, err := transferWorth(t, posted, code, rates)
	if err == nil {
		full, err = rates.Convert(full, code)
	}
	if err != nil {
		return 0, err
	}
	return money.MulDiv(full.Amount, part, came, money.RoundHalfAwayFromZero)
}

// givenTo adds up what the transfers from start to before end paid of a bill, in one currency, as far as given says it:
// each due date once, in the period in which it is paid, whichever period it was due in. beyond is the part of it that is for none.
func givenTo(budget domain.Budget, bill domain.Recurring, posted []domain.Transaction, given map[string]repay.Given, start, end time.Time, code string, rates currency.Rates) (total, beyond int64, err error) {
	for _, t := range posted {
		paid := given[t.ID]
		if paid.Bills[bill.ID] <= 0 || !t.CountsInReports() || !dateutil.InRange(t.Date, start, end) || !ownsTransactionScope(budget, t) {
			continue
		}
		for _, one := range []struct {
			to   *int64
			part int64
		}{{&total, paid.Bills[bill.ID]}, {&beyond, paid.Beyond[bill.ID]}} {
			part, err := partOf(t, one.part, paid.Came, posted, code, rates)
			if err == nil {
				*one.to, err = money.Add(*one.to, part)
			}
			if err != nil {
				return 0, 0, fmt.Errorf("transfer-paid recurring %q: %w", bill.ID, err)
			}
		}
	}
	return total, beyond, nil
}

// payerOf returns the index of the bill that a transfer pays and takes it off what is missing for that one. It is one of those
// that ran on that day, and -1 when all of them had stopped.
func (d debtBill) payerOf(full money.Money, day time.Time, missing []int64, rates currency.Rates) (int, error) {
	fits, open, first := -1, -1, -1
	ran := bills.RanOn(d.payers, day)
	for i, payer := range d.payers {
		if !slices.ContainsFunc(ran, func(bill domain.Recurring) bool { return bill.ID == payer.ID }) {
			continue
		}
		if first < 0 {
			first = i
		}
		if missing[i] <= 0 {
			continue
		}
		if open < 0 {
			open = i
		}
		size := payer.Amount.Abs().Amount
		if fits < 0 && missing[i] >= size && withinBillTolerance(payer, full, day, rates) {
			fits = i
		}
	}
	to := first
	if fits >= 0 {
		to = fits
	} else if open >= 0 {
		to = open
	}
	if to < 0 {
		return to, nil
	}
	paid, known, _, err := rates.ConvertOn(full, d.payers[to].Amount.Currency, day)
	if err == nil && known {
		missing[to], err = money.Sub(missing[to], paid.Amount)
	}
	return to, err
}

// asks returns what a number of the payments ask for together, in the smallest unit of the bill's currency.
func (t billTime) asks(count int) (int64, error) {
	size, err := t.bill.Amount.AbsChecked()
	if err == nil {
		size.Amount, err = money.Mul(size.Amount, int64(count))
	}
	if err != nil {
		return 0, fmt.Errorf("recurring %q in a period: %w", t.bill.ID, err)
	}
	return size.Amount, nil
}

// open returns what the payments that were not paid at once ask for, and one of them, in one currency.
func (t billTime) open(code string, rates currency.Rates) (whole, one int64, err error) {
	size, err := t.bill.Amount.AbsChecked()
	if err == nil {
		size, err = rates.Convert(size, code)
	}
	if err == nil {
		whole, err = money.Mul(size.Amount, int64(len(t.payments)-t.paid))
	}
	if err != nil {
		return 0, 0, fmt.Errorf("scale recurring %q commitment to %s: %w", t.bill.ID, code, err)
	}
	return whole, size.Amount, nil
}

// billPaid is what the payments from one day to before another did for a bill, and what it asks for.
type billPaid struct {
	debt debtBill
	// payments are the payments that were due, and times the same ones by what they ask for.
	payments []domain.Payment
	times    []billTime
	// byTransfer is what went out by transfer in all. towards is the part of it that went to the debt of the
	// bill, in parts or at once, and beyond the part of that which is for no due date of the bill: see repay.Given.Beyond.
	byTransfer, towards, beyond int64
	// interest is what byTransfer has less, because the budget counts it as spent already: see debtInterest.
	interest   int64
	start, end time.Time
	// settled says that money was put aside for the due day, so that nothing is asked for it any more. Nil says it of none.
	settled func(day time.Time) bool
}

// mostLate is how many days after its day the transfer that pays a bill is still looked for in a budget.
const mostLate = 45

// withOtherMonths returns the payments of a bill from start to before end, and after them, without payments, what
// it asked for shortly before and after: a payment for another month can go out in these days.
func withOtherMonths(r domain.Recurring, times []billTime, start, end time.Time) []billTime {
	out := slices.Clone(times)
	for _, near := range append(byAmount(r, start.AddDate(0, 0, -mostLate), end.AddDate(0, 1, 0)), billTime{bill: r}) {
		if !slices.ContainsFunc(out, func(t billTime) bool { return t.bill.Amount == near.bill.Amount }) {
			out = append(out, billTime{bill: near.bill})
		}
	}
	return out
}

// payBill finds what was paid for a bill from start to before end, in the currency code.
// It counts all the days it is given: the caller passes CountedUntil as the end.
func payBill(budget domain.Budget, bills []domain.Recurring, posted []domain.Transaction, claimed []bool, known Known, byID map[string]domain.Account, r domain.Recurring, start, end time.Time, code string, rates currency.Rates) (billPaid, error) {
	out := billPaid{debt: payingDebt(r, bills, known.Accounts, start, end, rates), times: byAmount(r, start, end), start: start, end: end}
	if end.After(start) {
		out.payments = r.Payments(start, end.Add(-1))
	}
	for i, at := range withOtherMonths(r, out.times, start, end) {
		paid, sent, err := claimPostedMatchesWithRates(budget, posted, claimed, byID, known.Categories, out.debt, at.bill, len(at.payments), start, end, code, rates)
		if err == nil {
			out.byTransfer, err = money.Add(out.byTransfer, sent)
		}
		if err != nil {
			return out, err
		}
		if i < len(out.times) {
			out.times[i].paid = paid
		}
	}
	if out.debt.id == "" {
		return out, nil
	}
	given, err := known.told()
	if err != nil {
		return out, err
	}
	owed := int64(0)
	if out.debt.card {
		if owed, _, err = out.unpaid(code, rates); err != nil {
			return out, err
		}
	}
	if out.towards, out.beyond, err = out.debt.paidTo(budget, r, owed, posted, given, start, end, code, rates); err != nil {
		return out, err
	}
	if out.byTransfer, err = money.Add(out.byTransfer, out.towards); err != nil {
		return out, fmt.Errorf("sum transfer-paid recurring %q: %w", r.ID, err)
	}
	return out, nil
}

// unpaid returns what the payments that were not paid at once ask for, and the largest of them, in one
// currency.
func (p billPaid) unpaid(code string, rates currency.Rates) (total, largest int64, err error) {
	for _, at := range p.times {
		whole, one, err := at.open(code, rates)
		if err == nil {
			total, err = money.Add(total, whole)
		}
		if err != nil {
			return 0, 0, err
		}
		largest = max(largest, one)
	}
	return total, largest, nil
}

// item names the bill behind what was paid by transfer.
func (p billPaid) item(r domain.Recurring, code string) CommittedItem {
	due := p.start
	if len(p.payments) > 0 {
		due = p.payments[0].Day
	}
	return CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: money.New(p.byTransfer, code), Interest: without(p.interest, code), Due: due}
}

// openItem is what is still to be paid of the bill, less the interest on its debt that is counted as spent already.
func (p billPaid) openItem(r domain.Recurring, code string, rates currency.Rates, ask StillDue, interest *debtInterest) (CommittedItem, error) {
	amount, due, payments, err := p.open(r, code, rates, ask)
	if err != nil {
		return CommittedItem{}, err
	}
	covered, err := interest.from(p.debt.id, amount, 0)
	if err != nil {
		return CommittedItem{}, err
	}
	if payments = less(payments, covered); len(payments) > 0 {
		due = payments[0].Day
	}
	return CommittedItem{RecurringID: r.ID, Label: r.Label, Amount: money.New(amount-covered, code), Interest: without(covered, code), Due: due, Payments: payments}, nil
}

// open returns what is still to be paid of the bill in these days, and the first day on which something is. ask
// has the answer, because it knows which due date every payment was for, also one that came late or early. Without
// it only the payments of these days are known.
func (p billPaid) open(r domain.Recurring, code string, rates currency.Rates, ask StillDue) (int64, time.Time, []OpenPayment, error) {
	if ask == nil {
		total, first, err := p.openWithin(r, code, rates)
		return total, first, nil, err
	}
	open, err := ask(r, p.start, p.end)
	total, first := int64(0), time.Time{}
	out := make([]OpenPayment, 0, len(open))
	for i := 0; err == nil && i < len(open); i++ {
		if p.settled != nil && p.settled(open[i].Day) {
			continue
		}
		rest, convertErr := rates.Convert(open[i].Amount, code)
		if err = convertErr; err == nil {
			total, err = money.Add(total, rest.Amount)
		}
		out = append(out, OpenPayment{Day: open[i].Day, Amount: rest})
	}
	if err != nil {
		return 0, time.Time{}, nil, fmt.Errorf("still to pay of recurring %q: %w", r.ID, err)
	}
	if len(out) > 0 {
		first = out[0].Day
	}
	return total, first, out, nil
}

// openWithin is open by the payments of these days alone.
func (p billPaid) openWithin(r domain.Recurring, code string, rates currency.Rates) (int64, time.Time, error) {
	whole, one, err := p.unpaid(code, rates)
	if err != nil {
		return 0, time.Time{}, err
	}
	own, err := money.Sub(whole, p.towards)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("scale recurring %q commitment: %w", r.ID, err)
	}
	day := time.Time{}
	for _, at := range p.times {
		if at.paid == len(at.payments) {
			continue
		}
		if first := at.payments[at.paid].Day; day.IsZero() || first.Before(day) {
			day = first
		}
	}
	if p.towards > 0 && own <= amountTolerance(one) {
		own = 0
	}
	return max(own, 0), day, nil
}
