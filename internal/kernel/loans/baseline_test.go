// SPDX-License-Identifier: MIT

package loans_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The worked examples of docs/port/pages/loans.md (#474). The first payment is on Jan 1, 2027. The
// figures were worked out by hand and script before this code was there, so they are never to be
// taken from it.

// Nobody entered a payment, so it is worked out from the term as a lender does it. The second loan
// began 39 months ago.
func TestExamplesWithATerm(t *testing.T) {
	for _, want := range []struct {
		left                    int
		first, last             time.Time
		payment, interest, rest int64 // rest is the last payment
	}{
		{72, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2032, 12, 1, 0, 0, 0, 0, time.UTC), 413_80, 5793_74, 413_94},
		{33, time.Date(2023, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2029, 9, 1, 0, 0, 0, 0, time.UTC), 806_01, 2598_47, 806_15},
	} {
		got := exampleLoan(t, "", func(a *domain.Account) {
			a.OpeningBalance, a.MinPayment, a.TermMonths, a.OriginationDate = usd(-24000_00), money.Money{}, 72, want.first
		})
		f := got.Facts
		if got.State != loans.Ends || !f.WorkedOut || got.Payment != usd(want.payment) || f.Left != want.left || got.Interest != usd(want.interest) ||
			!got.Ends.Equal(want.last) || !f.TermEnds.Equal(want.last) || f.LastPayment != usd(want.rest) || f.LastWhy != loans.LastRounding || f.Total != usd(24000_00+want.interest) {
			t.Errorf("%d left: %+v, %+v", want.left, got.Row, f)
		}
	}
}

// So small a loan over so long a term cannot come out in whole cents.
func TestATermThatDoesNotComeOut(t *testing.T) {
	got := exampleLoan(t, "", func(a *domain.Account) {
		a.OpeningBalance, a.MinPayment, a.TermMonths, a.OriginationDate = usd(-1_00), money.Money{}, 360, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	})
	if got.State != loans.Ends || got.Facts.LastWhy != loans.LastUneven || got.Facts.Left >= 360 {
		t.Errorf("%+v", got.Facts)
	}
}

// A payment that somebody entered, as the page shows it.
func TestExamplesWithAPayment(t *testing.T) {
	for name, want := range map[string]struct {
		kind             domain.AccountType
		owed, payment    int64
		rate             float64
		count            int
		interest, amount int64 // amount is the last payment
		last             time.Time
	}{
		"car loan":    {domain.TypeLoan, 16200_00, 620_00, 7.4, 29, 1519_67, 359_67, time.Date(2029, 5, 1, 0, 0, 0, 0, time.UTC)},
		"mortgage":    {domain.TypeMortgage, 213480_00, 1480_00, 4.1, 200, 81106_74, 66_74, time.Date(2043, 8, 1, 0, 0, 0, 0, time.UTC)},
		"no interest": {domain.TypePersonalLoan, 5600_00, 200_00, 0, 28, 0, 200_00, time.Date(2029, 4, 1, 0, 0, 0, 0, time.UTC)},
	} {
		got := exampleLoan(t, "", func(a *domain.Account) {
			a.Type, a.OpeningBalance, a.MinPayment, a.InterestRateAPR = want.kind, usd(-want.owed), usd(want.payment), ptr(want.rate)
		})
		if got.State != loans.Ends || got.Payment != usd(want.payment) || got.Facts.Left != want.count || got.Interest != usd(want.interest) ||
			got.Facts.LastPayment != usd(want.amount) || (got.Facts.LastWhy == loans.LastLeft) != (want.amount != want.payment) || got.Facts.Total != usd(want.owed+want.interest) || !got.Ends.Equal(want.last) {
			t.Errorf("%s: %+v, %+v", name, got.Row, got.Facts)
		}
	}
}

// $100.00 more a month on the car loan: 25 payments instead of 29, and $1,294.19 of interest instead
// of $1,519.67.
func TestExampleWithMore(t *testing.T) {
	got := exampleLoan(t, "100", func(*domain.Account) {})
	want := loans.Stop{Extra: usd(100_00), Pays: usd(720_00), Effect: loans.Sooner, Ends: time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC),
		Interest: usd(1294_19), Sooner: loans.Span{Months: 4}, Saves: usd(225_48)}
	if got.Chosen == nil {
		t.Fatal("nothing is said about the extra amount")
	}
	if want.Balances = got.Chosen.Balances; len(want.Balances) != 26 || !reflect.DeepEqual(*got.Chosen, want) {
		t.Errorf("got %+v, want %+v", got.Chosen, want)
	}
	count, last := 0, money.Money{}
	for _, year := range got.Years {
		count += len(year.Months)
		last = year.Months[len(year.Months)-1].Payment
	}
	if count != 25 || last != usd(214_19) {
		t.Errorf("%d payments, the last %v", count, last)
	}
}

// exampleLoan is the page's answer about the car loan with a change, on Dec 20, 2026.
func exampleLoan(t *testing.T, extra string, change func(*domain.Account)) *loans.Loan {
	t.Helper()
	f, api := service(t, with(carLoan(), func(a *domain.Account) {
		a.DueDayOfMonth = 1
		change(a)
	}))
	f.Clock.Set(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	got := page(t, api, loans.View{Extra: extra}).Loan
	if got == nil {
		t.Fatal("no loan")
	}
	return got
}
