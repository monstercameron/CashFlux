// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, value := range map[string]string{
		"household1.title":               "Household",
		"household1.subtitle":            "Manage household members, default accounts, currency and budgeting style, visible navigation screens, and exchange rates.",
		"household1.heroTitle":           "%d %s · %s base",
		"household1.heroSubtitle":        "Members, base currency, budgeting method, and exchange rates shape balances and reports across CashFlux.",
		"household1.heroSubtitleStale":   "%d exchange %s older than 30 days — refresh below so multi-currency totals stay accurate.",
		"household1.memberSingular":      "member",
		"household1.memberPlural":        "members",
		"household1.rateSingular":        "rate is",
		"household1.ratePlural":          "rates are",
		"household1.manageMembers":       "Manage members →",
		"household1.pipelineMembers":     "People",
		"household1.pipelineMembersVal":  "%d %s",
		"household1.pipelineDefaultAcct": "Default: %s",
		"household1.pipelineDefaultNone": "No default account",
		"household1.pipelineBudget":      "Currency & method",
		"household1.pipelineBudgetVal":   "%s · %s",
		"household1.pipelineScreens":     "Workspace & FX",
		"household1.pipelineScreensVal":  "%d of %d screens",
		"household1.pipelineFXNone":      "No custom FX rates",
		"household1.pipelineFXSub":       "%d custom FX rates",
		"household1.pipelineFXStale":     "%d stale FX rate(s)",
		"household1.peopleCardTitle":     "People & defaults",
		"household1.peopleCardDesc":      "Everyone who shares accounts, budgets, or spending in this household.",
		"household1.currencyCardTitle":   "Currency & budgeting",
		"household1.baseCurrencyDesc":    "Reports, net worth, and cross-currency totals convert into this currency.",
		"household1.methodSimpleShort":   "Simple",
		"household1.methodZeroShort":     "Zero-based",
		"household1.methodEnvelopeShort": "Envelope",
		"household1.methodSimpleDesc":    "Independent monthly limits for each category.",
		"household1.methodZeroDesc":      "Assign every dollar of income — Budgets highlights any unassigned amount.",
		"household1.methodEnvelopeDesc":  "Carry unspent category balances forward into the next period.",
		"household1.screensCardTitle":    "Visible screens",
		"household1.screensShownPill":    "%d / %d shown",
		"household1.fxCardTitle":         "Exchange rates",
		"household1.fxConfiguredPill":    "%d configured",
		"household1.fxStalePill":         "%d stale",
	} {
		english[key] = value
	}
}
