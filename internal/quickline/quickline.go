// SPDX-License-Identifier: MIT

// Package quickline reads a payment out of one typed line, such as "42 Whole Foods yesterday" or
// "€12 Café Nord". It is a small grammar that needs no service.
//
// What a person typed is never read as something else. A line that names a currency is in that currency,
// a number is read as in every amount field, and a line that could mean two things has a Doubt instead of
// an answer. Whoever calls it asks then.
//
// Pure Go without a clock: the day is a parameter.
package quickline

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/duedate"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Doubt is why a line cannot be booked as it stands.
type Doubt string

// The doubts.
const (
	NoAmount    Doubt = "noAmount"    // no number can be the amount
	Amounts     Doubt = "amounts"     // more than one number can be the amount
	DayOrAmount Doubt = "dayOrAmount" // About can be a day or an amount
	Unclear     Doubt = "unclear"     // About fits several currencies of the household, which are in Codes
	NoSuch      Doubt = "noSuch"      // the household has no account in the currency that About names
	TwoKinds    Doubt = "twoKinds"    // About names two currencies
	Moves       Doubt = "moves"       // the line speaks of money between own accounts
)

// Direction is which way a line says that the money goes.
type Direction int

// The directions.
const (
	Unsaid Direction = iota
	Out
	In
)

// Household is what the reader has to know.
type Household struct {
	// Codes are the currencies of the accounts that a payment can go to.
	Codes []string
	// Usual is the currency that a number is in when a line names none. There "20 Dollar Tree" is a shop,
	// and elsewhere it is about dollars.
	Usual string
	// Shop reports whether a payee of this name is known. A word for money at the start of such a name, as in
	// "20 Euro Car Parts", is no currency. It may be nil.
	Shop func(name string) bool
	// Days is how the person who types writes a day.
	Days duedate.How
	// DecimalComma says that this person types a comma before the decimals: "12,50" is 12.50.
	DecimalComma bool
}

// Reading is what a line says. With a Doubt there is no Number, and what else is there is what was clear all
// the same.
type Reading struct {
	Doubt Doubt
	About string
	Codes []string

	// Number is the amount as it was typed, without its sign and currency. A sum such as "12+8.50" is one.
	Number string
	// Code is the currency that the line names, or empty.
	Code string
	Way  Direction
	// Words are the line without the amount, its currency and the day.
	Words string
	// Payee is Words without what only leads to a name, such as "spent" and "at", with capitals.
	Payee string
	// Day is the day that the line names, or zero.
	Day time.Time
}

// Amount reads the number of a line in the currency of the account it goes to.
func (r Reading) Amount(units currency.Units, code string) (int64, error) {
	amount, err := units.ReadTyped(r.Number, code)
	if err == nil && amount < 0 { // a sum such as "5 - 8" says neither in nor out
		return 0, money.ErrInvalidAmount
	}
	return amount, err
}

// line is a line that is being read. Everything points to its words.
type line struct {
	words   []string
	home    Household
	asTyped bool // nothing but the amount and its currency is taken out
	numbers []number
	marks   map[int]string // what names a currency and is not written on a number
	marked  map[int]bool   // the words that belong to marks
	kept    []bool         // the words that are no day
}

// written undoes what the app does to a minus sign, and keeps a point in the middle from looking like
// the mark of this package.
var written = strings.NewReplacer("\u2212", "-", "\u2060", "", hidden, " ")

// hidden stands for a word that has nothing to do with the day.
const hidden = "\u00b7"

// Read reads a line on the day of now. With asTyped only the amount and its currency are taken out of the
// words, so there is no Day.
func Read(text string, now time.Time, asTyped bool, home Household) Reading {
	l := &line{words: strings.Fields(written.Replace(text)), home: home, asTyped: asTyped}
	if !asTyped && l.moves() {
		return Reading{Doubt: Moves}
	}
	l.joinSums()
	l.find()
	clear := slices.DeleteFunc(slices.Clone(l.numbers), func(n number) bool { return !n.clear() && !l.besideMark(n) })
	if len(clear) > 1 {
		return Reading{Doubt: Amounts}
	}
	day, doubt := l.day(now, clear)
	if doubt != nil {
		return *doubt
	}
	amount, doubt := l.choose(clear)
	if doubt != nil {
		return *doubt
	}
	out := Reading{Way: amount.way, Day: day, Words: l.rest(amount)}
	if out.Code, doubt = l.currency(amount); doubt != nil {
		out.Doubt, out.About, out.Codes = doubt.Doubt, doubt.About, doubt.Codes
	} else {
		out.Number = amount.text
	}
	out.Payee = title(clean(out.Words, home.Days.Spanish))
	if out.Way == Unsaid && !asTyped && income(out.Words, home.Days.Spanish) {
		out.Way = In
	}
	return out
}

// day takes the day out of the words. A number that is clearly the amount is no part of it: "$4 May Deli".
func (l *line) day(now time.Time, clear []number) (time.Time, *Reading) {
	l.kept = slices.Repeat([]bool{true}, len(l.words))
	if l.asTyped || len(l.words) == 0 {
		return time.Time{}, nil
	}
	words := slices.Clone(l.words)
	for _, n := range clear {
		words[n.at] = hidden
	}
	if i := betweenDays(words, l.home.Days); i >= 0 {
		return time.Time{}, &Reading{Doubt: DayOrAmount, About: l.words[i]}
	}
	read := l.home.Days.ParsePast(strings.Join(words, " "), now)
	if read.Matched != "" {
		copy(l.kept, read.Kept)
	}
	return read.Due, nil
}

// choose returns the number that is the amount.
func (l *line) choose(clear []number) (number, *Reading) {
	left := slices.DeleteFunc(slices.Clone(l.numbers), func(n number) bool { return !l.kept[n.at] })
	cents := slices.DeleteFunc(slices.Clone(left), func(n number) bool { return !hundredths.MatchString(n.text) })
	var amount number
	switch {
	case len(left) == 0:
		return number{}, &Reading{Doubt: NoAmount}
	case len(clear) == 1:
		amount = clear[0]
	case len(left) == 1:
		amount = left[0]
	case len(cents) == 1:
		amount = cents[0]
	default:
		return number{}, l.torn(left)
	}
	others := slices.DeleteFunc(slices.Clone(left), func(n number) bool { return n.at == amount.at })
	if !l.asTyped {
		if len(clear) == 0 && amount.day && (l.afterOn(amount) || strings.HasSuffix(l.words[amount.at], ".")) {
			return number{}, &Reading{Doubt: DayOrAmount, About: l.words[amount.at]}
		}
		for i, word := range l.words {
			if l.kept[i] && slashed.MatchString(strings.Trim(word, ",;:!?()")) {
				return number{}, &Reading{Doubt: DayOrAmount, About: word}
			}
		}
		for _, n := range others {
			if n.day || l.afterOn(n) {
				return number{}, &Reading{Doubt: DayOrAmount, About: l.words[n.at]}
			}
		}
	}
	for _, n := range others { // a whole number belongs to the name, as in "7 Eleven"
		if !whole.MatchString(n.text) || l.oneNumber(amount, n) || l.apart(amount, n) {
			return number{}, &Reading{Doubt: Amounts}
		}
	}
	return amount, nil
}

// torn is the doubt about several numbers that can all be the amount.
func (l *line) torn(numbers []number) *Reading {
	if i := slices.IndexFunc(numbers, func(n number) bool { return !l.asTyped && (n.day || l.afterOn(n)) }); i >= 0 {
		return &Reading{Doubt: DayOrAmount, About: l.words[numbers[i].at]}
	}
	return &Reading{Doubt: Amounts}
}

// currency returns the currency of the household that the line names for its amount.
func (l *line) currency(amount number) (string, *Reading) {
	named := strings.Fields(amount.mark)
	for _, i := range slices.Sorted(maps.Keys(l.marks)) {
		// Beside a sign on the amount, a code elsewhere may be a part of the name: "$20 Autodesk CAD".
		if mark := l.marks[i]; amount.mark == "" || l.beside(i, amount) || slices.Contains(l.home.Codes, strings.ToUpper(mark)) {
			named = append(named, mark)
		}
	}
	if len(named) == 0 {
		return "", nil
	}
	about := strings.Join(slices.Compact(slices.Clone(named)), " ")
	fits := func(code string) bool {
		return !slices.ContainsFunc(named, func(mark string) bool { return !currency.Fits(mark, code) })
	}
	here := slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(l.home.Codes))), func(code string) bool { return !fits(code) })
	switch {
	case len(here) == 1:
		return here[0], nil
	case len(here) > 1:
		return "", &Reading{Doubt: Unclear, About: about, Codes: here}
	case len(named) > 1 && !slices.ContainsFunc(currency.Codes(), fits):
		return "", &Reading{Doubt: TwoKinds, About: about}
	}
	return "", &Reading{Doubt: NoSuch, About: about}
}

// rest are the words that are left without the amount, what names its currency and the day.
func (l *line) rest(amount number) string {
	var out []string
	for i, word := range l.words {
		switch {
		case !l.kept[i] || i == amount.at:
		case l.marked[i] && (amount.mark == "" || l.beside(i, amount) || slices.Contains(l.home.Codes, strings.ToUpper(l.marks[i]))):
			if last := len(out) - 1; i == len(l.words)-1 && last >= 0 && in[strings.ToLower(out[last])] {
				out = out[:last] // "in euros"
			}
		default:
			out = append(out, word)
		}
	}
	return strings.Trim(strings.Join(out, " "), " ,;:-+")
}
