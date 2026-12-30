// SPDX-License-Identifier: MIT

package budgets

import (
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

func TestLandingSentencesEnglishAndSpanish(t *testing.T) {
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	why := budgets.Why{
		Line: budgets.Line{
			Landings: []budgets.Landing{
				{Name: "Insurance", SetAside: money.New(60000, "USD"), Paid: money.New(30000, "USD"), HasPaid: true},
				{Name: "Club", SetAside: money.New(60000, "USD"), Paid: money.New(60000, "USD"), HasPaid: true},
				{Name: "Tax", SetAside: money.New(60000, "USD"), Paid: money.New(64000, "USD"), HasPaid: true},
				{Name: "Gym", SetAside: money.New(12000, "USD")},
				{Name: "Insurance", SetAside: money.New(5000, "USD"), Freed: true, Stop: "paused"},
				{Name: "Cable", SetAside: money.New(4000, "USD"), Freed: true, Stop: "cancelled"},
				{Name: "News", SetAside: money.New(3000, "USD"), Freed: true, Stop: "removed"},
				{Name: "Hosting", SetAside: money.New(2000, "USD"), Freed: true},
				{Name: "Domain", SetAside: money.New(-1500, "USD"), Freed: true},
			},
		},
	}
	wantByLocale := map[string][]string{
		"en": {
			"Insurance: $600 was set aside, $300 of it is free again.",
			"Club: $600 was paid from what was set aside.",
			"Tax: $600 was set aside; $40 more counts as spent.",
			"Gym: $120 was paid from what was set aside.",
			"Insurance is paused: $50 that was set aside is free again.",
			"Cable was cancelled: $40 that was set aside is free again.",
			"News was deleted: $30 that was set aside is free again.",
			"$20 that was set aside for Hosting is free again.",
			"$15 that was paid ahead for Domain counts as spent now.",
		},
		"es": {
			"Insurance: se apartaron $600 y $300 vuelven a estar libres.",
			"Club: se pagaron $600 con lo apartado.",
			"Tax: se apartaron $600; $40 más cuentan como gastados.",
			"Gym: se pagaron $120 con lo apartado.",
			"Insurance está en pausa: los $50 apartados vuelven a estar libres.",
			"Cable se canceló: los $40 apartados vuelven a estar libres.",
			"News se eliminó: los $30 apartados vuelven a estar libres.",
			"Los $20 apartados para Hosting vuelven a estar libres.",
			"Los $15 pagados por adelantado para Domain cuentan ahora como gastados.",
		},
	}
	for locale, want := range wantByLocale {
		bundle := i18n.NewBundle(locale)
		bundle.AddCatalog("en", Copy)
		bundle.AddCatalog("es", texts.Catalog())
		ctx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), locale)
		said := landings(ctx, why)
		if len(said) != len(want) {
			t.Fatalf("%s: got %d sentences, want %d", locale, len(said), len(want))
		}
		for i := range want {
			if got := said[i].String(ctx); got != want[i] {
				t.Errorf("%s[%d] = %q, want %q", locale, i, got, want[i])
			}
		}
	}
}
