// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
)

// older has a budget and a bill from before amounts named their currency, in a household that went from dollars to
// yen.
type older struct {
	settings.API
	all      settings.Assumed
	answered settings.Answer
}

func (o *older) Assumed(context.Context) (settings.Assumed, error) { return o.all, nil }

func (o *older) NameAssumed(_ context.Context, answer settings.Answer, stamp kernel.Stamp) (kernel.Receipt, error) {
	if stamp != o.all.Stamp {
		return kernel.Receipt{}, kernel.ErrConflict
	}
	o.answered, o.all = answer, settings.Assumed{}
	return kernel.Receipt{}, nil
}

func reading(code, then string, likely bool, food, rent int64) settings.AssumedReading {
	return settings.AssumedReading{Answer: settings.Answer{Currency: code, Then: then}, Likely: likely, Amounts: []money.Money{money.New(food, code), money.New(rent, code)}}
}

// Settings says that older amounts do not name their currency, and shows what each answer makes of them, so that the
// person recognises the right one.
func TestOlderAmountsWithoutACurrency(t *testing.T) {
	area := &older{all: settings.Assumed{Currency: "JPY", Stamp: "1",
		Amounts:  []settings.AssumedAmount{{Kind: settings.AssumedBudget, Name: "Food", Amount: money.New(50000, "JPY")}, {Kind: settings.AssumedBill, Name: "Rent", Amount: money.New(-120000, "JPY")}},
		Readings: []settings.AssumedReading{reading("JPY", "JPY", true, 50000, -120000), reading("USD", "USD", true, 50000, -120000), reading("USD", "JPY", true, 5000000, -12000000), reading("EUR", "EUR", false, 50000, -120000)}}}
	s, _ := open(t, "/settings?view=currencies", func(f *fake) { area.API, f.API = f.API, area })
	s.WaitFor("what they count in", has(s, "They count in Japanese Yen (JPY), but nothing says that this is right."))
	s.WaitFor("the amounts", has(s, "Food ¥50,000, Rent ¥120,000"))
	s.Press("button", "Say the currency")
	s.WaitFor("the other reading", has(s, "US Dollar (USD): Food $50,000.00, Rent $120,000.00"))
	s.WaitFor("every other currency", has(s, "Another currency"))
	s.Press("radio", "US Dollar (USD): Food $500.00, Rent $1,200.00")
	s.Press("button", "Save currency")
	s.WaitFor("the question to go", gone(s, "Older amounts without a currency"))
	if area.answered != (settings.Answer{Currency: "USD", Then: "USD"}) {
		t.Errorf("the answer is %+v", area.answered)
	}
}
