// SPDX-License-Identifier: MIT

package engineenv

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A purchase in May that came back in June is spent in no month at all, for every variable about
// spending, and what came back is not income.
func TestVariablesCountARefundWithItsPurchase(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	paid := []domain.Transaction{
		{ID: "jacket", AccountID: "a", CategoryID: "clothing", Payee: "Shop", Date: day(time.May, 20), Amount: money.New(-12000, "USD")},
		{ID: "back", AccountID: "a", CategoryID: "clothing", Payee: "Shop", Date: day(time.June, 2), Amount: money.New(12000, "USD")},
		{ID: "food", AccountID: "a", CategoryID: "food", Payee: "Market", Date: day(time.June, 3), Amount: money.New(-3000, "USD")},
	}
	links := []domain.TxnLink{{ID: "r", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"jacket", "back"}, Amount: money.New(12000, "USD")}}
	got := Vars(Data{
		Transactions: paid, Ledger: budgeting.NewNettedLedgerWithLater(paid, links), Rates: currency.Rates{Base: "USD"}, Now: day(time.June, 15),
	})
	for name, want := range map[string]float64{
		"report_prev_spend": 0, "report_top_payee_spend": 30, "report_avg_expense": 30, "report_burn": 0,
		"assistant_spend_mtd": 30, "assistant_spend_prev": 0, "assistant_top_merchant": 30,
	} {
		if v, ok := got[name]; !ok || v != want {
			t.Errorf("%s = %v (%v), want %v", name, v, ok, want)
		}
	}
}

// Cash lasts as long as the last three months say. 900 dollars spent, of which 300 came back, are 600 in
// three months, 200 in a month.
func TestCashRunwayTakesRefundsOffSpending(t *testing.T) {
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	paid := []domain.Transaction{
		{ID: "sofa", AccountID: "a", CategoryID: "home", Date: day(time.April, 20), Amount: money.New(-90000, "USD")},
		{ID: "back", AccountID: "a", CategoryID: "home", Date: day(time.May, 2), Amount: money.New(30000, "USD")},
	}
	links := []domain.TxnLink{{ID: "r", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"sofa", "back"}, Amount: money.New(30000, "USD")}}
	account := domain.Account{ID: "a", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: money.New(100000, "USD")}
	of := func(transactions []domain.Transaction, ledger budgeting.NettedLedger) float64 {
		return Vars(Data{Accounts: []domain.Account{account}, Transactions: transactions, Ledger: ledger, Rates: currency.Rates{Base: "USD"}, Now: day(time.June, 15)})["cash_runway_days"]
	}
	plain := []domain.Transaction{{ID: "sofa", AccountID: "a", CategoryID: "home", Date: day(time.April, 20), Amount: money.New(-60000, "USD")}}
	got, want := of(paid, budgeting.NewNettedLedgerWithLater(paid, links)), of(plain, budgeting.NewNettedLedger(plain))
	if got != want || got < 55 || got > 65 {
		t.Errorf("400 dollars at 200 a month last %v days, want %v", got, want)
	}
}
