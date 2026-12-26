// SPDX-License-Identifier: MIT

package investments

import "testing"

func TestIsMarketReturnCategorySpanishAndAccents(t *testing.T) {
	yes := []string{
		"Ganancia de inversión",
		"ganancia de inversion",
		"Ganancias de inversión",
		"Ganancia de capital",
		"Ganancias de capital",
		"Pérdida de inversión",
		"perdida de inversion",
		"Pérdida de capital",
		"Pérdidas de capital",
		"Dividendo",
		"Dividendos",
		"Intereses",
		"Capital gains",
	}
	for _, name := range yes {
		if !isMarketReturnCategory(name) {
			t.Errorf("isMarketReturnCategory(%q) = false, want true", name)
		}
	}
	no := []string{"Groceries", "Hobbies & interests", "Salario", "Alquiler"}
	for _, name := range no {
		if isMarketReturnCategory(name) {
			t.Errorf("isMarketReturnCategory(%q) = true, want false", name)
		}
	}
}
