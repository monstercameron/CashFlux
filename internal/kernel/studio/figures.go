// SPDX-License-Identifier: MIT

package studio

import "github.com/monstercameron/CashFlux/internal/kernel"

// Subject groups figures by what they are about.
type Subject string

// The subjects, in the order the groups have. Yours are the household's own.
const (
	Yours        Subject = "yours"
	Money        Subject = "money"
	OfAccounts   Subject = "accounts"
	OfBudgets    Subject = "budgets"
	OfGoals      Subject = "goals"
	OfDebts      Subject = "debts"
	OfEvents     Subject = "events"
	OfPlans      Subject = "plans"
	OfPayments   Subject = "payments"
	OfFields     Subject = "fields"
	EverythingOf Subject = "other"
)

// Figures is what a search found.
type Figures struct {
	CanEdit bool
	// Own is how many figures the household has made, whatever the search is.
	Own int
	// Groups are the subjects with at least one match.
	Groups []FigureGroup
}

// FigureGroup is the figures about one subject, by title.
type FigureGroup struct {
	Subject Subject
	Figures []FigureRow
}

// FigureRow is one figure.
type FigureRow struct {
	// Name is what formulas call it. It never changes.
	Name string
	// Title is what people call it, and About a sentence that explains it, which may be empty.
	Title, About Label
	Own          bool
	// Value is nil when it cannot be worked out, and Problem then says why. An amount without an
	// exchange rate is named in Missing and is no problem.
	Value   *Value
	Problem *kernel.Problem
	Missing []string
	// Uses is in how many tiles, workflows, first sentences of pages and own figures it stands.
	Uses int
}

// FigureDetails is one figure with where it comes from.
type FigureDetails struct {
	FigureRow
	CanEdit bool
	Stamp   kernel.Stamp
	// Formula is empty for a figure that is read directly from the records.
	Formula string
	// Shown is how its value is shown when it is no amount.
	Shown ValueKind
	// Parts are the figures in the formula, in their order and without repeats.
	Parts []FigurePart
	Used  []Use
}

// FigurePart is a figure inside a formula with its value, which is nil when it cannot be worked out.
type FigurePart struct {
	Name  string
	Title Label
	// Missing lists the currencies without an exchange rate that Value leaves out.
	Value   *Value
	Missing []string
}

// UseKind is what uses a figure.
type UseKind string

// What can use a figure.
const (
	InTile     UseKind = "tile"
	InWorkflow UseKind = "workflow"
	InPage     UseKind = "page"
	InFigure   UseKind = "figure"
)

// Use is one place where a figure stands. For InFigure the id is the figure's name.
type Use struct {
	Kind      UseKind
	ID, Title string
}

// FigureDraft is a figure as filled in on a form.
type FigureDraft struct {
	// Name is what formulas call it: small letters, digits and underscores, a letter first. When it is
	// empty, AddFigure makes one from the title that is still free. Adding the same draft twice adds
	// one figure.
	Name string
	// Title is what people call it, at most 60 characters.
	Title string
	// Formula adds, compares and divides figures. Amounts are added exactly, and an amount and a
	// number cannot be added.
	Formula string
	// Shown is Number, Percent, InMonths or InDays, for a value that is no amount. Amount fits a
	// formula of nothing but typed numbers; one with an amount in it is an amount by itself.
	Shown ValueKind
	About string
}

// FigureEdit is a changed figure. Stamp is the one the form was opened with.
type FigureEdit struct {
	FigureDraft
	Stamp kernel.Stamp
}

// Checked is what a formula gives now.
type Checked struct {
	// Value is nil when Problem is set or the formula is empty.
	Value   *Value
	Missing []string
	Parts   []FigurePart
	// Problem says what is wrong, between the characters Start and End, End not included. Both are 0
	// when it is about the whole formula.
	Problem    *kernel.Problem
	Start, End int
}
