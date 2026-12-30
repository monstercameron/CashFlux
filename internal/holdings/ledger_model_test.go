// SPDX-License-Identifier: MIT

package holdings

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

var hlCurrencies = []string{"USD", "JPY", "KWD"}

func hlInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

// TestHoldingsLedgerMatchesTheProvedModel compares holdings.Position.With, dearer, and FeeByYear
// against formal/lean/CashFlux/HoldingsLedger.lean via formal/lean/vectors/holdings-ledger.tsv.
func TestHoldingsLedgerMatchesTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "holdings-ledger.tsv")
	k0, k1, k2 := 0, 0, 0
	for i, line := range rows {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "0":
			k0++
			var purchases []Purchase
			var bought quantity.Decimal
			if f[1] != "" {
				for idx, spec := range strings.Split(f[1], ",") {
					p := strings.Split(spec, ":")
					sh := quantity.Decimal(hlInt64(t, p[0]))
					bought += sh
					purchases = append(purchases, Purchase{
						ID:     fmt.Sprintf("l%d", idx),
						Shares: sh,
						Cost:   hlInt64(t, p[1]),
						Known:  p[2] == "1",
					})
				}
			}
			pos := Position{Currency: "USD", Shares: bought, Bought: bought, Purchases: purchases}
			newShares := quantity.Decimal(hlInt64(t, f[2]))
			var targetCost *int64
			if f[3] == "1" {
				c := hlInt64(t, f[4])
				targetCost = &c
			}
			wantOk := f[5] == "1"
			wantUndShares := quantity.Decimal(hlInt64(t, f[6]))
			wantUndCost := hlInt64(t, f[7])
			wantTotalCost := hlInt64(t, f[8])

			got, err := pos.With(newShares, targetCost)
			if wantOk && err != nil {
				t.Fatalf("row %d: With error: %v", i+1, err)
			}
			if !wantOk && err == nil {
				t.Fatalf("row %d: With succeeded unexpectedly: %+v", i+1, got)
			}
			if !wantOk {
				continue
			}
			if got.Undated.Shares != wantUndShares || got.Undated.Cost != wantUndCost {
				t.Fatalf("row %d: Undated=(%d, %d), want (%d, %d)", i+1, got.Undated.Shares, got.Undated.Cost, wantUndShares, wantUndCost)
			}
			gotCost := int64(-1)
			if got.Cost != nil {
				gotCost = *got.Cost
			}
			if gotCost != wantTotalCost {
				t.Fatalf("row %d: Cost=%d, want %d", i+1, gotCost, wantTotalCost)
			}
		case "1":
			k1++
			a := Purchase{Shares: quantity.Decimal(hlInt64(t, f[1])), Cost: hlInt64(t, f[2]), Known: f[3] == "1"}
			b := Purchase{Shares: quantity.Decimal(hlInt64(t, f[4])), Cost: hlInt64(t, f[5]), Known: f[6] == "1"}
			want := int(hlInt64(t, f[7]))
			if got := dearer(a, b); got != want {
				t.Fatalf("row %d: dearer=%d, want %d", i+1, got, want)
			}
			if gotRev := dearer(b, a); gotRev != -want {
				t.Fatalf("row %d: dearer antisymmetry violated: %d vs %d", i+1, gotRev, -want)
			}
		case "2":
			k2++
			cur := hlCurrencies[hlInt64(t, f[1])]
			sh := quantity.Decimal(hlInt64(t, f[2]))
			pr := quantity.Decimal(hlInt64(t, f[3]))
			fe := quantity.Decimal(hlInt64(t, f[4]))
			wantFee := hlInt64(t, f[5])
			pos := Position{Currency: cur, Units: currency.Units{}, Shares: sh, Price: &pr, Fee: &fe}
			got, ok, err := pos.FeeByYear()
			if err != nil || !ok || got.Amount != wantFee {
				t.Fatalf("row %d: FeeByYear=(%v, %v, %v), want %d", i+1, got, ok, err, wantFee)
			}
		}
	}
	if k0 < 10 || k1 < 6 || k2 < 6 {
		t.Fatalf("too few rows checked: k0=%d k1=%d k2=%d", k0, k1, k2)
	}
}
