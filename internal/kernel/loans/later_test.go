// SPDX-License-Identifier: MIT

package loans_test

import (
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
)

// A rate that is saved and begins later is said with the answer, in the details and in the form, and the
// schedule counts with it.
func TestARateThatBeginsLater(t *testing.T) {
	october := on(10, 1)
	later := func(change func(*domain.Account)) loans.Page {
		_, api := service(t, with(published(), func(a *domain.Account) {
			a.PaymentIncludes = ptr(usd(206_13))
			change(a)
			*a = a.WithRateChange(6.5, october)
		}))
		got := page(t, api, loans.View{AccountID: "house"})
		form, err := api.Form(t.Context(), "house")
		if err != nil || form.Next == nil || !form.Next.From.Equal(october) || form.Next.Rate.Cmp(*percent(t, 6.5)) != 0 || form.Rate.Cmp(*percent(t, 3.875)) != 0 {
			t.Errorf("the form has %v and then %+v, %v", form.Rate, form.Next, err)
		}
		return got
	}

	// Worked out from the term: the term stays, and the page says what the payment becomes.
	got := later(func(*domain.Account) {})
	next := got.Answer.Next
	if !got.Answer.Last.Equal(time.Date(2056, 6, 1, 0, 0, 0, 0, time.UTC)) || next == nil || next.Payment == nil || next.Payment.Amount <= got.Loan.Payment.Amount+200_00 {
		t.Fatalf("%+v, then %+v", got.Answer, next)
	}
	if month := got.Loan.Years[0].Months[3]; !month.Day.Equal(october) || month.Payment.Amount+206_13 != next.Payment.Amount || got.Loan.Facts.LastWhy != loans.LastRounding {
		t.Errorf("October is %+v and the last payment %q; announced was %v", month, got.Loan.Facts.LastWhy, next.Payment)
	}

	// Entered by somebody: it stays, and the loan takes longer.
	got = later(func(a *domain.Account) { a.MinPayment = usd(1300_00) })
	if next := got.Answer.Next; next == nil || next.Payment != nil || !got.Answer.Last.After(time.Date(2046, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("%+v, then %+v", got.Answer, next)
	}

	// Enough for the interest of today, and not from October on.
	got = later(func(a *domain.Account) { a.MinPayment = usd(1000_00) })
	if a := got.Answer; a.Case != loans.NeverEnds || !a.Short.Equal(october) || a.MonthInterest.Amount <= 793_87 || a.Next == nil {
		t.Errorf("%+v", a)
	}
}

// The rate that holds already is no new one.
func TestARateThatBeganIsNotAnnounced(t *testing.T) {
	_, api := service(t, published().WithRateChange(6.5, on(1, 1)))
	if got := page(t, api, loans.View{}); got.Answer.Next != nil || got.Loan.Facts.Next != nil || got.Loan.Facts.Rate.Cmp(*percent(t, 6.5)) != 0 {
		t.Errorf("%+v with %v", got.Answer.Next, got.Loan.Facts.Rate)
	}
}

// Interest that does not fit fails, and is not shown as something else.
func TestInterestThatDoesNotFit(t *testing.T) {
	_, api := service(t, with(published(), func(a *domain.Account) {
		a.OpeningBalance.Amount, a.InterestRateAPR = -math.MaxInt64/2, ptr(100000.0)
	}))
	for _, view := range []loans.View{{}, {AccountID: "house"}} {
		if got, err := api.Page(t.Context(), view); err == nil {
			t.Errorf("%+v", got.Answer)
		}
	}
}

// The loan was free, and got a rate of 6 % since April 1 after two payments. When that is taken back from Activity after a
// third payment, no entry of $0.00 stays: without the rate none of them would have been booked.
func TestARateThatIsTakenBackLeavesNoEntriesOfNothing(t *testing.T) {
	loan := carLoan()
	loan.InterestRateAPR = ptr(0.0)
	f, api := service(t, loan)
	change(t, f, pays("april", "car", on(4, 5), 620_00))
	change(t, f, pays("may", "car", on(5, 5), 620_00))
	form, err := api.Form(t.Context(), "car")
	if err != nil {
		t.Fatal(err)
	}
	edit := form.Edit
	edit.Rate, edit.RateKind, edit.RateFrom = percent(t, 6), loans.RateChanged, on(4, 1)
	receipt, err := api.SetTerms(t.Context(), edit)
	if err != nil {
		t.Fatal(err)
	}
	change(t, f, pays("june", "car", on(6, 5), 620_00))
	// 16200.00 costs 81.00, 15661.00 costs 78.31 (78.305), and 15119.31 costs 75.60.
	expect(t, f, "at 6 %", map[string]int64{"loan-interest-car-2026-04": -81_00, may: -78_31, june: -75_60})
	if _, err := f.Reverse(t.Context(), receipt.EntryID, func(*kernel.Tx, kernel.Reversal) error { return nil }); err != nil {
		t.Fatal(err)
	}
	expect(t, f, "without the rate", map[string]int64{})
}

// Two bills of $310.00 pay the loan on the 5th and the 20th. Each due date of the first month is a line of the schedule with
// its own amount, and the interest of the month stands with the first of them.
func TestTheScheduleHasTheOpenDueDatesOfAMonth(t *testing.T) {
	f, api := service(t, carLoan())
	f.Clock.Set(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	for id, day := range map[string]int{"first": 5, "second": 20} {
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: id, Label: id, Amount: usd(-310_00), Cadence: domain.CadenceMonthly,
			NextDue: on(6, day), AccountID: "checking", PaysAccountID: "car"})
	}
	got := page(t, api, loans.View{AccountID: "car"})
	if got.Loan == nil || len(got.Loan.Years) == 0 {
		t.Fatalf("no schedule: %+v", got.Loan)
	}
	for i, want := range []struct {
		day                  time.Time
		paid, interest, left int64
	}{{on(6, 5), 310_00, 99_90, 15_989_90}, {on(6, 20), 310_00, 0, 15_679_90}} { // 16200.00 costs 99.90 at 7.4 %
		if p := got.Loan.Years[0].Months[i]; !p.Day.Equal(want.day) || p.Payment != usd(want.paid) || p.Interest != usd(want.interest) || p.Left != usd(want.left) {
			t.Errorf("line %d is %+v, want %+v", i, p, want)
		}
	}
}
