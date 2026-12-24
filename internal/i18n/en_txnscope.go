// SPDX-License-Identifier: MIT

package i18n

// txnScopeKeys holds the strings for the transactions ledger's scope model
// (C574/C575): the one-line statement of what the ledger is showing, the
// "viewing as" member-lens chip, and the clear/close controls that now name
// exactly what they remove. Merged via init so this file never touches en.go.
var txnScopeKeys = Catalog{
	// The scope line above the ledger. It states the size of the view, its
	// denominator, and every scope that produced it, so no visible count is left
	// for the user to reverse-engineer.
	// (The DATE half of the scope is stated by the ledger's own period bar
	// immediately above this line, so it is deliberately not repeated here.)
	"transactions.scopeAll":         "Showing all %s transactions",
	"transactions.scopeAllOne":      "Showing all 1 transaction",
	"transactions.scopeNarrowed":    "Showing %s of %s transactions",
	"transactions.scopeNarrowedOne": "Showing %s of 1 transaction",
	"transactions.scopeNet":         "Net: %s",
	"transactions.scopeLens":        "viewing as %s",
	"transactions.scopeAria":        "What this ledger is showing",
	// Said only when a row could not be folded into the base currency (no exchange
	// rate saved for it). Without this the net silently covered fewer rows than the
	// count printed beside it.
	"transactions.scopeUnconverted": "%d not included (no exchange rate)",
	// C681: transfer legs are money you still own. Summed into a figure labelled
	// "net" they describe moving money as earning or spending it — and filtering
	// to one leg of a pair makes that the only available reading. Stated apart.
	"transactions.scopeMoved": "%s transferred between your accounts",
	// The counterpart is not in THIS VIEW. It may exist outside the filter, so the
	// wording describes the view rather than accusing the data of being broken.
	"transactions.scopeUnpaired":           "%d transfers are missing their other account",
	"transactions.scopeUnpairedOne":        "1 transfer is missing its other account",
	"transactions.transferDirectionLocked": "Transfer direction stays fixed to keep both accounts balanced. To reverse it, remove the transfer link or record a new transfer.",

	// The member lens, shown as its own chip rather than folded in with the page's
	// filters — it comes from the top bar and its ✕ clears the top bar, not a filter.
	"transactions.lensChip":       "Viewing as %s",
	"transactions.lensChipRemove": "Show everyone again",

	// Chips that used to render their raw stored value: the "no category yet"
	// quick filter showed the literal "1", and a custom-field filter showed its
	// value with no hint of which field it belonged to.
	"transactions.chipUncategorized": "No category yet",
	"transactions.chipChargesOnly":   "Fees and interest",
	"transactions.chipCustom":        "%s: %s",

	// One reset, and it counts what it will remove. The toolbar's second "Clear
	// filters" button did exactly the same thing as this and is gone.
	"transactions.clearAllFiltersN": "Clear %s",

	// The review backlog is measured across the whole household; the ledger beside
	// it usually is not. The button says so on hover and to assistive tech.
	"transactions.reviewScopeTitle": "%d transactions need review across your household, including ones hidden by these filters",

	// Classification provenance (C579). The mark is one small word beside a
	// category nobody has confirmed; the sentences behind it say what filed the
	// row, and name the rule when one accounts for it.
	"transactions.autoMark":           "Added automatically",
	"transactions.autoWhyRule":        "Added automatically by your rule matching \"%s\". This category needs review — open the transaction to change it or mark it reviewed.",
	"transactions.autoWhyRuleUnnamed": "Added automatically by one of your rules. This category needs review — open the transaction to change it or mark it reviewed.",
	"transactions.autoWhySource":      "Added from your bill schedule",
	"transactions.autoWhySourceOther": "Added from %s. This category needs review.",
	"transactions.autoWhyUnknown":     "Added automatically. This category needs review.",
	"transactions.confirmCategory":    "Mark reviewed",
	"transactions.confirmedCategory":  "Category reviewed",

	// The one primary entry point and its type-scoped menu (C573). Each label names
	// the KIND of thing being created, and the form it opens is already set that way.
	"transactions.addExpense":  "Expense (money out)",
	"transactions.addIncome":   "Income (money in)",
	"transactions.addTransfer": "Transfer (between your accounts)",
	// The section heading sits over "Import" and had to stop reading as a fourth
	// KIND of transaction: the three items above it are kinds, so a heading of the
	// same weight in the same list gets read as one. It names the different thing
	// this section is — a bulk route in, rather than one entry.
	"transactions.addFromFile":       "Many at once",
	"transactions.showNote":          "Show note",
	"transactions.hideNote":          "Hide note",
	"transactions.calPreviewLabel":   "Transactions on %s",
	"transactions.calPreviewLoading": "Loading this day…",
	"transactions.calPreviewEmpty":   "No transactions on this day.",
	"transactions.calPreviewMore":    "+%d more",
	"txnmark.clearedDetail":          "This charge has cleared your bank. Cleared charges make up the cleared balance.",
	"txnmark.clearedCTA":             "Show cleared charges",
	"txnmark.reviewDetail":           "This charge is waiting for a look. Confirm its category, amount and account before it counts as final.",
	"txnmark.reviewCTA":              "Open review inbox",
	"txnmark.dupCTA":                 "Open duplicates",
	"txnmark.noteDetail":             "This charge has a note.",
	"txnmark.editCTA":                "Edit transaction",
	// The global "+" menu names the same three kinds the page's Add menu does, so a
	// user meets one vocabulary wherever they start (C573).
	"addmenu.expense": "Expense",
	"addmenu.income":  "Income — money coming in",
	// C604: headings that sort eleven creation actions by JOB. Money that moved
	// leads and needs no heading; these two mark where the everyday stops.
	"addmenu.sectionPlan":  "Plan & track",
	"addmenu.sectionSetup": "Set up",

	// The one-hop breadcrumb out of a cross-page correction (C581).
	"returnTo.back":          "Back to %s",
	"returnTo.aria":          "Return to %s",
	"returnTo.note":          "your filters and page are still there",
	"returnTo.dismiss":       "Dismiss this shortcut back",
	"returnTo.labelSearch":   "Transactions, filtered to \"%s\"",
	"returnTo.labelFiltered": "Transactions, with %s applied",
	"returnTo.labelPlain":    "Transactions",

	// Calendar month/year context (C603). Under "All dates" the caption named the
	// ledger's scope and nothing named the month the GRID was drawing, so a wall of
	// day numbers had no month anywhere on screen; and a leading/trailing square was
	// dimmed but otherwise announced as a bare number.
	"transactions.calShowingMonth":  "%s · showing %s",
	"transactions.calDayOtherMonth": "%s — %s, not part of the month shown",
	"transactions.calPicked":        "Showing %s only. Use the date bar above to widen it again.",
	"transactions.calPickedFromAll": "Showing %s only. \"All dates\" in the bar above brings the rest back.",

	// The Status column (C578): the row's state as a word, in a lane of its own.
	"transactions.colStatus":      "Status",
	"transactions.statusReviewed": "Reviewed",
	// C601: a charge can be settled AND unreviewed. The column shows the state that
	// asks for a person; this joins the other one back on for the tooltip.
	"transactions.statusAlso":    "%s · %s",
	"transactions.colStatusHint": "Spells out reconciled / cleared / needs review, so the row's state reads without decoding the ✓ ✓✓ • markers.",
	// C618: "Needs review" claims the row is waiting in the Review inbox. A charge
	// that already HAS a category (filed by a rule, or added without ticking
	// "Mark as reviewed") is not in that queue, so saying it needs review sent
	// people looking for a card that was never there. It is unconfirmed, which is
	// a different thing, and the tooltip says where it actually stands.
	"transactions.statusUnconfirmed":      "Needs review",
	"transactions.statusUnconfirmedTitle": "Needs review — this category was added automatically. Open the transaction to change the category or mark it reviewed.",

	// The pending band above the ledger (C582), collapsed to one fact by default.
	"transactions.upcomingSummary":     "%d scheduled this month, %s still expected",
	"transactions.upcomingShow":        "Show them",
	"transactions.upcomingHide":        "Hide",
	"transactions.upcomingShowAria":    "Show scheduled items: %s",
	"transactions.upcomingHideAria":    "Hide scheduled items: %s",
	"transactions.upcomingSeeSchedule": "See the whole schedule",

	// Shared toolbar controls whose labels were generic enough to be ambiguous
	// once several clear/close controls sat next to each other.
	"action.clearSearch": "Clear search",
	"filters.closePanel": "Close the filter panel — your filters stay applied",
	// C619: search is debounced, so for a moment the rows below still answer the
	// PREVIOUS query. Say so, rather than letting someone act on results their
	// typing has already excluded.
	"filters.searchPending": "Searching…",
	"filters.summaryLead":   "Filtering by",
}

func init() {
	for k, v := range txnScopeKeys {
		english[k] = v
	}
}
