// SPDX-License-Identifier: MIT

package studio

import "github.com/monstercameron/CashFlux/internal/kernel"

// Draft is a tile as filled in on a form. Which of the fields below Places counts depends on Kind;
// the others are ignored and not saved.
type Draft struct {
	ID string
	// Title is at most 60 characters. Two tiles may have the same.
	Title string
	Kind  Kind
	Time  Time
	// Width is how wide the tile is on a board it is new on.
	Width Width
	// Places are the ids of the boards it stands on.
	Places []string

	// Lines are the figures of the kind Figure, one to four.
	Lines []Line
	List  List
	Chart ChartOf
	// Text is the note: paragraphs with an empty line between them, "- " before the entries of a
	// list, "# " before a heading, "> " before a quotation, **words** for strong and *words* for stressed
	// ones, [words](address) for a link and {{formula}} for a figure.
	Text string
	File File
	// Steps are in the order they were added. The last one that nothing takes from is what the tile
	// shows.
	Steps []Step
}

// Edit is a changed tile. Stamp is the one the form was opened with. It covers what the tile shows,
// its title, and which boards it stands on (not its width or order on those boards).
type Edit struct {
	Draft
	Stamp kernel.Stamp
}

// Line is one figure of a tile.
type Line struct {
	// Formula is the name of a figure or a formula of one's own.
	Formula string
	// Shown is how to show a value that is no amount. Amounts ignore it.
	Shown ValueKind
	// Below is a line of words under it, with formulas in double braces. It may be empty.
	Below string
	// Target is a formula for what it is measured against. Empty is no target. It has to be of the
	// same kind: an amount for an amount.
	Target string
	// Compare adds the same figure over as many days just before. For a time that is one or more
	// whole months it is as many whole months before.
	Compare bool
}

// Listed says which records a list holds.
type Listed string

const (
	// Transactions are those of the tile's time, dated up to today.
	Transactions Listed = "transactions"
	// Accounts are the ones in use, with their balance of today.
	Accounts Listed = "accounts"
	// Budgets are those of the period that is running, with what is spent of the limit.
	Budgets Listed = "budgets"
	// Goals are the ones that are not archived, with what is saved of the target.
	Goals Listed = "goals"
	// Bills are what falls due from today on for 30 days, and what is late.
	Bills Listed = "bills"
	// Tasks are the open to-dos.
	Tasks Listed = "tasks"
	// Categories are those with spending in the tile's time, without transfers and less refunds.
	Categories Listed = "categories"
)

// Order is how a list is sorted. An order that does not fit the records is refused with ProblemOrder.
type Order string

const (
	// Standard is newest first for transactions, the most used first for budgets and categories,
	// soonest first for bills and to-dos, and the order of their own page for the others.
	Standard Order = ""
	// Largest is the largest amount first, by its value in the main currency and without its sign.
	// It fits all but to-dos.
	Largest Order = "largest"
	// ByName is alphabetical. It fits all but transactions.
	ByName Order = "name"
	// Oldest is the oldest first. It fits only transactions.
	Oldest Order = "oldest"
)

// Side limits transactions to one direction. Transfers between the household's own accounts are on
// neither side, and what was left out of reports is not either.
type Side string

const (
	// Both is every transaction.
	Both Side = ""
	// Spent are the payments. What came back for one is not listed.
	Spent Side = "spent"
	// Earned is the income.
	Earned Side = "earned"
)

// List is what the kind Records shows.
type List struct {
	Of Listed
	// The ids and the tag narrow it down, and all that are set have to hold. An account fits
	// transactions and bills, a category with the ones below it transactions and budgets, a tag
	// transactions, a member everything. Others are ignored.
	AccountID, CategoryID, MemberID, Tag string
	// Only fits transactions.
	Only  Side
	Order Order
	// Rows is how many to show at most: 3, 5 or 10. A tile of an earlier version can have another number,
	// which it keeps until somebody chooses one of these.
	Rows int
}

// ChartKind is what a chart shows.
type ChartKind string

const (
	// NetWorth is what the household owns without what it owes at the end of each month, and today.
	NetWorth ChartKind = "worth"
	// Flow is what came in and what was spent in each month.
	Flow ChartKind = "flow"
	// Spending is what was spent in each month: in Chart.CategoryID and below it, with Chart.Tag, or
	// with the value of a field. With none of them set it is all spending.
	Spending ChartKind = "spending"
	// Income is what came in in each month, limited like Spending.
	Income ChartKind = "income"
	// Left is what came in less what was spent in each month, limited like Spending. A month in which
	// more was spent is below zero.
	Left ChartKind = "left"
	// OfFigure is one figure or formula at the end of each month, or over each month when it is about
	// a time.
	OfFigure ChartKind = "figure"
	// Shares is the spending of the tile's time by category, the largest five and the rest.
	Shares ChartKind = "shares"
)

// ChartOf is what the kind Chart shows. Spending, Income and Left count split lines by their own category and tags,
// less refunds, and without transfers.
type ChartOf struct {
	Over                 ChartKind
	Formula              string
	CategoryID, Tag      string
	FieldKey, FieldValue string
	// Months is 6, 12 or 24, the current one included, or another number like List.Rows. Shares ignores
	// it.
	Months int
}

// File is one of the household's files.
type File struct {
	ID, Name string
	// Picture is true for an image, false for a file with columns.
	Picture bool
	// Describe says in words what the picture shows. A picture without it is refused with
	// ProblemDescribe.
	Describe string
}

// StepKind is what a step does.
type StepKind string

const (
	// Take starts with records (Of) or with one figure (Formula).
	Take StepKind = "take"
	// Keep keeps the rows whose Column passes Test with Value.
	Keep StepKind = "keep"
	// AddUp makes one row for each different value of By, or a single value when By is empty, by
	// putting Column together as Sum says.
	AddUp StepKind = "sum"
	// Work is a formula that can use the names of other steps.
	Work StepKind = "work"
	// Choose takes the first step of From when Formula is true, otherwise the second.
	Choose StepKind = "choose"
	// Show decides how the result is drawn: As.
	Show StepKind = "show"
	// Join puts up to four shown results below one another.
	Join StepKind = "join"
	// Button does something when it is pressed: Press.
	Button StepKind = "button"
	// Former is a step of an earlier version that can no longer be added. It keeps working, or is
	// passed over when it only changed colours. Commands take it from the saved tile by its id, so
	// only its ID and From count here.
	Former StepKind = "former"
)

// Sum is how a column is put together.
type Sum string

// The ways to put a column together. Rows counts rows and needs no column.
const (
	Added    Sum = "added"
	Rows     Sum = "rows"
	Average  Sum = "average"
	Smallest Sum = "smallest"
	Greatest Sum = "greatest"
)

// Test compares a column with a value. Words are compared without regard to capital letters.
type Test string

// The tests of a step. More and Less fit only columns of numbers, amounts and days.
const (
	Is       Test = "is"
	IsNot    Test = "isNot"
	Contains Test = "contains"
	More     Test = "more"
	Less     Test = "less"
)

// Pressed is what a button does.
type Pressed string

const (
	// ApplyRules gives transactions without a category the one their rules say.
	ApplyRules Pressed = "applyRules"
	// BookDue books the repeating payments that are due and book themselves.
	BookDue Pressed = "bookDue"
	// AddTask adds a to-do with the title in Step.Value.
	AddTask Pressed = "addTask"
)

// Step is one step of a tile. Each StepKind says which fields it uses. Value is what Keep compares
// with, the heading of what Show shows when several are joined, and the words on a Button.
type Step struct {
	ID string
	// Name is what later formulas call it. It is optional and differs from every figure and step.
	Name string
	Kind StepKind
	// From are the ids of the steps it takes from. Empty is the step before it.
	From    []string
	Of      Listed
	Formula string
	Column  string
	Test    Test
	Value   string
	Sum     Sum
	By      string
	As      Kind
	Press   Pressed
	// List narrows down the records that Take starts with, as in a list. For Show it says how a list is
	// sorted and how long it is. Its Of is ignored.
	List List
	// Line says how Show shows a figure: its fields apart from Formula. Its formulas can use the names of
	// other steps.
	Line Line
	// Chart is a chart that Take starts with when Of and Formula are empty. Show then draws it as it is,
	// and Keep and AddUp get its points or shares.
	Chart ChartOf
}
