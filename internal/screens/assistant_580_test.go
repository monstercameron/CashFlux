// SPDX-License-Identifier: MIT

package screens

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/smart"
)

func TestAnomalyFlagSubject(t *testing.T) {
	if got := anomalyFlagSubject(insights.Anomaly{CategoryID: "food", Category: "Groceries"}); got != "food" {
		t.Errorf("got %q, want food", got)
	}
	if got := anomalyFlagSubject(insights.Anomaly{Category: "Groceries"}); got != "Groceries" {
		t.Errorf("got %q, want Groceries", got)
	}
}

func TestSmartInsightTarget(t *testing.T) {
	route, acct, text := smartInsightTarget(smart.Insight{
		Page:   smart.PageAccounts,
		Action: &smart.Action{Kind: smart.ActionNavigate, Route: "/transactions", RelatedType: "account", RelatedID: "chk-1"},
	})
	if route != "/transactions" || acct != "chk-1" || text != "" {
		t.Errorf("account target = (%q, %q, %q)", route, acct, text)
	}

	route, acct, text = smartInsightTarget(smart.Insight{
		Page:   smart.PageTransactions,
		Action: &smart.Action{Kind: smart.ActionNavigate, Route: "/transactions", RelatedType: "subscription", RelatedID: "Netflix"},
	})
	if route != "/transactions" || acct != "" || text != "Netflix" {
		t.Errorf("subscription target = (%q, %q, %q)", route, acct, text)
	}

	route, acct, text = smartInsightTarget(smart.Insight{
		Page:   smart.PageTransactions,
		Action: &smart.Action{Kind: smart.ActionNavigate, Route: "/transactions", RelatedType: "search", RelatedID: "Coffee Shop"},
	})
	if route != "/transactions" || acct != "" || text != "Coffee Shop" {
		t.Errorf("search target = (%q, %q, %q)", route, acct, text)
	}

	route, acct, text = smartInsightTarget(smart.Insight{Page: smart.PageAccounts})
	if route != "/accounts" || acct != "" || text != "" {
		t.Errorf("fallback target = (%q, %q, %q)", route, acct, text)
	}
}

func TestFlagContextKeyAllowsSameTitleFindings(t *testing.T) {
	a := smart.Insight{Feature: "SMART-T2", Key: "SMART-T2:2026-12-01:coffee:500", Title: "Possible duplicate of Coffee"}
	b := smart.Insight{Feature: "SMART-T2", Key: "SMART-T2:2026-12-10:coffee:500", Title: "Possible duplicate of Coffee"}
	if flagContextKey(a, "detail A") == flagContextKey(b, "detail B") {
		t.Error("distinct findings with the same title must have different context keys")
	}
	c := smart.Insight{Feature: "SMART-T2", Title: "Possible duplicate"}
	d := smart.Insight{Feature: "SMART-T2", Title: "Possible duplicate"}
	if flagContextKey(c, "first charge") == flagContextKey(d, "second charge") {
		t.Error("keyless findings with different details must have different context keys")
	}
}

func TestSpeechLangTag(t *testing.T) {
	cases := map[i18n.Lang]string{
		"":      "en-US",
		"en":    "en-US",
		"es":    "es-ES",
		"fr":    "fr-FR",
		"de":    "de-DE",
		"pt-PT": "pt-PT",
		"sv":    "sv",
	}
	for in, want := range cases {
		if got := speechLangTag(in); got != want {
			t.Errorf("speechLangTag(%q) = %q, want %q", in, got, want)
		}
	}
}
