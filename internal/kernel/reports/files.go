// SPDX-License-Identifier: MIT

package reports

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The codes of the columns, which FileRequest.Headings names.
const (
	columnMonth    = "month"
	columnIn       = "in"
	columnOut      = "out"
	columnKept     = "kept"
	columnCategory = "category"
	columnShop     = "shop"
	columnMember   = "member"
	columnAccount  = "account"
	columnDay      = "day"
	columnAmount   = "amount"
	columnPaid     = "paid" // as it was paid, in its own currency
	columnPaidIn   = "paidCurrency"
	columnLine     = "line" // of the tax form
	columnName     = "name"
	columnHeld     = "held"
	columnLong     = "long"
	columnShort    = "short"
	columnGain     = "gain"
	columnCurrency = "currency"
	columnDays     = "days"
)

// sheet collects the rows of a file.
type sheet struct {
	name     string // of the file
	days     string
	headings map[string]string
	rows     [][]string
}

// called returns the name of a column or a kind of line in the language of the person.
func (s *sheet) called(code string) string { return csvsafe.Guard(cmp.Or(s.headings[code], code)) }

// titles starts the file. Every file ends with the currency and the days.
func (s *sheet) titles(codes ...string) {
	var row []string
	for _, code := range append(codes, columnCurrency, columnDays) {
		row = append(row, s.called(code))
	}
	s.rows = append(s.rows, row)
}

func (s *sheet) add(code string, cells ...string) {
	s.rows = append(s.rows, append(cells, code, s.days))
}

// label returns the name of a line, or that of its kind.
func (s *sheet) label(l Line) string {
	if l.Kind != Named {
		return s.called(string(l.Kind))
	}
	return csvsafe.Guard(l.Name)
}

func (s *sheet) file() (File, error) {
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	if err := w.WriteAll(s.rows); err != nil {
		return File{}, fmt.Errorf("reports: write a file: %w", err)
	}
	return File{Name: s.name + ".csv", MIME: "text/csv", Data: out.Bytes()}, nil
}

// plain returns an amount as a number without its currency.
func plain(m money.Money) string { return money.FormatMinor(m.Amount, currency.Decimals(m.Currency)) }

func (f *facts) file(view View, request FileRequest) (File, error) {
	switch request.Kind {
	case DeductionsFile, SalesFile:
		return f.taxFile(request)
	case MonthsFile, CategoriesFile, ShopsFile, MembersFile, IncomeFile, PaymentsFile:
	default:
		return File{}, fmt.Errorf("%w: no file %q", kernel.ErrInvalid, request.Kind)
	}
	r, err := f.reportOf(view)
	if err != nil {
		return File{}, err
	}
	s := newSheet(request, r.span.From, r.span.To)
	switch request.Kind {
	case MonthsFile:
		err = r.months(s)
	case CategoriesFile:
		err = r.listed(s, columnCategory, lookback.Out, ByCategory)
	case ShopsFile:
		err = r.listed(s, columnShop, lookback.Out, ByShop)
	case MembersFile:
		err = r.listed(s, columnMember, lookback.Out, ByMember)
	case IncomeFile:
		err = r.listed(s, columnCategory, lookback.In, ByCategory)
	default:
		err = r.paid(s)
	}
	if err != nil {
		return File{}, err
	}
	return s.file()
}

func newSheet(request FileRequest, from, to time.Time) *sheet {
	days := from.Format(time.DateOnly) + "/" + to.Format(time.DateOnly)
	return &sheet{
		name: strings.Join([]string{string(request.Kind), from.Format(time.DateOnly), to.Format(time.DateOnly)}, "-"),
		days: days, headings: request.Headings,
	}
}

func (r *report) months(s *sheet) error {
	s.titles(columnMonth, columnIn, columnOut, columnKept)
	for _, month := range r.span.period().Steps(lookback.ByMonth) {
		step, err := r.step(month.Period, lookback.ByMonth)
		if err != nil {
			return err
		}
		s.add(r.rates.Base, step.ID, plain(step.In), plain(step.Out), plain(step.Kept))
	}
	return nil
}

func (r *report) listed(s *sheet, column string, side lookback.Side, by By) error {
	list, err := r.list(side, by, false)
	if err != nil {
		return err
	}
	s.titles(column, columnAmount)
	for _, line := range list.Lines {
		if !line.Amount.IsZero() {
			s.add(line.Amount.Currency, s.label(line), plain(line.Amount))
		}
	}
	return nil
}

// paid lists every transaction that counts, the oldest first. Money that came in has a minus, so that
// the sum is what was spent less what came in.
func (r *report) paid(s *sheet) error {
	s.titles(columnDay, columnShop, columnAccount, columnCategory, columnAmount, columnPaid, columnPaidIn)
	for _, side := range []lookback.Side{lookback.Out, lookback.In} {
		for _, entry := range r.book.Entries(r.span.period(), side) {
			t := entry.Transaction
			for _, line := range entry.Lines {
				if err := r.paidLine(s, entry, line, keepDay(day(t)), csvsafe.Guard(r.shop(t)), csvsafe.Guard(r.account[t.AccountID].Name)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *report) paidLine(s *sheet, entry lookback.Entry, line counted.Line, about ...string) error {
	category := Line{Kind: NoValue}
	if known, ok := r.category[line.CategoryID]; ok {
		category = Line{Name: known.Name}
	}
	own, err := line.Own.NegChecked()
	if err != nil {
		return fmt.Errorf("reports: a payment: %w", err)
	}
	amount := "" // without an exchange rate there is none
	if !entry.NoRate {
		value, err := line.Value.NegChecked()
		if err != nil {
			return fmt.Errorf("reports: a payment: %w", err)
		}
		amount = plain(value)
	}
	s.add(r.rates.Base, append(about, s.label(category), amount, plain(own), own.Currency)...)
	return nil
}

func (f *facts) taxFile(request FileRequest) (File, error) {
	year, from, to := f.taxDays(request.Year)
	s := newSheet(request, from, to)
	if request.Kind == SalesFile {
		if err := f.soldFile(s, lookback.Period{From: from, To: to}); err != nil {
			return File{}, err
		}
		return s.file()
	}
	lines, _, err := f.deductible(year)
	if err != nil {
		return File{}, err
	}
	s.titles(columnLine, columnCategory, columnAmount)
	for _, line := range lines {
		for _, category := range line.Categories {
			s.add(category.Amount.Currency, csvsafe.Guard(line.Code), s.label(category), plain(category.Amount))
		}
	}
	return s.file()
}

func (f *facts) soldFile(s *sheet, days lookback.Period) error {
	sold, err := f.sales(days)
	if err != nil {
		return err
	}
	s.titles(columnDay, columnName, columnHeld, columnGain)
	if sold == nil {
		return nil
	}
	for _, part := range []struct {
		held  string
		sales []Sale
	}{{columnLong, sold.Long}, {columnShort, sold.Short}} {
		for _, sale := range part.sales {
			s.add(sale.Gain.Currency, keepDay(sale.Day), csvsafe.Guard(sale.Name), s.called(part.held), plain(sale.Gain))
		}
	}
	for _, sale := range sold.LeftOut { // Nobody knows the gain, so its cells stay empty.
		s.add("", keepDay(sale.Day), csvsafe.Guard(sale.Name), "", "")
	}
	return nil
}
