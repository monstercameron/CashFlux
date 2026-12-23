// SPDX-License-Identifier: MIT

package settingsinput

import "testing"

func TestParseIdleCashBenchmarkAPR(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want float64
	}{
		{name: "trimmed positive", in: " 4.375 ", want: 4.375},
		{name: "zero disables", in: "0", want: 0},
		{name: "negative disables", in: "-1", want: 0},
		{name: "invalid disables", in: "four", want: 0},
		{name: "blank disables", in: "", want: 0},
		{name: "nan disables", in: "NaN", want: 0},
		{name: "infinity disables", in: "Inf", want: 0},
		{name: "overflow disables", in: "1e999", want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseIdleCashBenchmarkAPR(tt.in); got != tt.want {
				t.Fatalf("ParseIdleCashBenchmarkAPR(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
