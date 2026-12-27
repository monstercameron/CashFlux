// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

var dashCurrencies = []string{"BHD", "CLP", "EUR", "GBP", "JPY", "KWD", "USD", "ZZZ"}

var dashFX = map[string]float64{
	"CLP": 0.0001,
	"EUR": 1.13,
	"JPY": 0.0067,
	"KWD": 3.25,
}

func dashInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

func dashParseAccounts(t *testing.T, text string) []domain.Account {
	t.Helper()
	parts := strings.Split(text, ",")
	out := make([]domain.Account, 0, len(parts))
	for i, item := range parts {
		f := strings.Split(item, ":")
		if len(f) != 5 {
			t.Fatalf("bad account spec %q", item)
		}
		counts := dashInt64(t, f[0]) == 1
		isLiab := dashInt64(t, f[1]) == 1
		owedPos := dashInt64(t, f[2]) == 1
		cur := dashCurrencies[dashInt64(t, f[3])]
		bal := dashInt64(t, f[4])
		acct := domain.Account{
			ID:                  fmt.Sprintf("a%02d", i),
			Name:                fmt.Sprintf("Acct %02d", i),
			Class:               domain.ClassAsset,
			Type:                domain.TypeChecking,
			Currency:            cur,
			OpeningBalance:      money.New(bal, cur),
			OwnerID:             domain.GroupOwnerID,
			Scope:               domain.ScopeShared,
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

func dashMissing(t *testing.T, text string) []string {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = dashCurrencies[dashInt64(t, p)]
	}
	return out
}

// TestDashboardWorthMatchesTheProvedModel compares dashboard.API.Page TileWorth (Own, Owe, Net,
// and Missing exchange rates) against formal/lean/CashFlux/InvestmentPages.lean via
// formal/lean/vectors/investment-pages-worth.tsv.
func TestDashboardWorthMatchesTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "investment-pages-worth.tsv")
	if len(rows) < 80 {
		t.Fatalf("investment-pages-worth.tsv has only %d lines", len(rows))
	}
	view := dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileWorth: {}}}
	for i, line := range rows {
		f := strings.Split(line, "\t")
		if len(f) != 9 {
			t.Fatalf("row %d: got %d fields, want 9", i+1, len(f))
		}
		accts := dashParseAccounts(t, f[0])
		wantAssets, wantDebts, wantNet := dashInt64(t, f[1]), dashInt64(t, f[2]), dashInt64(t, f[3])
		wantOwnMissing, wantOweMissing, wantNetMissing := dashMissing(t, f[4]), dashMissing(t, f[5]), dashMissing(t, f[6])

		fix := kerneltest.New(t)
		if _, err := fix.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(dashFX)})
		}}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, fix, kernel.Accounts, accts...)
		got, err := dashboard.New(fix.Kernel).Page(t.Context(), view)
		if err != nil {
			t.Fatalf("row %d: Page error: %v", i+1, err)
		}
		w := got.Tiles.Worth
		if w == nil {
			t.Fatalf("row %d: Tiles.Worth is nil (failed=%v)", i+1, got.Tiles.Failed)
		}
		if w.Own.Amount.Amount != wantAssets || w.Owe.Amount.Amount != wantDebts || w.Net.Amount.Amount != wantNet {
			t.Errorf("row %d: own=%d owe=%d net=%d, want %d / %d / %d",
				i+1, w.Own.Amount.Amount, w.Owe.Amount.Amount, w.Net.Amount.Amount, wantAssets, wantDebts, wantNet)
		}
		if !slices.Equal(w.Net.Missing, wantNetMissing) ||
			!slices.Equal(w.Own.Missing, wantOwnMissing) ||
			!slices.Equal(w.Owe.Missing, wantOweMissing) {
			t.Errorf("row %d: missing net=%v own=%v owe=%v, want net=%v own=%v owe=%v",
				i+1, w.Net.Missing, w.Own.Missing, w.Owe.Missing,
				wantNetMissing, wantOwnMissing, wantOweMissing)
		}
	}
}
