// SPDX-License-Identifier: MIT

package kernel

import (
	"errors"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Total is a sum in one currency together with the amounts that could not be included. A page
// must show that the figure is incomplete whenever Missing is not empty.
type Total struct {
	Amount money.Money
	// Missing lists the currencies, sorted and without repeats, that have no exchange rate.
	Missing []string
}

// Complete reports whether every amount was included.
func (t Total) Complete() bool { return len(t.Missing) == 0 }

// Summer adds amounts of any currency into one Total. The zero value is not usable; call NewSummer.
type Summer struct {
	rates   currency.Rates
	to      string
	sum     money.Money
	missing map[string]bool
}

// NewSummer returns a Summer in the household's base currency.
func NewSummer(r Reader) (*Summer, error) {
	value, err := Settings(r)
	if err != nil {
		return nil, err
	}
	return NewSummerIn(value.RatesIn(value.BaseCurrency)), nil
}

// NewSummerIn is NewSummer for a query that has read the household's rates already and adds up many
// totals with them. The sum is in the base currency of the rates.
func NewSummerIn(rates currency.Rates) *Summer {
	return &Summer{rates: rates, to: rates.Base, sum: money.Zero(rates.Base), missing: make(map[string]bool)}
}

// Add includes an amount. An amount without an exchange rate is recorded as missing instead of
// being counted at face value. The error is an overflow.
func (s *Summer) Add(amount money.Money) error {
	if amount.IsZero() {
		return nil
	}
	converted, err := s.rates.Convert(amount, s.to)
	if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
		s.missing[amount.Currency] = true
		return nil
	}
	if err != nil {
		return err
	}
	sum, err := s.sum.Add(converted)
	if err != nil {
		return err
	}
	s.sum = sum
	return nil
}

// Total returns the sum so far.
func (s *Summer) Total() Total {
	return Total{Amount: s.sum, Missing: slices.Sorted(maps.Keys(s.missing))}
}
