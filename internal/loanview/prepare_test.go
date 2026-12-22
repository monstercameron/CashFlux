package loanview

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPrepareLoanSchedulesAndExactExtra(t *testing.T) {
	a := domain.Account{ID: "loan", Name: "Loan", Currency: "USD", Type: domain.TypeLoan, TermMonths: 12, InterestRateAPR: ptr(0)}
	in := Input{Account: a, Balance: money.New(120000, "USD"), TermMonths: 12, ExtraText: "12.34", Now: time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)}
	r := Prepare(in)
	if !r.BalanceKnown || r.ExtraErr != nil || r.ExtraMinor != 1234 {
		t.Fatalf("bad parse/facts: %+v", r)
	}
	if len(r.BaseRows) != 12 || len(r.ExtraRows) == 0 || r.MonthsSaved <= 0 || r.InterestSaved < 0 {
		t.Fatalf("bad schedules: %+v", r)
	}
}

func TestPrepareLoanInputAndBalanceErrors(t *testing.T) {
	a := domain.Account{Currency: "JPY", Type: domain.TypeMortgage, InterestRateAPR: ptr(0)}
	for _, tc := range []struct {
		name, extra  string
		term         int
		balanceErr   error
		wantExtraErr bool
	}{
		{name: "excess precision", extra: "1.5", term: 12, wantExtraErr: true},
		{name: "negative", extra: "-1", term: 12, wantExtraErr: true},
		{name: "bad term", extra: "1", term: 1201},
		{name: "balance failure", extra: "1", term: 12, balanceErr: errors.New("bad balance")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Prepare(Input{Account: a, Balance: money.New(1000, "JPY"), BalanceErr: tc.balanceErr, TermMonths: tc.term, ExtraText: tc.extra, Now: time.Now()})
			if tc.wantExtraErr && r.ExtraErr == nil {
				t.Fatalf("input error hidden: %+v", r)
			}
			if tc.name == "bad term" && r.TermErr == nil {
				t.Fatalf("term error missing")
			}
			if tc.name == "balance failure" && (r.BalanceKnown || len(r.BaseRows) != 0) {
				t.Fatalf("balance failure became schedule: %+v", r)
			}
		})
	}
}

func TestALoanThatStartedEarlierEndsWhenItsTermEnds(t *testing.T) {
	// $244,000 is left of a mortgage over 360 months that started in September 2019. In July 2026,
	// 278 payments are left, and the last one is due on 1 September 2049.
	a := domain.Account{Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeMortgage, InterestRateAPR: ptr(4.1),
		TermMonths: 360, OriginationDate: time.Date(2019, 9, 1, 0, 0, 0, 0, time.UTC)}
	in := Input{Account: a, Balance: money.New(24_400_000, "USD"), TermMonths: 360, Now: time.Date(2026, 7, 10, 20, 0, 0, 0, time.UTC)}
	r := Prepare(in)
	if !r.FromStart || r.Remaining != 278 || r.MonthlyPayment != 136_094 || r.PayoffDate.Format("2006-01-02") != "2049-09-01" {
		t.Errorf("%d left, %d a month until %s", r.Remaining, r.MonthlyPayment, r.PayoffDate.Format("2006-01-02"))
	}
	if first := r.BaseRows[0].Date.Format("2006-01-02"); first != "2026-08-01" {
		t.Errorf("the first payment is on %s, want 2026-08-01", first)
	}
	// On a due date that day's payment counts as made.
	in.Now = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	if r = Prepare(in); r.Remaining != 277 || r.PayoffDate.Format("2006-01-02") != "2049-09-01" {
		t.Errorf("on 1 August %d are left until %s", r.Remaining, r.PayoffDate.Format("2006-01-02"))
	}
	in.Now = time.Date(2050, 1, 1, 0, 0, 0, 0, time.UTC)
	if r = Prepare(in); !errors.Is(r.TermErr, ErrPastTerm) || len(r.BaseRows) != 0 {
		t.Errorf("after the term: %v, %d payments", r.TermErr, len(r.BaseRows))
	}
}

func TestALoanWithoutAStartCountsFromToday(t *testing.T) {
	a := domain.Account{Currency: "USD", Type: domain.TypeLoan, InterestRateAPR: ptr(5), DueDayOfMonth: 31}
	r := Prepare(Input{Account: a, Balance: money.New(100_000, "USD"), TermMonths: 12, Now: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if r.FromStart || r.Remaining != 12 || r.BaseRows[0].Date.Format("01-02") != "02-28" || r.BaseRows[1].Date.Format("01-02") != "03-31" {
		t.Errorf("%d left, first payments %s and %s", r.Remaining, r.BaseRows[0].Date.Format("01-02"), r.BaseRows[1].Date.Format("01-02"))
	}
}

func ptr(v float64) *float64 { return &v }
