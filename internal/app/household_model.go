// SPDX-License-Identifier: MIT

package app

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
)

// householdTabSummary holds the derived presentation state for the Household
// settings tab's StatusHero and Pipeline.
type householdTabSummary struct {
	BaseCode       string
	BaseName       string
	MethodKey      string
	MethodDescKey  string
	MemberCount    int
	VisibleScreens int
	TotalScreens   int
	HiddenScreens  int
	FXConfigured   int
	FXTotal        int
	FXStale        int
	HasStaleFX     bool
	HeroTone       string // "warn" | "accent" | "neutral"
}

// householdBudgetMethodKey returns the short i18n key for a budgeting method.
func householdBudgetMethodKey(m budgeting.Methodology) string {
	switch m {
	case budgeting.MethodZeroBased:
		return "household1.methodZeroShort"
	case budgeting.MethodEnvelope:
		return "household1.methodEnvelopeShort"
	default:
		return "household1.methodSimpleShort"
	}
}

// householdBudgetMethodDescKey returns the plain-English description key for a
// budgeting methodology.
func householdBudgetMethodDescKey(m budgeting.Methodology) string {
	switch m {
	case budgeting.MethodZeroBased:
		return "household1.methodZeroDesc"
	case budgeting.MethodEnvelope:
		return "household1.methodEnvelopeDesc"
	default:
		return "household1.methodSimpleDesc"
	}
}

// householdCurrencyName returns the full currency display name for code, or the
// normalized code itself when unrecognized.
func householdCurrencyName(code string) string {
	norm := strings.ToUpper(strings.TrimSpace(code))
	if norm == "" {
		norm = "USD"
	}
	if c, ok := currency.Lookup(norm); ok && strings.TrimSpace(c.Name) != "" {
		return c.Name
	}
	return norm
}

// buildHouseholdTabSummary computes the derived Household tab summary metrics
// and hero tone from raw counts and settings.
func buildHouseholdTabSummary(memberCount, visibleScreens, totalScreens, fxConfigured, fxTotal, fxStale int, base string, method budgeting.Methodology) householdTabSummary {
	normBase := strings.ToUpper(strings.TrimSpace(base))
	if normBase == "" {
		normBase = "USD"
	}
	if memberCount < 0 {
		memberCount = 0
	}
	if totalScreens < 0 {
		totalScreens = 0
	}
	if visibleScreens < 0 {
		visibleScreens = 0
	}
	if visibleScreens > totalScreens && totalScreens > 0 {
		visibleScreens = totalScreens
	}
	hidden := totalScreens - visibleScreens
	if hidden < 0 {
		hidden = 0
	}
	if fxConfigured < 0 {
		fxConfigured = 0
	}
	if fxTotal < 0 {
		fxTotal = 0
	}
	if fxStale < 0 {
		fxStale = 0
	}

	tone := "neutral"
	switch {
	case fxStale > 0:
		tone = "warn"
	case memberCount > 0:
		tone = "accent"
	}

	return householdTabSummary{
		BaseCode:       normBase,
		BaseName:       householdCurrencyName(normBase),
		MethodKey:      householdBudgetMethodKey(method),
		MethodDescKey:  householdBudgetMethodDescKey(method),
		MemberCount:    memberCount,
		VisibleScreens: visibleScreens,
		TotalScreens:   totalScreens,
		HiddenScreens:  hidden,
		FXConfigured:   fxConfigured,
		FXTotal:        fxTotal,
		FXStale:        fxStale,
		HasStaleFX:     fxStale > 0,
		HeroTone:       tone,
	}
}
