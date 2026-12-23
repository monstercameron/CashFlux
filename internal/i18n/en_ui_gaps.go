// SPDX-License-Identifier: MIT

package i18n

var uiGapKeys = Catalog{
	"help.whatsNewHealth":        "Financial-health score — a 0–100 read of your overall position with next steps.",
	"help.whatsNewDatesContrast": "Friendlier dates everywhere, and clearer light-mode contrast.",
	"help.whatsNewPWA":           "Installable app (PWA) with an on-brand icon and offline support.",
	"help.whatsNewPrivacy":       "A privacy line in the sidebar — your data stays on this device by default.",
	"ui.trendChart":              "Trend chart",
	"ui.showLess":                "Show less",
	"ui.showMoreCount":           "Show %d more",
	"ui.moreActions":             "More actions",
	"ui.removeNamed":             "Remove %s",
}

func init() {
	for k, v := range uiGapKeys {
		english[k] = v
	}
}
