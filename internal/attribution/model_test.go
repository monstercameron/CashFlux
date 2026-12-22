// SPDX-License-Identifier: MIT

package attribution

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// TestBridgeMatchesTheProvedModel compares debts with formal/lean/CashFlux/NetWorth.lean, where it
// is proved that the steps lead exactly from the first balance to the last in any order.
func TestBridgeMatchesTheProvedModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "steps.tsv"))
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
	count := 0
	for line := range strings.Lines(string(raw)) {
		v := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(v) != 8 {
			t.Fatalf("%q has %d fields", line, len(v))
		}
		debt := liabilityAcct("debt", "Debt", domain.TypeLoan, number(v[1]))
		debt.LiabilitySign = domain.LiabilityNegativeOwed
		if v[0] == "1" {
			debt.LiabilitySign = domain.LiabilityPositiveOwed
		}
		in := Input{Accounts: []domain.Account{debt}, Rates: rates(), Since: since, Until: until}
		for i, day := range []string{v[3], v[2]} {
			for text := range strings.SplitSeq(day, ",") {
				if text != "" {
					booked := domain.Transaction{ID: strconv.Itoa(len(in.Txns)), AccountID: "debt", Date: since.AddDate(0, 0, -i), Amount: usd(number(text))}
					in.Txns = append(in.Txns, booked)
				}
			}
		}
		b, err := BuildBridge(in)
		if err != nil || b.StartMinor != number(v[4]) || b.EndMinor != number(v[5]) ||
			b.Leg(LegDebtPaidDown) != number(v[6]) || b.Leg(LegNewDebt) != number(v[7]) || b.Leg(LegResidual) != 0 {
			t.Fatalf("%q: %+v, %v", line, b, err)
		}
		count++
	}
	if count < 1000 {
		t.Fatalf("only %d lines", count)
	}
}
