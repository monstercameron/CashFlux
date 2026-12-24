// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
)

func TestIssue554And641ScreenDeriveMatchesKernel(t *testing.T) {
	stubBudgetRowBrowser(t)
	app := primaryAccountsGoalsApp(t)
	settings := app.Settings()
	settings.BaseCurrency = "USD"
	settings.FXRates = currency.Quotes(map[string]float64{"EUR": 1.085})
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	for _, acc := range []domain.Account{
		{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Currency: "USD"},
		{ID: "sav", Name: "Savings", Type: domain.TypeSavings, Class: domain.ClassAsset, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Currency: "USD"},
		{ID: "eur", Name: "Euro", Type: domain.TypeChecking, Class: domain.ClassAsset, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Currency: "EUR"},
	} {
		if err := app.PutAccount(acc); err != nil {
			t.Fatal(err)
		}
	}
	day := dateutil.MonthStart(time.Now()).AddDate(0, 0, 2)
	txns := []domain.Transaction{
		{ID: "jacket", Date: day, AccountID: "chk", CategoryID: "clothes", Desc: "Jacket", Amount: money.New(-20_000, "USD")},
		{ID: "refund", Date: day.AddDate(0, 0, 1), AccountID: "chk", CategoryID: "clothes", Desc: "Refund", Amount: money.New(20_000, "USD")},
		{ID: "xfer-out", Date: day, AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Desc: "To Savings", Amount: money.New(-50_000, "USD")},
		{ID: "xfer-in", Date: day, AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "g1", Desc: "From Checking", Amount: money.New(50_000, "USD")},
		{
			ID: "eur-split", Date: day, AccountID: "eur", Desc: "Euro Split", Amount: money.New(-1_000, "EUR"),
			Splits: []domain.CategorySplit{
				{CategoryID: "a", Amount: money.New(-333, "EUR")},
				{CategoryID: "b", Amount: money.New(-333, "EUR")},
				{CategoryID: "c", Amount: money.New(-334, "EUR")},
			},
		},
	}
	for _, tx := range txns {
		if err := app.PutTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.PutTxnLink(domain.TxnLink{ID: "rf1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"jacket", "refund"}}); err != nil {
		t.Fatal(err)
	}
	rates := app.Settings().RatesIn("USD")
	labels := txnLabelsForApp(app, nil, nil)

	// Whole view: jacket+refund net to $0 spent / $0 income; EUR split is $10.85 and category parts sum to $10.85.
	allDerived := deriveTxnScope(app, app.Transactions(), txnfilter.Criteria{}, labels, rates, "USD")
	if allDerived.View.Spent != 1_085 || allDerived.View.Income != 0 {
		t.Fatalf("allDerived = spent %d income %d, want 1085/0", allDerived.View.Spent, allDerived.View.Income)
	}
	var catSum int64
	for _, c := range allDerived.View.Categories {
		catSum += c.Minor
	}
	if catSum != 1_085 {
		t.Fatalf("category sum = %d, want 1085 (%+v)", catSum, allDerived.View.Categories)
	}

	// Filtered to Checking: paired transfer must NOT be reported as unpaired.
	chkDerived := deriveTxnScope(app, app.Transactions(), txnfilter.Criteria{Account: "chk"}, labels, rates, "USD")
	if chkDerived.View.UnpairedRows != 0 {
		t.Fatalf("checking UnpairedRows = %d, want 0", chkDerived.View.UnpairedRows)
	}
}
