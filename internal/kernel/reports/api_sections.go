// SPDX-License-Identifier: MIT

package reports

import "github.com/monstercameron/CashFlux/internal/money"

// Section names a part of Page that can be loaded separately when it comes near the screen.
type Section string

const (
	// SectionSummary holds the headline answer, flow, shares, checks, basis, filters and saved views.
	SectionSummary Section = "summary"
	// SectionReasons holds Went, Came and Findings.
	SectionReasons Section = "reasons"
	// SectionChart holds Steps, StepKind, KeptIn, Finished and Rhythm.
	SectionChart Section = "chart"
)

// Table is what came in and went out by step.
type Table struct {
	// Columns are months, up to 12 of them, else years, at most the last 12. They hold the days of the
	// view only, so that a row adds up to its Total unless years were cut off.
	Columns []Step
	Cut     bool
	// Rows are the categories of what was spent, then those of what came in.
	Rows []TableRow
	// Totals are In, Out and Kept of all Rows, in this order.
	In, Out, Kept TableRow
}

// TableRow is a category, or a total. One of kind NoRate is in its own currency and in no total.
type TableRow struct {
	Line Line
	// Income says that it came in.
	Income bool
	Cells  []money.Money
	Total  money.Money
}

// Full is what the version for paper adds.
type Full struct {
	Table Table
	// Lists has what went out in all Ways except ByPayment and that of the page, with the 25 largest
	// lines of each and Others.
	Lists []WayList
}

// WayList is a list and what it goes by.
type WayList struct {
	Way  Way
	List List
}
