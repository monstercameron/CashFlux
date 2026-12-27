// SPDX-License-Identifier: MIT

package balancesheet

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestMissingThroughScopesBySideAndSkipsZeroAndExcluded(t *testing.T) {
	today := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	accounts := []domain.Account{
		// Positive unrated asset -> Own & Net only.
		{ID: "chf-cash", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF", OpeningBalance: money.New(500_00, "CHF")},
		// Unrated liability with debt (positive owed convention) -> Owe & Net only.
		{ID: "gbp-card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "GBP", OpeningBalance: money.New(200_00, "GBP")},
		// Overdrawn unrated checking -> Owe & Net only.
		{ID: "jpy-over", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "JPY", OpeningBalance: money.New(-5000, "JPY")},
		// Overpaid unrated card (negative owed convention, positive balance) -> Own & Net only.
		{ID: "cad-overpaid", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "CAD", OpeningBalance: money.New(100_00, "CAD")},
		// Zero-balance unrated account -> skipped.
		{ID: "bhd-zero", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "BHD", OpeningBalance: money.New(0, "BHD")},
		// Archived unrated account -> skipped.
		{ID: "aud-arch", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "AUD", OpeningBalance: money.New(900_00, "AUD"), Archived: true},
		// Excluded unrated account -> skipped.
		{ID: "nzd-excl", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "NZD", OpeningBalance: money.New(900_00, "NZD"), ExcludeFromNetWorth: true},
		// Future-dated transaction on zero-balance account does not count today -> skipped.
		{ID: "sek-future", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "SEK", OpeningBalance: money.New(0, "SEK")},
	}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "sek-future", Date: today.AddDate(0, 0, 1), Amount: money.New(100_00, "SEK")},
	}
	got, err := MissingThrough(accounts, txns, today, rates)
	if err != nil {
		t.Fatalf("MissingThrough: %v", err)
	}
	if !slices.Equal(got.Own, []string{"CAD", "CHF"}) {
		t.Errorf("Own = %v, want [CAD CHF]", got.Own)
	}
	if !slices.Equal(got.Owe, []string{"GBP", "JPY"}) {
		t.Errorf("Owe = %v, want [GBP JPY]", got.Owe)
	}
	if !slices.Equal(got.Net, []string{"CAD", "CHF", "GBP", "JPY"}) {
		t.Errorf("Net = %v, want [CAD CHF GBP JPY]", got.Net)
	}
}
