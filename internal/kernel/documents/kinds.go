// SPDX-License-Identifier: MIT

package documents

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/orderimport"
	"github.com/monstercameron/CashFlux/internal/pdftext"
	"github.com/monstercameron/CashFlux/internal/receipttext"
	"github.com/monstercameron/CashFlux/internal/statement"
	"github.com/monstercameron/CashFlux/internal/textdecode"
)

// receiptLines is how long a text can be and still be one receipt.
const receiptLines = 100

// split reads a file into imports, one for each account it is about. code is the currency of a
// receipt that names none, and units what the household counts amounts in. unread says that only a service can read the file.
func split(f File, code string, units currency.Units) (parts []*imported, unread bool, err error) {
	sum := sha256.Sum256(f.Data)
	base := head{Kind: Statement, Sum: hex.EncodeToString(sum[:]), PaymentID: f.TransactionID}
	pdf := bytes.HasPrefix(f.Data, []byte("%PDF"))
	text := plainText(f.Data, pdf)
	source, err := statement.OpenIn(f.Data, code, units)
	bought := currency.Of(text, code)
	if orders := ordersFrom(base, text, bought, units); orders != nil && !pdf && f.TransactionID == "" {
		if len(orders.lines) > limits.Lines {
			return nil, false, refuse("file", ProblemLines, f.Name, limits.Lines)
		}
		orders.Cut = source.CutOff
		holdOne([]*imported{orders}, f, false)
		return []*imported{orders}, false, nil
	}
	receipt := receiptFrom(base, text, bought, units)
	unclear := errors.Is(err, statement.ErrPicture) || errors.Is(err, statement.ErrKind)
	switch {
	case receipt != nil && (f.TransactionID != "" || unclear):
		holdOne([]*imported{receipt}, f, pdf)
		return []*imported{receipt}, false, nil
	case errors.Is(err, statement.ErrPicture), pdf && errors.Is(err, statement.ErrLocked):
		// Banks protect files that open without a password all the same, and a service reads those.
		base.Kind, base.Unread, base.Held, base.Currency = Receipt, true, true, code
		base.Locked = !errors.Is(err, statement.ErrPicture)
		return []*imported{{head: base, data: f.Data}}, true, nil
	case err != nil:
		return nil, false, refuse("file", problemOf(err), f.Name)
	case f.TransactionID != "":
		return nil, false, refuse("file", ProblemKind, f.Name) // It is no receipt.
	}
	total := len(source.Lines)
	for _, sheet := range source.More {
		total += len(sheet.Lines)
	}
	for _, account := range source.Accounts {
		total += len(account.Transactions)
		parts = append(parts, fromBank(base, account))
	}
	if total > limits.Lines {
		return nil, false, refuse("file", ProblemLines, f.Name, limits.Lines)
	}
	if total == 0 {
		return nil, false, refuse("file", ProblemEmpty, f.Name)
	}
	if len(source.Accounts) > 0 {
		parts = slices.DeleteFunc(parts, func(in *imported) bool { return len(in.lines) == 0 })
		parts[len(parts)-1].Cut = source.CutOff
		parts[0].Omitted = named(source.Omitted)
		holdOne(parts, f, false)
		return parts, false, nil
	}
	for _, sheet := range append([]statement.Source{source}, source.More...) {
		parts = append(parts, byAccount(base, sheet)...)
	}
	if receipt != nil && source.Separator == 0 && len(parts) == 1 {
		parts[0].Text = text
	}
	holdOne(parts, f, pdf)
	return parts, false, nil
}

// named are the parts of a file that were left out, without the whole number of an account.
func named(omitted []statement.Omitted) []statement.Omitted {
	out := slices.Clone(omitted)
	for i := range out {
		if out[i].What == statement.OmittedTrades {
			out[i].Name = called(out[i].Name)
		}
	}
	return out
}

// holdOne keeps the raw file bytes while a single import is unfinished so that Smart+ can read it via Offer.
func holdOne(parts []*imported, f File, always bool) {
	if (always || f.Smart) && len(parts) == 1 {
		parts[0].Held, parts[0].data = true, f.Data
	}
}

// plainText returns the text of a file, or nothing when it has none.
func plainText(data []byte, pdf bool) string {
	if pdf {
		text, err := pdftext.ExtractText(data)
		if err != nil {
			return ""
		}
		return text
	}
	text, err := textdecode.Decode(data)
	text, isText := textdecode.WithoutNUL(text)
	if err != nil || !isText || !utf8.ValidString(text) {
		return ""
	}
	return text
}

// receiptFrom reads a text as one receipt, or returns nil when it is none.
func receiptFrom(base head, text, code string, units currency.Units) *imported {
	if strings.Count(text, "\n") > receiptLines {
		return nil
	}
	r, ok := receipttext.Read(text, units.Decimals(code))
	if !ok {
		return nil
	}
	p := purchase{Shop: r.Shop, Day: r.Day, Total: r.Total, Currency: code}
	for i, l := range r.Lines {
		p.Parts = append(p.Parts, part{ID: "1." + strconv.Itoa(i+1), Text: l.Text, Amount: l.Amount})
	}
	in := &imported{head: base}
	in.Kind, in.Currency, in.lines = Receipt, code, []line{{ID: "1", Number: 1, Raw: r.Shop, Purchase: &p}}
	return in
}

// ordersFrom reads the list of orders of a shop, or returns nil when a text is none. A line that
// cannot be read is kept as one, so that it is asked about.
func ordersFrom(base head, text, code string, units currency.Units) *imported {
	orders, unread, err := orderimport.ParseRetailCSV(text, code, units)
	named := func(o orderimport.Order) bool { return len(o.Items) > 0 }
	if err != nil || !slices.ContainsFunc(orders, named) {
		if orders, unread = orderimport.ParseOrdersPaste(text, code, units); len(orders) == 0 {
			return nil
		}
	}
	in := &imported{head: base}
	in.Kind, in.Currency = Orders, code
	add := func(l line) {
		l.Number = len(in.lines) + 1
		l.ID = strconv.Itoa(l.Number)
		if l.Purchase != nil {
			for i := range l.Purchase.Parts {
				l.Purchase.Parts[i].ID = l.ID + "." + strconv.Itoa(i+1)
			}
		}
		in.lines = append(in.lines, l)
	}
	for _, o := range orders {
		p := purchase{Number: o.ID, Day: o.Date, Total: o.TotalMinor, Currency: cmp.Or(o.Currency, code)}
		var names []string
		for _, item := range o.Items {
			names = append(names, item.Name)
			p.Parts = append(p.Parts, part{Text: item.Name, Amount: item.LineTotalMinor()})
		}
		p.Goods = cmp.Or(strings.Join(names[:min(len(names), 3)], ", "), o.ID)
		add(line{Raw: strings.TrimSpace(o.ID + " " + p.Goods), Purchase: &p})
	}
	for _, u := range unread {
		flaw := statement.BadAmount
		if u.Why == orderimport.NoOrderNumber {
			flaw = statement.NoText
		}
		add(line{Raw: u.Raw, Bad: flaw})
	}
	return in
}

// readAs reads the text of an import anew, as one receipt or as a list.
func (in *imported) readAs(r kernel.Reader, receipt bool, base string, units currency.Units) error {
	if receipt == (in.Kind == Receipt) {
		return nil
	}
	var read *imported
	if receipt {
		read = receiptFrom(head{}, in.Text, currency.Of(in.Text, base), units)
	} else if source, err := statement.OpenTextIn(in.Text, base, units); err == nil {
		read = byAccount(head{Kind: Statement}, source)[0]
	}
	if read == nil {
		return refuse(string(QuestionReceipt), ProblemChoice)
	}
	in.Kind, in.lines, in.layout = read.Kind, read.lines, read.layout
	return in.useFormat(r)
}
