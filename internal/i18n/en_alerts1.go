// SPDX-License-Identifier: MIT

package i18n

func init() {
	for key, value := range map[string]string{
		"alerts1.title":                 "Alerts & reminders",
		"alerts1.subtitle":              "Choose which household money events CashFlux watches for, how you hear about them, and when balances count as stale.",
		"alerts1.heroActiveTitle":       "Alerts active in-app and in browser",
		"alerts1.heroActiveSubtitle":    "%d of %d alert rules are watching your household, with browser pop-ups enabled.",
		"alerts1.heroInAppTitle":        "Alerts active in-app",
		"alerts1.heroInAppSubtitle":     "%d of %d alert rules are watching your household. Turn on browser notifications below for desktop pop-ups.",
		"alerts1.heroMutedTitle":        "All alert rules are paused",
		"alerts1.heroMutedSubtitle":     "No alerts will fire until you turn at least one rule back on below.",
		"alerts1.heroBrowserPill":       "In-app + browser",
		"alerts1.heroInAppPill":         "In-app only",
		"alerts1.heroMutedPill":         "Paused",
		"alerts1.activeRulesPill":       "%d/%d active",
		"alerts1.pipelineRules":         "Rules",
		"alerts1.pipelineRulesVal":      "%d of %d on",
		"alerts1.pipelineRulesSub":      "Watching household activity",
		"alerts1.pipelineRulesMutedSub": "All rules paused",
		"alerts1.pipelineDelivery":      "Delivery",
		"alerts1.pipelineBrowserVal":    "In-app + browser",
		"alerts1.pipelineBrowserSub":    "Desktop pop-ups enabled",
		"alerts1.pipelineInAppVal":      "In-app feed",
		"alerts1.pipelineInAppSub":      "Browser pop-ups off",
		"alerts1.pipelineSchedule":      "Schedule",
		"alerts1.pipelineQuietOff":      "Quiet hours off",
		"alerts1.pipelineQuietSub":      "Digest: %s",
		"alerts1.deliveryCardTitle":     "Delivery & schedule",
		"alerts1.browserDesc":           "Show desktop pop-ups when new alerts land outside quiet hours.",
		"alerts1.digestDesc":            "How often CashFlux summarizes your spending in the notification feed.",
		"alerts1.freshnessCardTitle":    "Balance freshness windows",
		"alerts1.freshnessDaysUnit":     "days",
		"alerts1.freshnessZeroNote":     "Set any account type to 0 days to never flag its balances as stale.",
		"alerts1.rulesCardTitle":        "Alert rules",
		"alerts1.rulesCardSubtitle":     "Toggle individual events, tune thresholds, route ownership to a household member, or test what matches today.",
		"alerts1.ruleMutedTag":          "Off",
		"alerts1.limitInvalid":          "Enter a number using your currency's decimals.",
		"alerts1.limitZero":             "Use the switch to turn this alert off instead of entering 0.",
		"alerts1.limitSaved":            "Alert limit saved.",
		"alerts1.limitDoubt":            "Saved as %s. Was this meant to be %s? Save the right amount to confirm.",
	} {
		english[key] = value
	}
}
