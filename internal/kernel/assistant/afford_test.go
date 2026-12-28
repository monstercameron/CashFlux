// SPDX-License-Identifier: MIT

package assistant

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAffordMultipleAndRepeated(t *testing.T) {
	// Number of things times a price is worked out (English and Spanish).
	for text, want := range map[string]struct {
		price int64
		month time.Time
	}{
		"Can we afford six $300 bikes?":                  {1800_00, time.Time{}},
		"Can we afford 6 $300 bikes?":                    {1800_00, time.Time{}},
		"Can we afford six $300 bikes by December?":      {1800_00, day(12, 1)},
		"Can we afford three $150 tickets?":              {450_00, time.Time{}},
		"Can we afford 4 bikes at $250 each?":            {1000_00, time.Time{}},
		"¿Podemos permitirnos seis bicis de $300?":       {1800_00, time.Time{}},
		"¿Puedo comprar 3 entradas de $200?":             {600_00, time.Time{}},
		"¿Podemos permitirnos dos sofás de $900 en dic?": {1800_00, day(12, 1)},
	} {
		got := understand(text, wednesday)
		if got.topic != onAfford || got.price.Amount != want.price || !got.month.Equal(want.month) {
			t.Errorf("%q: got topic=%q price=%v month=%v, want onAfford %d %v", text, got.topic, got.price, got.month, want.price, want.month)
		}
	}

	// Questions that may mean several or repeated payments without a clear total must ask,
	// never answer Yes for one payment.
	for _, text := range []string{
		"Can we afford a couple of $300 bikes?",
		"Can we afford a $300 fortnightly cleaner?",
		"Can we afford a $300 retainer?",
		"Can we afford $300 bikes?",
		"Can we afford several $300 bikes?",
		"Can we afford $300 a month?",
		"Can we afford six $300 retainers?",
		"¿Podemos permitirnos una suscripción de $300?",
		"¿Podemos permitirnos unas bicis de $300?",
		"¿Podemos pagar un servicio quincenal de $300?",
		"¿Puedo pagar $300 cada mes?",
	} {
		got := understand(text, wednesday)
		if got.topic == onAfford {
			t.Errorf("%q: parsed as single onAfford (%v), must ask instead", text, got.price)
		}
		if got.topic != onAffordAsk || got.askPrice.Amount != 300_00 {
			t.Errorf("%q: got topic=%q askPrice=%v, want onAffordAsk $300", text, got.topic, got.askPrice)
		}
	}

	// End-to-end through Answer(): six $300 bikes checks $1,800; a $300 retainer asks instead of calling Afford.
	h := household(t)
	var checked []int64
	h.afford = func(price money.Money, _ time.Time) Afforded {
		checked = append(checked, price.Amount)
		return Afforded{State: AffordFits, Left: usd(500_00), Until: day(3, 31)}
	}
	facts := must(h.Answer(t.Context(), "Can we afford six $300 bikes?"))(t)
	if len(checked) != 1 || checked[0] != 1800_00 {
		t.Fatalf("six $300 bikes checked %v, want [180000]", checked)
	}
	if len(facts) == 0 || facts[0].Kind != SayAfford || facts[0].Amount != usd(1800_00) {
		t.Fatalf("six $300 bikes answered %+v", facts)
	}

	facts = must(h.Answer(t.Context(), "Can we afford a $300 retainer?"))(t)
	if len(checked) != 1 {
		t.Fatalf("retainer called Afford (%v), must ask instead", checked)
	}
	if len(facts) != 1 || facts[0].Kind != SayAffordAsk || facts[0].Amount != usd(300_00) {
		t.Fatalf("retainer answered %+v, want SayAffordAsk $300", facts)
	}
}

// An amount in another currency must not be read as the household's own money: "CHF 300" once got "Yes.
// After paying $300".
func TestAffordLeavesOtherCurrenciesAlone(t *testing.T) {
	in := func(base string) known {
		k := wednesday
		k.base = base
		return k
	}
	for text, base := range map[string]string{
		"Can we afford a CHF 300 watch?":                 "USD",
		"Can we afford a 300 CHF watch?":                 "USD",
		"Can we afford $300 CAD?":                        "USD",
		"Can we afford 300 euros?":                       "USD",
		"Can we afford 300 pounds?":                      "USD",
		"Can I spend 300 euros?":                         "USD",
		"Can we afford 300 Canadian dollars?":            "USD",
		"Can we afford 300 US dollars?":                  "EUR",
		"Can we afford 300 dollars?":                     "EUR",
		"Can we afford 300 American dollars?":            "CAD",
		"Can we afford 300 try?":                         "USD",
		"¿Podemos permitirnos 300 francos?":              "USD",
		"¿Podemos permitirnos 300 dólares canadienses?":  "USD",
		"¿Podemos permitirnos un reloj de 300 pesos?":    "USD",
		"¿Puedo comprar un reloj de 300 euros en junio?": "USD",
	} {
		if got := understand(text, in(base)); got.topic == onAfford || got.topic == onAffordAsk {
			t.Errorf("%q in %s: %+v, want no answer", text, base, got)
		}
	}
	for text, base := range map[string]string{
		"Can we afford a USD 300 bike?":  "USD",
		"Can we afford $300 USD?":        "USD",
		"Can we afford 300 US dollars?":  "USD",
		"Can we afford a $300 pen?":      "USD",
		"Can we afford 300 dollars?":     "CAD",
		"Can we afford CHF 300?":         "CHF",
		"Can we afford 300 Swiss francs": "CHF",
		"Can we afford 300 euros?":       "EUR",
	} {
		if got := understand(text, in(base)); got.topic != onAfford || got.price != money.New(300_00, base) {
			t.Errorf("%q in %s: %+v, want 300 %s", text, base, got, base)
		}
	}
}

// In Spanish a price can have a comma before its decimals. In English "12,50" is still no price.
func TestAffordWithADecimalComma(t *testing.T) {
	spanish := wednesday
	spanish.comma = true
	for text, want := range map[string]int64{"¿Puedo permitirme algo de 12,50?": 1250, "¿Puedo permitirme $1.234,56?": 123456, "¿Puedo permitirme $1,200?": 120000} {
		if got := understand(text, spanish).price; got.Amount != want {
			t.Errorf("%q: %v, want %d", text, got, want)
		}
	}
	if got := understand("Can I afford something for 12,50?", wednesday).price; got.Amount != 0 {
		t.Errorf("12,50 is read as %v", got)
	}
}
