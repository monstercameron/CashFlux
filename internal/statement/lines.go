// SPDX-License-Identifier: MIT

package statement

import (
	"cmp"
	"math"
	"math/big"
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
	// Turned says that the file writes what is spent without a minus, and what is paid back with one. It is
	// a person's answer, and counts only where the file does not say otherwise.
	Turned bool
	// Answered says that a person was asked about Turned, so that the balances of a debt do not decide it.
	Answered bool
	// Card says that the account is a credit card, and Debt that what it holds is owed.
	Card, Debt bool
	// Words are the meanings that a person gave to words in the column of directions, by WordKey.
	Words map[string]Meaning
	// Told are the directions that a person gave to single lines that were Undirected, by their number.
	Told map[int]Meaning
	// Opening and Closing are the balances that the file states, as money in the account, or nil.
	Opening, Closing *int64

	ways *ways // how the lines get their direction, once that is settled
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
	// Sign is open when nothing in the file says the direction of its amounts.
	Sign Doubt
	// Said reports that the file itself says the direction of its lines. Turning all of them around would
	// contradict it.
	Said bool
	// Words are the words that say the direction of its lines, when it is words that do. Of those without
	// a meaning a person has to say what they stand for.
	Words []Word
}

// Flaw says why a line cannot be read.
type Flaw string

// The flaws.
const (
	BadDay    Flaw = "day"
	BadAmount Flaw = "amount"
	NoText    Flaw = "text"
	TooShort  Flaw = "short"
	// Undirected is a line of which the file does not say whether money came or went. Its Amount goes the way of
	// the other lines, to propose it, and HasAmount is false.
	Undirected Flaw = "direction"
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
	// Fee is the part of the amount that the file has in a column for fees. It is zero or above when it was paid.
	Fee int64
	// CalledOff is the word of the bank when it says that the payment did not happen, such as "DECLINED".
	CalledOff string
	// WentThrough: the bank says that the payment is done, such as "COMPLETED".
	WentThrough bool
	// Pending: the bank says that the payment is on its way, such as "PENDING". Its amount can still change.
	Pending bool
	Flaw    Flaw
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
	default:
		r.Layout.Text = s.unnamedText(r.Layout)
	}
	return s.Doubts(r, decimals)
}

// Doubts looks at the columns of r and returns it with what their values show about the order of day
// and month and the decimal mark, and with what they leave open.
func (s Source) Doubts(r Reading, decimals int) (Reading, Doubts) {
	r.Layout.Direction = s.unnamedDirection(r.Layout)
	var d Doubts
	order, monthFirst, dayFirst := s.order(r.Layout.Day)
	d.Order = Doubt{Example: order, Settled: monthFirst != dayFirst && min(monthFirst, dayFirst) == 0}
	r.Order = MonthDay
	if dayFirst > monthFirst {
		r.Order = DayMonth
	}
	dots, commas := 0, 0
	for _, line := range s.Lines {
		decimals := s.decimalsOf(line, r.Layout, decimals)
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
	settled, d := s.Directions(r, d, decimals)
	settled.ways = nil // The caller may still say more about the file.
	return settled, d
}

// Directions settles how the lines get their direction, and returns d with what the file leaves open about
// it. Read does as the reading says that it returns, also for a source with more lines. Nothing that the
// reading says may change after it.
func (s Source) Directions(r Reading, d Doubts, decimals int) (Reading, Doubts) {
	w, sign, words := s.reader(r, decimals).settle()
	w = w.told(r.Told)
	r.ways, d.Sign, d.Said, d.Words = &w, sign, w.said, words
	r.Turned = w.sign < 0 && !w.byWord
	return r, d
}

// order returns a day that can be read in two ways, and how many can be read in one order only. A day without
// its year has two meanings also when only the end of the statement has them.
func (s Source) order(column int) (example string, monthFirst, dayFirst int) {
	o := s.dayOptions()
	for _, line := range s.Lines {
		day := at(line.Cells, column)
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
	switch s.Shown {
	case MonthDay:
		monthFirst++
	case DayMonth:
		dayFirst++
	}
	return example, monthFirst, dayFirst
}

// decimalsOf returns how many decimals the amounts of a line have. usual are those of the statement.
func (s Source) decimalsOf(line SourceLine, l Layout, usual int) int {
	if s.DecimalsOf == nil {
		return usual
	}
	return s.DecimalsOf(l.currencyOf(line.Cells))
}

// currencyOf returns what a line says about its currency: the code in the column for it, and the sign or code that
// is written on the amount itself. Both can be empty.
func (l Layout) currencyOf(cells []string) (code, mark string) {
	for _, column := range []int{l.Amount, l.Out, l.In} {
		if marks := currency.Marks(at(cells, column)); len(marks) > 0 {
			mark = marks[0]
			break
		}
	}
	return strings.ToUpper(at(cells, l.Currency)), mark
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

func (s Source) dayOptions() dayOptions {
	return dayOptions{serial: s.Spreadsheet, from1904: s.From1904, last: s.Last, lastDayFirst: s.LastDayFirst}
}

// reader holds what is the same for every line of a file.
type reader struct {
	Source
	Reading
	decimals int
	day      dayOptions
	// feeMinus says that the column for fees writes every amount with a minus.
	feeMinus bool
}

func (s Source) reader(r Reading, decimals int) reader {
	out := reader{Source: s, Reading: r, decimals: decimals, day: s.dayOptions()}
	for _, line := range s.Lines {
		if fee, ok := out.value(at(line.Cells, r.Layout.Fee)); ok && fee > 0 {
			return out
		}
	}
	out.feeMinus = true
	return out
}

// Read reads every line of a table, all with the same decimals. The result has as many lines as the source.
func (s Source) Read(r Reading, decimals int) []Line {
	if r.ways == nil {
		r, _ = s.Directions(r, Doubts{}, decimals)
	}
	s.DecimalsOf = nil
	in := s.reader(r, decimals)
	out := make([]Line, 0, len(s.Lines))
	for _, line := range s.Lines {
		out = append(out, in.line(line))
	}
	in.propose(out)
	return out
}

// propose gives the lines without a direction the amount that they have if they went the way of the others: of
// those with the same text, or else of most of them.
func (r reader) propose(lines []Line) {
	ways, all := map[string]int{}, 0
	for _, line := range lines {
		if line.HasAmount {
			way := cmp.Compare(line.Amount, 0)
			ways[WordKey(line.Text)] += way
			all += way
		}
	}
	told := map[int]Meaning{}
	for _, line := range lines {
		if line.Flaw == Undirected {
			told[line.Number] = MeansOut
			if cmp.Or(ways[WordKey(line.Text)], all) > 0 {
				told[line.Number] = MeansIn
			}
		}
	}
	w := r.ways.told(told)
	for i := range lines {
		if lines[i].Flaw == Undirected {
			lines[i].Amount, _ = r.effect(r.mark(r.entry(r.Source.Lines[i]), w), w)
		}
	}
}

func (r reader) line(source SourceLine) Line {
	l, cells := r.Layout, source.Cells
	line := Line{
		Number: source.Number, Raw: source.Raw, Text: strings.Join(strings.Fields(at(cells, l.Text)), " "),
		Category: at(cells, l.Category), CalledOff: calledOff(at(cells, l.State)), WentThrough: says(at(cells, l.State), wentThroughWords),
		Pending: says(at(cells, l.State), pendingWords),
	}
	var dayErr error
	line.Day, dayErr = readDay(at(cells, l.Day), r.Order, r.day)
	e := r.mark(r.entry(source), *r.ways)
	directed := true
	if e.readable {
		line.Amount, directed = r.effect(e, *r.ways)
		if line.HasAmount = directed; directed && !r.ways.noFee {
			line.Fee, _ = r.fee(cells)
		}
	}
	line.Currency, line.Mark = l.currencyOf(cells)
	line.Balance, line.HasBalance = e.balance, e.balanced
	switch {
	case len(cells) <= l.Day || len(cells) <= max(l.Amount, min(l.Out, l.In)):
		line.Flaw = TooShort
	case dayErr != nil:
		line.Flaw = BadDay
	case !directed && l.Amount >= 0 && r.feeRead(cells):
		line.Flaw = Undirected
	case !line.HasAmount:
		line.Flaw = BadAmount
	case line.Text == "":
		line.Flaw = NoText
	}
	return line
}

// fee is what a line took from the account beside its amount. A minus in the column says that a fee was
// given back, unless the bank writes all of them with one. It is false when it cannot be read.
func (r reader) fee(cells []string) (int64, bool) {
	text := at(cells, r.Layout.Fee)
	if text == "" {
		return 0, true
	}
	fee, ok := r.value(text)
	if r.feeMinus {
		fee = -fee
	}
	return fee, ok
}

func (r reader) feeRead(cells []string) bool { _, ok := r.fee(cells); return ok }

// outAndIn reads a pair of columns. A sign there says that something was taken back, so -5.00 in the
// column for money out is 5.00 in, unless the bank writes everything in that column with a minus.
func (r reader) outAndIn(outText, inText string, w ways) (int64, bool) {
	out, okOut := r.value(outText)
	in, okIn := r.value(inText)
	switch {
	case outText != "" && !okOut, inText != "" && !okIn, !okOut && !okIn, out != 0 && in != 0:
		return 0, false
	case out == 0 && w.inMinus:
		return -in, true
	case out == 0:
		return in, true
	case w.outMinus:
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
