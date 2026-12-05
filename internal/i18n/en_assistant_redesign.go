// SPDX-License-Identifier: MIT

package i18n

// assistantRedesignKeys holds English strings for the redesigned /assistant
// hub (Ask, Insights, Automations) built on shared StatusHero, Pipeline,
// Stepper, SectionHeader, FindingRow, Disclosure, and SettingRow components.
var assistantRedesignKeys = Catalog{
	// ── Automations hero & pipeline ──────────────────────────────────────────
	"auto.heroTitleFindings":  "%d items need a look",
	"auto.heroTitleQuiet":     "Everything looks quiet",
	"auto.heroTitleOff":       "Automations are paused",
	"auto.heroPillActive":     "%d watching",
	"auto.heroPillOff":        "All off",
	"auto.heroPillAIBilled":   "%d AI",
	"auto.heroPillFreeOnly":   "Free · $0",
	"auto.heroActionManage":   "Manage rules",
	"auto.pipelineAria":       "Automations posture",
	"auto.pipelineWatching":   "Watching",
	"auto.pipelineWatchingV":  "%d rules",
	"auto.pipelineWatchingD":  "Density: %s",
	"auto.pipelineFindings":   "Needs you",
	"auto.pipelineFindingsV":  "%d open",
	"auto.pipelineFindingsD":  "%d watching quietly",
	"auto.pipelineSpend":      "AI spend",
	"auto.pipelineSpendNone":  "None yet",
	"auto.pipelineSpendSub":   "This month",
	"auto.findingsSub":        "Automatic checks that noticed something worth reviewing.",
	"auto.manageTitle":        "Manage automations",
	"auto.densityRowTitle":    "Where hints appear",
	"auto.densityRowDesc":     "Choose how often automatic hints surface across your screens.",
	"auto.bulkRowTitle":       "Quick setup",
	"auto.bulkRowDesc":        "Turn on every free on-device check, enable everything, or pause all rules.",
	"auto.digestSub":          "A scheduled summary of your top findings posted to Notifications.",
	"auto.aiSpendTitle":       "AI usage this month",
	"auto.aiSpendSub":         "Tracks billed AI automation calls and your optional monthly ceiling.",

	// ── Insights hero, pipeline & stepper ────────────────────────────────────
	"insights1.pipelineAria":     "Spending period overview",
	"insights1.pipelinePrior":    "Prior period",
	"insights1.pipelineMerchant": "Top merchant",
	"insights1.pipelineMerchant0": "None yet",
	"insights1.pipelineFlagged":  "Flagged activity",
	"insights1.pipelineFlagged0": "All clear",
	"insights1.pipelineFlaggedN": "%d items",
	"insights1.stepperAria":      "Monthly review steps",
	"insights1.stepShortRecap":   "Recap",
	"insights1.stepShortFindings": "Findings",
	"insights1.stepShortBudgets": "Budgets",
	"insights1.stepShortGoals":   "Goals",
	"insights1.stepShortClose":   "Wrap up",
	"insights1.flaggedSub":       "Possible duplicates, unusual charges, and missed bills.",
	"insights1.highlightsSub":    "Categories that shifted meaningfully versus your recent average.",
	"insights1.nextSub":          "Highest-impact actions ranked by urgency and dollar effect.",
	"insights1.habitsSub":        "Recurring spending patterns detected across your ledger.",
	"insights1.trendSub":         "Total monthly spending across the last six complete months.",
	"insights1.merchantsSub":     "Where the most money went over the trailing 90 days.",
	"insights1.pinnedSub":        "Saved answers you pinned from Ask for quick reference.",
	"insights1.periodShortMonth": "This month",
	"insights1.periodShortLast":  "Last month",
	"insights1.periodShort3M":    "3M",
	"insights1.periodShort12M":   "12M",
	"insights1.showMore":         "Show %d more",
	"insights1.showLess":         "Show less",

	// ── Ask header, settings card & drawer ───────────────────────────────────
	"ask1.modePillLive":      "Live agent",
	"ask1.modePillLocal":     "On-device",
	"ask1.settingsTitle":     "Chat settings",
	"ask1.settingsSub":       "Applies to the next message you send in this conversation.",
	"ask1.rowModelTitle":     "Model",
	"ask1.rowModelDesc":      "Choose which AI model answers your questions.",
	"ask1.rowThinkTitle":     "Thinking depth",
	"ask1.rowThinkDesc":      "Higher effort takes longer but helps with multi-step math.",
	"ask1.rowCapTitle":       "Conversation token cap",
	"ask1.rowCapDesc":        "Optional ceiling to keep long chats predictable.",
	"ask1.rowPrivacyTitle":   "Data sharing level",
	"ask1.rowPrivacyDesc":    "Toggle between full ledger detail and aggregates only.",
	"ask1.rowPromptTitle":    "System instructions",
	"ask1.rowPromptDesc":     "Customize the agent's tone and preferences.",
	"ask1.keyCalloutTitle":   "Running on-device answers",
	"ask1.heroSubLive":        "Connected to %s — reads your live household figures and asks before making changes.",
	"ask1.heroSubRejected":    "The configured AI key for %s was rejected. Update it in AI settings to restore Ask.",
	"ask1.modePillRejected":   "Key rejected",
	"ask1.modePillVerified":   "Verified",
	"ask1.openAISettings":     "Open AI settings",
	"ask1.heroSubLocal":       "Answering from your local figures on this device — connect AI in Settings for full agent actions.",
	"ask1.notesCount":        "Notes & chats (%d)",
	"ask1.drawerTitle":       "Notes & chats",
	"ask1.drawerAria":        "Notes and saved conversations",
}

func init() {
	for k, v := range assistantRedesignKeys {
		english[k] = v
	}
}
