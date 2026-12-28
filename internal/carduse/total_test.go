// SPDX-License-Identifier: MIT

package carduse

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

func rates(t *testing.T) currency.Rates {
	t.Helper()
	return currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.13, "VND": 0.00004})}
}

// total adds up cards of which each is a debt and a limit.
func total(t *testing.T, cards ...[2]money.Money) *Total {
	t.Helper()
	out := &Total{Rates: rates(t)}
	for _, c := range cards {
		if _, err := out.Add(c[0], c[1]); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func card(owed, limit int64, code string) [2]money.Money {
	return [2]money.Money{money.New(owed, code), money.New(limit, code)}
}

// The same card once more, in another currency, changes nothing: the percentage stays the proved one.
func TestATotalMatchesTheProvedModel(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean", "vectors", "card-use.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(text)), "\n") {
		var owed, limit, pay int64
		var percent int
		if _, err := fmt.Sscan(line, &owed, &limit, &percent, &pay); err != nil {
			t.Fatal(err)
		}
		one := total(t, card(owed, limit, "USD"))
		if got, ok, err := one.Percent(); got != percent || !ok || err != nil {
			t.Errorf("one card, %d of %d: %d%%, %v, %v; the model says %d%%", owed, limit, got, ok, err, percent)
		}
		if got, err := one.Stay(Target); got != money.New(pay, "USD") || err != nil {
			t.Errorf("%d of %d: pay %v, %v; the model says %d", owed, limit, got, err, pay)
		}
		if got, ok, err := total(t, card(owed, limit, "USD"), card(owed, limit, "VND")).Percent(); got != percent || !ok || err != nil {
			t.Errorf("two cards, %d of %d: %d%%, %v, %v; the model says %d%%", owed, limit, got, ok, err, percent)
		}
	}
}

func TestTotal(t *testing.T) {
	for name, c := range map[string]struct {
		cards   [][2]money.Money
		percent int
		known   bool
		pay     int64
	}{
		"nothing":                       {nil, 0, false, 0},
		"no limit":                      {[][2]money.Money{card(500, 0, "USD")}, 0, false, 0},
		"no rate":                       {[][2]money.Money{card(500, 1000, "CHF"), card(100, 1000, "USD")}, 10, true, 0},
		"paid too much gives nothing":   {[][2]money.Money{card(-900, 1000, "USD"), card(1000, 1000, "USD")}, 50, true, 400},
		"both round to nothing":         {[][2]money.Money{card(60, 100, "VND"), card(0, 20, "VND")}, 50, true, 1},
		"one rounds to nothing":         {[][2]money.Money{card(100, 100, "VND"), card(0, 1, "USD")}, 29, true, 0},
		"a limit in another currency":   {[][2]money.Money{{money.New(113, "USD"), money.New(100, "EUR")}}, 100, true, 80},
		"a hair more on no card":        {[][2]money.Money{{money.New(3, "EUR"), money.New(11, "USD")}}, 30, true, 1},
		"the limits together, exceeded": {[][2]money.Money{card(1_000_01, 1_000_00, "USD"), card(1_000_00, 1_000_00, "EUR")}, 101, true, 1491_01},
	} {
		used := total(t, c.cards...)
		percent, known, err := used.Percent()
		if percent != c.percent || known != c.known || err != nil {
			t.Errorf("%s: %d%%, %v, %v; want %d%%, %v", name, percent, known, err, c.percent, c.known)
		}
		if pay, err := used.Stay(Target); pay != money.New(c.pay, "USD") || err != nil {
			t.Errorf("%s: pay %v, %v; want %d", name, pay, err, c.pay)
		}
	}
}

func TestATotalThatDoesNotFit(t *testing.T) {
	for name, more := range map[string][2]money.Money{"debts": card(math.MaxInt64, 1, "USD"), "limits": card(1, math.MaxInt64, "USD")} {
		if _, err := total(t, card(1, 1, "USD")).Add(more[0], more[1]); !errors.Is(err, money.ErrOverflow) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if counted, err := total(t).Add(money.New(1, "VND"), money.New(math.MaxInt64, "USD")); counted || !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a limit that does not fit into the currency of its card: %v, %v", counted, err)
	}
	if _, _, err := total(t, card(math.MaxInt64, 1, "USD"), card(1, 1, "VND")).Percent(); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a percentage that does not fit: %v", err)
	}
	if _, err := total(t, card(math.MaxInt64, 1, "EUR")).Stay(Target); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("a payment that does not fit: %v", err)
	}
}
