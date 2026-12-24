// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A receipt whose parts do not add up counts whole, and the page says so with the amounts.
func TestReceiptsWhosePartsDoNotAddUp(t *testing.T) {
	dollars := func(minor int64) money.Money { return money.New(minor, "USD") }
	one := func(change func(*categories.Uneven)) categories.Uneven {
		out := categories.Uneven{Count: 1, ID: "warehouse", Payee: "Harbor Warehouse Club", Category: "Groceries", Total: kernel.Total{Amount: dollars(7000)}, Amount: dollars(9000), Gap: dollars(5000)}
		if change != nil {
			change(&out)
		}
		return out
	}
	for name, c := range map[string]struct {
		uneven           categories.Uneven
		says, link, href string
	}{
		"short": {one(nil), "A receipt of $90.00 from Harbor Warehouse Club counts whole under “Groceries”: its parts are $50.00 short.", "Open it", "/transactions?open=warehouse"},
		"over, without a shop and a category": {
			one(func(u *categories.Uneven) { u.Payee, u.Category, u.Over = "", "", true }),
			"A receipt of $90.00 counts whole under “Without a category”: its parts are $50.00 more than that.", "Open it", "/transactions?open=warehouse",
		},
		"income": {
			one(func(u *categories.Uneven) { u.Income, u.Payee, u.Category = true, "Lakeside Studio", "Salary" }),
			"Income of $90.00 from Lakeside Studio counts whole under “Salary”: its parts are $50.00 short.", "Open it", "/transactions?open=warehouse",
		},
		"several": {
			categories.Uneven{Count: 3, Total: kernel.Total{Amount: dollars(24000)}},
			"3 transactions each count whole in one category, $240.00 together: their parts do not add up.", "Review them", "/transactions?review=waiting",
		},
		"several without an exchange rate": {
			categories.Uneven{Count: 3, Total: kernel.Total{Amount: dollars(24000), Missing: []string{"CHF"}}},
			"3 transactions each count whole in one category: their parts do not add up.", "Review them", "/transactions?review=waiting",
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := examples()
			f.page = func(p *categories.Page) { p.Uneven = c.uneven }
			s := open(t, f, "/categories")
			s.WaitFor(c.says, has(s, c.says))
			if href, _ := s.Find("link", c.link).Attr("href"); href != c.href {
				t.Errorf("it leads to %q", href)
			}
		})
	}
	s := open(t, examples(), "/categories")
	s.WaitFor("the lists", has(s, "Income"))
	if strings.Contains(s.Text(), "counts whole") {
		t.Error("the page speaks of a receipt that is not there")
	}
}
