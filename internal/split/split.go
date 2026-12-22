// SPDX-License-Identifier: MIT

// Package split divides an amount by weights, by percentages or over the lines of a transaction.
// Amounts are integer minor units, and the rounding remainder is handed out so that the parts add up to
// the total exactly. Shared costs are the business of the household area of the kernel.
package split

// Share is one member's portion of a split, in minor units.
type Share struct {
	MemberID string
	Amount   int64
}

// Transfer is a payment to draw: From pays To the given minor-unit Amount.
type Transfer struct {
	From   string
	To     string
	Amount int64
}
