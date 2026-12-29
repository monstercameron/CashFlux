// SPDX-License-Identifier: MIT

package wordcheck_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/webui/language"
	"github.com/monstercameron/CashFlux/internal/webui/pages/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/pages/categories"
	"github.com/monstercameron/CashFlux/internal/webui/pages/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

// TestSetAsideWordingIsConsistent ensures Budgets, Categories, Transactions, and Home (Dashboard)
// consistently use "set aside" in English and "apartado/apartados" in Spanish for set-aside money.
func TestSetAsideWordingIsConsistent(t *testing.T) {
	for name, cat := range map[string]i18n.Catalog{
		"budgets":      budgets.Copy,
		"categories":   categories.Copy,
		"transactions": transactions.Copy,
		"dashboard":    dashboard.Copy,
	} {
		for key, text := range cat.Messages {
			if strings.Contains(strings.ToLower(text), "put aside") {
				t.Errorf("%s %s says %q (use 'set aside')", name, key, text)
			}
		}
		for key, forms := range cat.Plurals {
			for _, text := range []string{forms.One, forms.Other} {
				if strings.Contains(strings.ToLower(text), "put aside") {
					t.Errorf("%s %s says %q (use 'set aside')", name, key, text)
				}
			}
		}
	}

	es, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"web.budgets.", "web.categories.", "web.transactions.", "web.dashboard."} {
		for key, text := range es.Messages {
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			// "web.dashboard.sum.keep" translates "kept as asked" (reserved), not set-aside money.
			if key == "web.dashboard.sum.keep" {
				continue
			}
			if strings.Contains(strings.ToLower(text), "reservad") {
				t.Errorf("es %s says %q (use 'apartado/apartados')", key, text)
			}
		}
	}
}
