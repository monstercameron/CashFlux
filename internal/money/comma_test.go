// SPDX-License-Identifier: MIT

package money_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPointDecimals(t *testing.T) {
	for text, want := range map[string]string{
		"12,50": "12.50", "12,5": "12.5", "0,125": "0.125", "1234,56": "1234.56", "1.234,56": "1234.56", "12.345.678,9": "12345678.9",
		"1234,567": "1234.567", "1.234,567": "1234.567", "1,0845": "1.0845", "-12,50": "-12.50", "12,50 €": "12.50 €", "$12,50": "$12.50", "12,50+3,20": "12.50+3.20",
		// What the app writes itself, and what is no number of either kind.
		"1,234": "1,234", "1,234.50": "1,234.50", "1,234,567": "1,234,567", "12.50": "12.50", "1234": "1234", "": "", "Café": "Café",
		"1.234": "1.234", "12.34,56": "12.34,56", "0.123,45": "0.123,45", "1234.567,8": "1234.567,8", "1,2,3": "1,2,3", "1,23.4": "1,23.4", "12,": "12,", ",50": ",50", "1..234,5": "1..234,5",
	} {
		if got, err := money.PointDecimals(text, 2); err != nil || got != want {
			t.Errorf("%q: %q, %v, want %q", text, got, err, want)
		}
	}
	for text, clear := range map[string]bool{"1,234": false, "123,456": false, "12,345,678": true, "0,125": true, "1234,567": true, "1,234.5": true, "1,23": true} {
		if _, err := money.PointDecimals(text, 8); (err == nil) != clear || err != nil && !errors.Is(err, money.ErrSeparators) {
			t.Errorf("%q with 8 decimals: %v", text, err)
		}
	}
}

// An amount that is typed the Spanish way is the same amount as the one the app writes. Nothing that was read
// without PointDecimals is read as another amount with it.
func TestPointDecimalsKeepsTheAmount(t *testing.T) {
	r := rand.New(rand.NewPCG(8, 5))
	swap := strings.NewReplacer(".", ",", ",", ".")
	for range 20_000 {
		minor := r.Int64N(1 << (1 + r.IntN(50)))
		written := money.Group(money.FormatMinor(minor, 2))
		for _, text := range []string{written, swap.Replace(written), strings.ReplaceAll(swap.Replace(written), ".", "")} {
			pointed, err := money.PointDecimals(text, 2)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := money.ReadTyped(pointed, 2); err != nil || got != minor {
				t.Fatalf("%q as %q: %d, %v, want %d", text, pointed, got, err, minor)
			}
		}
		noise := make([]byte, 1+r.IntN(9))
		for i := range noise {
			noise[i] = "0123456789.,,.-+"[r.IntN(16)]
		}
		before, err := money.ReadTyped(string(noise), 2)
		if err != nil {
			continue
		}
		pointed, err := money.PointDecimals(string(noise), 2)
		if after, readErr := money.ReadTyped(pointed, 2); err != nil || readErr != nil || after != before {
			t.Fatalf("%q was %d and is %d as %q: %v", noise, before, after, pointed, fmt.Sprint(err, readErr))
		}
	}
}
