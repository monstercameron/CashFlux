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
	if !slices.Equal(got.Accounts, []string{"chf-cash", "gbp-card", "jpy-over", "cad-overpaid"}) {
		t.Errorf("Accounts = %v", got.Accounts)
	}
}

// Francs were there until 10 March and pounds came on the 20th. Yen never moved, and there were none.
func TestMissingOverATime(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	account := func(id, code string, opening int64) domain.Account {
		return domain.Account{ID: id, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: code, OpeningBalance: money.New(opening, code)}
	}
	left := account("left out", "NZD", 100)
	left.ExcludeFromNetWorth = true
	accounts := []domain.Account{account("dollars", "USD", 100), account("francs", "CHF", 500), account("pounds", "GBP", 0), account("yen", "JPY", 0), left}
	txns := []domain.Transaction{
		{ID: "out", AccountID: "francs", Date: day(10), Amount: money.New(-500, "CHF")},
		{ID: "in", AccountID: "pounds", Date: day(20), Amount: money.New(700, "GBP")},
		{ID: "nothing", AccountID: "yen", Date: day(15), Amount: money.New(0, "JPY")},
	}
	rates := currency.Rates{Base: "USD"}
	for _, c := range []struct {
		name            string
		cutoffs         []int
		net, accountIDs []string
		during          []string
	}{
		{"before anything", []int{5, 6}, []string{"CHF"}, []string{"francs"}, []string{"CHF"}},
		{"between", []int{11, 16}, nil, nil, nil},
		{"after", []int{21, 28}, []string{"GBP"}, []string{"pounds"}, []string{"GBP"}},
		{"all of it", []int{9, 16, 28}, []string{"CHF", "GBP"}, []string{"francs", "pounds"}, []string{"CHF", "GBP"}},
	} {
		cutoffs := make([]time.Time, len(c.cutoffs))
		for i, d := range c.cutoffs {
			cutoffs[i] = day(d)
		}
		got, err := MissingOver(accounts, txns, cutoffs, rates)
		if err != nil || !slices.Equal(got.Net, c.net) || !slices.Equal(got.Own, c.net) || len(got.Owe) != 0 || !slices.Equal(got.Accounts, c.accountIDs) {
			t.Errorf("%s: %+v, %v, want %v of %v", c.name, got, err, c.net, c.accountIDs)
		}
		during, err := MissingDuring(accounts, txns, cutoffs[0], cutoffs[len(cutoffs)-1].AddDate(0, 0, -1), rates)
		if err != nil || !slices.Equal(during, c.during) {
			t.Errorf("%s: during it %v, %v, want %v", c.name, during, err, c.during)
		}
	}
	if got, err := MissingDuring(accounts, txns, day(12), day(25), rates); err != nil || !slices.Equal(got, []string{"GBP"}) {
		t.Errorf("pounds that came during the time: %v, %v", got, err)
	}
	rates.Rates = currency.Quotes(map[string]float64{"CHF": 1, "GBP": 1, "JPY": 1})
	if got, err := MissingOver(accounts, txns, []time.Time{day(5)}, rates); err != nil || len(got.Net) != 0 {
		t.Errorf("with every rate %v, %v", got, err)
	}
	if got, err := MissingDuring(accounts, txns, day(1), day(28), rates); err != nil || len(got) != 0 {
		t.Errorf("with every rate %v, %v", got, err)
	}
}
