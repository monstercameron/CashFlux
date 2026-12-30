// SPDX-License-Identifier: MIT

package amountmath

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/money"
)

// ErrGrouping reports separators that do not split a number into thousands, as in 1,23.
var ErrGrouping = errors.New("amountmath: the separators are not in the places of thousands")

// ErrSigns reports an amount that says money in and money out at once.
var ErrSigns = errors.New("amountmath: the amount has conflicting signs")

// Separators says how a file or a person writes numbers. A zero value leaves it to each number:
//
//   - With both a dot and a comma, the last one is the decimal mark: 1.234,56 and 1,234.56.
//   - One that comes more than once separates thousands: 1.234.567.
//   - A single comma before exactly three digits separates thousands: 1,234 is not 1.234. A number
//     with a leading zero cannot have thousands, so 0,125 is a fraction.
//   - Any other single dot or comma is the decimal mark: 12,50 is 12.50, never 1250.
type Separators struct{ Decimal, Group rune }

// symbols are the currency signs that a written amount may have.
const symbols = "$£€¥"

// blanks separate thousands too: a space, the narrow and unbreakable ones, and apostrophes.
const blanks = " \u00a0\u2009\u202f'\u2019"

// minus turns a real minus sign into the typed one, without the joiner that keeps it on the line of
// its number.
var minus = strings.NewReplacer("\u2212", "-", "\u2060", "")

// Read returns the minor units of an amount as people, banks and models write it: with a currency
// sign, separators, a sign before or after it, parentheses or DR for money out, and CR for money in.
// It never rounds. What cannot be read for certain is an error, not a different amount.
func Read(text string, decimals int, sep Separators) (int64, error) {
	plain, out, err := Unsigned(text, decimals, sep)
	if err != nil {
		return 0, err
	}
	if out {
		plain = "-" + plain
	}
	return money.ParseMinor(plain, decimals)
}

// Unsigned splits a written amount into its number, in the form 1234.56, and whether it is money out.
// It is for text that goes into an amount field, where the account and its currency come later.
func Unsigned(text string, decimals int, sep Separators) (plain string, out bool, err error) {
	if len(text) > money.MaxAmountLength {
		return "", false, fmt.Errorf("%w: the text is too long", money.ErrInvalidAmount)
	}
	s := strings.TrimSpace(minus.Replace(text))
	in := false
	switch end := strings.ToUpper(s); {
	case strings.HasSuffix(end, "DR"):
		out, s = true, strings.TrimSpace(s[:len(s)-2])
	case strings.HasSuffix(end, "CR"):
		in, s = true, strings.TrimSpace(s[:len(s)-2])
	}
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		out, s = true, strings.TrimSpace(s[1:len(s)-1])
		if strings.ContainsAny(s, "+-") {
			return "", false, ErrSigns
		}
	}
	s = strings.TrimSpace(strings.TrimLeft(s, symbols))
	switch {
	case strings.HasPrefix(s, "-"):
		out, s = true, s[1:]
	case strings.HasPrefix(s, "+"):
		in, s = true, s[1:]
	case strings.HasSuffix(s, "-"):
		out, s = true, s[:len(s)-1]
	}
	if in && out || strings.ContainsAny(s, "+-") {
		return "", false, ErrSigns
	}
	plain, err = Plain(strings.TrimSpace(strings.Trim(strings.TrimSpace(s), symbols)), decimals, sep)
	return plain, out, err
}

// Plain returns a number without a sign in the form 1234.56. decimals is the precision of its
// currency, which settles what zeros after the decimal mark mean: 1234.00 is a whole number of yen.
func Plain(s string, decimals int, sep Separators) (string, error) {
	if decimals < 0 || decimals > money.MaxDecimals {
		return "", fmt.Errorf("%w: %w", money.ErrInvalidAmount, money.ErrInvalidPrecision)
	}
	mark := sep.Decimal
	if mark == 0 {
		mark = decimalMark(s, decimals)
	}
	whole, fraction := s, ""
	if mark != 0 {
		whole, fraction, _ = strings.Cut(s, string(mark))
	}
	if whole == "" && fraction == "" || !onlyDigits(fraction) {
		return "", fmt.Errorf("%w: not a number", money.ErrInvalidAmount)
	}
	whole, err := ungroup(whole, sep.Group, mark)
	if err != nil {
		return "", err
	}
	// Three zeros may be a thousand, so they are left for the caller to refuse.
	if extra := len(fraction) - decimals; extra > 0 && len(fraction) != 3 && strings.Trim(fraction[decimals:], "0") == "" {
		fraction = fraction[:decimals]
	}
	if fraction == "" {
		return whole, nil
	}
	return whole + "." + fraction, nil
}

// decimalMark returns the decimal mark of a number, or 0 when it has none.
func decimalMark(s string, decimals int) rune {
	dot, comma := strings.LastIndexByte(s, '.'), strings.LastIndexByte(s, ',')
	switch {
	case dot >= 0 && comma >= 0:
		if dot > comma {
			return '.'
		}
		return ','
	case dot < 0 && comma < 0:
		return 0
	}
	mark, at := '.', dot
	if comma >= 0 {
		mark, at = ',', comma
	}
	if strings.Count(s, string(mark)) > 1 {
		return 0
	}
	thousands := mark == ',' && len(s)-at-1 == 3 && !strings.ContainsAny(s[:at], blanks) && !(decimals == 3 && strings.Trim(s[:at], "0") == "")
	if thousands {
		return 0
	}
	return mark
}

// ungroup removes the separators of thousands. group is the only one allowed next to blanks, or 0
// for any. Groups of two before the last one are how thousands are written in India: 12,34,567.
func ungroup(whole string, group, mark rune) (string, error) {
	if onlyDigits(whole) {
		return whole, nil
	}
	var used rune
	for _, r := range whole {
		switch {
		case r >= '0' && r <= '9':
		case r == mark || !strings.ContainsRune(".,"+blanks, r):
			return "", fmt.Errorf("%w: not a number", money.ErrInvalidAmount)
		case used != 0 && r != used, group != 0 && r != group && !strings.ContainsRune(blanks, r):
			return "", ErrGrouping
		default:
			used = r
		}
	}
	groups := strings.Split(whole, string(used))
	first, last := groups[0], groups[len(groups)-1]
	middle := groups[1 : len(groups)-1]
	if first == "" || len(first) > 3 || first[0] == '0' || len(last) != 3 ||
		slices.ContainsFunc(middle, func(g string) bool { return len(g) != 3 && len(g) != 2 }) {
		return "", ErrGrouping
	}
	return strings.Join(groups, ""), nil
}

func onlyDigits(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
}
