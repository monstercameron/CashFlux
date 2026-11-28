// SPDX-License-Identifier: MIT

package reportview

import "testing"

func TestNormalizeReportTab(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", TabSummary},
		{"summary", TabSummary},
		{"SUMMARY", TabSummary},
		{"full", TabFull},
		{" FULL ", TabFull},
		{"evidence", TabFull},
		{"annual", TabFull},
		{"unknown", TabSummary},
	}
	for _, tc := range cases {
		if got := NormalizeReportTab(tc.in); got != tc.want {
			t.Errorf("NormalizeReportTab(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestReportTabPaths(t *testing.T) {
	if got := ReportTabPath("summary"); got != "/reports/summary" {
		t.Errorf("ReportTabPath(summary) = %q", got)
	}
	if got := ReportTabPath("full"); got != "/reports/full" {
		t.Errorf("ReportTabPath(full) = %q", got)
	}
	if got := ReportTabPath("bogus"); got != "/reports/summary" {
		t.Errorf("ReportTabPath(bogus) = %q", got)
	}

	pathCases := []struct {
		path   string
		isRpt  bool
		tab    string
	}{
		{"/reports", true, TabSummary},
		{"/reports/", true, TabSummary},
		{"/reports/summary", true, TabSummary},
		{"/reports/full", true, TabFull},
		{"/reports/full#rpta-04", true, TabFull},
		{"/reports/full?x=1", true, TabFull},
		{"/reports/other", true, TabSummary},
		{"/todo", false, TabSummary},
		{"/reports-other", false, TabSummary},
	}
	for _, tc := range pathCases {
		if got := IsReportPath(tc.path); got != tc.isRpt {
			t.Errorf("IsReportPath(%q) = %v, want %v", tc.path, got, tc.isRpt)
		}
		if got := ReportTabFromPath(tc.path); got != tc.tab {
			t.Errorf("ReportTabFromPath(%q) = %q, want %q", tc.path, got, tc.tab)
		}
	}
	if tab, ok := ParseReportTabPath("/reports"); ok || tab != TabSummary {
		t.Errorf("ParseReportTabPath(/reports) = (%q, %v), want (%q, false)", tab, ok, TabSummary)
	}
	if tab, ok := ParseReportTabPath("/reports/full"); !ok || tab != TabFull {
		t.Errorf("ParseReportTabPath(/reports/full) = (%q, %v), want (%q, true)", tab, ok, TabFull)
	}
	if tab, ok := ParseReportTabPath("/reports/summary"); !ok || tab != TabSummary {
		t.Errorf("ParseReportTabPath(/reports/summary) = (%q, %v), want (%q, true)", tab, ok, TabSummary)
	}
}

func TestTabsMetadata(t *testing.T) {
	tabs := Tabs()
	if len(tabs) != 2 {
		t.Fatalf("len(Tabs()) = %d, want 2", len(tabs))
	}
	if tabs[0].Key != TabSummary || tabs[0].TestID != "rpta-mode-summary" {
		t.Errorf("tab[0] = %+v", tabs[0])
	}
	if tabs[1].Key != TabFull || tabs[1].TestID != "rpta-mode-full" {
		t.Errorf("tab[1] = %+v", tabs[1])
	}
	if TabCaptionKey(TabSummary) == TabCaptionKey(TabFull) {
		t.Error("Summary and Full tabs should have distinct job captions")
	}
}
