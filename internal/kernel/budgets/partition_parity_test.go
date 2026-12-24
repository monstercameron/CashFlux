// SPDX-License-Identifier: MIT

package budgets

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPartitionLedgerParityWithSplit(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	ledger := budgeting.NettedLedger{
		{ID: "usd", AccountID: "chk", Date: now, Amount: money.New(-1000, "USD")},
		{ID: "eur-goal", AccountID: "chk", Date: now, Amount: money.New(-2000, "EUR"), GoalID: " g1 "},
		{ID: "gbp-unrated", AccountID: "chk", Date: now, Amount: money.New(-3000, "GBP")},
		{ID: "refund", AccountID: "chk", Date: now, Amount: money.New(500, "USD")},
		{ID: "xfer", AccountID: "chk", TransferAccountID: "sav", Date: now, Amount: money.New(-5000, "USD")},
		{ID: "split", AccountID: "chk", Date: now, Amount: money.New(-4000, "USD"), Splits: []domain.CategorySplit{
			{CategoryID: "a", Amount: money.New(-2000, "USD")},
			{CategoryID: "b", Amount: money.New(-2000, "USD")},
		}},
		{ID: "future", AccountID: "chk", Date: now.AddDate(0, 0, 10), Amount: money.New(-900, "USD"), GoalID: "g2"},
		{ID: "blank-goal", AccountID: "chk", Date: now, Amount: money.New(-100, "USD"), GoalID: "   "},
		{ID: "damaged", AccountID: "", Date: time.Time{}, Amount: money.Money{}},
	}

	p := picture{
		calendar: calendar{
			base:  "USD",
			rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})},
		},
		figures: budgeting.ViewInput{Ledger: &ledger},
	}
	p.partitionLedger()

	wantRated, wantUnrated := split(ledger, func(tx domain.Transaction) bool { return p.rated(tx.Amount.Currency) })
	wantGoals, _ := split(ledger, func(tx domain.Transaction) bool { return strings.TrimSpace(tx.GoalID) != "" })

	if !reflect.DeepEqual(p.ratedTxns, wantRated) {
		t.Fatalf("ratedTxns differ:\ngot:  %+v\nwant: %+v", p.ratedTxns, wantRated)
	}
	if !reflect.DeepEqual(p.unratedTxns, wantUnrated) {
		t.Fatalf("unratedTxns differ:\ngot:  %+v\nwant: %+v", p.unratedTxns, wantUnrated)
	}
	if !reflect.DeepEqual(p.goalPaid, wantGoals) || p.hasGoalPaid != (len(wantGoals) > 0) {
		t.Fatalf("goalPaid differ:\ngot:  %+v (%v)\nwant: %+v", p.goalPaid, p.hasGoalPaid, wantGoals)
	}

	// All-rated fast path aliases the ledger slice without dropping any rows.
	allRated := budgeting.NettedLedger{
		{ID: "u1", Date: now, Amount: money.New(-100, "USD")},
		{ID: "u2", Date: now, Amount: money.New(-200, "USD")},
	}
	pAll := picture{
		calendar: calendar{base: "USD", rates: currency.Rates{Base: "USD"}},
		figures:  budgeting.ViewInput{Ledger: &allRated},
	}
	pAll.partitionLedger()
	if !reflect.DeepEqual(pAll.ratedTxns, []domain.Transaction(allRated)) || len(pAll.unratedTxns) != 0 || pAll.hasGoalPaid {
		t.Fatalf("all-rated fast path wrong: rated=%+v unrated=%+v goalPaid=%v", pAll.ratedTxns, pAll.unratedTxns, pAll.hasGoalPaid)
	}
}
