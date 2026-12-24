// SPDX-License-Identifier: MIT

package dues_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestMinimumsAndRegularUnchangedWithIncomesAndFutureEntered proves that computing Minimums
// from open/behind bills (skipping Incomes and entered future transactions) gives the exact
// same Minimums and Regular figures as filtering Ahead(Today + Longest) when the book has both.
func TestMinimumsAndRegularUnchangedWithIncomesAndFutureEntered(t *testing.T) {
	f := home(t)
	card := account("visa", domain.TypeCreditCard, usd(-120000))
	card.MinPayment, card.DueDayOfMonth = usd(7500), 15
	loan := account("car", domain.TypeLoan, usd(-900000))
	loan.MinPayment, loan.DueDayOfMonth = usd(30000), 5
	eurCard := account("eur-card", domain.TypeCreditCard, money.New(-50000, "EUR"))
	eurCard.MinPayment, eurCard.DueDayOfMonth = money.New(4000, "EUR"), 20
	kerneltest.Seed(t, f, kernel.Accounts, card, loan, eurCard)

	// Mix recurring incomes, bills, and a bill matching the car loan so it merges/dedupes.
	loanBill := item("car-bill", usd(-30000), domain.CadenceMonthly, day(4, 5), "chk")
	loanBill.Label = loan.Name
	kerneltest.Seed(t, f, kernel.Recurring,
		item("paycheck", usd(250000), domain.CadenceBiweekly, day(3, 27), "chk"),
		item("bonus", usd(50000), domain.CadenceMonthly, day(4, 1), "chk"),
		item("rent", usd(-140000), domain.CadenceMonthly, day(4, 1), "chk"),
		loanBill,
	)

	// Mix entered future transactions (income, expense, card charge, cash transfer).
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("future-pay", "chk", day(3, 25), usd(250000)),
		spend("future-repair", "chk", day(4, 2), usd(-80000)),
		spend("future-card", "visa", day(4, 10), usd(-5000)),
		domain.Transaction{ID: "xf-out", Desc: "Move", Date: day(3, 28), Amount: usd(-10000), AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "xf1"},
		domain.Transaction{ID: "xf-in", Desc: "Move", Date: day(3, 28), Amount: usd(10000), AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "xf1"},
	)

	if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
		b, err := dues.Read(r, f.Kernel.Now())
		if err != nil {
			return 0, err
		}
		// 1) Fast path: call Minimums and Regular BEFORE Ahead populates b.ahead.
		gotMin, err := b.Minimums()
		if err != nil {
			return 0, err
		}
		gotIn, gotOut, err := b.Regular()
		if err != nil {
			return 0, err
		}

		// 2) Reference path: populate Ahead (verifying both incomes and entered future txns exist).
		to := b.Today.AddDate(0, 0, dues.Longest)
		ahead, err := b.Ahead(to)
		if err != nil {
			return 0, err
		}
		hasIncome, hasEntered := false, false
		for _, d := range ahead {
			if d.State == dues.Entered {
				hasEntered = true
			}
			if d.ItemID != "" && d.Amount.IsPositive() {
				hasIncome = true
			}
		}
		if !hasIncome || !hasEntered {
			t.Fatalf("test book missing expected dues: hasIncome=%v hasEntered=%v", hasIncome, hasEntered)
		}

		// 3) Cached path (filters Ahead(to)) must match byte-for-byte.
		wantMin, err := b.Minimums()
		if err != nil {
			return 0, err
		}
		wantIn, wantOut, err := b.Regular()
		if err != nil {
			return 0, err
		}
		if !reflect.DeepEqual(gotMin, wantMin) {
			t.Fatalf("Minimums mismatch:\ngot =%+v\nwant=%+v", gotMin, wantMin)
		}
		if !reflect.DeepEqual(gotIn, wantIn) || !reflect.DeepEqual(gotOut, wantOut) {
			t.Fatalf("Regular mismatch:\ngot =(%+v, %+v)\nwant=(%+v, %+v)", gotIn, gotOut, wantIn, wantOut)
		}
		// Also double-check the exact legacy Minimums loop against Ahead directly.
		var legacy []dues.Due
		seen := map[string]bool{}
		for _, d := range ahead {
			if d.ItemID == "" && d.DebtID != "" && !seen[d.DebtID] {
				seen[d.DebtID] = true
				acct, _ := b.Account(d.DebtID)
				d.Amount, err = acct.MinPayment.Abs().NegChecked()
				if err != nil {
					return 0, err
				}
				d.Value, err = b.Value(d.Amount)
				if err != nil {
					return 0, err
				}
				legacy = append(legacy, d)
			}
		}
		if !reflect.DeepEqual(gotMin, legacy) {
			t.Fatalf("Minimums vs legacy Ahead filter mismatch:\ngot =%+v\nwant=%+v", gotMin, legacy)
		}
		// Guard against zero date regressions.
		if b.Today.Equal(time.Time{}) {
			t.Fatal("zero Today")
		}
		return 0, nil
	}); err != nil {
		t.Fatal(err)
	}
}
