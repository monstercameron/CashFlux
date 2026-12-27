// SPDX-License-Identifier: MIT

package reports

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// The codes of the columns, which FileRequest.Headings names.
const (
	columnMonth        = "month"
	columnIn           = "in"
	columnOut          = "out"
	columnKept         = "kept"
	columnCategory     = "category"
	columnShop         = "shop"
	columnMember       = "member"
	columnAccount      = "account"
	columnDay          = "day"
	columnAmount       = "amount"
	columnPaid         = "paid" // as it was paid, in its own currency
	columnPaidIn       = "paidCurrency"
	columnLine         = "line" // of the tax form
	columnName         = "name"
	columnHeld         = "held"
	columnLong         = "long"
	columnShort        = "short"
	columnShortUndated = "shortUndated"
	columnRetirement   = "retirement"
	columnGain         = "gain"
	columnMissing      = "missing" // the currencies without an exchange rate, which are in no amount of the row
	columnCurrency     = "currency"
	columnDays         = "days"

	// The same for the time that the report is compared with.
	columnMonthBefore   = "monthBefore"
	columnInBefore      = "inBefore"
	columnOutBefore     = "outBefore"
	columnKeptBefore    = "keptBefore"
	columnMissingBefore = "missingBefore"
	columnBefore        = "before"
	columnDaysBefore    = "daysBefore"
)

// sheet collects the rows of a file.
type sheet struct {
	name     string // of the file
	days     string
	before   string // the days it is compared with; empty when it is not
	headings map[string]string
	rows     [][]string
}

// called returns the name of a column or a kind of line in the language of the person.
func (s *sheet) called(code string) string { return csvsafe.Guard(cmp.Or(s.headings[code], code)) }

// titles starts the file. Every file ends with the currency and the days, and one that compares with the
// days of the time before.
func (s *sheet) titles(codes ...string) {
	var row []string
	codes = append(codes, columnCurrency, columnDays)
	if s.before != "" {
		codes = append(codes, columnDaysBefore)
	}
	for _, code := range codes {
		row = append(row, s.called(code))
	}
	s.rows = append(s.rows, row)
}

func (s *sheet) add(code string, cells ...string) {
	cells = append(cells, code, s.days)
	if s.before != "" {
		cells = append(cells, s.before)
	}
	s.rows = append(s.rows, cells)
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
	if r.before != nil && request.Kind != PaymentsFile { // A payment happens only once.
		s.before = interval(r.before.From, r.before.To)
	}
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
	return &sheet{
		name: strings.Join([]string{string(request.Kind), from.Format(time.DateOnly), to.Format(time.DateOnly)}, "-"),
		days: interval(from, to), headings: request.Headings,
	}
}

// interval returns the first and the last day of a time in the way of ISO 8601.
func interval(from, to time.Time) string {
	return from.Format(time.DateOnly) + "/" + to.Format(time.DateOnly)
}

// months puts the months of the time before beside those of the time, the first beside the first. Days of
// somebody's own choice can touch one month more than the days before them. The cells beside it are empty.
func (r *report) months(s *sheet) error {
	now, missing, err := r.monthly(r.span.period())
	if err != nil {
		return err
	}
	titles := []string{columnMonth, columnIn, columnOut, columnKept, columnMissing}
	var before [][]string
	if r.before != nil {
		var also bool
		if before, also, err = r.monthly(r.before.period()); err != nil {
			return err
		}
		missing = missing || also
		titles = append(titles, columnMonthBefore, columnInBefore, columnOutBefore, columnKeptBefore, columnMissingBefore)
	}
	if !missing {
		titles = slices.DeleteFunc(titles, func(code string) bool { return code == columnMissing || code == columnMissingBefore })
	}
	s.titles(titles...)
	row := func(rows [][]string, i int) []string {
		cells := make([]string, monthCells)
		if i < len(rows) {
			copy(cells, rows[i])
		}
		if !missing {
			cells = cells[:monthCells-1]
		}
		return cells
	}
	for i := range max(len(now), len(before)) {
		cells := row(now, i)
		if r.before != nil {
			cells = append(cells, row(before, i)...)
		}
		s.add(r.rates.Base, cells...)
	}
	return nil
}

// monthCells is how many cells monthly fills for a month.
const monthCells = 5

// monthly returns for every month of a time its name, what came in, what was spent, what was kept, and
// the currencies that are in none of these amounts. missing says whether there are any.
func (r *report) monthly(days lookback.Period) (rows [][]string, missing bool, err error) {
	for _, month := range days.Steps(lookback.ByMonth) {
		flow, err := r.book.Flow(month.Period)
		if err != nil {
			return nil, false, err
		}
		noRate := slices.Compact(slices.Sorted(slices.Values(slices.Concat(flow.In.NoRate, flow.Out.NoRate))))
		missing = missing || len(noRate) > 0
		rows = append(rows, []string{
			month.From.Format("2006-01"), r.rates.TwoDecimals.Plain(flow.In.Amount), r.rates.TwoDecimals.Plain(flow.Out.Amount), r.rates.TwoDecimals.Plain(flow.Kept.Amount), strings.Join(noRate, " "),
		})
	}
	return rows, missing, nil
}

// listed puts what the lines of a list came to before beside what they come to now. What fell to zero
// has a line as well.
func (r *report) listed(s *sheet, column string, side lookback.Side, by By) error {
	split := r.splitter(by, side)
	now, before, compared, err := r.rows(side, split)
	if err != nil {
		return err
	}
	changes, err := lookback.Changes(now, before)
	if err != nil {
		return err
	}
	titles := []string{column, columnAmount}
	if compared {
		titles = append(titles, columnBefore)
	}
	s.titles(titles...)
	for _, change := range changes {
		if change.Amount.IsZero() && change.Before.IsZero() {
			continue
		}
		line := Line{Kind: NoRate}
		if change.NoRate == "" {
			line = split.line(change.Key)
		}
		cells := []string{s.label(line), r.rates.TwoDecimals.Plain(change.Amount)}
		if compared {
			cells = append(cells, r.rates.TwoDecimals.Plain(change.Before))
		}
		s.add(change.Amount.Currency, cells...)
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
		amount = r.rates.TwoDecimals.Plain(value)
	}
	s.add(r.rates.Base, append(about, s.label(category), amount, r.rates.TwoDecimals.Plain(own), own.Currency)...)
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
	lines, _, unrated, err := f.deductibleRows(year)
	if err != nil {
		return File{}, err
	}
	s.titles(columnLine, columnCategory, columnAmount)
	for _, line := range lines {
		for _, category := range line.Categories {
			s.add(category.Amount.Currency, csvsafe.Guard(line.Code), s.label(category), f.rates.TwoDecimals.Plain(category.Amount))
		}
	}
	for _, row := range unrated {
		s.add(row.Amount.Currency, "", s.label(Line{Kind: NoRate}), f.rates.TwoDecimals.Plain(row.Amount))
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
			held := part.held
			if part.held == columnShort && sale.Undated {
				held = columnShortUndated
			}
			s.add(sale.Gain.Currency, keepDay(sale.Day), csvsafe.Guard(sale.Name), s.called(held), f.rates.TwoDecimals.Plain(sale.Gain))
		}
	}
	for _, sale := range sold.LeftOut { // The gain is not known or does not count, so its cells stay empty.
		held := ""
		if sale.Why == InRetirement {
			held = s.called(columnRetirement)
		}
		s.add("", keepDay(sale.Day), csvsafe.Guard(sale.Name), held, "")
	}
	return nil
}
