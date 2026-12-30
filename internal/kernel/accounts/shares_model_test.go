// SPDX-License-Identifier: MIT

package accounts_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var ipCurrencies = []string{"BHD", "CLP", "EUR", "GBP", "JPY", "KWD", "USD", "ZZZ"}

var ipFX = map[string]float64{
	"CLP": 0.0001,
	"EUR": 1.13,
	"JPY": 0.0067,
	"KWD": 3.25,
}

func ipInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

func ipInts(t *testing.T, text string) []int {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]int, len(parts))
	for i, p := range parts {
		out[i] = int(ipInt64(t, p))
	}
	return out
}

func ipParseAccounts(t *testing.T, text string) []domain.Account {
	t.Helper()
	if text == "" {
		return nil
	}
	parts := strings.Split(text, ",")
	out := make([]domain.Account, 0, len(parts))
	for i, item := range parts {
		f := strings.Split(item, ":")
		if len(f) != 5 {
			t.Fatalf("bad account spec %q", item)
		}
		counts := ipInt64(t, f[0]) == 1
		isLiab := ipInt64(t, f[1]) == 1
		owedPos := ipInt64(t, f[2]) == 1
		cur := ipCurrencies[ipInt64(t, f[3])]
		bal := ipInt64(t, f[4])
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

func ipMissingCodes(t *testing.T, text string) []string {
	t.Helper()
	ids := ipInts(t, text)
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = ipCurrencies[id]
	}
	return out
}

func ipUnion(a, b []string) []string {
	if len(a)+len(b) == 0 {
		return nil
	}
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(a, b))))
}

func ipSharePercents(shares []accounts.Share) []int {
	if len(shares) == 0 {
		return nil
	}
	out := make([]int, len(shares))
	for i, s := range shares {
		out[i] = s.Percent
	}
	return out
}

// TestSharesMatchTheProvedModel compares accounts.API.Page (Own, Owe, Opening.Owned, Opening.Owed,
// missing FX rates, and share percentages) against formal/lean/CashFlux/InvestmentPages.lean via
// formal/lean/vectors/investment-pages-worth.tsv.
func TestSharesMatchTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "investment-pages-worth.tsv")
	if len(rows) < 80 {
		t.Fatalf("investment-pages-worth.tsv has only %d lines", len(rows))
	}
	for i, line := range rows {
		f := strings.Split(line, "\t")
		if len(f) != 9 {
			t.Fatalf("row %d: got %d fields, want 9", i+1, len(f))
		}
		accts := ipParseAccounts(t, f[0])
		wantAssets, wantDebts, wantNet := ipInt64(t, f[1]), ipInt64(t, f[2]), ipInt64(t, f[3])
		wantOwnMissing, wantOweMissing, wantNetMissing := ipMissingCodes(t, f[4]), ipMissingCodes(t, f[5]), ipMissingCodes(t, f[6])
		wantOwn, wantOwe := ipInts(t, f[7]), ipInts(t, f[8])

		fxFixture := kerneltest.New(t)
		if _, err := fxFixture.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(ipFX)})
		}}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, fxFixture, kernel.Accounts, accts...)
		got := page(t, accounts.New(fxFixture.Kernel), accounts.View{})

		if got.Opening.Owned.Amount.Amount != wantAssets || got.Opening.Owed.Amount.Amount != wantDebts {
			t.Errorf("row %d: owned=%d owed=%d, want %d / %d",
				i+1, got.Opening.Owned.Amount.Amount, got.Opening.Owed.Amount.Amount, wantAssets, wantDebts)
		}
		if net := got.Opening.Owned.Amount.Amount - got.Opening.Owed.Amount.Amount; net != wantNet {
			t.Errorf("row %d: owned-owed=%d, want net %d", i+1, net, wantNet)
		}
		if !slices.Equal(got.Opening.Owned.Missing, wantOwnMissing) ||
			!slices.Equal(got.Opening.Owed.Missing, wantOweMissing) ||
			!slices.Equal(ipUnion(got.Opening.Owned.Missing, got.Opening.Owed.Missing), wantNetMissing) {
			t.Errorf("row %d: missing owned=%v owed=%v, want owned=%v owed=%v net=%v",
				i+1, got.Opening.Owned.Missing, got.Opening.Owed.Missing, wantOwnMissing, wantOweMissing, wantNetMissing)
		}
		if gotOwn := ipSharePercents(got.Own); !slices.Equal(gotOwn, wantOwn) {
			t.Errorf("row %d: Own percents=%v, want %v", i+1, gotOwn, wantOwn)
		}
		if gotOwe := ipSharePercents(got.Owe); !slices.Equal(gotOwe, wantOwe) {
			t.Errorf("row %d: Owe percents=%v, want %v", i+1, gotOwe, wantOwe)
		}
	}
}
