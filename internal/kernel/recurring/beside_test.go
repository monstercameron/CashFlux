// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The card asks for $400.00 on the 5th. A euro is $1.25.
func TestAFormKnowsThatABillComesOnTopOfTheCard(t *testing.T) {
	at := time.Date(2026, time.June, 20, 0, 0, 0, 0, time.UTC)
	bill := func(id string, amount int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: "Card " + id, Amount: usd(-amount), Cadence: domain.CadenceMonthly, NextDue: at, AccountID: "chk", PaysAccountID: "card", CreatedAt: at}
	}
	form := func(change func(*Draft)) Draft {
		d := Draft{ID: "new", Amount: usd(-100_00), Cadence: domain.CadenceMonthly, AccountID: "chk", PaysAccountID: "card"}
		change(&d)
		return d
	}
	for name, c := range map[string]struct {
		has  []domain.Recurring
		form Draft
		card func(*domain.Account)
		want bool
	}{
		"clearly smaller":                   {form: form(func(*Draft) {}), want: true},
		"another day":                       {form: form(func(d *Draft) { d.NextDue = at }), want: true},
		"80 euros":                          {form: form(func(d *Draft) { d.Amount = money.New(-80_00, "EUR") }), want: true},
		"320 euros are the payment":         {form: form(func(d *Draft) { d.Amount = money.New(-320_00, "EUR") })},
		"as large":                          {form: form(func(d *Draft) { d.Amount = usd(-400_00) })},
		"rounded down":                      {form: form(func(d *Draft) { d.Amount = usd(-399_00) })},
		"larger":                            {form: form(func(d *Draft) { d.Amount = usd(-500_00) })},
		"every three months":                {form: form(func(d *Draft) { d.Amount, d.Cadence = usd(-400_00), domain.CadenceQuarterly }), want: true},
		"beside a bill that is the payment": {has: []domain.Recurring{bill("whole", 400_00)}, form: form(func(*Draft) {})},
		"the rest of the payment":           {has: []domain.Recurring{bill("most", 300_00)}, form: form(func(*Draft) {})},
		"a saved one":                       {has: []domain.Recurring{bill("new", 100_00)}, form: form(func(*Draft) {}), want: true},
		"a saved one that becomes smaller":  {has: []domain.Recurring{bill("new", 400_00)}, form: form(func(*Draft) {}), want: true},
		"a saved one that becomes as large": {has: []domain.Recurring{bill("new", 100_00)}, form: form(func(d *Draft) { d.Amount = usd(-400_00) })},
		"it pays no debt":                   {form: form(func(d *Draft) { d.PaysAccountID, d.PaysNoDebt = "", true })},
		"it is income":                      {form: form(func(d *Draft) { d.Amount = usd(100_00) })},
		"the card asks for nothing":         {card: func(a *domain.Account) { a.MinPayment = usd(0) }, form: form(func(*Draft) {})},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, c.has...)
			card := creditCard("card", "Card", "USD", -9_000_00, 400_00, 5)
			if c.card != nil {
				c.card(&card)
			}
			kerneltest.Seed(t, f, kernel.Accounts, card)
			choices, err := api.Choices(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			asks, got := choices.Beside(c.form)
			if got != c.want || got && asks != usd(400_00) {
				t.Errorf("Beside = %v, %v; want %v with $400.00", asks, got, c.want)
			}
		})
	}
}
