// SPDX-License-Identifier: MIT

// Package kerneltext holds in English what the kernel, the alerts and the routines say. Each text has a key such
// as "budgets.problem.name", which is the code that the kernel returns. The pages have their own texts in their
// copy.go, and other languages are in internal/webui/language.
package kerneltext

import (
	"fmt"
	"iter"
	"maps"
)

// texts are English texts by their key. Values go to the places that fmt knows, such as %s and %d.
type texts = map[string]string

var english = together(
	accounts, activity, admin, allocation, artifacts, assistant, budgets, categories, dashboard, debt, device,
	documents, duplicates, events, fixplan, goals, household, investments, kernel, loans, menu, networth,
	notifications, notify, pages, planning, pricecreep, recurring, reports, routines, rules, settings, setup,
	studio, studioFigures(), tasks, todo, transactions, wfpreset, why, workflows,
)

func together(areas ...texts) texts {
	all := texts{}
	for _, area := range areas {
		maps.Copy(all, area)
	}
	return all
}

// Say returns the text of a key with its values, or the key where there is no text.
func Say(key string, values ...any) string {
	text, ok := english[key]
	if !ok {
		text = key
	}
	if len(values) == 0 {
		return text
	}
	return fmt.Sprintf(text, values...)
}

// All returns every key with its text, in no order.
func All() iter.Seq2[string, string] { return maps.All(english) }
