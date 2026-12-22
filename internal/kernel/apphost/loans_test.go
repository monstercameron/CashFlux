// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The old screens and imports save by themselves. The interest that is estimated for a loan payment
// follows them all the same: it comes with the payment, is spending once, makes way for the interest
// on the lender's statement, and goes with the payment.
func TestTheInterestOfAPaymentFollowsTheOldApp(t *testing.T) {
	app := upkeepApp(t)
	apr := 7.4
	if err := app.PutAccount(domain.Account{ID: "car", Name: "Car loan", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeLoan,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(-16200_00, "USD"), InterestRateAPR: &apr,
		MinPayment: money.New(620_00, "USD")}); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)
	_, payment, err := app.CreateTransferPair(appstate.TransferParams{FromAccountID: "checking", ToAccountID: "car", AmountMinor: 620_00, Date: day, Desc: "Payment"})
	if err != nil {
		t.Fatal(err)
	}
	estimate := "loan-interest-car-2026-05"
	expect := func(why string, spent int64, want ...string) {
		t.Helper()
		all, sum, others := app.Transactions(), int64(0), []string{}
		counter := counted.New(all, nil, currency.Rates{Base: "USD"})
		for _, row := range all {
			if row.AccountID == "car" && !row.IsTransfer() {
				others = append(others, row.ID)
			}
			entry, err := counter.Count(row)
			if err != nil {
				t.Fatal(err)
			}
			if entry.Kind == counted.Spent {
				sum += entry.Value.Amount
			}
		}
		if len(others) != len(want) || len(want) > 0 && want[0] != "" && others[0] != want[0] {
			t.Errorf("%s: %v on the loan, want %v", why, others, want)
		}
		if sum != spent && sum != -spent {
			t.Errorf("%s: %d is spending, want %d", why, sum, spent)
		}
	}
	// $16,200.00 at 7.4%, for one month.
	expect("a payment", 99_90, estimate)

	csv := fmt.Sprintf("date,desc,amount\n%s,Interest charged,-99.12\n", day.AddDate(0, 0, 2).Format("2006-01-02"))
	if result, err := app.ImportTransactionsCSV([]byte(csv), "car", ""); err != nil || result.Imported != 1 {
		t.Fatalf("%+v, %v", result, err)
	}
	expect("the lender's statement", 99_12, "")
	for _, row := range app.Transactions() {
		if row.ID == estimate {
			t.Errorf("the estimate stands next to the lender's charge")
		}
		if !row.IsTransfer() && strings.HasPrefix(row.Desc, "Interest") {
			if err := app.DeleteTransaction(row.ID); err != nil {
				t.Fatal(err)
			}
		}
	}

	second, _, err := app.CreateTransferPair(appstate.TransferParams{FromAccountID: "checking", ToAccountID: "car", AmountMinor: 620_00, Date: day.AddDate(0, 1, 0), Desc: "Payment"})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteTransactionWithTransferPair(second); err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteTransactionWithTransferPair(payment); err != nil {
		t.Fatal(err)
	}
	expect("the payments are gone", 0)
}
