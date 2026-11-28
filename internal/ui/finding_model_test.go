// SPDX-License-Identifier: MIT

package ui

import "testing"

func TestNormalizeFindingSeverity(t *testing.T) {
	cases := []struct {
		in   string
		want FindingSeverity
		cls  string
	}{
		{"alert", FindingAlert, "is-alert"},
		{"ALERT", FindingAlert, "is-alert"},
		{"warn", FindingWarn, "is-warn"},
		{"warning", FindingWarn, "is-warn"},
		{"nudge", FindingNudge, "is-nudge"},
		{"info", FindingInfo, "is-info"},
		{"", FindingInfo, "is-info"},
		{"unknown", FindingInfo, "is-info"},
	}
	for _, tc := range cases {
		got := NormalizeFindingSeverity(tc.in)
		if got != tc.want {
			t.Errorf("NormalizeFindingSeverity(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if cls := FindingSeverityClass(got); cls != tc.cls {
			t.Errorf("FindingSeverityClass(%q) = %q, want %q", got, cls, tc.cls)
		}
		if amt := FindingAmountClass(got); amt != tc.cls {
			t.Errorf("FindingAmountClass(%q) = %q, want %q", got, amt, tc.cls)
		}
	}
}

func TestClampHeadingLevel(t *testing.T) {
	cases := []struct{ in, want int }{
		{0, 2},
		{1, 2},
		{2, 2},
		{3, 3},
		{4, 4},
		{5, 2},
	}
	for _, tc := range cases {
		if got := ClampHeadingLevel(tc.in); got != tc.want {
			t.Errorf("ClampHeadingLevel(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
