// SPDX-License-Identifier: MIT

package statement

import "testing"

func TestParseAmountConsistentDebitMarkersAndConflicts151(t *testing.T) {
	for _, tc := range []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"-25.00 DR", -2500, false},
		{"25.00 DR", -2500, false},
		{"-25.00", -2500, false},
		{"25.00-", -2500, false},
		{"25.00- DR", -2500, false},
		{"(25.00)", -2500, false},
		{"(25.00) DR", -2500, false},
		{"25.00 CR", 2500, false},
		{"+25.00 CR", 2500, false},
		{"-25.00 CR", 0, true},
		{"+25.00 DR", 0, true},
		{"(25.00) CR", 0, true},
	} {
		got, err := ParseAmount(tc.in, 2)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseAmount(%q) = %d, want conflict error", tc.in, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("ParseAmount(%q) = (%d, %v), want (%d, nil)", tc.in, got, err, tc.want)
		}
	}
}
