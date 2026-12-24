// SPDX-License-Identifier: MIT

package i18n

var goalsFixesKeys = Catalog{
	"goalsFixes.roundupsNeedsGoal":     "Needs a goal",
	"goalsFixes.invalidMoneyGoal":      "Choose an active savings or debt goal to receive money.",
	"goalsFixes.checkedInThisPeriod":   "Checked in",
	"goalsFixes.checkInAlreadyPeriod":  "You already checked in for this period.",
	"goalsFixes.waterfallBodyRange":    "%s received across %d income entries (%s – %s).",
	"goalsFixes.skippedTitle":          "Not included in this payday plan",
	"goalsFixes.skipNoLinked":          "%s — no linked account yet. Edit the goal to pick a checking or savings account.",
	"goalsFixes.skipLiability":         "%s — linked to %s (a loan or credit account). Link a checking or savings account to reserve payday money.",
	"goalsFixes.skipNoFree":            "%s — %s has no free balance left to earmark.",
	"goalsFixes.skipNoQuota":           "%s — no monthly contribution or target date set.",
	// %s = the goal, then the code of a currency.
	"goalsFixes.skipNoRate":            "%s — there is no exchange rate for %s. Add one in Settings.",
	// %s = the codes of currencies.
	"goalsFixes.incomeNoRate":          "Income in %s is not counted here, because it has no exchange rate. Add one in Settings.",
	"goalsFixes.contribLedgerHint":     "Books a transfer from %s to %s and sets the money aside there. It does not count as spending.",
	"goalsFixes.requiredPaceFmt":       "%s (needed for deadline — no plan set)",
	"goalsFixes.allocTotalUnappliedHint": "You entered %s, while the accounts below total %s. Click Split evenly or Split proportionally to apply it.",
	"goalsFixes.allocTotalUnappliedErr":  "Apply your edited total (%s) with Split evenly or Split proportionally before saving, or adjust the account amounts (currently %s).",
}

func init() {
	for k, v := range goalsFixesKeys {
		english[k] = v
	}
}
