// SPDX-License-Identifier: MIT

// Package cloudoffer holds what CashFlux Cloud costs, so that no two places can name different
// prices.
package cloudoffer

import "github.com/monstercameron/CashFlux/internal/money"

// Offer is the price and trial of Cloud, paid by the year or by the month.
type Offer struct {
	Year, Month money.Money
	TrialDays   int
}

// Current returns today's offer.
func Current() Offer {
	return Offer{Year: money.New(3499, "USD"), Month: money.New(399, "USD"), TrialDays: 14}
}
