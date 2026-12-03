// SPDX-License-Identifier: MIT

//go:build js && wasm

package styles

// registerNotifTriage adds the small polish the 2026-07-19 triage-queue pass
// needs on the Notifications and Smart surfaces. The three-way triage tabs
// themselves reuse the shared .nhx-toggle chrome (registered by
// registerNotifyHistorySurface); this file only adds the Smart findings-feed
// segment spacing and a calm treatment for an empty "Needs you" bucket, all on
// theme tokens so light and dark both read correctly.
func registerNotifTriage() {
	// Smart findings triage bar: combine the Needs-you / Watching switch with
	// search and filter selects in one compact, responsive horizontal toolbar so
	// the first finding sits high above the fold.
	rule(".smart-triage-bar",
		prop("display", "flex"),
		prop("flex-wrap", "wrap"),
		prop("align-items", "center"),
		prop("gap", "var(--space-2) var(--space-3)"),
		prop("margin-bottom", "var(--space-4)"),
	)
	rule(".smart-triage-bar .filter-strip-controls",
		prop("flex", "1 1 26rem"),
		prop("min-width", "0"),
	)
	rule(".smart-triage-bar .filter-strip-controls .field",
		prop("flex", "1 1 9rem"),
		prop("min-width", "7.5rem"),
		prop("width", "auto"),
	)
	rule(".smart-triage-bar .fctrl-select",
		prop("flex", "0 0 auto"),
	)
	// Fallback margin when [data-testid="smart-triage-view"] is rendered standalone.
	rule("[data-testid=\"smart-triage-view\"]",
		prop("flex", "0 0 auto"),
	)

	// A calm, centered empty state — an empty "Needs you" queue is a win, so it
	// reads as a quiet all-clear rather than a terse error line.
	rule("[data-testid=\"smart-triage-empty\"]",
		prop("padding", "var(--space-5) var(--space-2)"),
		prop("text-align", "center"),
		prop("color", "var(--text-dim)"),
	)
	rule(".notif-list .empty",
		prop("padding", "var(--space-5) var(--space-2)"),
		prop("text-align", "center"),
		prop("color", "var(--text-dim)"),
	)
}
