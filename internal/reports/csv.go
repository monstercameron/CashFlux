// SPDX-License-Identifier: MIT

package reports

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/csvsafe"
)

// CategoryCSV renders a spending-by-category report as CSV bytes: a header row
// then one row per category with its name, this-period amount, prior-period
// amount, and percent change (blank when there's no comparison baseline). It is
// decoupled from formatting via callbacks — name resolves a category id to a
// label and amount renders a minor-units value as a plain decimal string (no
// currency symbol or grouping, so the numbers stay spreadsheet-friendly). Pure:
// it builds the bytes with the standard library, no platform dependencies.
func CategoryCSV(rows []CategorySpend, name func(id string) string, amount func(int64) string, missing ...string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Category", "Amount", "Prior", "Change %"})
	for _, r := range rows {
		change := ""
		if r.HasDelta {
			change = strconv.FormatInt(r.DeltaPct, 10)
		}
		_ = w.Write([]string{csvsafe.Guard(name(r.CategoryID)), amount(r.Amount), amount(r.Prior), change})
	}
	w.Flush()
	return AppendMissingRateRow(buf.Bytes(), missing)
}

// MemberCSV renders a spending-by-member report as CSV bytes: a header row then
// one row per member with the resolved name and amount. Like CategoryCSV it is
// decoupled from formatting via callbacks (name resolves a member id, amount
// renders minor units as a plain decimal). Pure, standard-library only.
func MemberCSV(rows []MemberSpend, name func(id string) string, amount func(int64) string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Member", "Amount"})
	for _, r := range rows {
		_ = w.Write([]string{csvsafe.Guard(name(r.MemberID)), amount(r.Amount)})
	}
	w.Flush()
	return buf.Bytes()
}

// CustomFieldCSV renders a spending-by-custom-field report as CSV bytes: a
// header row then one row per distinct field value with the display value and
// total amount. fieldLabel is the column header for the value column (typically
// the field's Label from its Def). amount renders a minor-units integer as a
// plain decimal string. Pure, standard-library only.
func CustomFieldCSV(rows []CustomFieldSpend, fieldLabel string, amount func(int64) string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{csvsafe.Guard(fieldLabel), "Amount"})
	for _, r := range rows {
		_ = w.Write([]string{csvsafe.Guard(r.Value), amount(r.Amount)})
	}
	w.Flush()
	return buf.Bytes()
}

// PayeeCSV renders a top-payees report as CSV bytes: a header row then one row
// per payee with its name and total spend. amount renders minor-units as a plain
// decimal string. Pure, standard-library only.
func PayeeCSV(rows []PayeeTotal, amount func(int64) string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Payee", "Amount"})
	for _, r := range rows {
		name := r.Name
		if name == "" {
			name = "(no description)"
		}
		_ = w.Write([]string{csvsafe.Guard(name), amount(r.Amount)})
	}
	w.Flush()
	return buf.Bytes()
}

// LargestExpensesCSV renders a largest-expenses report as CSV bytes: a header
// row then one row per item with its description, category id (the caller may
// pre-resolve names by wrapping the amount callback if needed, but a simple
// approach passes the raw id and lets the spreadsheet user join it), date
// (ISO yyyy-mm-dd), and amount. amount renders minor-units as a plain decimal.
// Pure, standard-library only.
func LargestExpensesCSV(rows []ExpenseItem, name func(id string) string, amount func(int64) string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Description", "Category", "Date", "Amount"})
	for _, r := range rows {
		desc := r.Desc
		if desc == "" {
			desc = "(no description)"
		}
		_ = w.Write([]string{csvsafe.Guard(desc), csvsafe.Guard(name(r.CategoryID)), r.Date.Format("2006-01-02"), amount(r.Amount)})
	}
	w.Flush()
	return buf.Bytes()
}

// YearTaxCSV renders a year-end / tax summary (L16) as CSV: a per-category block
// (Category, Income, Expense, Net) followed by a TOTAL row with the headline
// income/expense/net. name resolves a category id to a label; amount renders
// minor units as a plain decimal. Pure, standard-library only.
func YearTaxCSV(s YearTaxSummary, name func(id string) string, amount func(int64) string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{csvsafe.Guard("Tax year"), strconv.Itoa(s.Year)})
	_ = w.Write([]string{"Category", "Income", "Expense", "Net"})
	for _, r := range s.Rows {
		_ = w.Write([]string{csvsafe.Guard(name(r.CategoryID)), amount(r.Income), amount(r.Expense), amount(r.Net)})
	}
	_ = w.Write([]string{"TOTAL", amount(s.TotalIncome), amount(s.TotalExpense), amount(s.NetIncome)})
	if len(s.Missing) > 0 {
		_ = w.Write([]string{"Missing: amounts without an exchange rate", csvsafe.Guard(strings.Join(s.Missing, "; "))})
	}
	w.Flush()
	return buf.Bytes()
}

// MonthlyFlowCSV renders the month-by-month review as CSV bytes: one row per
// month with income, spending, net and savings rate (C384).
//
// This was the report's largest table with no export. The audit finding worth
// recording is why it was missed: the exports were built per ANALYSIS — category
// spend, top payees, tax totals — and the monthly grid is not an analysis, it is
// the raw shape everything else is derived from. It is also the one people most
// want in a spreadsheet.
//
// Savings rate is written as a plain integer percent with no sign decoration; a
// negative rate is a real reading (a month that spent more than it earned) and
// must round-trip as a negative number rather than as text.
func MonthlyFlowCSV(flows []PeriodFlow, amount func(int64) string, missing ...string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Month", "Income", "Spending", "Net", "Savings rate %"})
	for _, f := range flows {
		_ = w.Write([]string{
			f.Start.Format("2006-01"),
			amount(f.Income),
			amount(f.Expense),
			amount(f.Net()),
			strconv.Itoa(f.SavingsRate()),
		})
	}
	w.Flush()
	return AppendMissingRateRow(buf.Bytes(), missing)
}

// AppendMissingRateRow appends the missing-exchange-rate footer row used by
// YearTaxCSV to any report CSV when currencies were left out.
func AppendMissingRateRow(data []byte, missing []string) []byte {
	if len(missing) == 0 {
		return data
	}
	var buf bytes.Buffer
	buf.Write(data)
	if buf.Len() > 0 && buf.Bytes()[buf.Len()-1] != '\n' {
		buf.WriteByte('\n')
	}
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"Missing: amounts without an exchange rate", csvsafe.Guard(strings.Join(missing, "; "))})
	w.Flush()
	return buf.Bytes()
}
