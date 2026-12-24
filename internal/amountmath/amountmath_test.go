// SPDX-License-Identifier: MIT

package amountmath

import "testing"

func TestEvalAmount(t *testing.T) {
	tests := []struct {
		name, in string
		decimals int
		want     string // empty when the field keeps what was typed
	}{
		{"plain integer passes through", "12", 2, ""},
		{"plain decimal passes through", "45.99", 2, ""},
		{"plain with commas passes through", "1,234.56", 2, ""},
		{"whitespace plain passes through", "  45.99  ", 2, ""},
		{"empty is not a formula", "", 2, ""},
		{"whitespace only", "   ", 2, ""},
		{"leading minus alone is not a formula", "-5", 2, ""},

		{"multiplication", "45.99*3", 2, "137.97"},
		{"division", "120/4", 2, "30.00"},
		{"a third is rounded once", "100/3*3", 2, "100.00"},
		{"grouped", "(12+8)*2", 2, "40.00"},
		{"addition", "10+5.5", 2, "15.50"},
		{"from left to right", "20-8-2", 2, "10.00"},
		{"products first", "1 + 2 * 3", 2, "7.00"},
		{"signs inside", "20*-1*-1", 2, "20.00"},
		{"thousands", "1,234*2", 2, "2468.00"},
		{"a comma as the decimal mark", "12,50*2", 2, "25.00"},
		{"currency signs", "$12.50*2 + €1", 2, "26.00"},
		{"half a cent goes up", "1.005*1", 2, "1.01"},
		{"no binary fractions", "0.07*100", 2, "7.00"},
		{"yen have no decimals", "100*3", 0, "300"},
		{"yen sum has no decimals (#558)", "500+250", 0, "750"},
		{"three decimals", "1.255*1", 3, "1.255"},
		{"dinar sum keeps three decimals (#558)", "1.234+1.111", 3, "2.345"},
		{"large amounts are exact", "9007199254740993+0", 0, "9007199254740993"},

		{"negative result rejected", "10-20", 2, ""},
		{"junk rejected", "abc", 2, ""},
		{"trailing operator rejected", "5*", 2, ""},
		{"open parenthesis rejected", "(5*2", 2, ""},
		{"closed parenthesis rejected", "5*2)", 2, ""},
		{"no operator rejected", "5 (2)", 2, ""},
		{"division by zero rejected", "5/0", 2, ""},
		{"unknown variable rejected", "x*2", 2, ""},
		{"too large rejected", "9223372036854775807*2", 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := EvalAmount(tt.in, tt.decimals)
			if got != tt.want || ok != (tt.want != "") {
				t.Errorf("EvalAmount(%q, %d) = %q, %v, want %q", tt.in, tt.decimals, got, ok, tt.want)
			}
		})
	}
}
