// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, value := range (Catalog{
		// #620 — unreadable lines preserved in review, running balance check.
		"impc.unreadableLine":   "Line %d could not be read (%s): %s",
		"impc.unreadableDay":    "unreadable date",
		"impc.unreadableAmount": "unreadable amount",
		"impc.unreadableText":   "missing description",
		"impc.unreadableShort":  "incomplete line",
		"impc.unreadableOther":  "invalid format",

		"importux.runningBalanceOk":    "Running balance adds up across all %d lines.",
		"importux.runningBalanceBreak": "Running balance does not add up at row %d — a transaction may be missing or out of order.",
		"importux.runningBalanceGap":   "Running balance does not add up at row %d (off by %s) — a transaction may be missing or out of order.",

		// #618 — credit-card positive-purchase sign prompt and format control.
		"impc.signDirection":        "Purchases are written as",
		"impc.signMinus":            "Negative (e.g. -45.99)",
		"impc.signPlus":             "Positive (flip all signs)",
		"impc.signQuestion":         "Are these purchases? This credit card file lists positive amounts (for example %s). If they are charges, flip all signs so they count as spending instead of income.",
		"impc.signFlipAction":       "Flip all signs",
		"impc.signKeepAction":       "Keep as shown",

		// #617 — receipt duplicate / bank-line match confirmation.
		"documents.receiptDupConfirm":   "This receipt looks like a payment already imported (%s). Import it again as a separate transaction?",
		"documents.receiptMatchConfirm": "This receipt matches %d existing payment(s) in your ledger. Cancel to attach it to the matching payment, or confirm to create a separate transaction.",
		"documents.receiptMatchRow":     "Matches scanned receipt (%s) — excluded to avoid counting it twice. Remove the receipt or choose Book separately if this is a different purchase.",
		"documents.bookSeparately":      "Book separately",
	}) {
		english[key] = value
	}
}
