// SPDX-License-Identifier: MIT

// Package cloudoffer holds what CashFlux Cloud costs, so that no two places can name different
// prices.
package cloudoffer

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Offer is the price and trial of Cloud, paid by the year or by the month.
type Offer struct {
	Year, Month money.Money
	TrialDays   int
}

// Wire is the JSON representation exchanged between server and client.
type Wire struct {
	YearAmount  int64  `json:"yearAmount"`
	MonthAmount int64  `json:"monthAmount"`
	Currency    string `json:"currency"`
	TrialDays   int    `json:"trialDays"`
}

// Current returns the default offer used when server settings do not override it.
func Current() Offer {
	return Offer{Year: money.New(3499, "USD"), Month: money.New(399, "USD"), TrialDays: 14}
}

// Normalize returns a copy of o with uppercase, trimmed currency codes.
func (o Offer) Normalize() Offer {
	o.Year.Currency = strings.ToUpper(strings.TrimSpace(o.Year.Currency))
	o.Month.Currency = strings.ToUpper(strings.TrimSpace(o.Month.Currency))
	return o
}

// Valid reports whether o has positive annual and monthly prices in one known
// currency and a non-negative trial length.
func (o Offer) Valid() bool {
	o = o.Normalize()
	if o.Year.Amount <= 0 || o.Month.Amount <= 0 || o.TrialDays < 0 {
		return false
	}
	return o.Year.Currency != "" && o.Year.Currency == o.Month.Currency && currency.Valid(o.Year.Currency)
}

// Equal reports whether o and other describe the same prices, currency, and trial length.
func (o Offer) Equal(other Offer) bool {
	a, b := o.Normalize(), other.Normalize()
	return a.Year == b.Year && a.Month == b.Month && a.TrialDays == b.TrialDays
}

// ToWire encodes o for JSON transport.
func (o Offer) ToWire() Wire {
	o = o.Normalize()
	return Wire{
		YearAmount:  o.Year.Amount,
		MonthAmount: o.Month.Amount,
		Currency:    o.Year.Currency,
		TrialDays:   o.TrialDays,
	}
}

// ToOffer decodes w into a normalized Offer.
func (w Wire) ToOffer() Offer {
	code := strings.ToUpper(strings.TrimSpace(w.Currency))
	return Offer{
		Year:      money.New(w.YearAmount, code),
		Month:     money.New(w.MonthAmount, code),
		TrialDays: w.TrialDays,
	}
}

// FormatPrice formats m using its standard ISO-4217 symbol and decimals so
// Cloud prices never vary with an individual household's display settings.
func FormatPrice(m money.Money) string {
	decimals := 2
	symbol := strings.ToUpper(strings.TrimSpace(m.Currency))
	if c, ok := currency.Lookup(m.Currency); ok {
		decimals = c.Decimals
		symbol = c.Symbol
	}
	return money.FormatAccounting(m.Amount, decimals, symbol)
}

// YearPrice formats the annual price using its currency's symbol and decimals.
func (o Offer) YearPrice() string { return FormatPrice(o.Year) }

// MonthPrice formats the monthly price using its currency's symbol and decimals.
func (o Offer) MonthPrice() string { return FormatPrice(o.Month) }
