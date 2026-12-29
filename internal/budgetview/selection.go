// SPDX-License-Identifier: MIT

// Package budgetview contains pure presentation and draft decisions for the
// Budgets screen. Inputs are snapshots; results never mutate those snapshots.
package budgetview

import (
	"maps"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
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

// TrackingMetadata contains formatted metadata for the selected period.
type TrackingMetadata struct {
	Categories map[string]string
	TagCount   map[string]int
	TagTotal   map[string]string
}
