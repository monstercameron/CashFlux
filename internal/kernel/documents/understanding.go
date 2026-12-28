// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importai"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// strangeDay marks a line that a service gave a day which cannot be on the statement. It is one more
// statement.Flaw.
const strangeDay statement.Flaw = "strange"

// besideDays is how far a day may lie outside the days of its statement: a card books what was bought in
// the period before. A wrong year is much further away.
const besideDays = 100

// understand takes what a service read in a file as the lines of the import, in the place of those it had. A
// statement of several accounts becomes one import for each. others is how many more that makes.
func understand(tx *kernel.Tx, in *imported, document importai.Document, service string) (others int, err error) {
	w, err := readWorld(tx, tx.Now())
	if err != nil {
		return 0, err
	}
	base := in.head
	base.layout, base.Text, base.Part, base.Alike = layout{}, "", "", false
	base.Unread, base.Locked, base.Held, base.ReadBy, base.Readings = false, false, true, service, in.Readings+1
	if document.Receipt || in.PaymentID != "" {
		if !document.Receipt {
			return 0, refuse("file", ProblemAnswer, in.File)
		}
		base.Kind, base.AccountID, base.Currency = Receipt, "", in.Currency
		*in = imported{head: base}
		in.lines = []line{{ID: "1", Number: 1, Purchase: in.receiptOf(w, document)}}
		return 0, nil
	}
	parts, lines := make([]*imported, len(document.Accounts)), 0
	for i, account := range document.Accounts {
		parts[i] = &imported{head: base}
		parts[i].tableOf(w, account)
		lines += len(account.Rows)
	}
	if lines > limits.Lines {
		return 0, refuse("file", ProblemAnswer, in.File)
	}
	if len(parts) > 1 {
		// One reading of the file is several imports now, which are answered and added one by one.
		for _, part := range parts {
			part.Held = false
		}
		if err := kernel.ClearValue(tx, kernel.Values, fileName(in.ID)); err != nil {
			return 0, err
		}
	}
	chosen := cmp.Or(in.AccountID, in.For)
	if a, ok := w.account[chosen]; !ok || a.Archived {
		chosen = "" // It went away since the file was chosen.
	}
	if err := storeParts(tx, in.ID, parts, chosen); err != nil {
		return 0, err
	}
	*in = *parts[0]
	return len(parts) - 1, nil
}

// receiptOf is a receipt as a service read it. An amount that cannot be read is 0, and then shows in
// what is open up to the total. Categories named by the service are kept as proposals until accepted.
func (in *imported) receiptOf(w *world, document importai.Document) *purchase {
	p := purchase{Shop: document.Shop, Day: plainDay(document.Day), Currency: in.Currency}
	if currency.Valid(document.Currency) {
		p.Currency = document.Currency
	}
	read := func(s string) int64 {
		minor, _ := plainAmount(s, p.Currency, w.units)
		return minor
	}
	for i, row := range document.Rows {
		x := part{ID: "1." + strconv.Itoa(i+1), Text: row.Description, Amount: read(row.Amount)}
		if id := w.categoryNamed(row.Category, -1); id != "" {
			x.ProposedID = id
		}
		p.Parts = append(p.Parts, x)
	}
	if p.Total = read(document.Total); p.Total == 0 {
		if rest, err := p.rest(); err == nil {
			if neg, err := money.Neg(rest); err == nil {
				p.Total = neg // There is no total, so it is the sum of the lines.
			}
		}
	}
	return &p
}

// plainDay reads a day as a service was told to write it, or returns zero.
func plainDay(s string) time.Time {
	when, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}
	}
	return when
}

// plainAmount reads an amount as a service was told to write it, or returns 0 and false.
func plainAmount(s, code string, units currency.Units) (int64, bool) {
	minor, err := amountmath.Read(s, units.Decimals(code), amountmath.Separators{Decimal: '.'})
	if err != nil {
		return 0, false
	}
	return minor, true
}

// tableOf keeps the lines that a service read for one account as a table, which is then read like any other.
// Categories named by the service are kept as proposals on each line rather than as a column of the file.
func (in *imported) tableOf(w *world, account importai.Account) {
	in.Kind, in.AccountID = Statement, ""
	in.Part = strings.TrimSpace(account.Name + " " + account.Number)
	if currency.Valid(account.Currency) {
		in.Currency = account.Currency
	}
	in.Begin, in.Until = plainDay(account.From), plainDay(account.To)
	if in.Until.Before(in.Begin) || in.Until.After(w.today.AddDate(0, 0, 1)) {
		in.Begin, in.Until = time.Time{}, time.Time{} // Nothing can be checked against that.
	}
	in.Header, in.Separator = []string{"Date", "Description", "Amount", "Currency"}, '\t'
	for i, row := range account.Rows {
		in.lines = append(in.lines, in.lineOf(w, i+1, row))
	}
	in.StartRaw, in.EndRaw, in.Printed = account.Start, account.End, true
	// The service was told how to write days and amounts, so there is nothing to ask.
	in.Answers = map[QuestionKind]string{QuestionDecimal: ".", QuestionOrder: string(statement.MonthDay)}
}

func (in *imported) lineOf(w *world, number int, row extract.Row) line {
	cells := []string{row.Date, row.Description, row.Amount, cmp.Or(row.Currency, in.Currency)}
	for i := range cells {
		cells[i] = strings.ReplaceAll(cells[i], `"`, "'") // A quote would join columns.
	}
	out := line{ID: strconv.Itoa(number), Number: number, Raw: strings.Join(cells, "\t")}
	if when := plainDay(row.Date); !when.IsZero() && in.strange(when, w.today) {
		out.Bad = strangeDay
	}
	if row.Category != "" {
		sign := int64(-1)
		if minor, _ := plainAmount(row.Amount, cmp.Or(row.Currency, in.Currency), w.units); minor > 0 {
			sign = 1
		}
		out.ProposedID = w.categoryNamed(row.Category, sign)
	}
	return out
}

// strange reports whether a day cannot be on the statement.
func (in *imported) strange(when, today time.Time) bool {
	if when.After(today.AddDate(0, 0, 1)) {
		return true // Nothing that is still to come is booked.
	}
	return !in.Begin.IsZero() && when.Before(in.Begin.AddDate(0, 0, -besideDays)) || !in.Until.IsZero() && when.After(in.Until.AddDate(0, 0, besideDays))
}

// miss is by how much all the lines that a service read miss the balances of the statement, whatever a
// person did with them since. It is 0 when they agree, and when that cannot be said (yet).
func (c compared) miss(in *imported) int64 {
	if in.ReadBy == "" || in.Kind != Statement {
		return 0
	}
	stated := c.balances(in)
	if stated == nil || stated.Off == nil || *stated.Off == 0 {
		return 0
	}
	amounts := make([]int64, len(c.verdicts))
	for i, v := range c.verdicts {
		if v.said.Flaw != "" && v.state != StateLeft {
			return 0 // It is asked about first.
		}
		amount, ok := c.effect(v)
		if !ok {
			return 0 // It was left out, and nobody knows what it was in the currency of the account.
		}
		amounts[i] = amount
	}
	off, err := statement.Off(*stated.Start, *stated.End, amounts)
	if err != nil {
		return 0
	}
	return off
}

// sumsQuestion asks whether lines that miss the statement may be used as they are. An answer holds as long as they
// miss it by the same amount. Nil when there is nothing to ask.
func (c compared) sumsQuestion(in *imported) *Question {
	off := c.miss(in)
	if off == 0 {
		return nil
	}
	amount := money.New(off, c.account.Currency)
	q := &Question{Kind: QuestionSums, Amount: &amount, Options: []Choice{{ID: Accept}}, Open: in.Answers[QuestionSums] != strconv.FormatInt(off, 10)}
	if !q.Open {
		q.Chosen = Accept
	}
	return q
}

// readsAgain reports whether a service can read the file of an import that has been read.
func (in *imported) readsAgain() bool { return in.Held && !in.Unread && !in.finished() }
