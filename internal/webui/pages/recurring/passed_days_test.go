// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
)

// tongues are English and Spanish as the page has them.
func tongues(t *testing.T) map[string]context.Context {
	t.Helper()
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]context.Context{}
	for tag, catalog := range map[string]i18n.Catalog{"en": Copy, "es": {Messages: texts.Messages}} {
		bundle := i18n.NewBundle(tag)
		if tag == "en" {
			for _, words := range design.Texts() {
				bundle.AddCatalog(tag, words)
			}
		}
		bundle.AddCatalog(tag, catalog)
		out[tag] = i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), tag)
	}
	return out
}

// A payment that may still be booked is open and its day is over: it is not said to be due as if that lay ahead.
func TestTheDayOfAPaymentThatHasPassed(t *testing.T) {
	today := time.Date(2026, time.December, 8, 0, 0, 0, 0, time.UTC)
	on := func(state recurring.DueState, days int) recurring.Due {
		return recurring.Due{Due: dues.Due{BillID: "card", Name: "Card", Day: today.AddDate(0, 0, days), State: state, Amount: money.New(-3500, "USD")}}
	}
	t.Cleanup(func() { design.SetLanguage("en") })
	for tag, want := range map[string][4]string{
		"en": {"Due since Dec\u00a05", "Due today", "Due Dec\u00a05, no payment seen", "It was due on Dec\u00a05."},
		"es": {"Pendiente desde el\u00a05\u00a0dic", "Vence hoy", "Vencía el\u00a05\u00a0dic, sin pago a la vista", "Venció el\u00a05\u00a0dic."},
	} {
		design.SetLanguage(tag)
		ctx := tongues(t)[tag]
		waits := on(recurring.Waiting, -3)
		detail := recurring.Detail{Item: recurring.Item{Name: "Card", Amount: money.New(-3500, "USD"), Cadence: "monthly"}, Bill: &waits}
		says := standing(ctx, sheet{Page: recurring.Page{Today: today}}, detail)
		got := [4]string{dayFact(ctx, today, waits).Text, dayFact(ctx, today, on(recurring.Open, 0)).Text, dayFact(ctx, today, on(recurring.Unconfirmed, -3)).Text, says[len(says)-1].String(ctx)}
		if got != want {
			t.Errorf("%s: %q, want %q", tag, got, want)
		}
	}
}
