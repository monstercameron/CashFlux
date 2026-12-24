// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ofx"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// badCurrency marks a line in another currency than the account. It is one more statement.Flaw.
const badCurrency statement.Flaw = "currency"

// said is what the lines of an import say, one for each line. Amounts are money into the account in
// its minor units, whatever sign the account books them with.
type said struct {
	code    string // the currency of the amounts
	units   currency.Units
	source  statement.Source
	reading statement.Reading
	doubts  statement.Doubts
	// file is what the file says, lines what counts after a person corrected it.
	file, lines []statement.Line
}

// source returns the lines of the file as they were split.
func (in *imported) source(whole bool) statement.Source {
	s := statement.Source{Header: in.Header, Separator: in.Separator, Spreadsheet: in.Spreadsheet, Last: in.Last, Whole: whole}
	for _, l := range in.lines {
		if l.Number > 0 {
			s.Lines = append(s.Lines, statement.SourceLine{Number: l.Number, Raw: l.Raw, Cells: s.Cut(l.Raw)})
		}
	}
	return s
}

// say reads the lines for an account. Without one, the currency of the file or that of the household
// serves to show them.
func (in *imported) say(account domain.Account, known bool, base string, units currency.Units) said {
	if in.Kind != Statement {
		return in.sayPurchases()
	}
	code := cmp.Or(in.Currency, base)
	if known {
		code = account.Currency
	}
	decimals := units.Decimals(code)
	turned := in.Answers[QuestionSign] == SignPlus
	out := said{code: code, units: units}
	if in.Bank {
		statementOf := ofx.Statement{Currency: in.Currency}
		for _, l := range in.lines {
			if l.Bank != nil {
				statementOf.Transactions = append(statementOf.Transactions, *l.Bank)
			}
		}
		out.reading.Turned = turned
		out.file = statement.ReadAccount(statementOf, turned, decimals)
	} else {
		out.source = in.source(currency.Valid(code) && decimals == 0)
		out.reading, out.doubts, out.file = in.table(out.source, decimals, turned, known && account.Type == domain.TypeCreditCard)
	}
	if known && in.Answers[QuestionSign] == "" && out.doubts.Sign.Example == "" {
		out.doubts.Sign.Example = out.contrary(account, out.file, code, in.Bank || out.reading.Layout.Amount >= 0)
	}
	next := 0
	for _, l := range in.lines {
		var read statement.Line
		if l.Number > 0 && next < len(out.file) {
			if l.Number == in.CutLine {
				// Half a day or half an amount can look like another one.
				out.file[next].Flaw = statement.TooShort
			}
			read = out.file[next]
			next++
			read.Raw = l.Raw
			switch {
			case read.Flaw != "":
			case l.Bad != "":
				read.Flaw = l.Bad
			case known && currency.Valid(read.Currency) && read.Currency != account.Currency:
				read.Flaw = badCurrency
			case read.Amount == 0:
				read.Flaw = statement.BadAmount
			}
		}
		if l.Edit != nil {
			read.Day, read.Text, read.Amount, read.HasAmount, read.Flaw = l.Edit.Day, l.Edit.Text, l.Edit.Amount, true, ""
		}
		out.lines = append(out.lines, read)
	}
	return out
}

// contrary returns an example amount when a card file appears to write purchases above zero: either a
// card repayment came out negative, or most non-repayment lines in a single-amount file are positive.
func (s said) contrary(account domain.Account, lines []statement.Line, code string, singleAmount bool) string {
	var firstPositive string
	positive, negative := 0, 0
	for _, line := range lines {
		if !line.HasAmount || line.Amount == 0 {
			continue
		}
		if line.Amount < 0 {
			if importdraft.IsLikelyCardRepayment(account, line.Text, -line.Amount) {
				return s.plain(line.Amount, code)
			}
			negative++
			continue
		}
		if account.Type == domain.TypeCreditCard && !importdraft.IsLikelyCardRepayment(account, line.Text, line.Amount) {
			positive++
			firstPositive = cmp.Or(firstPositive, s.plain(line.Amount, code))
		}
	}
	if singleAmount && account.Type == domain.TypeCreditCard && positive > negative {
		return firstPositive
	}
	return ""
}

// table reads the lines of a file with columns, as the file and the answers say.
func (in *imported) table(source statement.Source, decimals int, turned, card bool) (statement.Reading, statement.Doubts, []statement.Line) {
	whole := source
	if in.CutLine > 0 && len(source.Lines) > 1 { // Half a value says nothing about the others.
		whole.Lines = slices.DeleteFunc(slices.Clone(source.Lines), func(l statement.SourceLine) bool { return l.Number == in.CutLine })
	}
	reading, doubts := whole.Settle(decimals)
	if in.Columns != nil {
		reading.Layout = *in.Columns
		reading, doubts = whole.Doubts(reading, decimals)
	}
	reading.Turned, reading.Card = turned, card
	// An answer stands as a choice between the two ways the example can be read.
	if choice := in.Answers[QuestionOrder]; choice != "" {
		reading.Order, doubts.Order.Settled = statement.DateOrder(choice), true
	}
	if choice := in.Answers[QuestionDecimal]; choice != "" {
		reading.Decimal, doubts.Decimal.Settled = rune(choice[0]), true
	}
	if in.Answers[QuestionSign] != "" {
		doubts.Sign.Settled = true
	}
	if in.ReadBy != "" {
		doubts.Sign = statement.Doubt{} // It was told which sign to give. What looks contrary is still asked.
	}
	return reading, doubts, source.Read(reading, decimals)
}

// keys names every line so that the same line of another file gets the same name: by the account, the
// bank's own number if there is one, the day, the amount and the text. Equal lines are counted,
// because two coffees on one day are two payments. The names follow what the file says and not what
// a person corrected.
func (in *imported) keys(s said) []string {
	seen := map[string]int{}
	out := make([]string, 0, len(in.lines))
	next := 0
	for _, l := range in.lines {
		parts := []string{in.AccountID}
		switch {
		case in.Kind != Statement:
			parts = l.purchaseKey(in.ID)
		case l.Number == 0:
			parts = append(parts, "added", in.ID, l.ID)
		default:
			read := s.file[next]
			next++
			switch {
			case read.Flaw != "" && read.Flaw != statement.NoText:
				parts = append(parts, "raw", words(l.Raw))
			case read.BankID != "":
				parts = append(parts, "id", read.BankID, day(read.Day), strconv.FormatInt(read.Amount, 10))
			default:
				parts = append(parts, "line", day(read.Day), strconv.FormatInt(read.Amount, 10), words(read.Text))
			}
		}
		key := strings.Join(parts, "\x1f")
		seen[key]++
		if n := seen[key]; n > 1 {
			key += "\x1f" + strconv.Itoa(n)
		}
		out = append(out, key)
	}
	return out
}

// words returns a text without what differs between two files of one bank: capitals and spaces.
func words(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// signature is what a decision about a line is bound to.
func signature(l statement.Line) string {
	return hash(day(l.Day), strconv.FormatInt(l.Amount, 10), words(l.Text), string(l.Flaw))
}

// plain writes an amount for a choice, in the decimals of its currency.
func (s said) plain(minor int64, code string) string { return s.units.Plain(money.New(minor, code)) }

// questions returns what can be settled about the whole file.
func (in *imported) questions(s said, code string, accounts []Choice) []Question {
	receipt := Question{Kind: QuestionReceipt, Options: []Choice{{ID: Yes}, {ID: No}}, Chosen: No}
	if in.Kind == Receipt {
		receipt.Chosen = Yes
	}
	if in.Kind != Statement {
		var out []Question
		if in.Cut {
			out = append(out, in.end(s))
		}
		if in.Text != "" {
			out = append(out, receipt)
		}
		return out
	}
	account := Question{Kind: QuestionAccount, Example: in.Part, Options: accounts, Chosen: in.AccountID}
	account.Open = !slices.ContainsFunc(accounts, func(c Choice) bool { return c.ID == in.AccountID })
	out := []Question{account}
	if d := s.doubts.Order; d.Example != "" {
		q := Question{Kind: QuestionOrder, Example: d.Example, Open: d.Open()}
		for _, order := range []statement.DateOrder{statement.MonthDay, statement.DayMonth} {
			when, err := s.source.Day(d.Example, order)
			if err != nil {
				continue
			}
			choice := day(when)
			q.Options = append(q.Options, Choice{ID: choice})
			if order == s.reading.Order && !q.Open {
				q.Chosen = choice
			}
		}
		out = append(out, q)
	}
	if d := s.doubts.Decimal; d.Example != "" {
		q := Question{Kind: QuestionDecimal, Example: d.Example, Open: d.Open()}
		for _, mark := range []rune{'.', ','} {
			if minor, ok := s.source.Amount(d.Example, mark, s.units.Decimals(code)); ok {
				q.Options = append(q.Options, Choice{ID: s.plain(minor, code)})
				if mark == s.reading.Decimal && !q.Open {
					q.Chosen = s.plain(minor, code)
				}
			}
		}
		out = append(out, q)
	}
	sign := Question{Kind: QuestionSign, Example: s.doubts.Sign.Example, Options: []Choice{{ID: SignMinus}, {ID: SignPlus}}, Open: s.doubts.Sign.Open()}
	if !sign.Open {
		sign.Chosen = SignMinus
		if s.reading.Turned {
			sign.Chosen = SignPlus
		}
	}
	// A service is told which sign to give, so there is nothing to show unless the lines look contrary.
	if in.ReadBy == "" || sign.Example != "" || in.Answers[QuestionSign] != "" {
		out = append(out, sign)
	}
	if in.Text != "" {
		out = append(out, receipt)
	}
	if in.Cut {
		out = append(out, in.end(s))
	}
	return out
}

// end asks whether a file that ends too early may be used as it is.
func (in *imported) end(s said) Question {
	q := Question{Kind: QuestionEnd, Options: []Choice{{ID: Accept}}, Chosen: in.Answers[QuestionEnd]}
	q.Open = q.Chosen == ""
	lines := s.file
	if in.Kind != Statement {
		lines = s.lines
	}
	var first, last time.Time
	for _, l := range lines {
		if l.Day.IsZero() || l.Flaw == statement.TooShort {
			continue
		}
		if last = l.Day; first.IsZero() {
			first = l.Day
		}
	}
	if !s.doubts.Order.Open() { // Else the day is a guess.
		q.Example, q.Older = day(last), last.Before(first)
	}
	return q
}

func day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

// hash returns a short name for some values, the same on every device.
func hash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:16])
}
