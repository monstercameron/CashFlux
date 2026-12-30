// SPDX-License-Identifier: MIT

// Package receipttext reads the text of one receipt: the shop, the day, what was bought and the total.
package receipttext

import (
	"regexp"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// Receipt is what a receipt says. What cannot be read for certain is left empty, so that a person is
// asked: a day such as 03/04 is one of two days.
type Receipt struct {
	Shop  string
	Day   time.Time
	Total int64
	Lines []Line
}

// Line is one line of a receipt. Its amount is above zero for something bought and below for a
// discount.
type Line struct {
	Text   string
	Amount int64
}

var (
	// An amount ends a line. A letter after it names the tax.
	priced = regexp.MustCompile(`^(.*?)[\s:]+([-+(\x{2212}]?\s?[$£€¥]?\s?[-\x{2212}]?\d[\d.,']*\)?-?\s?[€£]?)(?:\s+[A-Z*]{1,2})?$`)
	total  = regexp.MustCompile(`(?i)^(?:grand |order |your )?total(?: due| paid| amount)?$|^(?:amount|balance) due$|^(?:gesamt|summe|totale|importe total|total ttc)$`)
	// between names a sum of lines that are already there.
	between = regexp.MustCompile(`(?i)^(?:sub ?-?total|total (?:savings|items|discount).*|items? sold|zwischensumme)$`)
	days    = regexp.MustCompile(`\b(?:\d{1,2}[/.-]\d{1,2}[/.-]\d{4}|\d{4}-\d{2}-\d{2}|[A-Z][a-z]{2,8}\.? \d{1,2}, ?\d{4}|\d{1,2} [A-Z][a-z]{2,8} \d{4})\b`)
)

// Read reads the text of a receipt whose amounts have so many decimals. ok is false when no line has
// an amount, or one has more than there can be. What comes after the total is how it was paid, and is no part of it.
func Read(text string, decimals int) (r Receipt, ok bool) {
	var sum int64
	for _, line := range strings.Split(text, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if r.Day.IsZero() {
			r.Day = dayIn(line)
		}
		name, amount, has := split(line, decimals)
		switch {
		case has && (money.Money{Amount: amount}).ExceedsMax():
			return Receipt{}, false
		case !has:
			if r.Shop == "" && strings.ContainsFunc(line, isLetter) && !days.MatchString(line) {
				r.Shop = line
			}
		case total.MatchString(name):
			if amount <= 0 {
				continue
			}
			r.Total = amount
			return r, true
		case between.MatchString(name):
		default:
			next, err := money.Add(sum, amount)
			if err != nil || (money.Money{Amount: next}).ExceedsMax() {
				return Receipt{}, false
			}
			sum = next
			r.Lines = append(r.Lines, Line{Text: name, Amount: amount})
		}
	}
	r.Total = sum
	return r, len(r.Lines) > 0 && sum > 0
}

// split returns the text and the amount of a line. A whole number is no amount in a currency with
// decimals: it is a count, a number of the shop or a year.
func split(line string, decimals int) (name string, amount int64, ok bool) {
	parts := priced.FindStringSubmatch(line)
	if parts == nil || !strings.ContainsFunc(parts[1], isLetter) {
		return "", 0, false
	}
	written := strings.TrimSpace(parts[2])
	if decimals > 0 && !strings.ContainsAny(written, ".,$£€¥") {
		return "", 0, false
	}
	amount, err := amountmath.Read(written, decimals, amountmath.Separators{})
	if err != nil {
		return "", 0, false
	}
	return strings.TrimRight(strings.TrimSpace(parts[1]), ":. "), amount, true
}

// dayIn returns the day in a line when it can only be one.
func dayIn(line string) time.Time {
	written := days.FindString(line)
	if written == "" {
		return time.Time{}
	}
	first, errFirst := statement.Source{}.Day(written, statement.MonthDay)
	second, errSecond := statement.Source{}.Day(written, statement.DayMonth)
	switch {
	case errFirst != nil && errSecond != nil, errFirst == nil && errSecond == nil && !first.Equal(second):
		return time.Time{}
	case errFirst != nil:
		return second
	}
	return first
}

func isLetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 0xBF }
