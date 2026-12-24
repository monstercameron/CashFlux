// SPDX-License-Identifier: MIT

package i18n

// oldReportsKeys holds English copy for the current Reports screens (#548, #549, #552, #553).
// internal/i18n has no Spanish catalog; the new design's Spanish catalog lives in internal/webui/language/texts.
var oldReportsKeys = Catalog{
	"rpta.noRateCurrencies":       "That leaves out amounts in %s, which have no exchange rate.",
	"rpta.beforeNoRateCurrencies": "The comparison period leaves out amounts in %s, which have no exchange rate.",
	"rpta.noRateAddLink":          "Add exchange rate",
	"reports.taxSummaryNoRate":    "Tax summary saved without amounts in %s (no exchange rate).",
	"reports.taxSummaryFailed":    "Could not build the tax summary: %s",
}

func init() {
	for key, text := range oldReportsKeys {
		english[key] = text
	}
}
