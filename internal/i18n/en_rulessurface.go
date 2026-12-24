// SPDX-License-Identifier: MIT

package i18n

// rulesSurfaceKeys holds the English strings for the redesigned /rules
// automation-ledger surface: the hero (auto-filing coverage + figure chips +
// the plain-English takeaway) and the per-rule weight rows. Merged via init so
// this file does not touch en.go.
var rulesSurfaceKeys = Catalog{
	"rules.heroTitle":       "Auto-filing",
	"rules.heroLabel":       "Filed automatically",
	"rules.countWord":       "%d rules",
	"rules.countWordOne":    "1 rule",
	"rules.firstWins":       "first match wins",
	"rules.chipRules":       "Rules",
	"rules.chipCovered":     "Auto-filed",
	"rules.chipShadowed":    "Never fire",
	"rules.chipSuggested":   "Suggestions ready",
	"rls.coverTake":         "In the last 12 months, your rules filed %s of %d transactions on their own.",
	"rls.noneTake":          "No rules yet — add one below and matching transactions will file themselves.",
	"rls.shadowClauseOne":   "1 rule never fires — an earlier rule always matches first.",
	"rls.shadowClauseN":     "%d rules never fire — earlier rules always match first.",
	"rls.suggestClause":     "%d ready-made rules are waiting below.",
	"rules.caughtSub":       "in 12 months",
	"rules.menuAria":        "Rule actions",
	"rules.condLabel":       "Matches when %s",
	"rules.moveUp":          "Move up (runs earlier)",
	"rules.moveDown":        "Move down (runs later)",
	"rls.cond.joiner":       " and ",
	"rls.cond.fieldPayee":   "the payee",
	"rls.cond.fieldDesc":    "the description",
	"rls.cond.textContains": "%s contains \"%s\"",
	"rls.cond.textEquals":   "%s is exactly \"%s\"",
	"rls.cond.amtGt":        "the amount is over %s",
	"rls.cond.amtGte":       "the amount is at least %s",
	"rls.cond.amtLt":        "the amount is under %s",
	"rls.cond.amtLte":       "the amount is at most %s",
	"rls.cond.amtEq":        "the amount is exactly %s",
	"rls.cond.amtNeq":       "the amount is not %s",
	"rls.cond.acctIs":       "the account is %s",
	"rls.cond.acctIsNot":    "the account is not %s",
	"rules.smartTitle":      "Smart+ suggestions",
	"rules.smartHint":       "Let AI read the transactions your rules don't cover and propose new rules. Nothing is sent anywhere until you turn this on and run a scan.",
	"rules.smartToggle":     "Suggest rules with AI",
	"rules.smartScan":       "Scan my transactions",
	"rules.smartRescan":     "Scan again",
	"rules.smartScanning":   "Reading your uncovered transactions…",
	"rules.smartEmpty":      "The scan found no new rules worth suggesting — your rules already cover the recognizable patterns.",
	"rules.smartMeta":       "AI suggestion — you can edit or delete the rules you add like any other.",
}

func init() {
	for k, v := range rulesSurfaceKeys {
		english[k] = v
	}
}
