// SPDX-License-Identifier: MIT

package accountview

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestNormalizeSortMode(t *testing.T) {
	cases := map[string]SortMode{
		"":             SortAttention,
		"  ":           SortAttention,
		"unknown":      SortAttention,
		"attention":    SortAttention,
		"type":         SortType,
		"balance_desc": SortBalanceDesc,
		"balance_asc":  SortBalanceAsc,
		"name":         SortName,
		"due":          SortDueDate,
		"apr_desc":     SortAPRDesc,
		"stale_oldest": SortStaleOldest,
	}
	for raw, want := range cases {
		if got := NormalizeSortMode(raw); got != want {
			t.Errorf("NormalizeSortMode(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestSortModes(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	freshDate := now.AddDate(0, 0, -2)
	staleRecent := now.AddDate(0, 0, -40)
	staleOld := now.AddDate(0, 0, -90)

	aprCard := 24.99
	aprLoan := 6.5
	aprZero := 0.0

	baseAccounts := []domain.Account{
		{ID: "mort", Name: "Mortgage", Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD", DueDayOfMonth: 1, BalanceAsOf: freshDate},
		{ID: "card", Name: "Rewards Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", DueDayOfMonth: 22, InterestRateAPR: &aprCard, BalanceAsOf: staleRecent},
		{ID: "chk", Name: "Joint Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", BalanceAsOf: staleOld},
		{ID: "bill", Name: "City Power", Class: domain.ClassLiability, Type: domain.TypeUtilities, Currency: "USD", DueDayOfMonth: 15, BalanceAsOf: freshDate},
		{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", DueDayOfMonth: 5, InterestRateAPR: &aprLoan}, // never updated
		{ID: "ira", Name: "Roth IRA", Class: domain.ClassAsset, Type: domain.TypeRetirement, Currency: "USD", InterestRateAPR: &aprZero, BalanceAsOf: freshDate},
		{ID: "condo", Name: "Condo", Class: domain.ClassAsset, Type: domain.TypeProperty, Currency: "USD", BalanceAsOf: freshDate},
	}
	balances := map[string]money.Money{
		"mort":  money.New(-15000000, "USD"),
		"card":  money.New(-1200000, "USD"),
		"chk":   money.New(2500000, "USD"),
		"bill":  money.New(0, "USD"),
		"loan":  money.New(-2000000, "USD"),
		"ira":   money.New(600000, "USD"),
		"condo": money.New(30000000, "USD"),
	}
	windows := freshness.DefaultWindows()
	rates := currency.Rates{Base: "USD"}

	idsOf := func(list []domain.Account) []string {
		out := make([]string, len(list))
		for i, a := range list {
			out[i] = a.ID
		}
		return out
	}

	tests := []struct {
		name string
		mode SortMode
		want []string
	}{
		{
			name: "attention matches risk-first (stale then contribution desc)",
			mode: SortAttention,
			want: []string{"chk", "card", "loan", "condo", "ira", "bill", "mort"},
		},
		{
			name: "type orders by archetype progression",
			mode: SortType,
			want: []string{"chk", "ira", "condo", "bill", "card", "loan", "mort"},
		},
		{
			name: "balance high to low puts biggest assets first and biggest debt last",
			mode: SortBalanceDesc,
			want: []string{"condo", "chk", "ira", "bill", "card", "loan", "mort"},
		},
		{
			name: "balance low to high puts largest debts first",
			mode: SortBalanceAsc,
			want: []string{"mort", "loan", "card", "bill", "ira", "chk", "condo"},
		},
		{
			name: "name sorts alphabetically case-insensitively",
			mode: SortName,
			want: []string{"loan", "bill", "condo", "chk", "mort", "card", "ira"},
		},
		{
			name: "due date puts 1st..31st first then undated accounts in attention order",
			mode: SortDueDate,
			want: []string{"mort", "loan", "bill", "card", "chk", "condo", "ira"},
		},
		{
			name: "apr descending puts highest positive APR first then non-APR accounts",
			mode: SortAPRDesc,
			want: []string{"card", "loan", "chk", "condo", "ira", "bill", "mort"},
		},
		{
			name: "least recently updated puts never-updated then oldest timestamp first",
			mode: SortStaleOldest,
			want: []string{"loan", "chk", "card", "condo", "ira", "bill", "mort"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cp := append([]domain.Account(nil), baseAccounts...)
			Sort(cp, tc.mode, balances, windows, rates, "USD", now)
			got := idsOf(cp)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Sort(%q) = %v, want %v", tc.mode, got, tc.want)
			}
		})
	}
}

func TestSortBalanceConvertsForeignCurrency(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	accounts := []domain.Account{
		{ID: "usd", Name: "USD Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		{ID: "eur", Name: "EUR Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
	}
	balances := map[string]money.Money{
		"usd": money.New(100000, "USD"), // $1,000
		"eur": money.New(95000, "EUR"),  // €950 * 1.2 = $1,140 > $1,000
	}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.2})}
	Sort(accounts, SortBalanceDesc, balances, freshness.DefaultWindows(), rates, "USD", now)
	if accounts[0].ID != "eur" {
		t.Errorf("expected EUR account ($1,140) before USD ($1,000), got %s first", accounts[0].ID)
	}
}
