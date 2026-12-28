// SPDX-License-Identifier: MIT

package statement

import (
	"cmp"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/ofx"
)

// Reading says how the values of a file are to be read.
type Reading struct {
	Layout Layout
	// Order is that of day and month in days such as 03/04/2026.
	Order DateOrder
	// Decimal is the decimal mark, or 0 when each amount shows it.
	Decimal rune
	// Turned says that the file writes what is spent without a minus, and what is paid back with one.
	Turned bool
	// Card says that the account is a credit card.
	Card bool
}

// Doubt is something the file does not settle by itself.
type Doubt struct {
	// Example is a value that can be read in two ways, or empty.
	Example string
	// Settled says that other values in the file show how it is meant.
	Settled bool
}

// Open reports whether a person has to say how the values are to be read.
func (d Doubt) Open() bool { return d.Example != "" && !d.Settled }

// Doubts are what a person may have to say before the lines can be read.
type Doubts struct {
	Order, Decimal Doubt
	// Sign is open when no amount in the file has a sign and nothing else says its direction.
	Sign Doubt
}

// Flaw says why a line cannot be read.
type Flaw string

// The flaws.
const (
	BadDay    Flaw = "day"
	BadAmount Flaw = "amount"
	NoText    Flaw = "text"
	TooShort  Flaw = "short"
)

// Line is what a line of a file says. With a Flaw, the values that could be read are still there.
type Line struct {
	Number int
	Raw    string
	// BankID is the bank's own number for the transaction.
	BankID string
	Day    time.Time
	Text   string
	// Amount is what the line does to the account, in minor units.
	Amount             int64
	HasAmount          bool
	Balance            int64
	HasBalance         bool
	Currency, Category string
	// Mark is the sign or code of a currency that is written on the amount itself, or empty.
	Mark string
	Flaw Flaw
}

// Settle finds out how a table is to be read, and what it leaves open.
func (s Source) Settle(decimals int) (Reading, Doubts) {
	r := Reading{Layout: LayoutOf(s.Header)}
	switch {
	case s.Separator == 0:
		r.Layout = NoLayout()
		r.Layout.Day, r.Layout.Text, r.Layout.Amount, r.Layout.Balance = 0, 1, 2, 3
	case !r.Layout.Usable():
		r.Layout = s.guess()
	}
	return s.Doubts(r, decimals)
}

// Doubts looks at the columns of r and returns it with what their values show about the order of day
// and month and the decimal mark, and with what they leave open.
func (s Source) Doubts(r Reading, decimals int) (Reading, Doubts) {
	var d Doubts
	order, monthFirst, dayFirst := s.order(r.Layout.Day)
	d.Order = Doubt{Example: order, Settled: monthFirst != dayFirst && min(monthFirst, dayFirst) == 0}
	r.Order = MonthDay
	if dayFirst > monthFirst {
		r.Order = DayMonth
	}
	dots, commas := 0, 0
	for _, line := range s.Lines {
		for _, i := range []int{r.Layout.Amount, r.Layout.Out, r.Layout.In, r.Layout.Balance} {
			clue, open := numberFormatClue(at(line.Cells, i), decimals)
			switch {
			case open:
				d.Decimal.Example = cmp.Or(d.Decimal.Example, at(line.Cells, i))
			case clue.DecimalSep == '.':
				dots++
			case clue.DecimalSep == ',':
				commas++
			}
		}
	}
	d.Decimal.Settled = dots != commas && min(dots, commas) == 0
	r.Decimal = 0
	switch {
	case !d.Decimal.Settled:
	case commas > 0:
		r.Decimal = ','
	default:
		r.Decimal = '.'
	}
	d.Sign.Example = s.unsigned(r.Layout)
	return r, d
}

// order returns a day that can be read in two ways, and how many can be read in one order only.
func (s Source) order(column int) (example string, monthFirst, dayFirst int) {
	o := s.dayOptions()
	for _, line := range s.Lines {
		day := at(line.Cells, column)
		parts, separator := numbers(withoutTime(day))
		if parts == nil || len(parts[0]) == 4 || separator == '.' {
			continue
		}
		_, month := readDay(day, MonthDay, o)
		_, other := readDay(day, DayMonth, o)
		switch {
		case month == nil && other == nil:
			if readsBothWays(day, o) {
				example = cmp.Or(example, day)
			}
		case month == nil:
			monthFirst++
		case other == nil:
			dayFirst++
		}
	}
	return example, monthFirst, dayFirst
}

// unsigned returns an amount of a file that writes all of them without a sign and does not say their
// direction anywhere, or nothing.
func (s Source) unsigned(l Layout) (example string) {
	if l.Amount < 0 || s.directed(l) {
		return ""
	}
	for _, line := range s.Lines {
		amount := at(line.Cells, l.Amount)
		if signed(amount) {
			return ""
		}
		if strings.ContainsAny(amount, "123456789") {
			example = cmp.Or(example, amount)
		}
	}
	return example
}

func at(cells []string, i int) string {
	if i < 0 || i >= len(cells) {
		return ""
	}
	return strings.TrimSpace(cells[i])
}

// signed reports whether an amount says its own direction.
func signed(amount string) bool {
	upper := strings.ToUpper(amount)
	return strings.ContainsAny(amount, "-+(\u2212") || strings.HasSuffix(upper, "DR") || strings.HasSuffix(upper, "CR")
}

// direction returns 1 for a word that means money in, -1 for money out, and 0 for one that does not say.
// A payment is money in on a card's statement and money out on any other.
func direction(word string, card bool) int64 {
	if strings.EqualFold(word, "payment") {
		word = "debit"
		if card {
			word = "credit"
		}
	}
	switch way, ok := amountmath.DirectionOf(word); {
	case !ok:
		return 0
	case way == amountmath.In:
		return 1
	}
	return -1
}

// directed reports whether a column says the direction of every amount.
func (s Source) directed(l Layout) bool {
	return l.Direction >= 0 && !slices.ContainsFunc(s.Lines, func(line SourceLine) bool {
		return at(line.Cells, l.Amount) != "" && direction(at(line.Cells, l.Direction), false) == 0
	})
}

func (s Source) dayOptions() dayOptions {
	return dayOptions{serial: s.Spreadsheet, from1904: s.From1904, last: s.Last}
}

// reader holds what is the same for every line of a file.
type reader struct {
	Source
	Reading
	decimals int
	day      dayOptions
	// directed says that a column has the direction of each amount.
	directed bool
	// outNegative says that the column for money out writes every amount with a minus.
	outNegative bool
}

// Read reads every line of a table. The result has as many lines as the source.
func (s Source) Read(r Reading, decimals int) []Line {
	in := reader{Source: s, Reading: r, decimals: decimals, day: s.dayOptions()}
	in.directed = r.Layout.Amount >= 0 && s.directed(r.Layout) &&
		!slices.ContainsFunc(s.Lines, func(line SourceLine) bool { return signed(at(line.Cells, r.Layout.Amount)) })
	in.outNegative = !slices.ContainsFunc(s.Lines, func(line SourceLine) bool {
		out, ok := in.value(at(line.Cells, r.Layout.Out))
		return ok && out > 0
	})
	out := make([]Line, 0, len(s.Lines))
	for _, line := range s.Lines {
		out = append(out, in.line(line))
	}
	return out
}

func (r reader) line(source SourceLine) Line {
	l, cells := r.Layout, source.Cells
	line := Line{
		Number: source.Number, Raw: source.Raw, Text: strings.Join(strings.Fields(at(cells, l.Text)), " "),
		Currency: strings.ToUpper(at(cells, l.Currency)), Category: at(cells, l.Category),
	}
	var dayErr error
	line.Day, dayErr = readDay(at(cells, l.Day), r.Order, r.day)
	line.Amount, line.HasAmount = r.amount(cells)
	for _, column := range []int{l.Amount, l.Out, l.In} {
		if marks := currency.Marks(at(cells, column)); line.Mark == "" && len(marks) > 0 {
			line.Mark = marks[0]
		}
	}
	line.Balance, line.HasBalance = r.value(at(cells, l.Balance))
	switch {
	case len(cells) <= l.Day || len(cells) <= max(l.Amount, min(l.Out, l.In)):
		line.Flaw = TooShort
	case dayErr != nil:
		line.Flaw = BadDay
	case !line.HasAmount:
		line.Flaw = BadAmount
	case line.Text == "":
		line.Flaw = NoText
	}
	return line
}

// amount returns what a line does to the account.
func (r reader) amount(cells []string) (int64, bool) {
	amount, ok := int64(0), false
	if r.Layout.Amount >= 0 {
		if amount, ok = r.value(at(cells, r.Layout.Amount)); ok && r.directed {
			amount *= direction(at(cells, r.Layout.Direction), r.Card)
		}
	} else {
		amount, ok = r.outAndIn(at(cells, r.Layout.Out), at(cells, r.Layout.In))
	}
	if r.Turned {
		amount = -amount
	}
	return amount, ok
}

// outAndIn reads a pair of columns. A sign there says that something was taken back, so -5.00 in the
// column for money out is 5.00 in, unless the bank writes everything in that column with a minus.
func (r reader) outAndIn(outText, inText string) (int64, bool) {
	out, okOut := r.value(outText)
	in, okIn := r.value(inText)
	switch {
	case outText != "" && !okOut, inText != "" && !okIn, !okOut && !okIn, out != 0 && in != 0:
		return 0, false
	case out == 0:
		return in, true
	case r.outNegative:
		return out, true
	}
	return -out, true
}

func (r reader) value(cell string) (int64, bool) {
	separators := amountmath.Separators{Decimal: r.Decimal}
	if r.Spreadsheet {
		if exact, ok := fifteenDigits(cell); ok {
			cell, separators.Decimal = exact, '.'
		}
	}
	minor, err := amountmath.Read(cell, r.decimals, separators)
	// The smallest number of all has no opposite.
	return minor, err == nil && minor != math.MinInt64
}

// fifteenDigits returns a number as a spreadsheet shows it. Excel stores 45.99 as the nearest binary
// fraction and may write that into the file, as 45.990000000000002, but it keeps 15 digits only.
func fifteenDigits(cell string) (string, bool) {
	if cell == "" || len(cell) > 40 || strings.Trim(cell, "0123456789.-eE+") != "" {
		return "", false
	}
	if _, exponent, ok := strings.Cut(strings.ToUpper(cell), "E"); ok && len(strings.Trim(exponent, "+-")) > 2 {
		return "", false
	}
	v, ok := new(big.Rat).SetString(cell)
	if !ok {
		return "", false
	}
	whole := len(new(big.Int).Quo(new(big.Int).Abs(v.Num()), v.Denom()).String())
	text := v.FloatString(max(0, 15-whole))
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text, true
}

// ReadAccount reads the transactions of an OFX statement. The result has as many lines as the
// statement has transactions.
func ReadAccount(account ofx.Statement, turned bool, decimals int) []Line {
	out := make([]Line, 0, len(account.Transactions))
	for i, t := range account.Transactions {
		line := Line{
			Number: i + 1, Raw: t.Raw, BankID: t.ID, Text: strings.Join(strings.Fields(t.Text()), " "),
			Currency: cmp.Or(t.CurrencyCode, account.Currency),
		}
		var dayErr, amountErr error
		line.Day, dayErr = ofx.ParseDay(t.Posted)
		line.Amount, amountErr = ofx.ParseAmount(t.Amount, decimals)
		line.HasAmount = amountErr == nil && line.Amount != math.MinInt64
		if turned {
			line.Amount = -line.Amount
		}
		switch {
		case dayErr != nil:
			line.Flaw = BadDay
		case !line.HasAmount:
			line.Flaw = BadAmount
		case line.Text == "":
			line.Flaw = NoText
		}
		out = append(out, line)
	}
	return out
}

// Day reads one day of the file in an order of day and month, to show what an example can mean.
func (s Source) Day(text string, order DateOrder) (time.Time, error) {
	return readDay(text, order, s.dayOptions())
}

// Amount reads one amount of the file with a decimal mark, to show what an example can mean.
func (s Source) Amount(text string, mark rune, decimals int) (int64, bool) {
	return reader{Source: s, Reading: Reading{Decimal: mark}, decimals: decimals}.value(text)
}
