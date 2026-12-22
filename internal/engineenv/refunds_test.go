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
		Transactions: paid, Ledger: budgeting.NewNettedLedger(paid, links), Rates: currency.Rates{Base: "USD"}, Now: day(time.June, 15),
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
