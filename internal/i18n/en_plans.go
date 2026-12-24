// SPDX-License-Identifier: MIT

package i18n

// plansKeys holds the English strings for the Plans comparison screen (R31-plans).
// Added via init to avoid touching the user-WIP en.go file.
var plansKeys = Catalog{
	"plans.pageTitle":               "Plans",
	"plans.pageSub":                 "Simple, honest pricing.",
	"plans.freeTitle":               "Free — always",
	"plans.freeTagline":             "Everything on this device, forever.",
	"plans.freeFeature1":            "Full budgeting, goals, and reports",
	"plans.freeFeature2":            "Planning, debt payoff, and insights",
	"plans.freeFeature3":            "AI with your own OpenAI key",
	"plans.freeFeature4":            "No account required · no expiry",
	"plans.freePrice":               "$0 / forever",
	"plans.cloudTitle":              "Cloud — optional add-on",
	"plans.cloudTagline":            "Sync across devices.",
	"plans.cloudFeature1":           "Everything in Free",
	"plans.cloudFeature2":           "Multi-device sync (records and files encrypted)",
	"plans.cloudTrialDays":          "%d-day free trial. Cancel anytime.",
	"plans.priceAnnual":             "%s/year",
	"plans.priceMonthly":            "%s/month",
	"settings.cloudTrialNoteDays":   "%d-day trial. Annual is the default plan.",
	"cloud.upgradeBoundaryTrial":    "Everything you use today is free and stays on your device. Cloud is an optional add-on — free for %d days, then %s. Cancel anytime.",
	"cloud.upgradeBoundaryTrialOne": "Everything you use today is free and stays on your device. Cloud is an optional add-on — free for 1 day, then %s. Cancel anytime.",
	"cloud.upgradeBoundaryNoTrial":  "Everything you use today is free and stays on your device. Cloud is an optional add-on — %s. Cancel anytime.",
	"plans.cloudTrust":              "Cancel or export anytime · records and files are encrypted before upload · the app stays free and local.",
	"plans.startTrial":              "Start free trial",
	"plans.manageSub":               "Manage subscription",
	"plans.learnCloud":              "Set up Cloud sync",
	"plans.currentPlan":             "Free · on this device",
	"plans.currentCloud":            "Cloud · your plan",
	"plans.backToPlans":             "View plans →",
	// Stands where the price would be, until the server says that checkout is possible.
	"cloud.notOpen":     "CashFlux Cloud is not open for subscriptions yet.",
	"cloud.bannerEnded": "Cloud subscription ended — back to free local mode. Your data is safe.",
	"plans.orSelfHost":  "Prefer to self-host? Run your own CashFlux server — same app, your data, no lock-in. See Settings → Cloud.",
}

func init() {
	for k, v := range plansKeys {
		english[k] = v
	}
}
