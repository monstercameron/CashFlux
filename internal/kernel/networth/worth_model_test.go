// SPDX-License-Identifier: MIT

package networth_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var nwCurrencies = []string{"BHD", "CLP", "EUR", "GBP", "JPY", "KWD", "USD", "ZZZ"}

var nwFX = map[string]float64{
	"CLP": 0.0001,
	"EUR": 1.13,
	"JPY": 0.0067,
	"KWD": 3.25,
}

func nwInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

func nwParseAccounts(t *testing.T, text string) []domain.Account {
	t.Helper()
	parts := strings.Split(text, ",")
	out := make([]domain.Account, 0, len(parts))
	for i, item := range parts {
		f := strings.Split(item, ":")
		if len(f) != 5 {
			t.Fatalf("bad account spec %q", item)
		}
		counts := nwInt64(t, f[0]) == 1
		isLiab := nwInt64(t, f[1]) == 1
		owedPos := nwInt64(t, f[2]) == 1
		cur := nwCurrencies[nwInt64(t, f[3])]
		bal := nwInt64(t, f[4])
		acct := domain.Account{
			ID:                  fmt.Sprintf("a%02d", i),
			Name:                fmt.Sprintf("Acct %02d", i),
			Class:               domain.ClassAsset,
			Type:                domain.TypeChecking,
			Currency:            cur,
			OpeningBalance:      money.New(bal, cur),
			BalanceAsOf:         on(3, 17),
			ExcludeFromNetWorth: !counts,
		}
		if isLiab {
			acct.Class = domain.ClassLiability
			acct.Type = domain.TypeCreditCard
			acct.LiabilitySign = domain.LiabilityNegativeOwed
			if owedPos {
				acct.LiabilitySign = domain.LiabilityPositiveOwed
			}
		}
		out = append(out, acct)
	}
	return out
}

func nwMissing(t *testing.T, text string) []string {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = nwCurrencies[nwInt64(t, p)]
	}
	return out
}

// TestNetWorthMatchesTheProvedModel compares networth.API.Page (Own.Total, Owe.Total, Net,
// Missing exchange rates, and side share totals) against formal/lean/CashFlux/InvestmentPages.lean
// via formal/lean/vectors/investment-pages-worth.tsv.
func TestNetWorthMatchesTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "investment-pages-worth.tsv")
	if len(rows) < 80 {
		t.Fatalf("investment-pages-worth.tsv has only %d lines", len(rows))
	}
	for i, line := range rows {
		f := strings.Split(line, "\t")
		if len(f) != 9 {
			t.Fatalf("row %d: got %d fields, want 9", i+1, len(f))
		}
		accts := nwParseAccounts(t, f[0])
		wantAssets, wantDebts, wantNet := nwInt64(t, f[1]), nwInt64(t, f[2]), nwInt64(t, f[3])
		wantOwnMissing, wantOweMissing, wantNetMissing := nwMissing(t, f[4]), nwMissing(t, f[5]), nwMissing(t, f[6])

		fix := kerneltest.New(t)
		if _, err := fix.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(nwFX)})
		}}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, fix, kernel.Accounts, accts...)
		got, err := networth.New(fix.Kernel).Page(t.Context(), networth.View{Months: 6})
		if err != nil {
			t.Fatalf("row %d: Page error: %v", i+1, err)
		}
		if got.Own.Total.Amount.Amount != wantAssets ||
			got.Owe.Total.Amount.Amount != wantDebts ||
			got.Net.Amount.Amount != wantNet {
			t.Errorf("row %d: own=%d owe=%d net=%d, want %d / %d / %d",
				i+1, got.Own.Total.Amount.Amount, got.Owe.Total.Amount.Amount, got.Net.Amount.Amount,
				wantAssets, wantDebts, wantNet)
		}
		if !slices.Equal(got.Net.Missing, wantNetMissing) ||
			!slices.Equal(got.Own.Total.Missing, wantOwnMissing) ||
			!slices.Equal(got.Owe.Total.Missing, wantOweMissing) {
			t.Errorf("row %d: missing net=%v own=%v owe=%v, want net=%v own=%v owe=%v",
				i+1, got.Net.Missing, got.Own.Total.Missing, got.Owe.Total.Missing,
				wantNetMissing, wantOwnMissing, wantOweMissing)
		}
		if wantAssets > 0 {
			var sum int64
			for _, p := range got.Own.Parts {
				sum += p.Percent
			}
			if sum != 100 {
				t.Errorf("row %d: Own.Parts percents sum to %d, want 100", i+1, sum)
			}
		}
		if wantDebts > 0 {
			var sum int64
			for _, p := range got.Owe.Parts {
				sum += p.Percent
			}
			if sum != 100 {
				t.Errorf("row %d: Owe.Parts percents sum to %d, want 100", i+1, sum)
			}
		}
	}
}
