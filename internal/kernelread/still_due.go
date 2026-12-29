// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// Asked reports whether somebody is asked for a payment of a bill that is not dealt with: from the first due date
// that the bill still has, and once its day has passed only when the biller does not collect it. A bill that is
// added with its first payment on the 17th asks for nothing on the 10th.
func Asked(item domain.Recurring, payment domain.Payment, today time.Time) bool {
	return !dateutil.CalendarDayUTC(payment.Scheduled).Before(item.NextDue) && !(item.Autopay && payment.Day.Before(today))
}

// BeforeItBegan reports whether a day in the rhythm of a bill is before the first payment that there is of it, so
// that no list has it unless it was dealt with. The next due date of a bill moves on as it is paid, so a day before
// it counts from the day on which the bill was added, and from the beginning of this month when nobody knows that.
func BeforeItBegan(item domain.Recurring, p domain.Payment, today time.Time) bool {
	if !p.Scheduled.Before(item.NextDue) {
		return false
	}
	if !p.Day.Before(today) {
		return true
	}
	if !item.CreatedAt.IsZero() && p.Scheduled.Before(dateutil.CalendarDayUTC(item.CreatedAt)) {
		return true
	}
	return item.NextDue.After(today) && p.Day.Before(dateutil.MonthStart(today))
}

// BillsDue answers the questions of budgets about bills as Bills and Home do. It reads the debts when it is asked
// first.
type BillsDue struct {
	load    func() (*Debts, error)
	r       kernel.Reader
	now     time.Time
	debts   *Debts
	entered map[string][]budgeting.OpenPayment
}

// ReadBillsDue makes one from the accounts, transactions and items of the household. Nobody may change those as long as it
// is asked. now is the kernel's clock, and r has to be the one of the question that is being answered.
func ReadBillsDue(r kernel.Reader, now time.Time, accounts []domain.Account, transactions []domain.Transaction, items []domain.Recurring) *BillsDue {
	return &BillsDue{r: r, now: now, load: func() (*Debts, error) { return ReadDebtsShared(r, now, accounts, transactions, items) }}
}

// Debts returns the debts that the answers go by, so that the same question does not read them again.
func (b *BillsDue) Debts() (*Debts, error) {
	err := b.read()
	return b.debts, err
}

func (b *BillsDue) read() error {
	if b.debts != nil {
		return nil
	}
	debts, err := b.load()
	if err != nil {
		return err
	}
	b.debts, b.entered = debts, map[string][]budgeting.OpenPayment{}
	for _, l := range debts.enteredLater() {
		b.entered[l.itemID] = append(b.entered[l.itemID], budgeting.OpenPayment{Day: dateutil.CalendarDayUTC(l.t.Date), Amount: absMoney(l.t.Amount)})
	}
	return nil
}

// StillDue is a budgeting.StillDue. A payment that is entered for a later day has not been made yet, and counts on
// that day. Nothing is due of a payment that nobody is asked for: see Asked.
func (b *BillsDue) StillDue(bill domain.Recurring, from, until time.Time) ([]budgeting.OpenPayment, error) {
	if err := b.read(); err != nil || !until.After(from) {
		return nil, err
	}
	var out []budgeting.OpenPayment
	for _, payment := range bill.Payments(from, until.Add(-1)) {
		rest, err := b.debts.stillOpen(bill, payment)
		if err != nil {
			return nil, err
		}
		if rest.IsPositive() {
			out = append(out, budgeting.OpenPayment{Day: payment.Day, Amount: rest})
		}
	}
	for _, later := range b.entered[bill.ID] {
		if dateutil.InRange(later.Day, from, until) {
			out = append(out, later)
		}
	}
	slices.SortStableFunc(out, func(a, b budgeting.OpenPayment) int { return a.Day.Compare(b.Day) })
	return out, nil
}

// Given is a budgeting.Given. Every page that asks shares the answer until one of its tables changes.
func (b *BillsDue) Given() (map[string]repay.Given, error) {
	return givenOnce(b.r, b.now, b.Debts)
}

// GivenLater is a budgeting.Given for a page that has not read the debts. It reads them when somebody asks, which has to be
// while the question of r is being answered. now is the kernel's clock.
func GivenLater(r kernel.Reader, now time.Time) func() (map[string]repay.Given, error) {
	return func() (map[string]repay.Given, error) {
		debts, err := ReadDebts(r, now)
		if err != nil {
			return nil, err
		}
		return debts.Given()
	}
}

// OnCards returns what tells the entries on cards apart, for a usual month. given says what every transfer to a debt paid.
func OnCards(r kernel.Reader, given func() (map[string]repay.Given, error)) (cashflow.Cards, error) {
	categories, err := kernel.List(r, kernel.Categories)
	return cashflow.Cards{Bills: repay.CardBills(given), Categories: categories}, err
}

// Asks is a budgeting.Asks: what was skipped is no payment, and neither is a day before the bill began.
func (b *BillsDue) Asks(bill domain.Recurring, payment domain.Payment) (bool, error) {
	if err := b.read(); err != nil {
		return false, err
	}
	id, due := bills.RecurringBill(bill.ID), dateutil.CalendarDayUTC(payment.Scheduled)
	if bills.Skipped(b.debts.dueDates.Marked[domain.OccurrenceKey(id, due)]) {
		return false, nil
	}
	if !BeforeItBegan(ByDay(bill), payment, b.debts.Today) {
		return true, nil
	}
	return b.debts.bills.Settled(id, due)
}

// stillOpen returns what is still to be paid of one payment of a bill, zero when nobody is asked for it.
func (d *Debts) stillOpen(bill domain.Recurring, payment domain.Payment) (money.Money, error) {
	none := money.Zero(bill.Amount.Currency)
	if !Asked(ByDay(bill), payment, d.Today) {
		return none, nil
	}
	whole, err := bill.AmountOn(payment.Scheduled).AbsChecked()
	if err != nil {
		return none, err
	}
	due := bills.Bill{AccountID: bills.RecurringBill(bill.ID), Name: bill.Label, Amount: whole, DueDate: payment.Day, Scheduled: payment.Scheduled}
	if done, err := d.bills.Settled(due.AccountID, due.Named()); err != nil || done {
		return none, err
	}
	return d.bills.Rest(due)
}
