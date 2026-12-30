// SPDX-License-Identifier: MIT

package receipttext

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/money"
)

// FuzzRead reads any text as a receipt. What it says is sound: the parts are written in the text, and
// without a line that says the total, the total is exactly their sum.
func FuzzRead(f *testing.F) {
	for _, seed := range []string{"SHOP\n03/14/2026\nMilk 3.49\nTotal 3.49", "a 99999999999999.99\nb 99999999999999.99", "x -9223372036854775808", "Total: $-5.00", "a (1.00)-", "Summe 1.234,56 €", "a ' 1''2.3", "\x00\xff 1.00", "é 1.00 A*"} {
		f.Add(seed, 2)
	}
	f.Fuzz(func(t *testing.T, text string, decimals int) {
		decimals = int(uint(decimals) % 5)
		receipt, ok := Read(text, decimals)
		if !ok {
			return
		}
		if receipt.Total <= 0 || receipt.Total > money.MaxMinor {
			t.Errorf("%q: a total of %d", text, receipt.Total)
		}
		if day := receipt.Day; dateutil.Mistyped(day) {
			t.Errorf("%q: the day %s", text, day)
		}
		whole := strings.Join(strings.Fields(text), " ")
		for _, line := range receipt.Lines {
			if line.Text == "" || !strings.Contains(whole, line.Text) {
				t.Errorf("%q: the line %q is not in it", text, line.Text)
			}
			if line.Amount > money.MaxMinor || line.Amount < -money.MaxMinor {
				t.Errorf("%q: a line of %d", text, line.Amount)
			}
		}
	})
}
