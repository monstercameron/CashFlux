// SPDX-License-Identifier: MIT

package money

import (
	"fmt"
	"regexp"
	"strings"
)

// typedNumber is a number within a text, with its points and commas.
var typedNumber = regexp.MustCompile(`[0-9](?:[0-9.,]*[0-9])?`)

// PointDecimals writes the numbers of a text with a point before their decimals, for people who type a comma
// there: in Spanish that is the usual way, and the keypad of a phone may have nothing else. "12,50" becomes
// "12.50" and "1.234,56" becomes "1234.56". ReadTyped reads the result. Every number that can mean anything else
// stays as it is: "1,234" is the thousand that the app itself writes that way, and "1.234" is left for ReadTyped
// to refuse. Where a number can have more than two decimals, such as a rate or a share, "1,234" could be either,
// and is ErrSeparators.
func PointDecimals(text string, decimals int) (string, error) {
	var unclear error
	out := typedNumber.ReplaceAllStringFunc(text, func(number string) string {
		whole, fraction, found := strings.Cut(number, ",")
		if !found || strings.ContainsAny(fraction, ".,") {
			return number
		}
		first, thousands, grouped := strings.Cut(whole, ".")
		for group := range strings.SplitSeq(thousands, ".") {
			if grouped && len(group) != 3 {
				return number
			}
		}
		switch {
		case grouped && (len(first) > 3 || first[0] == '0'):
			return number
		case !grouped && len(fraction) == 3 && len(whole) <= 3 && whole[0] != '0': // 1,234
			if decimals > 2 {
				unclear = fmt.Errorf("%w: %w", ErrInvalidAmount, ErrSeparators)
			}
			return number
		}
		return strings.ReplaceAll(whole, ".", "") + "." + fraction
	})
	if unclear != nil {
		return "", unclear
	}
	return out, nil
}
