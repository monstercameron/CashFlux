// SPDX-License-Identifier: MIT

package studio

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ValueKind says what a value is, and with that which field of Value holds it.
type ValueKind string

const (
	// Amount is money: Money.
	Amount ValueKind = "amount"
	// Percent is a percentage: Hundredths, so that 1250 is 12.5%. A formula that gives 12.5 and is
	// shown as a percentage is 12.5%, not 1250%.
	Percent ValueKind = "percent"
	// Number is a number without a unit: Hundredths, so that 300 is 3.
	Number ValueKind = "number"
	// InMonths is a number of months to one decimal: Hundredths, so that 1060 is 10.6 months. In a text such a value is
	// a Number, because whoever wrote the text wrote the word as well.
	InMonths ValueKind = "months"
	// InDays is a number of days, in the same way.
	InDays ValueKind = "days"
	// YesNo is true or false: Yes.
	YesNo ValueKind = "yesNo"
	// Month is a calendar month: its first day in Day.
	Month ValueKind = "month"
)

// Value is a figure, worked out exactly and rounded once, half away from zero. Amounts are in the
// main currency; the ones without an exchange rate are left out and named beside it.
type Value struct {
	Kind       ValueKind
	Money      money.Money
	Hundredths int64
	Yes        bool
	Day        time.Time
}

// Link is the page behind what a tile shows, chosen by its data.
type Link struct {
	// Of is where the records are; empty is no link.
	Of Listed
	// Reports is true for spending by category or month, which Reports explains, and Worth for net
	// worth.
	Reports, Worth bool
	// The record or the filter the tile is limited to.
	AccountID, CategoryID, MemberID, Tag string
	// FileID is the file of a picture or a table.
	FileID string
	// From and To are the days the tile covers, both included, zero when it is about now.
	From, To time.Time
}

// Shown is what a tile shows. Which fields are set depends on Kind; for a tile made of steps Kind is
// that of its last step, and Join sets Parts.
type Shown struct {
	ID, Title string
	Kind      Kind
	Width     Width
	Today     time.Time
	// About is the account, category, tag, member or field value it is limited to, in the words of
	// the household. Empty is no limit.
	About string
	Link  Link
	// Waiting is true for a preview in which something still has to be chosen.
	Waiting bool
	// Empty is true when it works and there is nothing to show, such as no transactions this month.
	Empty bool
	// Missing lists the currencies, sorted and without repeats, without an exchange rate, whose
	// amounts are left out.
	Missing []string
	// Trouble is why there is nothing else here. NoRate is never one: the rest is shown.
	Trouble *Trouble
	// Doubts are what a saved tile of an earlier version may show otherwise than before. They are for the
	// household to look at: once somebody saves the tile, with or without a change, there are none.
	Doubts []Doubt
	// Twins are the records in its formulas that share their name with another one of their kind, so that it can say which
	// of them it is about.
	Twins []Twin

	Lines  []LineShown
	Rows   []Row
	More   int // records beyond Rows
	Says   Message
	Points []Point
	Slices []Slice
	Text   []Block
	File   FileShown
	Button *ButtonShown
	Parts  []Shown
	// Steps says what came out of each step, in the order of the draft, for the form.
	Steps []StepShown
}

// Twin is a record that is called the same as another one. Made is the day it was added, or zero when nobody knows.
type Twin struct {
	Name string
	Made time.Time
}

// LineShown is one figure of a tile.
type LineShown struct {
	// Label names the figure when there are several.
	Label Label
	Value Value
	// Missing lists the currencies without an exchange rate that Value leaves out, so that a sum that
	// is not complete never looks like one that is.
	Missing []string
	Below   []Words
	// Target is what it is measured against, and Used how much of that the value is in whole
	// percent, rounded down and never below 0. Target is nil without one or when it is zero or negative.
	Target *Value
	Used   int
	// Before is the same figure over the time before, and Change what came to it since. A share of
	// change is not given. Both are nil without a comparison.
	Before, Change *Value
}

// Words is a piece of a text: what was typed, or the value of a formula in it. Problem is set
// instead when the formula cannot be worked out, and Text is then the formula.
type Words struct {
	Text    string
	Value   *Value
	Link    string
	Problem *kernel.Problem
	// Strong and Stressed are how a note marks it.
	Strong, Stressed bool
}

// BlockKind is what a part of a note is.
type BlockKind string

// The parts of a note.
const (
	Paragraph BlockKind = "paragraph"
	Heading   BlockKind = "heading"
	Entry     BlockKind = "entry"
	Quote     BlockKind = "quote"
)

// Block is one paragraph, heading, quotation or entry of a list in a note.
type Block struct {
	Kind  BlockKind
	Words []Words
}

// Row is one record in a list.
type Row struct {
	// ID and Title are those of the record. The everyday amount of the flex method is the budget
	// budgeting.EverydayID and has no title: a page names it in the language of the person.
	ID, Title string
	// About is the category of a transaction, otherwise the account it belongs to. It may be empty.
	About string
	// Day is the day of a transaction, a bill or a to-do, zero for others and to-dos without one.
	Day time.Time
	// Amount is in the record's own currency: what a transaction moved, a balance, what is spent of
	// a budget or category, what a goal has, what a bill asks. It is nil for a to-do.
	Amount *money.Money
	// Whole is the amount of the whole transaction when only some of its lines are asked for. Amount is
	// then what those come to.
	Whole *money.Money
	// Of is the limit of a budget or the target of a goal, and Used how much of it that is in whole
	// percent, rounded down.
	Of   *money.Money
	Used int
	// Value is what a group of records comes to when it is no amount, such as how many there are.
	// Groups by day or month have a Day and no title.
	Value *Value
}

// MessageKind is what a chart has to say, and with that which fields of Message are set.
type MessageKind string

const (
	// Rose means that the last month is above the first: Change, positive. From and Value are the
	// two that are compared, of the days Since and Day. Only months that are over are compared, but
	// net worth counts today.
	Rose MessageKind = "rose"
	// Fell means that it is below: Change, positive.
	Fell MessageKind = "fell"
	// Same means that both are equal.
	Same MessageKind = "same"
	// Highest is the largest of the months: Day and Value. The current month counts.
	Highest MessageKind = "highest"
	// Leads is the largest share: Name and Value, a percentage of the whole.
	Leads MessageKind = "leads"
	// Kept is what came in without what was spent over all months: Value, not negative.
	Kept MessageKind = "kept"
	// Overspent is what was spent beyond what came in over all months: Value, positive.
	Overspent MessageKind = "overspent"
)

// Message is the one sentence of a chart. The kind is empty when there is nothing to say.
type Message struct {
	Kind       MessageKind
	Name       string
	Since, Day time.Time
	From       Value
	Value      Value
	Change     Value
}

// Point is one month of a chart. Value is nil for a month that could not be worked out: a gap, not
// a zero.
type Point struct {
	// Day is the last day of the month, or today for the current one.
	Day   time.Time
	Value *Value
	// Second is what was spent, for Flow, where Value is what came in.
	Second *Value
}

// Slice is one share of a whole. Rest marks what is not shown by itself. The shares in hundredths of
// a percent add up to 10000.
type Slice struct {
	ID, Name   string
	Rest       bool
	Value      Value
	Hundredths int
}

// FileShown is a picture or the first rows of a table. Cells are as they are in the file.
type FileShown struct {
	ID, Name, Describe string
	Columns            []string
	// Numbers says of each column whether all its cells are numbers, which then stand at the right.
	Numbers []bool
	// Cells are at most ten rows; Count is how many the file has.
	Cells [][]string
	Count int
}

// ButtonShown is a button in a tile. API.Press needs its step. Title is empty unless the household
// named it.
type ButtonShown struct {
	StepID string
	Press  Pressed
	Title  string
}

// StepShown is what came out of a step: a number of rows, or one value.
type StepShown struct {
	ID string
	// Rows is -1 when the result is a value. Grouped says that each row stands for several records.
	Rows    int
	Grouped bool
	Value   *Value
	// Missing lists the currencies without an exchange rate that Value or the rows leave out.
	Missing []string
	// Columns are what a step after it can keep, add up and sort.
	Columns []Column
	Problem *kernel.Problem
	// Waits says why nothing came out of a step without a Problem. It is empty for a step that is
	// complete, also when it has no rows and no value to say, such as one that draws.
	Waits StepWait
}

// StepWait says what a step waits for.
type StepWait string

const (
	// WaitsForChoice is a step in which something still has to be chosen.
	WaitsForChoice StepWait = "choice"
	// WaitsForStep is a step that takes from one that waits, or names one in its formula.
	WaitsForStep StepWait = "step"
)

// Column is a column of the rows between steps.
type Column struct {
	Name  string
	Label Label
	Kind  ColumnKind
}

// ColumnKind is what a column holds.
type ColumnKind string

// The kinds of columns.
const (
	OfWords   ColumnKind = "words"
	OfAmounts ColumnKind = "amounts"
	OfNumbers ColumnKind = "numbers"
	OfDays    ColumnKind = "days"
)
