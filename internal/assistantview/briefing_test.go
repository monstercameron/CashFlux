// SPDX-License-Identifier: MIT

package assistantview

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/insightsperiod"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/scope"
)

func TestBriefingScopeAndPeriodShareOneSnapshot(t *testing.T) {
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	visible := questionTxn("visible", "", "USD", -100, now)
	other := questionTxn("other", "", "USD", -900, now)
	other.AccountID = "other"
	prior := questionTxn("prior", "", "USD", -70, now.AddDate(0, -1, 0))
	in := BriefingInput{
		Accounts: []domain.Account{{ID: "checking"}, {ID: "other"}}, Transactions: []domain.Transaction{visible, other, prior},
		Scope: scope.ReportScope{AccountIDs: []string{"checking"}}, Period: insightsperiod.ThisMonth, Rates: currency.Rates{Base: "USD"}, Now: now,
	}
	got := DeriveBriefing(in)
	if got.Spent != 100 || got.Prior != 70 || len(got.Transactions) != 2 || len(got.MonthMerchants) != 1 || got.MonthMerchants[0].Amount != 100 || got.TrendError != nil {
		t.Fatalf("incorrect scoped briefing: %+v", got)
	}
	in.Period = insightsperiod.LastMonth
	last := DeriveBriefing(in)
	if last.Spent != 70 || last.Prior != 0 || last.Window.Period != insightsperiod.LastMonth {
		t.Fatalf("period selection was ignored: %+v", last)
	}
	if other.AccountID != "other" || len(in.Transactions) != 3 {
		t.Fatal("input snapshot mutated")
	}
}

func TestBriefingKeepsRatedSpendingNamesMissingRateAndUsesSelectedPeriodForTopMerchant(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	rentNov := questionTxn("rent-nov", "", "USD", -185000, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	rentDec := questionTxn("rent-dec", "", "USD", -185000, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	coffee := questionTxn("coffee", "", "USD", -4500, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC))
	coffee.Desc = "Cafe"
	chf := domain.Transaction{
		ID: "chf", AccountID: "checking", Desc: "Swiss Rail",
		Date: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), Amount: money.New(-4000, "CHF"),
	}
	in := BriefingInput{
		Accounts:     []domain.Account{{ID: "checking"}},
		Transactions: []domain.Transaction{rentNov, rentDec, coffee, chf},
		Scope:        scope.ReportScope{AccountIDs: []string{"checking"}},
		Period:       insightsperiod.ThisMonth,
		Rates:        currency.Rates{Base: "USD"},
		Now:          now,
	}
	got := DeriveBriefing(in)
	if got.Spent != 189500 || got.Prior != 185000 {
		t.Fatalf("spent=%d prior=%d, want 189500 and 185000", got.Spent, got.Prior)
	}
	if len(got.SpentTotal.Missing) != 1 || got.SpentTotal.Missing[0] != "CHF" {
		t.Fatalf("SpentTotal.Missing = %v, want [CHF]", got.SpentTotal.Missing)
	}
	if len(got.PriorTotal.Missing) != 0 {
		t.Fatalf("PriorTotal.Missing = %v, want empty", got.PriorTotal.Missing)
	}
	if len(got.MerchantsMissing) != 1 || got.MerchantsMissing[0] != "CHF" {
		t.Fatalf("MerchantsMissing = %v, want [CHF]", got.MerchantsMissing)
	}
	if len(got.MonthMerchantsMissing) != 1 || got.MonthMerchantsMissing[0] != "CHF" {
		t.Fatalf("MonthMerchantsMissing = %v, want [CHF]", got.MonthMerchantsMissing)
	}
	if got.SpendError != nil || got.MerchantsError != nil || got.MonthMerchantsError != nil {
		t.Fatalf("unexpected errors: spend=%v merchants=%v month=%v", got.SpendError, got.MerchantsError, got.MonthMerchantsError)
	}
	if len(got.MonthMerchants) != 1 || got.MonthMerchants[0].Amount != 185000 {
		t.Fatalf("MonthMerchants = %+v, want top rated merchant 185000", got.MonthMerchants)
	}
	// When viewing LastMonth, MonthMerchants reflects LastMonth rather than ThisMonth.
	in.Period = insightsperiod.LastMonth
	novPayee := questionTxn("nov-shop", "", "USD", -200000, time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC))
	novPayee.Desc = "November Store"
	in.Transactions = append(in.Transactions, novPayee)
	last := DeriveBriefing(in)
	if len(last.MonthMerchants) != 1 || last.MonthMerchants[0].Name != "November Store" || last.MonthMerchants[0].Amount != 200000 {
		t.Fatalf("LastMonth MonthMerchants = %+v, want November Store 200000", last.MonthMerchants)
	}
	if len(last.MonthMerchantsMissing) != 0 {
		t.Fatalf("LastMonth MonthMerchantsMissing = %v, want empty", last.MonthMerchantsMissing)
	}
}
