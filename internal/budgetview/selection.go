// SPDX-License-Identifier: MIT

// Package budgetview contains pure presentation and draft decisions for the
// Budgets screen. Inputs are snapshots; results never mutate those snapshots.
package budgetview

import (
	"fmt"
	"maps"
	"strings"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Translate resolves a catalog key using the caller's active language.
type Translate func(string, ...any) string

// FormatMoney uses the screen's accounting format without browser dependencies.
func FormatMoney(m money.Money) string {
	return money.FormatAccounting(m.Amount, currency.Decimals(m.Currency), currency.Symbol(m.Currency))
}

// BaseCurrency applies the screen's historical empty-currency fallback.
func BaseCurrency(base string) string {
	if base == "" {
		return "USD"
	}
	return base
}

func normalizeTag(tag string) string { return strings.ToLower(strings.TrimSpace(tag)) }

// ToggleSelection copies a checklist before toggling a key. Tag checklists ignore
// blank keys and normalize case and whitespace, just as their seed does.
func ToggleSelection(picked map[string]bool, key string, tag bool) map[string]bool {
	next := make(map[string]bool, len(picked)+1)
	maps.Copy(next, picked)
	if tag {
		key = normalizeTag(key)
		if key == "" {
			return next
		}
	}
	next[key] = !next[key]
	return next
}

// SelectionCount counts enabled, nonempty keys (including stale category keys).
func SelectionCount(picked map[string]bool) int {
	n := 0
	for key, on := range picked {
		if on && key != "" {
			n++
		}
	}
	return n
}

// CategoryOption is one filtered checklist row, with its path and overlap label.
type CategoryOption struct{ ID, Name, AlsoIn string }

// CategoryOptions preserves input order and counts categories hidden by kind
// independently of the search. The first named overlapping budget wins.
func CategoryOptions(cats []domain.Category, budgets []domain.Budget, exclude, query string, saving bool) ([]CategoryOption, int) {
	other := map[string]string{}
	for _, b := range budgets {
		if b.ID == exclude {
			continue
		}
		for _, id := range b.TrackedCategoryIDs() {
			if other[id] == "" {
				other[id] = b.Name
			}
		}
	}
	q := normalizeTag(query)
	hidden := 0
	var shown []CategoryOption
	for _, c := range cats {
		if !saving && c.Kind != domain.KindExpense {
			hidden++
			continue
		}
		label := catname.Label(cats, c)
		if q != "" && !strings.Contains(strings.ToLower(label), q) {
			continue
		}
		shown = append(shown, CategoryOption{ID: c.ID, Name: label, AlsoIn: other[c.ID]})
	}
	return shown, hidden
}

// CountTotalLabel formats picker metadata; a nonpositive count has no label.
func CountTotalLabel(n int, total string) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("%d \u00b7 %s", n, total)
}

// TrackingMetadata contains formatted metadata for the selected period.
type TrackingMetadata struct {
	Categories map[string]string
	TagCount   map[string]int
	TagTotal   map[string]string
}
