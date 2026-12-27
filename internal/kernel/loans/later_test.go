// SPDX-License-Identifier: MIT

package loans_test

import (
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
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
