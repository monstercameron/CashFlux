// SPDX-License-Identifier: MIT

package ui

import "strings"

// FindingSeverity classifies the urgency and semantic color rail of a
// FindingRow across Automations, Insights, Ask notes, and Notifications.
type FindingSeverity string

const (
	// FindingInfo is a quiet informational item.
	FindingInfo FindingSeverity = "info"
	// FindingNudge is a low-pressure optimization or suggestion.
	FindingNudge FindingSeverity = "nudge"
	// FindingWarn highlights something worth reviewing soon.
	FindingWarn FindingSeverity = "warn"
	// FindingAlert highlights an urgent issue that needs action.
	FindingAlert FindingSeverity = "alert"
)

// NormalizeFindingSeverity maps an arbitrary severity string to a canonical
// FindingSeverity, defaulting to FindingInfo for empty or unknown values.
func NormalizeFindingSeverity(raw string) FindingSeverity {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(FindingAlert):
		return FindingAlert
	case string(FindingWarn), "warning":
		return FindingWarn
	case string(FindingNudge):
		return FindingNudge
	default:
		return FindingInfo
	}
}

// FindingSeverityClass returns the CSS modifier class for a FindingSeverity.
func FindingSeverityClass(s FindingSeverity) string {
	return "is-" + string(NormalizeFindingSeverity(string(s)))
}

// FindingAmountClass returns the semantic text-tone class for a finding's
// headline amount.
func FindingAmountClass(s FindingSeverity) string {
	switch NormalizeFindingSeverity(string(s)) {
	case FindingAlert:
		return "is-alert"
	case FindingWarn:
		return "is-warn"
	case FindingNudge:
		return "is-nudge"
	default:
		return "is-info"
	}
}

// ClampHeadingLevel normalizes an HTML heading level for SectionHeader to the
// valid semantic range [2, 4], defaulting to 2.
func ClampHeadingLevel(level int) int {
	if level < 2 || level > 4 {
		return 2
	}
	return level
}
