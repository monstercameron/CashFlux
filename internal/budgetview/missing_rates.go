// SPDX-License-Identifier: MIT

package budgetview

import (
	"regexp"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
)

var unknownRateCodeRe = regexp.MustCompile(`(?:no exchange rate for currency|invalid exchange rate for currency):\s*"([A-Za-z]{3})"`)

// MissingRateCurrency extracts the currency code from an ErrUnknownRate or
// ErrInvalidRate error, or returns "" when the error does not name one.
func MissingRateCurrency(err error) string {
	if err == nil {
		return ""
	}
	if !currency.NoRate(err) {
		return ""
	}
	if m := unknownRateCodeRe.FindStringSubmatch(err.Error()); len(m) == 2 {
		return strings.ToUpper(m[1])
	}
	return ""
}
