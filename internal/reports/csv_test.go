// SPDX-License-Identifier: MIT

package reports

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCategoryCSV(t *testing.T) {
	rows := []CategorySpend{
		{CategoryID: "rent", Amount: 90000, Prior: 90000, DeltaPct: 0, HasDelta: true},
		{CategoryID: "food", Amount: 15000, Prior: 10000, DeltaPct: 50, HasDelta: true},
		{CategoryID: "new", Amount: 8000, Prior: 0, HasDelta: false}, // no baseline → blank change
	}
	name := func(id string) string {
		return map[string]string{"rent": "Rent", "food": "Food", "new": "New"}[id]
	}
	// Plain-decimal formatter (cents → dollars), spreadsheet-friendly.
	amount := func(v int64) string { return strconv.FormatInt(v/100, 10) }

	out := string(CategoryCSV(rows, name, amount))
	lines := strings.Split(strings.TrimRight(out, "\r\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4 (header + 3): %q", len(lines), out)
	}
	if strings.TrimRight(lines[0], "\r") != "Category,Amount,Prior,Change %" {
		t.Errorf("header = %q", lines[0])
	}
	if strings.TrimRight(lines[1], "\r") != "Rent,900,900,0" {
		t.Errorf("rent row = %q", lines[1])
	}
	if strings.TrimRight(lines[2], "\r") != "Food,150,100,50" {
		t.Errorf("food row = %q", lines[2])
	}
	// No-delta row leaves the change column blank.
	if strings.TrimRight(lines[3], "\r") != "New,80,0," {
		t.Errorf("new row = %q", lines[3])
	}
}

func TestMemberCSV(t *testing.T) {
	rows := []MemberSpend{
		{MemberID: "alice", Amount: 40000},
		{MemberID: "", Amount: 5000}, // unassigned
	}
	name := func(id string) string {
		if id == "" {
			return "(unassigned)"
		}
		return map[string]string{"alice": "Alice"}[id]
	}
	amount := func(v int64) string { return strconv.FormatInt(v/100, 10) }

	out := string(MemberCSV(rows, name, amount))
	lines := strings.Split(strings.TrimRight(out, "\r\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3 (header + 2): %q", len(lines), out)
	}
	if strings.TrimRight(lines[0], "\r") != "Member,Amount" {
		t.Errorf("header = %q", lines[0])
	}
	if strings.TrimRight(lines[1], "\r") != "Alice,400" {
		t.Errorf("alice row = %q", lines[1])
	}
	if strings.TrimRight(lines[2], "\r") != "(unassigned),50" {
		t.Errorf("unassigned row = %q", lines[2])
	}
}

func TestPayeeCSV(t *testing.T) {
	rows := []PayeeTotal{
		{Name: "Whole Foods", Amount: 25000},
		{Name: "", Amount: 5000}, // blank description
	}
	amount := func(v int64) string { return strconv.FormatInt(v/100, 10) }
	out := string(PayeeCSV(rows, amount))
	lines := strings.Split(strings.TrimRight(out, "\r\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3 (header + 2): %q", len(lines), out)
	}
	if strings.TrimRight(lines[0], "\r") != "Payee,Amount" {
		t.Errorf("header = %q", lines[0])
	}
	if strings.TrimRight(lines[1], "\r") != "Whole Foods,250" {
		t.Errorf("row 1 = %q", lines[1])
	}
	if strings.TrimRight(lines[2], "\r") != "(no description),50" {
		t.Errorf("blank-name row = %q", lines[2])
	}
}

func TestLargestExpensesCSV(t *testing.T) {
	rows := []ExpenseItem{
		{Desc: "Flight to NYC", CategoryID: "travel", Amount: 45000, Date: time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)},
		{Desc: "", CategoryID: "", Amount: 3000, Date: time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC)},
	}
	name := func(id string) string {
		return map[string]string{"travel": "Travel"}[id]
	}
	amount := func(v int64) string { return strconv.FormatInt(v/100, 10) }
	out := string(LargestExpensesCSV(rows, name, amount))
	lines := strings.Split(strings.TrimRight(out, "\r\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3 (header + 2): %q", len(lines), out)
	}
	if strings.TrimRight(lines[0], "\r") != "Description,Category,Date,Amount" {
		t.Errorf("header = %q", lines[0])
	}
	if strings.TrimRight(lines[1], "\r") != "Flight to NYC,Travel,2026-06-10,450" {
		t.Errorf("row 1 = %q", lines[1])
	}
	if strings.TrimRight(lines[2], "\r") != "(no description),,2026-06-05,30" {
		t.Errorf("blank-desc row = %q", lines[2])
	}
}

// C384: the monthly grid is the report's raw shape and had no export. It is also
// the table people most want in a spreadsheet.
func TestMonthlyFlowCSV(t *testing.T) {
	flows := []PeriodFlow{
		{Start: time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC), Income: 500000, Expense: 400000},
		// A month that spent more than it earned: the negative net and negative
		// rate must round-trip as numbers a spreadsheet will read as numbers.
		{Start: time.Date(2026, time.July, 1, 0, 0, 0, 0, time.UTC), Income: 300000, Expense: 450000},
		// No income at all — the rate is 0, not a divide-by-zero or a blank.
		{Start: time.Date(2026, time.August, 1, 0, 0, 0, 0, time.UTC), Income: 0, Expense: 12000},
	}
	got := string(MonthlyFlowCSV(flows, func(v int64) string {
		return strconv.FormatFloat(float64(v)/100, 'f', 2, 64)
	}))
	want := "Month,Income,Spending,Net,Savings rate %\n" +
		"2026-06,5000.00,4000.00,1000.00,20\n" +
		"2026-07,3000.00,4500.00,-1500.00,-50\n" +
		"2026-08,0.00,120.00,-120.00,0\n"
	if got != want {
		t.Errorf("MonthlyFlowCSV =\n%q\nwant\n%q", got, want)
	}
}

// An empty report still exports its header, so the file opens as a table with
// no rows rather than as an empty file that looks like a failed download.
func TestMonthlyFlowCSVEmptyKeepsItsHeader(t *testing.T) {
	got := string(MonthlyFlowCSV(nil, func(int64) string { return "0" }))
	if got != "Month,Income,Spending,Net,Savings rate %\n" {
		t.Errorf("empty export = %q", got)
	}
}

func TestAppendMissingRateRow(t *testing.T) {
	base := CategoryCSV([]CategorySpend{{CategoryID: "rent", Amount: 100000}}, func(string) string { return "Rent" }, func(int64) string { return "1000.00" })
	if got := string(AppendMissingRateRow(base, nil)); got != string(base) {
		t.Fatalf("empty missing changed CSV:\ngot  %q\nwant %q", got, string(base))
	}
	withMissing := string(AppendMissingRateRow(base, []string{"EUR", "JPY"}))
	wantSuffix := "Missing: amounts without an exchange rate,EUR; JPY\n"
	if !strings.HasSuffix(withMissing, wantSuffix) {
		t.Fatalf("missing footer not appended:\n%q", withMissing)
	}
	monthly := string(AppendMissingRateRow(MonthlyFlowCSV(nil, func(int64) string { return "0" }), []string{"JPY"}))
	if !strings.HasSuffix(monthly, "Missing: amounts without an exchange rate,JPY\n") {
		t.Fatalf("monthly CSV missing footer not appended:\n%q", monthly)
	}
}
