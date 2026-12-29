//go:build !js || !wasm

// SPDX-License-Identifier: MIT

package apphost_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// billByHand is the loan with a bill of $1,500.00 that nobody books by itself.
func billByHand(t *testing.T) *kerneltest.Fixture {
	t.Helper()
	f, _ := bookedLoan(t)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Loan payment", Amount: dollars(-1_500_00), Cadence: domain.CadenceMonthly,
		NextDue: in2026(3, 20), AccountID: "checking", PaysAccountID: "car", CreatedAt: in2026(3, 1)})
	return f
}

// April is paid on March 10, and March on March 20. When April costs 12 % instead of 6 %, its interest is 50.00 instead of
// 25.00, and March, which was paid after it, is charged on 3,550.00 instead of 3,525.00: 17.75 instead of 17.63.
func TestARateReachesWhatWasPaidAfterItsDueDate(t *testing.T) {
	f := billByHand(t)
	f.Clock.Set(in2026(3, 10).Add(12 * time.Hour))
	if _, err := recurring.New(f.Kernel).Pay(t.Context(), recurring.Payment{ID: "bill", Due: in2026(4, 20)}); err != nil {
		t.Fatal(err)
	}
	f.Clock.Set(in2026(3, 20).Add(12 * time.Hour))
	payLoan(t, f, "march", in2026(3, 20), 1_500_00)
	if got, want := interestOn(t, f), map[string]int64{"2026-03-10": -25_00, "2026-03-20": -17_63}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the interest is %v, want %v", got, want)
	}
	f.Clock.Set(in2026(4, 2).Add(12 * time.Hour))
	service := loans.New(f.Kernel)
	form, err := service.Form(t.Context(), "car")
	if err != nil {
		t.Fatal(err)
	}
	rate, err := money.Percent(12)
	if err != nil {
		t.Fatal(err)
	}
	form.Edit.Rate, form.Edit.RateKind, form.Edit.RateFrom = &rate, loans.RateChanged, in2026(4, 1)
	said, err := service.PreviewTerms(t.Context(), form.Edit.Terms)
	if err != nil {
		t.Fatal(err)
	}
	if said.Months != 2 || said.OwedChange != dollars(25_12) {
		t.Errorf("the form says that %d months change by %v, want 2 by 25.12", said.Months, said.OwedChange)
	}
	if _, err := service.SetTerms(t.Context(), form.Edit); err != nil {
		t.Fatal(err)
	}
	if got, want := interestOn(t, f), map[string]int64{"2026-03-10": -50_00, "2026-03-20": -17_75}; !reflect.DeepEqual(got, want) {
		t.Errorf("the interest is %v, want %v", got, want)
	}
}
