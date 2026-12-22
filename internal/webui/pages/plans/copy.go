// SPDX-License-Identifier: MIT

package plans

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the page. Every line is a promise: add one only together with the code that
// keeps it. Cloud has no way to subscribe, no trial and no line about backups or AI until #636 to
// #640 are settled.
var Copy = i18n.Catalog{Messages: map[string]string{
	"web.plans.title":  "Plans",
	"web.plans.answer": "CashFlux costs {price} on this device, forever. Cloud, an optional add-on, is not available yet.",

	"web.plans.free":          "Free, always",
	"web.plans.free.tagline":  "Everything on this device, forever.",
	"web.plans.free.price":    "{price} forever",
	"web.plans.free.includes": "What Free includes",
	"web.plans.free.budgets":  "Full budgeting, goals, and reports",
	"web.plans.free.planning": "Planning, debt payoff, and insights",
	"web.plans.free.ai":       "AI with your own OpenAI key",
	"web.plans.free.account":  "No account required, no expiry",

	"web.plans.cloud":            "Cloud, optional add-on",
	"web.plans.cloud.closed":     "Cloud is not available yet.",
	"web.plans.cloud.year":       "{price}/year",
	"web.plans.cloud.month":      "or {price}/month, billed monthly",
	"web.plans.cloud.includes":   "What Cloud includes",
	"web.plans.cloud.everything": "Everything in Free",
	"web.plans.cloud.sync":       "Multi-device sync (encrypted)",

	"web.plans.local":    "The app stays free and local.",
	"web.plans.selfHost": "Prefer to self-host? Run your own CashFlux server: same app, your data, no lock-in.",
	"web.plans.settings": "Cloud settings",
}}
