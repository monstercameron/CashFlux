// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"regexp"
	"testing"

	"github.com/monstercameron/CashFlux/internal/webui/language"
)

// dueOn finds the texts that say of a day that something is due on it, as if it were today or ahead.
var dueOn = map[string]*regexp.Regexp{
	"en": regexp.MustCompile(`(?i)\b(is|are) (next: \{amount\}, )?due \{day\}`),
	"es": regexp.MustCompile(`(?i)\bvencen?\b[^.«]*\{day\}`),
}

// neverPassed are the texts that a page only takes for today or a day ahead, with the reason.
var neverPassed = map[string]string{
	"web.accounts.file.until":         "the page says \"ran out\" of the others",
	"web.artifacts.is.until":          "the page has artifacts.is.over",
	"web.artifacts.until":             "the page has artifacts.until.over",
	"web.budgets.alert.bills":         "the last day of the period",
	"web.dashboard.cash.none":         "the last day that Home looks ahead to",
	"web.dashboard.need.taskDue":      "Home has need.taskLate",
	"web.due.debt":                    "design.LateSentence is for the others",
	"web.due.payment":                 "design.LateSentence is for the others",
	"web.planning.cash.daily":         "the next income",
	"web.recurring.answer.enough":     "the last day that Bills looks ahead to",
	"web.recurring.answer.lateEnough": "the last day that Bills looks ahead to",
	"web.recurring.answer.none":       "the last day that Bills looks ahead to",
	"web.recurring.answer.tight":      "the last day that Bills looks ahead to",
	"web.recurring.item.due":          "Bills has item.late",
	"web.reports.tax.lastDue":         "Reports has tax.lastDuePassed",
	"web.todo.answer.next":            "To-do names a late one first, with answer.oldest",
	"web.todo.did.doneNext":           "a series goes on after today",
	"web.todo.record.due":             "To-do has record.late",
}

// Nothing "is due" on a day that is over: "vence el 5 dic." was said of last week. A text with such a day has a second one
// for days that have passed (design.Passed), or stands in the list with the reason why it needs none.
func TestNothingIsDueOnADayThatIsOver(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	all, found := written(t), map[string]bool{}
	has := func(key string) bool {
		_, message := all.Messages[key]
		_, plural := all.Plurals[key]
		return message || plural
	}
	look := func(tongue, key, text string) {
		if !dueOn[tongue].MatchString(text) {
			return
		}
		found[key] = true
		if neverPassed[key] == "" && !has(key+".passed") {
			t.Errorf("%s: %s has no text for a day that has passed: %q", tongue, key, text)
		}
	}
	for key, text := range all.Messages {
		look("en", key, text)
		look("es", key, texts.Messages[key])
	}
	for key, forms := range all.Plurals {
		look("en", key, forms.Other)
		look("es", key, texts.Plurals[key]["other"])
	}
	for key := range neverPassed {
		if !found[key] {
			t.Errorf("%s says no such thing any more and does not have to be in the list", key)
		}
	}
}
