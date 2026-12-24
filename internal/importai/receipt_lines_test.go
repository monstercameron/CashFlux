// SPDX-License-Identifier: MIT

package importai

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/extract"
)

// A discount is a line of the receipt, and a comma can be the decimal mark (#657, #658).
func TestReceiptLinesKeepDiscountsAndDecimalCommas(t *testing.T) {
	for amount, want := range map[string]string{
		"18.00": "18.00", "-5.00": "-5.00", "(5.00)": "-5.00", "\u20135.00": "-5.00", "12,50": "12.50",
		"$1,234.50": "1234.50", "40.00 USD": "40.00", "40.00 EUR": "", "0.00": "", "1,2,3": "", "free": "",
	} {
		got := ValidateReceiptRows([]extract.Row{{Description: "line", Amount: amount}}, "USD", nil)[0]
		if got.Valid != (want != "") || got.Valid && got.Row.Amount != want {
			t.Errorf("%q = %q, valid %v, want %q", amount, got.Row.Amount, got.Valid, want)
		}
	}
}
