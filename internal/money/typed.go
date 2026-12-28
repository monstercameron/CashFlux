// SPDX-License-Identifier: MIT

package money

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrSeparators reports a comma that does not split a number into thousands, as in "12,50". Some
	// countries write decimals after a comma, so it could mean two amounts and is never guessed at.
	ErrSeparators = errors.New("money: commas separate thousands, and a point the decimals")
	// ErrTooPrecise reports more decimals than the currency has.
	ErrTooPrecise = errors.New("money: more decimals than the currency has")
)

// Ungroup takes the commas between thousands out of a number that a person typed: "1,234.5" becomes
// "1234.5". Commas in other places are ErrSeparators: "12,50", "0,125" and "1.234,50". It does not
// look at anything else, so what it returns may still be no number.
func Ungroup(text string) (string, error) {
	whole, fraction, pointed := strings.Cut(text, ".")
	groups := strings.Split(whole, ",")
	first := strings.TrimLeft(groups[0], "+-")
	misplaced := strings.Contains(fraction, ",") || len(groups) > 1 && (first == "" || len(first) > 3 || first[0] == '0')
	for _, group := range groups[1:] {
		misplaced = misplaced || len(group) != 3
	}
	if misplaced {
		return "", fmt.Errorf("%w: %w", ErrInvalidAmount, ErrSeparators)
	}
	plain := strings.Join(groups, "")
	if pointed && fraction != "" {
		plain += "." + fraction
	}
	return plain, nil
}

// ReadTyped reads a number as a person types it, with a point before its decimals and commas, if any,
// between thousands, into minor units. It is the only reader of typed numbers, so that every field
// gives the same answer to the same text. What is refused is ErrInvalidAmount, together with
// ErrSeparators, ErrOverflow or ErrTooPrecise when that is the reason.
func ReadTyped(text string, decimals int) (int64, error) {
	plain, err := Ungroup(text)
	if err != nil {
		return 0, err
	}
	value, err := ParseMinor(plain, decimals)
	if err == nil || errors.Is(err, ErrOverflow) {
		return value, err
	}
	whole, fraction, _ := strings.Cut(plain, ".")
	if len(fraction) > decimals && strings.Trim(whole+fraction, "+-0123456789") == "" {
		return 0, fmt.Errorf("%w: %w", ErrInvalidAmount, ErrTooPrecise)
	}
	return 0, err
}
