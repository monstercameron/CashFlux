// SPDX-License-Identifier: MIT

package apphost

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

// These are the faults that the random households with debts (randomtest) found, each as the smallest one that has it.

func monthlyBill(id string, amount int64, first time.Time) domain.Recurring {
	return debtBill(id, "Bill "+id, amount, domain.CadenceMonthly, first, "car")
}

func (c *debtHome) wantAsked(why string, to time.Time, want string) {
	c.t.Helper()
	if list, _ := c.asked("car", to); strings.Join(list, ", ") != want {
		c.t.Errorf("%s: Bills asks for %v, want %s", why, list, want)
	}
}

// The payment for March 28 was skipped. $500.00 two days before that day pay it after all, and April asks for its own. The
// same money on March 10 is not close to it, so it is for April.
func TestOnlyMoneyCloseToASkippedDueDatePaysIt(t *testing.T) {
	bill := monthlyBill("a", 500_00, onDay(2026, 3, 28))
	bill.CreatedAt = onDay(2026, 3, 1)
	for day, want := range map[int]string{26: "04-28 50000", 10: ""} {
		c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 20_000_00, 500_00, 0, 28)},
			Recurring: []domain.Recurring{bill}})
		_, err := c.h.Recurring.Skip(t.Context(), "a", onDay(2026, 3, 28))
		c.must(err)
		c.on(onDay(2026, 3, day)).send("chk", "car", dollars(500_00), onDay(2026, 3, day))
		c.wantAsked("paid on March "+onDay(2026, 3, day).Format("2"), onDay(2026, 4, 30), want)
	}
}

// Money came for April already when somebody skips April: it pays that one no more, and is no reason to ask for less in May
// when another payment comes close to the skipped day.
func TestMoneyBeforeASkippedDueDateIsNotCountedForIt(t *testing.T) {
	bill := monthlyBill("a", 500_00, onDay(2026, 3, 28))
	bill.CreatedAt = onDay(2026, 3, 1)
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 20_000_00, 500_00, 0, 28)},
		Recurring: []domain.Recurring{bill}})
	c.send("chk", "car", dollars(500_00), onDay(2026, 3, 1))
	_, err := c.h.Recurring.Skip(t.Context(), "a", onDay(2026, 4, 28))
	c.must(err)
	c.on(onDay(2026, 3, 29)).send("chk", "car", dollars(500_00), onDay(2026, 3, 29))
	c.on(onDay(2026, 4, 26)).send("chk", "car", dollars(100_00), onDay(2026, 4, 26))
	c.wantAsked("$100.00 near the skipped day", onDay(2026, 5, 31), "05-28 50000")
}

// Both bills of a loan are paid before its own payment day. Nothing is due on that day on top of them.
func TestALoanAsksForNothingOnTopOfTwoPaidBills(t *testing.T) {
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 20_000_00, 500_00, 0, 28)},
		Recurring: []domain.Recurring{monthlyBill("a", 250_00, onDay(2026, 3, 3)), monthlyBill("b", 250_00, onDay(2026, 3, 5))}})
	for id, day := range map[string]int{"a": 3, "b": 5} {
		_, err := c.h.Recurring.Pay(t.Context(), recurring.Payment{ID: id, Due: onDay(2026, 3, day)})
		c.must(err)
	}
	c.on(onDay(2026, 3, 6)).wantAsked("both are paid", onDay(2026, 3, 31), "")
}

// The app still has to book August by itself, and somebody took its booking of September back. What is sent by hand in
// September is for September: a part of it used to go to August, which the app books in full all the same.
func TestMoneyByHandIsNotForWhatTheAppBooks(t *testing.T) {
	bill := monthlyBill("a", 500_00, onDay(2026, 8, 20))
	bill.Autopost = true
	c := newDebtHome(t, onDay(2026, 8, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 20_000_00, 500_00, 0, 20)},
		Recurring: []domain.Recurring{bill}})
	paid, err := c.h.Recurring.Pay(t.Context(), recurring.Payment{ID: "a", Due: onDay(2026, 9, 20)})
	c.must(err)
	c.undoLater(paid.Receipt)
	c.on(onDay(2026, 8, 25)).send("chk", "car", dollars(300_00), onDay(2026, 8, 25))
	c.on(onDay(2026, 9, 11)).send("chk", "car", dollars(500_00), onDay(2026, 9, 11))
	c.wantAsked("August is booked by the app", onDay(2026, 9, 30), "08-20 50000")
}

// $1.53 of interest is left, and the app has one payment of August to book. On that day it changes the interest of September,
// and the first guess of what is enough was below zero: the app asked for all $200.00 and paid $198.49 too much.
func TestTheLastPaymentIsNoMoreThanWhatIsOwed(t *testing.T) {
	bill := monthlyBill("a", 200_00, onDay(2026, 8, 27))
	bill.Autopost = true
	c := newDebtHome(t, onDay(2026, 8, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 250_00, 200_00, 12, 27)},
		Recurring: []domain.Recurring{bill}})
	c.on(onDay(2026, 8, 31)).send("chk", "car", dollars(100_00), onDay(2026, 8, 31))
	c.on(onDay(2026, 9, 9)).send("chk", "car", dollars(152_50), onDay(2026, 9, 9))
	c.wantAsked("$1.53 is owed", onDay(2026, 9, 9), "08-27 151")
	_, err := c.h.Recurring.PostDue(t.Context())
	c.must(err)
	if l := c.loan("car"); !l.Favor.IsZero() || !l.Owed.IsZero() {
		t.Errorf("%v is owed and %v paid too much:\n%s", l.Owed, l.Favor, c.book("car"))
	}
}

// $300.00 is owed. Half a on March 28 was moved to April 15 and pays the loan off there, five days after half b of April. The
// debt was taken as paid off since March 28, so half b was asked for on no page and only $50.00 was left to pay.
func TestALastPaymentThatWasMovedHidesNoneBeforeIt(t *testing.T) {
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 550_00, 500_00, 0, 10)},
		Recurring: []domain.Recurring{monthlyBill("a", 250_00, onDay(2026, 3, 28)), monthlyBill("b", 250_00, onDay(2026, 3, 10))}})
	c.on(onDay(2026, 3, 10)).send("chk", "car", dollars(250_00), onDay(2026, 3, 10))
	_, err := c.h.Recurring.Move(t.Context(), "a", onDay(2026, 3, 28), onDay(2026, 4, 15))
	c.must(err)
	for _, day := range []int{1, 12} {
		c.on(onDay(2026, 4, day)).wantAsked("on April "+onDay(2026, 4, day).Format("2"), onDay(2026, 5, 31), "04-10 25000, 04-15 5000")
	}
}

// A card is paid in two halves. Credit names the first one that is open, and says "paid" only when both are.
func TestCreditNamesTheHalfThatIsOpen(t *testing.T) {
	card := carLoan("car", 2_000_00, 100_00, 18, 15)
	card.Type, card.CreditLimit = domain.TypeCreditCard, dollars(5_000_00)
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), card},
		Recurring: []domain.Recurring{monthlyBill("a", 50_00, onDay(2026, 3, 3)), monthlyBill("b", 50_00, onDay(2026, 3, 17))}})
	for _, step := range []struct {
		day, due int
		rest     int64
	}{{1, 3, 80_00}, {2, 17, 50_00}} {
		c.on(onDay(2026, 3, step.day)).send("chk", "car", dollars([]int64{20_00, 30_00}[step.day-1]), onDay(2026, 3, step.day))
		page, err := c.h.Credit.Page(t.Context(), credit.View{})
		c.must(err)
		if got := page.Cards[0]; got.DuePaid || !got.Due.Equal(onDay(2026, 3, step.due)) || got.DueLeast == nil || *got.DueLeast != dollars(step.rest) {
			t.Errorf("on March %d: Credit has %s, paid %v, %v; want March %d with %d", step.day, got.Due.Format("01-02"), got.DuePaid, got.DueLeast, step.due, step.rest)
		}
	}
}

// The bill of a card was due on March 28 and is moved to April 15. In April that is the next payment, with $50.00 left, as on
// Bills and Loans. Credit named April 28.
func TestCreditNamesADueDateThatWasMovedToTheNextMonth(t *testing.T) {
	card := carLoan("car", 2_000_00, 50_00, 18, 28)
	card.Type, card.CreditLimit = domain.TypeCreditCard, dollars(5_000_00)
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), card}, Recurring: []domain.Recurring{monthlyBill("a", 50_00, onDay(2026, 3, 28))}})
	_, err := c.h.Recurring.Move(t.Context(), "a", onDay(2026, 3, 28), onDay(2026, 4, 15))
	c.must(err)
	for day, due := range map[int]int{1: 15, 15: 15, 16: 28} {
		c.on(onDay(2026, 4, day))
		page, err := c.h.Credit.Page(t.Context(), credit.View{})
		c.must(err)
		if got := page.Cards[0]; got.DuePaid || !got.Due.Equal(onDay(2026, 4, due)) || got.DueLeast == nil || *got.DueLeast != dollars(50_00) {
			t.Errorf("on April %d: Credit has %s, paid %v, %v; want April %d with $50.00", day, got.Due.Format("01-02"), got.DuePaid, got.DueLeast, due)
		}
	}
}

// taxed is a loan of $20,000.00 at 6 % that asks for so much on the 14th, $200.00 of it for taxes, and a bill of so much.
func taxed(t *testing.T, payment, bill int64, itself bool) *debtHome {
	t.Helper()
	loan, taxes := carLoan("car", 20_000_00, payment, 6, 14), dollars(200_00)
	loan.PaymentIncludes = &taxes
	item := monthlyBill("a", bill, onDay(2026, 3, 14))
	item.Autopost, item.CreatedAt = itself, onDay(2026, 3, 1)
	return newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), loan}, Recurring: []domain.Recurring{item}})
}

// The app books March and April by itself next to payments by hand, and that is undone at once. Every entry is as it was:
// the due dates are left to the household now, and the money by hand was not for them when it came.
func TestUndoOfWhatTheAppBooksLeavesTheTaxes(t *testing.T) {
	for payment, sent := range map[int64][]int64{1_700_00: {1_200_00, 750_00}, 1_300_00: {750_00, 750_00}} {
		c := taxed(t, payment, 1_500_00, true)
		c.on(onDay(2026, 3, 20)).send("chk", "car", dollars(sent[0]), onDay(2026, 3, 20))
		c.on(onDay(2026, 4, 14)).send("chk", "car", dollars(sent[1]), onDay(2026, 4, 14))
		c.on(onDay(2026, 4, 22))
		before := c.book("car")
		posted, err := c.h.Recurring.PostDue(t.Context())
		c.must(err)
		_, err = c.h.Kernel.Undo(t.Context(), posted.Receipt)
		c.must(err)
		if after := c.book("car"); posted.Count == 0 || before != after {
			t.Errorf("%d were booked. Before:\n%s\nand after Undo:\n%s", posted.Count, before, after)
		}
	}
}

// $1,500.00 and $1,300.00 came on March 3, and the first one has the taxes of March. When it is removed, nothing that is left
// pays March, and the smaller one does not get its entry.
func TestAnotherPaymentOfTheDayDoesNotInheritTheTaxes(t *testing.T) {
	c := taxed(t, 1_500_00, 50_00, false)
	first := c.on(onDay(2026, 3, 3)).send("chk", "car", dollars(1_500_00), onDay(2026, 3, 3))
	c.send("chk", "car", dollars(1_300_00), onDay(2026, 3, 3))
	c.on(onDay(2026, 4, 23)).send("chk", "car", dollars(1_300_00), onDay(2026, 4, 23))
	taxes := func() (out []string) {
		for _, row := range c.rows() {
			if strings.HasPrefix(row.ID, repay.IncludedPrefix) {
				out = append(out, row.Date.Format("01-02"))
			}
		}
		return out
	}
	if got := taxes(); len(got) == 0 || got[0] != "03-03" {
		t.Fatalf("taxes on %v", got)
	}
	for _, row := range c.rows() {
		if row.Amount.Abs().Amount == 1_500_00 && row.AccountID == "car" {
			_, err := c.h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, c.h, row.ID)})
			c.must(err)
		}
	}
	if got := taxes(); len(got) != 0 {
		t.Errorf("%v: taxes on %v:\n%s", first.EntryID, got, c.book("car"))
	}
}

// nextIsBooked pays what Loans shows for the next payment, and holds the interest that is booked against what it said.
func (c *debtHome) nextIsBooked(why string) {
	c.t.Helper()
	next, before, was := c.loan("car").Next, c.loan("car").Owed, c.interest()
	day := next.Day
	if today := c.now.UTC().Truncate(24 * time.Hour); day.Before(today) {
		day = today
	}
	pays := dollars(next.Payment.Amount + next.Includes.Amount)
	c.on(day).send("chk", "car", pays, day)
	if got := c.interest() - was; got != next.Interest.Amount || *c.loan("car").Owed != next.Left {
		c.t.Errorf("%s: %v of %v is booked as interest and %v is left. Loans said %v and %v:\n%s", why, dollars(got), before, c.loan("car").Owed, next.Interest, next.Left, c.book("car"))
	}
}

func (c *debtHome) interest() (sum int64) {
	for _, row := range c.rows() {
		if strings.HasPrefix(row.ID, repay.InterestPrefix) {
			sum -= row.Amount.Amount
		}
	}
	return sum
}

// $1,500.00 came by hand while the app still had payments to book, so it has the taxes of a later due date. That booking
// is undone, and the next payment takes the taxes to its own day: until then nothing was owed for them, and its interest
// is $1.00 less. In the second household the interest of the month is booked already, and $1.00 of it is taken back.
func TestTheNextPaymentShowsTheInterestThatIsBookedAfterUndo(t *testing.T) {
	for why, home := range map[string]struct {
		payment, bill int64
		sent          map[int]int64 // by day from March 1
		undone        int
	}{
		"in another month":         {1_500_00, 1_300_00, map[int]int64{55: 1_500_00}, 63},
		"in a month with interest": {1_500_00, 1_300_00, map[int]int64{14: 1_500_00, 24: 1_500_00, 32: 1_500_00}, 41},
	} {
		c := taxed(t, home.payment, home.bill, true)
		for _, n := range slices.Sorted(maps.Keys(home.sent)) {
			day := onDay(2026, 3, 1).AddDate(0, 0, n)
			c.on(day).send("chk", "car", dollars(home.sent[n]), day)
		}
		c.on(onDay(2026, 3, 1).AddDate(0, 0, home.undone))
		posted, err := c.h.Recurring.PostDue(t.Context())
		c.must(err)
		_, err = c.h.Kernel.Undo(t.Context(), posted.Receipt)
		c.must(err)
		c.nextIsBooked(why)
	}
}

// taxDays pays a loan with $200.00 of taxes in $1,500.00 a month, removes one payment (or none, below zero), and returns the
// days of the taxes.
func taxDays(t *testing.T, owed int64, sent [][2]int64, remove int) string {
	loan, taxes := carLoan("car", owed, 1_500_00, 0, 14), dollars(200_00)
	loan.PaymentIncludes = &taxes
	c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), loan}})
	id := ""
	for i, pay := range sent {
		day := onDay(2026, 3, 1).AddDate(0, 0, int(pay[0]))
		c.on(day).send("chk", "car", dollars(pay[1]), day)
		if i != remove {
			continue
		}
		for _, row := range c.rows() {
			if row.IsTransfer() && row.AccountID == "car" && row.Date.Equal(day) {
				id = row.ID
			}
		}
	}
	if id != "" {
		_, err := c.h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, c.h, id)})
		c.must(err)
	}
	var out []string
	for _, row := range c.rows() {
		if strings.HasPrefix(row.ID, repay.IncludedPrefix) {
			out = append(out, row.Date.Format("01-02"))
		}
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// A payment is removed, and the taxes stand on the days on which they do for a household that never made it. What the removed
// one had booked was still owed when the later payments were looked at, so one that was only a part, or came when nothing
// was owed, was taken for the last payment and kept the taxes or got them.
func TestRemovingAPaymentLeavesTheTaxesOfTheOthers(t *testing.T) {
	for _, home := range []struct {
		owed int64
		sent [][2]int64 // days from March 1 and cents; the first one is removed
		want string
	}{
		{2_200_00, [][2]int64{{6, 600_00}, {11, 750_00}, {37, 1_800_00}, {91, 600_00}, {92, 1_800_00}}, "04-07, 06-01"},
		{3_300_00, [][2]int64{{52, 1_800_00}, {72, 1_800_00}, {83, 750_00}}, "05-12"},
		{3_200_00, [][2]int64{{25, 200_00}, {26, 1_800_00}, {34, 1_500_00}, {38, 750_00}, {69, 750_00}}, "03-27, 04-08"},
	} {
		if got, never := taxDays(t, home.owed, home.sent, 0), taxDays(t, home.owed, home.sent[1:], -1); got != home.want || never != home.want {
			t.Errorf("%d owed: taxes on %s, and %s without the payment; want %s", home.owed, got, never, home.want)
		}
	}
}

// The app still has to book a payment of an earlier month on its own day, and later months have their interest already. What
// Loans and Debt show counts that booking as made: its interest, what is left after it, and all that comes later. They used
// to show the interest of a payment today.
func TestThePreviewCountsWhatTheAppStillBooks(t *testing.T) {
	for why, home := range map[string]struct {
		owed  int64
		apr   float64
		taxes bool
		sent  map[time.Time]int64
		today time.Time
	}{
		"the last one":              {400_00, 6, false, map[time.Time]int64{onDay(2026, 4, 2): 150_00, onDay(2026, 5, 3): 100_00}, onDay(2026, 5, 9)},
		"interest was booked later": {20_000_00, 6, false, map[time.Time]int64{onDay(2026, 4, 2): 1_500_00}, onDay(2026, 4, 9)},
		"with taxes":                {20_000_00, 6, true, map[time.Time]int64{onDay(2026, 4, 2): 1_500_00}, onDay(2026, 4, 9)},
		// Nothing is left for April and May once it is booked, so their due dates ask for nothing and get what was sent.
		"the last one, with taxes": {3_500_00, 0, true, map[time.Time]int64{onDay(2026, 4, 22): 1_500_00, onDay(2026, 4, 26): 1_300_00, onDay(2026, 5, 10): 750_00}, onDay(2026, 5, 10)},
		"taxes are left after it":  {4_300_00, 0, true, map[time.Time]int64{onDay(2026, 3, 3): 1_500_00, onDay(2026, 3, 26): 1_300_00, onDay(2026, 4, 20): 200_00}, onDay(2026, 4, 20)},
	} {
		loan, taxes, bill := carLoan("car", home.owed, 1_500_00, home.apr, 14), dollars(200_00), monthlyBill("a", 1_500_00, onDay(2026, 3, 14))
		if bill.Autopost = true; home.taxes {
			loan.PaymentIncludes = &taxes
		}
		c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), loan}, Recurring: []domain.Recurring{bill}})
		for _, day := range slices.SortedFunc(maps.Keys(home.sent), time.Time.Compare) {
			c.on(day).send("chk", "car", dollars(home.sent[day]), day)
		}
		c.on(home.today)
		before, booked := c.loan("car"), c.interest()
		plan := c.debt("car")
		if before.Next.Day != onDay(2026, 3, 14) || plan.Interest != before.Interest || !plan.Done.Equal(before.Ends) {
			t.Fatalf("%s: Loans has %+v and ends on %v with %v, Debt on %v with %v", why, before.Next, before.Ends, before.Interest, plan.Done, plan.Interest)
		}
		posted, err := c.h.Recurring.PostDue(t.Context())
		c.must(err)
		after, more := c.loan("car"), c.interest()-booked
		if posted.Count != 1 || more != before.Next.Interest.Amount || *after.Owed != before.Next.Left || after.Interest.Amount+more != before.Interest.Amount || before.Next.Left.Amount > 0 && !after.Ends.Equal(before.Ends) {
			t.Errorf("%s: %d is booked, with %d of interest. %v is left with %v to come until %v; Loans said %+v with %v until %v:\n%s", why, posted.Count, more,
				after.Owed, after.Interest, after.Ends, before.Next, before.Interest, before.Ends, c.book("car"))
		}
	}
}

// A payment that paid off the loan no longer does once the rate of then is corrected. The taxes stand on the day of the payment
// that completes the due date with the right rate, as in a household that had it from the start, and Undo puts them back.
func TestACorrectedRateMovesTheTaxesOfTheLastPayment(t *testing.T) {
	home := func(rate float64) *debtHome {
		loan, taxes := carLoan("car", 1_000_00, 1_500_00, rate, 6), dollars(200_00)
		loan.PaymentIncludes = &taxes
		c := newDebtHome(t, onDay(2026, 3, 1), store.Dataset{Accounts: []domain.Account{checkingOf(), loan}})
		c.on(onDay(2026, 3, 4)).send("chk", "car", dollars(1_205_00), onDay(2026, 3, 4))
		c.on(onDay(2026, 3, 9)).send("chk", "car", dollars(1_500_00), onDay(2026, 3, 9))
		return c
	}
	c := home(6)
	paid := func() (sum int64) { // off the loan, which is overpaid here
		for _, row := range c.rows() {
			if row.AccountID == "car" {
				sum += row.Amount.Amount
			}
		}
		return sum
	}
	before, all, was := c.book("car"), c.dump(), paid()
	said, receipt := c.setTerms("car", "0.09", loans.RateWasWrong, time.Time{})
	if more := was - paid(); more != said.OwedChange.Amount || more <= 0 {
		t.Errorf("%d more is owed, and the form said %v", more, said.OwedChange)
	}
	if got, want := c.book("car"), home(9).book("car"); got != want || got == before {
		t.Errorf("after the correction:\n%s\nwith the right rate from the start:\n%s\nbefore it:\n%s", got, want, before)
	}
	c.undoLater(receipt)
	if got := c.dump(); got != all {
		t.Errorf("Undo leaves\n%s\nnot\n%s", got, all)
	}
}

// A loan costs 6 % since April, and nothing before it. The payment of April 15 has the interest of April, also when it had
// March 20 for a while, whatever came first, and when that is taken back from Activity after the rate was saved.
func TestAPaymentFromATimeWithoutInterestGetsItWhenItMoves(t *testing.T) {
	const pay, march, april, late, rate, undo = "pay", "to March", "to April", "pay on March 20", "the rate", "Undo of the move"
	run := func(steps ...string) string {
		c := newDebtHome(t, onDay(2026, 2, 15), store.Dataset{Accounts: []domain.Account{checkingOf(), carLoan("car", 10_000_00, 1_000_00, 0, 15)}})
		c.send("chk", "car", dollars(1_000_00), onDay(2026, 2, 15))
		c.on(onDay(2026, 4, 15))
		var moved kernel.Receipt
		move := func(day time.Time) {
			form, err := c.h.Transactions.Form(t.Context(), transfer.RowID("hand2", "in"), transactions.Seed{})
			c.must(err)
			form.Edit.Day = day
			moved, err = c.h.Transactions.Edit(t.Context(), form.Edit)
			c.must(err)
		}
		for _, step := range steps {
			switch step {
			case march:
				move(onDay(2026, 3, 20))
			case april:
				move(onDay(2026, 4, 15))
			case late:
				c.send("chk", "car", dollars(1_000_00), onDay(2026, 3, 20))
			case rate:
				c.setTerms("car", "0.06", loans.RateChanged, onDay(2026, 4, 1))
			case undo:
				c.undoLater(moved)
			case pay:
				c.send("chk", "car", dollars(1_000_00), onDay(2026, 4, 15))
			}
		}
		return c.book("car")
	}
	want := run(rate, pay)
	if !strings.Contains(want, "2026-04-15 -") {
		t.Fatalf("the payment of April has no interest:\n%s", want)
	}
	for _, steps := range [][]string{{pay, rate}, {rate, late, april}, {late, rate, april}, {rate, pay, march, april}, {pay, march, rate, april}, {pay, march, rate, undo}, {rate, pay, march, undo}} {
		if got := run(steps...); got != want {
			t.Errorf("%v:\n%s\nwhen it was paid on April 15 at once:\n%s", steps, got, want)
		}
	}
}
