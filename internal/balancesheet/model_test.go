// SPDX-License-Identifier: MIT

package balancesheet

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
)

// TestSidesMatchTheProvedModel compares with formal/lean/CashFlux/NetWorth.lean, where it is proved
// that the balance decides the side and that the two sides make net worth. The ledger, whose totals
// other pages show, has to draw the same line.
func TestSidesMatchTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "sides.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	number := func(text string) int64 {
		value, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	count, rates := 0, currency.Rates{Base: "USD"}
	for line := range strings.Lines(string(raw)) {
		v := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(v) != 3 {
			t.Fatalf("%q has %d fields", line, len(v))
		}
		var accounts []domain.Account
		for text := range strings.SplitSeq(v[0], ",") {
			if text == "" {
				continue
			}
			amount, debt := strings.CutPrefix(text, "d")
			account := acct(strconv.Itoa(len(accounts)), domain.ClassAsset, domain.TypeChecking, number(amount))
			if debt {
				account.Class, account.Type, account.LiabilitySign = domain.ClassLiability, domain.TypeLoan, domain.LiabilityNegativeOwed
			}
			accounts = append(accounts, account)
		}
		points, err := Series(accounts, nil, []time.Time{day(1)}, rates)
		if err != nil || points[0].AssetsMinor != number(v[1]) || points[0].LiabilitiesMinor != number(v[2]) {
			t.Fatalf("%q: %+v, %v", line, points, err)
		}
		total, err := ledger.NetWorthExplained(accounts, nil, rates)
		if err != nil || total.Assets.Amount != number(v[1]) || total.Liabilities.Amount != number(v[2]) {
			t.Fatalf("%q: the ledger has %+v, %v", line, total, err)
		}
		count++
	}
	if count < 400 {
		t.Fatalf("only %d lines", count)
	}
}
