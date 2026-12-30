// SPDX-License-Identifier: MIT

// Package schedulec groups business spending by the tax line it belongs on
// (FP-T1e, part 1).
//
// A category carried one `Deductible` bool, which answers "does this reduce my
// tax" and nothing else. At tax time the question is narrower and harder: WHICH
// LINE does it go on. "Deductible: $18,400" is a number nobody can transcribe
// onto a form, and the work of splitting it back out by hand is exactly the work
// the app should have been doing all year.
//
// The taxonomy is deliberately the real form's, not a tidier invention of our
// own. A neat internal scheme would have to be mapped to the form eventually,
// and that mapping is where the categories nobody thought about go missing.
package schedulec

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/csvsafe"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Line is a line of the form in one year.
type Line struct {
	// Key is what a category stores. It stays the same when the form gives the line another number.
	Key string
	// Code is the number on the form of that year ("8", "16b", "24b"). 16a and 16b are different
	// lines, so it is no number to compute with.
	Code string
	// Label is the form's wording, near enough to be recognizable beside it.
	Label string
	// Note explains a line whose wording is easily misread.
	Note string
}

// The first and the last year whose form this list was compared with. An earlier year gets the
// numbers of the first and a later one those of the last.
const (
	FirstYear = 2018
	LastYear  = 2026
)

// lines is the form in its order, with the numbers of 2018 to 2024. Those numbers are also the keys
// that categories store. Lines that are worked out on a form of their own (depletion, depreciation,
// goods sold, energy efficient buildings) are missing on purpose.
var lines = []Line{
	{Key: "8", Label: "Advertising"},
	{Key: "9", Label: "Car and truck expenses",
		Note: "Only if you deduct actual costs. Mileage is claimed separately and is not tracked here."},
	{Key: "10", Label: "Commissions and fees"},
	{Key: "11", Label: "Contract labor",
		Note: "People you paid who are not employees. Payments over the annual threshold may need a 1099."},
	{Key: "14", Label: "Employee benefit programs"},
	{Key: "15", Label: "Insurance (other than health)"},
	{Key: "16a", Label: "Interest — mortgage"},
	{Key: vehicleLoan, Label: "Interest — vehicle loan"},
	{Key: "16b", Label: "Interest — other"},
	{Key: "17", Label: "Legal and professional services"},
	{Key: "18", Label: "Office expense"},
	{Key: "19", Label: "Pension and profit-sharing plans"},
	{Key: "20a", Label: "Rent or lease — vehicles, machinery, equipment"},
	{Key: "20b", Label: "Rent or lease — other business property"},
	{Key: "21", Label: "Repairs and maintenance"},
	{Key: "22", Label: "Supplies"},
	{Key: "23", Label: "Taxes and licenses"},
	{Key: "24a", Label: "Travel"},
	{Key: "24b", Label: "Deductible meals",
		Note: "Meals are usually deductible at 50%. This reports what you spent, not the deductible share."},
	{Key: "25", Label: "Utilities"},
	{Key: "26", Label: "Wages"},
	{Key: "27a", Label: "Other expenses"},
	{Key: "30", Label: "Business use of your home",
		Note: "Computed on its own form from square footage; what is reported here is the spending you tagged."},
}

// vehicleLoan is a line of its own since 2026. Before, that interest went with other interest.
const vehicleLoan = "16-vehicle"

// code returns the number of a line on the form of a year.
func code(key string, year int) string {
	switch {
	case key == vehicleLoan:
		return "16b"
	case key == "16b" && year >= 2026:
		return "16c"
	case key == "27a" && year >= 2025:
		return "27b" // 27a is for energy efficient buildings since then
	}
	return key
}

// Form returns the lines of the form of a year, in its order.
func Form(year int) []Line {
	out := make([]Line, 0, len(lines))
	for _, l := range lines {
		if l.Key == vehicleLoan && year < 2026 {
			continue
		}
		l.Code = code(l.Key, year)
		out = append(out, l)
	}
	return out
}

// Lines is the newest form of the list, for picking a line. Store its Key, not its Code.
var Lines = Form(LastYear)

// Valid reports whether a category can store a key.
func Valid(key string) bool {
	return slices.ContainsFunc(lines, func(l Line) bool { return l.Key == key })
}

// LineOf returns the line of a year that a key belongs on.
func LineOf(key string, year int) (Line, bool) {
	if !Valid(key) {
		return Line{}, false
	}
	at := code(key, year)
	for _, l := range Form(year) {
		if l.Code == at {
			return l, true
		}
	}
	return Line{}, false
}

// Row is one tax line's total for the period.
type Row struct {
	Line Line
	// AmountMinor is what was spent, less money that came back, in minor units of the base currency.
	AmountMinor int64
	// CategoryIDs are the categories that fed it.
	CategoryIDs []string
}

// Summary is the grouped report.
type Summary struct {
	// Year is the year whose form the lines belong to.
	Year  int
	Rows  []Row
	Total int64
	// UnassignedMinor is deductible spending in categories without a tax line, and UnassignedIDs
	// names them. It is not put on the line for other expenses: that is a line with rules of its own.
	UnassignedMinor int64
	UnassignedIDs   []string
	// NoRate names the currencies without an exchange rate. Spending in them is missing from every
	// amount above.
	NoRate []string
}

// Input is what the report rests on.
type Input struct {
	// Transactions and Links are all of the household's, because money that comes back later is taken
	// off the purchase.
	Transactions []domain.Transaction
	Links        []domain.TxnLink
	Categories   []domain.Category
	// From and To are the period, without To. Its last day decides about the form.
	From, To time.Time
	Rates    currency.Rates
}

// Group totals deductible spending by tax line. What counts as spending, and for which category, is
// decided by internal/counted: the lines of a split count for their own categories, and refunds are
// taken off. A category that is not deductible does not count even when it has a tax line. The error
// is an amount too large to work with.
func Group(in Input) (Summary, error) {
	s := Summary{Year: in.To.AddDate(0, 0, -1).Year()}
	categories := make(map[string]domain.Category, len(in.Categories))
	for _, c := range in.Categories {
		if c.Deductible {
			categories[c.ID] = c
		}
	}
	amounts := map[string]int64{}
	catAmounts := map[string]map[string]int64{}
	noRate := map[string]bool{}
	counter := counted.NewWithLater(in.Transactions, in.Links, in.Rates)
	for _, t := range in.Transactions {
		if (!t.IsExpense() && !t.IsMoneyBack()) || !t.CountsInReports() || t.IsBalanceCheckpoint() || !dateutil.InRange(t.Date, in.From, in.To) {
			continue
		}
		entry, err := counter.Count(t)
		if err != nil {
			return Summary{}, fmt.Errorf("schedulec: %w", err)
		}
		if entry.Kind != counted.Spent {
			continue
		}
		for _, part := range entry.Lines {
			category, ok := categories[part.CategoryID]
			if !ok {
				continue
			}
			if entry.NoRate {
				noRate[entry.Own.Currency] = true
				continue
			}
			if part.Value.Amount == 0 {
				continue
			}
			line, _ := LineOf(string(category.TaxLine), s.Year) // without a line the code is empty
			if catAmounts[line.Code] == nil {
				catAmounts[line.Code] = map[string]int64{}
			}
			if catAmounts[line.Code][part.CategoryID], err = money.Sub(catAmounts[line.Code][part.CategoryID], part.Value.Amount); err != nil {
				return Summary{}, fmt.Errorf("schedulec: category %q: %w", part.CategoryID, err)
			}
			if amounts[line.Code], err = money.Sub(amounts[line.Code], part.Value.Amount); err != nil {
				return Summary{}, fmt.Errorf("schedulec: line %q: %w", line.Code, err)
			}
		}
	}
	var err error
	for _, l := range Form(s.Year) {
		if amounts[l.Code] == 0 {
			continue
		}
		s.Rows = append(s.Rows, Row{Line: l, AmountMinor: amounts[l.Code], CategoryIDs: nonZeroKeys(catAmounts[l.Code])})
		if s.Total, err = money.Add(s.Total, amounts[l.Code]); err != nil {
			return Summary{}, fmt.Errorf("schedulec: total: %w", err)
		}
	}
	s.UnassignedMinor = amounts[""]
	if s.UnassignedMinor != 0 {
		s.UnassignedIDs = nonZeroKeys(catAmounts[""])
	}
	if _, err = money.Add(s.Total, s.UnassignedMinor); err != nil {
		return Summary{}, fmt.Errorf("schedulec: deductible total: %w", err)
	}
	s.NoRate = sortedKeys(noRate)
	return s, nil
}

// sortedKeys returns a set's keys in a stable order.
func sortedKeys(m map[string]bool) []string { return slices.Sorted(maps.Keys(m)) }

// nonZeroKeys returns keys with non-zero totals in a stable order.
func nonZeroKeys(m map[string]int64) []string {
	var keys []string
	for k, v := range m {
		if v != 0 {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// CSV renders the grouped report for a spreadsheet or a preparer.
//
// The unassigned total is written as its own final row rather than omitted. A
// export that silently drops spending the app could not classify would be read
// as complete by whoever opens it next, which is usually not the person who knew.
func CSV(s Summary, name func(id string) string, amount func(int64) string) []byte {
	var b bytes.Buffer
	b.WriteString("Line,Description,Amount,Categories\n")
	for _, r := range s.Rows {
		names := make([]string, 0, len(r.CategoryIDs))
		for _, id := range r.CategoryIDs {
			names = append(names, name(id))
		}
		fmt.Fprintf(&b, "%s,%s,%s,%s\n",
			csvField(r.Line.Code), csvField(r.Line.Label), csvField(amount(r.AmountMinor)),
			csvField(csvsafe.Guard(strings.Join(names, "; "))))
	}
	fmt.Fprintf(&b, "%s,%s,%s,\n", csvField(""), csvField("Total"), csvField(amount(s.Total)))
	if s.UnassignedMinor != 0 {
		names := make([]string, 0, len(s.UnassignedIDs))
		for _, id := range s.UnassignedIDs {
			names = append(names, name(id))
		}
		fmt.Fprintf(&b, "%s,%s,%s,%s\n", csvField(""), csvField("Not assigned to a line"),
			csvField(amount(s.UnassignedMinor)), csvField(csvsafe.Guard(strings.Join(names, "; "))))
	}
	if len(s.NoRate) > 0 {
		fmt.Fprintf(&b, ",%s,,%s\n", csvField("Missing: amounts without an exchange rate"), csvField(strings.Join(s.NoRate, "; ")))
	}
	return b.Bytes()
}

// csvField quotes a field when it contains a comma, a quote or a newline.
func csvField(v string) string {
	if !strings.ContainsAny(v, ",\"\r\n") {
		return v
	}
	return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
}
