// SPDX-License-Identifier: MIT

package i18n

// xcKeys holds English strings for the cross-concept features XC5 (price-creep
// accept flow) and XC9 (payday pre-flight checklist). Kept in a separate file
// (not en.go) so this change does not touch the concurrent-WIP catalog file.
var xcKeys = Catalog{
	// --- XC9 payday pre-flight ---
	"preflight.title":          "Payday check-in",
	"preflight.subtitle":       "Before your next paycheck on %s, here's what's coming.",
	"preflight.lowPoint":       "Your balance is projected to dip to %s around %s.",
	"preflight.lowPointFloor":  "That's below your %s keep-floor — plan a move.",
	"preflight.lowPointOk":     "That stays above your keep-floor.",
	"preflight.billsHeading":   "Bills due this cycle",
	"preflight.autopay":        "Autopay",
	"preflight.markPlanned":    "Mark planned",
	"preflight.planned":        "Planned",
	"preflight.transfer":       "Move money",
	"preflight.dippingHeading": "Accounts running thin",
	"preflight.dippingItem":    "%s holds %s — below your keep-floor.",
	"preflight.dismiss":        "Dismiss",
	"preflight.empty":          "Nothing needs attention this cycle.",
	"preflight.noRate":         "Amounts in %s are left out here because there is no exchange rate for them. Add one in Settings.",
}

func init() {
	for k, v := range xcKeys {
		english[k] = v
	}
}
