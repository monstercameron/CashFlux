// SPDX-License-Identifier: MIT

package amountmath

import "strings"

// DirectionOf returns which way the money went by the word of a bank or a shop for a kind of entry, and
// false when the word does not say. "Payment" does not say: a payment on a card's own
// statement is money in, and on that of a checking account it is money out.
func DirectionOf(word string) (Direction, bool) {
	switch strings.Join(strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(strings.ToLower(word))), " ") {
	case "debit", "dr", "db", "dbit", "d", "out", "money out", "outflow", "withdrawal", "expense", "charge", "purchase", "sale", "fee":
		return Out, true
	case "credit", "cr", "crdt", "c", "in", "money in", "inflow", "deposit", "refund", "return", "income":
		return In, true
	}
	return Out, false
}
