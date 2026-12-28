// SPDX-License-Identifier: MIT

package lookback

import (
	"slices"
	"strings"
	"unicode"
)

// Charge is a cost of having money somewhere, or of not having it.
type Charge int

// The charges.
const (
	NoCharge Charge = iota
	Fee
	Interest
)

var (
	feeWords      = []string{"fee", "fees", "nsf", "overdraft", "penalty", "surcharge"}
	interestWords = []string{"interest", "apr", "interés", "interes", "intereses"}
)

// ChargeOf says from what a payment, its shop and its category are called whether it is a bank fee or
// interest. Only whole words count: "Late payment fee" is a fee, "Coffee shop" and "Pinterest" are
// not. Interest comes first, so that an "interest charge fee" is interest.
func ChargeOf(names ...string) Charge {
	words := strings.FieldsFunc(strings.ToLower(strings.Join(names, " ")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	among := func(list []string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return slices.Contains(list, word) })
	}
	switch {
	case among(interestWords):
		return Interest
	case among(feeWords):
		return Fee
	}
	return NoCharge
}
