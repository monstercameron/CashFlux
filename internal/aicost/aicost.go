// SPDX-License-Identifier: MIT

// Package aicost works out what requests to an AI service cost, and whether one still fits into a
// monthly limit. A token costs a small part of a cent, so everything is counted in billionths of a
// dollar. formal/lean/CashFlux/AssistantCost.lean has the proofs.
package aicost

import "github.com/monstercameron/CashFlux/internal/money"

const (
	// Currency is the one prices are in.
	Currency = "USD"
	// PerDollar and PerCent are how many units a dollar and a cent have.
	PerDollar = 1_000_000_000
	PerCent   = PerDollar / 100
)

// Tokens is what a request costs with these prices for one token.
func Tokens(inPrice, outPrice, in, out int64) (int64, error) {
	forIn, err := money.Mul(inPrice, in)
	if err != nil {
		return 0, err
	}
	forOut, err := money.Mul(outPrice, out)
	if err != nil {
		return 0, err
	}
	return money.Add(forIn, forOut)
}

// Cents rounds a cost up to cents, once: it is never less than the cost, and less than a cent more.
func Cents(cost int64) money.Money {
	up := cost / PerCent
	if cost%PerCent > 0 {
		up++
	}
	return money.New(up, Currency)
}

// Left is what remains of a limit after what was booked and what is kept free for requests on their way,
// and never below zero.
func Left(limit, booked, open int64) int64 { return max(limit-booked-open, 0) }

// LeftCents is Left in cents, rounded down, so that nobody is promised more than there is.
func LeftCents(limit, booked, open int64) money.Money {
	return money.New(Left(limit, booked, open)/PerCent, Currency)
}

// Fits says whether a request that costs at most so much can be made. Nothing fits once the limit is
// used up, also not what costs nothing.
func Fits(limit, booked, open, atMost int64) bool {
	return booked < limit && atMost <= limit-booked-open
}
