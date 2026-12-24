// SPDX-License-Identifier: MIT

package savedtxnview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnfilter"
)

func TestIssue556SummaryExcludesTransfersAndScopesSplits(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "paycheck", Date: day, AccountID: "chk", CategoryID: "income", Amount: money.New(100_000, "USD")},
		{ID: "groceries", Date: day, AccountID: "chk", CategoryID: "food", Amount: money.New(-30_000, "USD")},
		{ID: "xfer-out", Date: day, AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "g1", Amount: money.New(-50_000, "USD")},
		{ID: "split", Date: day, AccountID: "other", Amount: money.New(-12_000, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "groceries-cat", Amount: money.New(-8_000, "USD")},
			{CategoryID: "household-cat", Amount: money.New(-4_000, "USD")},
		}},
	}

	checkingView := SavedTxnView{ID: "v1", Name: "Checking", Criteria: txnfilter.Criteria{Account: "chk"}, Threshold: 70_000}
	resChk := checkingView.SummaryWithOptions(txns, SummaryOptions{Now: day})
	if resChk.ReportableTotal != 70_000 {
		t.Fatalf("checking view total = %d, want 70000 (transfers excluded)", resChk.ReportableTotal)
	}
	if resChk.ReportableSpent != -30_000 {
		t.Fatalf("checking view spent = %d, want -30000 (transfers and income excluded)", resChk.ReportableSpent)
	}
	if checkingView.CrossedThreshold(resChk.ReportableSpent) {
		t.Fatalf("checking alert at $700 fired on %d", resChk.ReportableSpent)
	}

	groceriesView := SavedTxnView{ID: "v2", Name: "Groceries", Criteria: txnfilter.Criteria{Category: "groceries-cat"}}
	resGroc := groceriesView.SummaryWithOptions(txns, SummaryOptions{Now: day})
	if resGroc.ReportableTotal != -8_000 {
		t.Fatalf("groceries split view total = %d, want -8000", resGroc.ReportableTotal)
	}
}

func TestIssue556SummaryNetsLinkedRefunds(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "jacket", Date: day, AccountID: "chk", CategoryID: "clothes", Amount: money.New(-20_000, "USD")},
		{ID: "refund", Date: day.AddDate(0, 0, 2), AccountID: "chk", CategoryID: "clothes", Amount: money.New(20_000, "USD")},
	}
	links := []domain.TxnLink{{ID: "l1", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"jacket", "refund"}}}
	v := SavedTxnView{ID: "v3", Name: "Clothes", Criteria: txnfilter.Criteria{Category: "clothes"}}
	res := v.SummaryWithOptions(txns, SummaryOptions{Now: day, Links: links, AllRows: txns})
	if res.ReportableTotal != 0 {
		t.Fatalf("clothes refund view total = %d, want 0", res.ReportableTotal)
	}
}
