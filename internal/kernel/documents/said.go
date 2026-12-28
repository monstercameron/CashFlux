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
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// badCurrency marks a line in another currency than the account. It is one more statement.Flaw.
const badCurrency statement.Flaw = "currency"

// said is what the lines of an import say, one for each line. Amounts are money into the account in
// minor units, whatever sign the account books them with.
type said struct {
	code    string // the currency of the account, or of the file while that is not known
	units   currency.Units
	source  statement.Source
	reading statement.Reading
	doubts  statement.Doubts
	// file is what the file says, with every amount in the decimals of code: the keys of lines are made of it, and
	// they never change. lines is what counts, each amount in the currency of its line and corrected by a person.
	// before is what each of lines was before that.
	file, lines, before []statement.Line
}

// source returns the lines of the file as they were split.
func (in *imported) source(whole bool) statement.Source {
	s := statement.Source{Header: in.Header, Separator: in.Separator, Spreadsheet: in.Spreadsheet, From1904: in.From1904, Whole: whole,
		Last: in.Last, LastDayFirst: in.LastDayFirst, Shown: in.Shown}
	for _, l := range in.lines {
		if l.Number > 0 {
			s.Lines = append(s.Lines, statement.SourceLine{Number: l.Number, Raw: l.Raw, Cells: s.Cut(l.Raw), Section: l.Section})
		}
	}
	return s
}

// say reads the lines for an account. Without one, the currency of the file or that of the household
// serves for what the lines do not say.
func (in *imported) say(account domain.Account, known bool, base string, units currency.Units) said {
	switch {
	case in.Kind != Statement:
		return in.sayPurchases()
	case known:
		return in.sayIn(account.Currency, account, true, units)
	}
	out := in.sayIn(cmp.Or(in.Currency, base), account, false, units)
	if only := onlyCurrency(out.file, out.code); in.Currency == "" && only != "" && only != out.code {
		return in.sayIn(only, account, false, units)
	}
	return out
}

// sayIn reads the lines of a statement in the decimals of a currency, and those that say another one in its own.
func (in *imported) sayIn(code string, account domain.Account, known bool, units currency.Units) said {
	decimals := units.Decimals(code)
	turned := in.Answers[QuestionSign] == SignPlus
	out := said{code: code, units: units}
	var read func(decimals int) []statement.Line
	if in.Bank {
		statementOf := ofx.Statement{Currency: in.Currency}
		for _, l := range in.lines {
			if l.Bank != nil {
				statementOf.Transactions = append(statementOf.Transactions, *l.Bank)
			}
		}
		out.reading.Turned = turned
		read = func(decimals int) []statement.Line { return statement.ReadAccount(statementOf, turned, decimals) }
		out.file = read(decimals)
	} else {
		out.source = in.source(currency.Valid(code) && decimals == 0)
		out.source.DecimalsOf = func(own, mark string) int { return units.Decimals(currencyOf(own, mark, code)) }
		out.reading, out.doubts, out.file = in.table(out.source, decimals, account, known)
		read = func(decimals int) []statement.Line { return out.source.Read(out.reading, decimals) }
	}
	own := out.inOwn(read)
	if known && in.Answers[QuestionSign] == "" && out.doubts.Sign.Example == "" && !out.doubts.Said {
		out.doubts.Sign.Example = out.contrary(account, slices.DeleteFunc(slices.Clone(own), out.foreign), code, in.Bank || out.reading.Layout.Amount >= 0)
	}
	next := 0
	for _, l := range in.lines {
		var read statement.Line
		if l.Number > 0 && next < len(own) {
			read = own[next]
			if l.Number == in.CutLine {
				// Half a day or half an amount can look like another one.
				out.file[next].Flaw, read.Flaw = statement.TooShort, statement.TooShort
			}
			next++
			read.Raw, read.Text = l.Raw, plainname.Clean(read.Text) // the keys are made of file
			// That it is in another currency also explains why its amount cannot be read.
			foreign := out.foreign(read) && (known || !currency.Valid(read.Currency))
			switch {
			case read.Flaw != "" && !(foreign && read.Flaw == statement.BadAmount) || read.CalledOff != "" && read.Amount == 0:
			case l.Bad != "":
				read.Flaw = l.Bad
			case foreign:
				read.Flaw = badCurrency
			case read.Amount == 0:
				read.Flaw = statement.BadAmount
			}
		}
		out.before = append(out.before, read)
		if l.Edit != nil {
			read.Day, read.Text, read.Amount, read.HasAmount, read.Flaw = l.Edit.Day, l.Edit.Text, l.Edit.Amount, true, ""
			read.Currency = code // whatever the file says: it is what the account was charged
		}
		out.lines = append(out.lines, read)
	}
	return out
}

// contrary returns an example amount when a card file appears to write purchases above zero: either a
// card repayment came out negative, or most non-repayment lines in a single-amount file are positive.
func (s said) contrary(account domain.Account, lines []statement.Line, code string, singleAmount bool) string {
	return importdraft.ContraryCardSign(account, lines, code, s.units, singleAmount)
}

// table reads the lines of a file with columns, as the file and the answers say.
func (in *imported) table(source statement.Source, decimals int, account domain.Account, known bool) (statement.Reading, statement.Doubts, []statement.Line) {
	whole := source
	if in.CutLine > 0 && len(source.Lines) > 1 { // Half a value says nothing about the others.
		whole.Lines = slices.DeleteFunc(slices.Clone(source.Lines), func(l statement.SourceLine) bool { return l.Number == in.CutLine })
	}
	reading, doubts := whole.Settle(decimals)
	if in.Columns != nil {
		reading.Layout = in.Columns.Beside(whole.Header)
		reading, doubts = whole.Doubts(reading, decimals)
	}
	// An answer stands as a choice between the two ways the example can be read.
	if choice := in.Answers[QuestionOrder]; choice != "" {
		reading.Order, doubts.Order.Settled = statement.DateOrder(choice), true
	}
	if choice := in.Answers[QuestionDecimal]; choice != "" {
		reading.Decimal, doubts.Decimal.Settled = rune(choice[0]), true
	}
	reading.Turned, reading.Answered = in.Answers[QuestionSign] == SignPlus, in.Answers[QuestionSign] != ""
	if known {
		reading.Card, reading.Debt = account.Type == domain.TypeCreditCard, account.IsLiability()
	}
	if known && in.ReadBy == "" { // What a service took for the wrong sign is asked about, also when the balances show it.
		read := func(raw string) *int64 { return in.written(raw, account, reading.Decimal, decimals) }
		reading.Opening, reading.Closing = in.stated(cmp.Or(in.Start, read(in.StartRaw)), account), in.stated(cmp.Or(in.End, read(in.EndRaw)), account)
	}
	reading.Words, reading.Told = in.words(), in.told()
	reading, doubts = whole.Directions(reading, doubts, decimals)
	if in.Answers[QuestionSign] != "" {
		doubts.Sign.Settled = true
	}
	if in.ReadBy != "" {
		doubts.Sign, doubts.Said, doubts.Words = statement.Doubt{}, false, nil // It was told which sign to give. What looks contrary is still asked.
	}
	return reading, doubts, source.Read(reading, decimals)
}

// words are the meanings that a person gave to words in the column of directions.
func (in *imported) words() map[string]statement.Meaning {
	out := map[string]statement.Meaning{}
	for kind, choice := range in.Answers {
		if word, ok := strings.CutPrefix(string(kind), string(QuestionWord)+":"); ok {
			out[word] = statement.Meaning(choice)
		}
	}
	return out
}

// told are the directions that a person gave to single lines, by their number in the file.
func (in *imported) told() map[int]statement.Meaning {
	out := map[int]statement.Meaning{}
	for _, l := range in.lines {
		if l.Direction != "" {
			out[l.Number] = l.Direction
		}
	}
	return out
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
			read.Amount += read.Fee // An earlier version left the fee out, and its lines are the same ones.
			switch {
			case read.Flaw != "" && read.Flaw != statement.NoText:
				parts = append(parts, "raw", words(l.Raw))
			case read.BankID != "":
				parts = append(parts, "id", read.BankID, day(read.Day), strconv.FormatInt(read.Amount, 10))
			default:
				parts = append(parts, "line", day(read.Day), strconv.FormatInt(read.Amount, 10), words(read.Text))
			}
			if read.CalledOff != "" { // A card is declined, and the same payment goes through a minute later.
				parts = append(parts, "called off")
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

// means reads the example for the decimal mark with one, as a choice shows it.
func (s said) means(mark rune) (choice string, ok bool) {
	example, decimals := s.doubts.Decimal.Example, s.units.Decimals(s.code)
	at := slices.IndexFunc(s.source.Lines, func(l statement.SourceLine) bool {
		return slices.ContainsFunc(l.Cells, func(cell string) bool { return strings.TrimSpace(cell) == example })
	})
	if at >= 0 { // It has the decimals of its line.
		decimals = s.source.DecimalsOf(s.file[at].Currency, s.file[at].Mark)
	}
	minor, ok := s.source.Amount(example, mark, decimals)
	return money.FormatMinor(minor, decimals), ok
}

// questions returns what can be settled about the whole file.
func (in *imported) questions(s said, accounts []Choice) []Question {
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
	account := Question{Kind: QuestionAccount, Example: cmp.Or(in.Part, in.Sheet), Options: accounts, Chosen: in.AccountID}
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
			if choice, ok := s.means(mark); ok {
				q.Options = append(q.Options, Choice{ID: choice})
				if mark == s.reading.Decimal && !q.Open {
					q.Chosen = choice
				}
			}
		}
		out = append(out, q)
	}
	out = append(out, s.wordQuestions()...)
	sign := Question{Kind: QuestionSign, Example: s.doubts.Sign.Example, Options: []Choice{{ID: SignMinus}, {ID: SignPlus}}, Open: s.doubts.Sign.Open()}
	if !sign.Open {
		sign.Chosen = SignMinus
		if s.reading.Turned {
			sign.Chosen = SignPlus
		}
	}
	// A service is told which sign to give, so there is nothing to show unless the lines look contrary. Where the
	// file says the direction itself, both answers would contradict it.
	if !s.doubts.Said && (in.ReadBy == "" || sign.Example != "" || in.Answers[QuestionSign] != "") {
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

// wordQuestions asks what each word stands for that says the direction of lines. One that the app knows, or that
// the balances of the file explain, is not open, and a person can still say otherwise.
func (s said) wordQuestions() []Question {
	var out []Question
	for _, word := range s.doubts.Words {
		q := Question{Kind: QuestionWord, Example: word.Text, Open: word.Means == ""}
		for _, means := range []statement.Meaning{statement.MeansIn, statement.MeansOut, statement.MeansEither} {
			q.Options = append(q.Options, Choice{ID: string(means) + ":" + statement.WordKey(word.Text)})
			if means == word.Means {
				q.Chosen = q.Options[len(q.Options)-1].ID
			}
		}
		out = append(out, q)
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
