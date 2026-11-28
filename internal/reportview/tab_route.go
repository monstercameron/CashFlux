// SPDX-License-Identifier: MIT

package reportview

import "strings"

// Canonical report tab slugs matching the URL-routed /reports/:tab hub.
const (
	TabSummary = "summary"
	TabFull    = "full"
)

// TabOrder defines the visual left-to-right order of Reports tabs for
// directional TabPanel transitions.
var TabOrder = []string{TabSummary, TabFull}

// TabSpec describes one top-level tab in the Reports hub.
type TabSpec struct {
	Key        string
	LabelKey   string
	CaptionKey string
	TestID     string
}

// Tabs returns the ordered list of Reports hub tabs.
func Tabs() []TabSpec {
	return []TabSpec{
		{
			Key:        TabSummary,
			LabelKey:   "rpta.modeSummary",
			CaptionKey: "reportsRedesign.tabSummaryJob",
			TestID:     "rpta-mode-summary",
		},
		{
			Key:        TabFull,
			LabelKey:   "rpta.modeFull",
			CaptionKey: "reportsRedesign.tabFullJob",
			TestID:     "rpta-mode-full",
		},
	}
}

// NormalizeReportTab maps a raw route param or stored slug onto a canonical
// Reports tab ("summary" or "full"), defaulting unknown values to "summary".
func NormalizeReportTab(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TabFull, "evidence", "annual", "details", "detail":
		return TabFull
	default:
		return TabSummary
	}
}

// ReportTabPath returns the canonical logical route for a Reports tab.
func ReportTabPath(tab string) string {
	return "/reports/" + NormalizeReportTab(tab)
}

// IsReportPath reports whether path belongs to the Reports hub (/reports or
// /reports/:tab).
func IsReportPath(path string) bool {
	p := strings.TrimSpace(path)
	if idx := strings.IndexAny(p, "?#"); idx >= 0 {
		p = p[:idx]
	}
	p = strings.TrimRight(p, "/")
	return p == "/reports" || strings.HasPrefix(p, "/reports/")
}

// ParseReportTabPath parses an explicit /reports/<tab> path and reports whether
// a tab segment was explicitly present in the URL.
func ParseReportTabPath(path string) (string, bool) {
	p := strings.TrimSpace(path)
	if idx := strings.IndexAny(p, "?#"); idx >= 0 {
		p = p[:idx]
	}
	p = strings.TrimRight(p, "/")
	if rest, ok := strings.CutPrefix(p, "/reports/"); ok && rest != "" {
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			rest = rest[:slash]
		}
		return NormalizeReportTab(rest), true
	}
	return TabSummary, false
}

// ReportTabFromPath extracts the canonical tab slug from a logical route path.
func ReportTabFromPath(path string) string {
	tab, _ := ParseReportTabPath(path)
	return tab
}

// TabCaptionKey returns the one-line job caption i18n key for the given tab.
func TabCaptionKey(tab string) string {
	if NormalizeReportTab(tab) == TabFull {
		return "reportsRedesign.tabFullJob"
	}
	return "reportsRedesign.tabSummaryJob"
}
