// SPDX-License-Identifier: MIT

package screens

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/smart"
)

// anomalyFlagSubject returns the stable identifier for a spending anomaly's
// category: its category ID when known, falling back to the name only when no
// ID is present.
func anomalyFlagSubject(a insights.Anomaly) string {
	if a.CategoryID != "" {
		return a.CategoryID
	}
	return a.Category
}

// flagVerdictKey returns the per-month judgement key for a subject.
func flagVerdictKey(subject string, now time.Time) string {
	return subject + "|" + now.Format("2006-01")
}

// smartInsightTarget resolves the destination route and optional transaction
// filter for a finding's "Show it" action.
func smartInsightTarget(ins smart.Insight) (route, accountID, text string) {
	route = "/transactions"
	if ins.Page == smart.PageAccounts {
		route = "/accounts"
	}
	if ins.Action == nil || ins.Action.Kind != smart.ActionNavigate || ins.Action.Route == "" {
		return route, "", ""
	}
	route = ins.Action.Route
	switch ins.Action.RelatedType {
	case "account":
		accountID = ins.Action.RelatedID
	case "subscription", "search":
		text = ins.Action.RelatedID
	}
	return route, accountID, text
}

// flagContextKey returns a stable deduplication key for attaching a finding to
// the composer, so two findings with the same title can both be attached.
func flagContextKey(ins smart.Insight, detail string) string {
	if ins.Key != "" {
		return ins.Key
	}
	return ins.Feature + "|" + ins.Title + "|" + detail
}

// speechLangTag converts the active app language to a BCP-47 tag suitable for
// Web Speech API recognition.
func speechLangTag(lang i18n.Lang) string {
	code := strings.TrimSpace(string(lang))
	if code == "" {
		return "en-US"
	}
	if strings.Contains(code, "-") {
		return code
	}
	switch strings.ToLower(code) {
	case "en":
		return "en-US"
	case "es":
		return "es-ES"
	case "fr":
		return "fr-FR"
	case "de":
		return "de-DE"
	case "pt":
		return "pt-BR"
	case "it":
		return "it-IT"
	case "nl":
		return "nl-NL"
	case "ja":
		return "ja-JP"
	case "ko":
		return "ko-KR"
	case "zh":
		return "zh-CN"
	default:
		return code
	}
}
