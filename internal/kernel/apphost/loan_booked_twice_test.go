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

// bookedLoan is a loan of $5,000.00 at 6 %, due on the 20th, with a bill of $1,500.00 since March that the app books by itself.
// step books what is due on a day, and takes it back when it is told so.
func bookedLoan(t *testing.T) (f *kerneltest.Fixture, step func(month time.Month, day int, back bool)) {
	t.Helper()
	f = kerneltest.New(t, func(cfg *kernel.Config) { cfg.Reactions = loans.Reactions() })
	percent := 6.0 // float: the rate as the account stores it
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: dollars(90_000_00)},
		domain.Account{ID: "car", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: dollars(-5_000_00),
			InterestRateAPR: &percent, MinPayment: dollars(1_500_00), DueDayOfMonth: 20})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Loan payment", Amount: dollars(-1_500_00), Cadence: domain.CadenceMonthly,
		NextDue: in2026(3, 20), AccountID: "checking", PaysAccountID: "car", Autopost: true, CreatedAt: in2026(3, 1)})
	return f, func(month time.Month, day int, back bool) {
		t.Helper()
		f.Clock.Set(in2026(month, day).Add(12 * time.Hour))
		posted, err := recurring.New(f.Kernel).PostDue(t.Context())
		if err != nil || posted.Count == 0 {
			t.Fatalf("the app booked %d on %d-%d: %v", posted.Count, month, day, err)
		}
		if !back {
			return
		}
		if _, err := f.Undo(t.Context(), posted.Receipt); err != nil {
			t.Fatal(err)
		}
	}
}

func dollars(minor int64) money.Money { return money.New(minor, "USD") }

func in2026(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

// payLoan enters a transfer from Checking to the loan.
func payLoan(t *testing.T, f *kerneltest.Fixture, id string, day time.Time, amount int64) kernel.Receipt {
	t.Helper()
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.pay", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, row := range []domain.Transaction{
			{ID: id + "-out", AccountID: "checking", Date: day, Desc: "Payment", Amount: dollars(-amount), TransferAccountID: "car", TransferGroupID: id},
			{ID: id, AccountID: "car", Date: day, Desc: "Payment", Amount: dollars(amount), TransferAccountID: "checking", TransferGroupID: id},
		} {
			if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
				return err
			}
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

// interestOn is the interest of a loan by the day on which it is booked.
func interestOn(t *testing.T, f *kerneltest.Fixture) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.AccountID == "car" && !row.IsTransfer() {
			out[row.Date.Format(time.DateOnly)] += row.Amount.Amount
		}
	}
	return out
}

// Somebody pays on April 11, takes back what the app books for March, and lets it book April. The payment of April 11 is
// for March since, and keeps its interest: 5,000.00 costs 25.00, and the 3,525.00 that are left cost 17.63.
func TestABookingAfterAnUndoLeavesTheInterestOfAnotherPayment(t *testing.T) {
	f, step := bookedLoan(t)
	f.Clock.Set(in2026(4, 11).Add(12 * time.Hour))
	payLoan(t, f, "own", in2026(4, 11), 1_500_00)
	step(4, 11, true)
	step(4, 21, false)
	if got, want := interestOn(t, f), map[string]int64{"2026-04-11": -25_00, "2026-04-20": -17_63}; !reflect.DeepEqual(got, want) {
		t.Errorf("the interest is %v, want %v", got, want)
	}
}
