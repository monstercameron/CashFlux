// SPDX-License-Identifier: MIT

package i18n

import "testing"

func TestReportsRedesignCatalogComplete(t *testing.T) {
	keys := []string{
		"reportsRedesign.tabListAria",
		"reportsRedesign.tabSummaryJob",
		"reportsRedesign.tabFullJob",
		"reportsRedesign.trendsSub",
		"reportsRedesign.provTip",
		"reportsRedesign.summaryAction",
		"reportsRedesign.rhythmHead",
		"reportsRedesign.rhythmSeason",
		"reportsRedesign.rhythmCadence",
		"reportsRedesign.creditChartTitle",
		"reportsRedesign.creditChartNote",
		"reportsRedesign.cashChartNote",
		"reportsRedesign.srChartNote",
		"reportsRedesign.nwChartNote",
		"reportsRedesign.catsHead",
		"reportsRedesign.strengthsHead",
		"reportsRedesign.winsHead",
	}
	for _, k := range keys {
		if got := english[k]; got == "" {
			t.Errorf("missing English i18n key %q", k)
		}
	}
}
