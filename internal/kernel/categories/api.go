// SPDX-License-Identifier: MIT

// Package categories holds the business logic of categories and how they nest.
//
// api.go holds the interface, the types of its commands and what a page shows.
package categories

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with categories.
//
// Figures are about the last 12 months: this month up to and including today, and the eleven months
// before it. They are in the household's main currency. Spending and income are those of Reports,
// Budgets and Home, from the same function: a line of a split counts in its own category, a linked
// refund lowers spending and is never income, and transfers and transactions dated after today count
// as neither.
//
// A category contains its subcategories, at any depth. What is said about a category includes them
// unless it says "itself". Categories that name each other in a circle, or one that is gone, as what
// they are part of are treated as being on their own.
//
// Every member may ask. The commands need kernel.EditRecords.
type API interface {
	// Page returns the categories as a list to look through.
	Page(ctx context.Context, view View) (Page, error)
	// Category returns one category and everything that uses it, or kernel.ErrNotFound.
	Category(ctx context.Context, id string) (Details, error)
	// Form returns what the form starts with: the category, or a new one when id is empty. A new one
	// is part of partOfID and of its kind when that names a category, else on its own and Spending.
	Form(ctx context.Context, id, partOfID string) (Form, error)
	// Choices returns the categories a person can pick for a purpose, in the order of the lists.
	Choices(ctx context.Context, ask Ask) ([]Choice, error)
	// TryEdit says what saving a draft would change besides the category itself. It refuses nothing:
	// while the draft cannot be saved it returns what can already be said.
	TryEdit(ctx context.Context, draft Draft) (EditEffects, error)
	// TryMerge says what Merge would change, worked out by the same function that changes it. An
	// unfinished choice gives the zero Effects.
	TryMerge(ctx context.Context, merge Merge) (Effects, error)
	// Missing lists references across saved records to category ids that no longer exist.
	Missing(ctx context.Context) ([]MissingRef, error)

	// Add creates a category. Adding the same draft twice changes nothing the second time.
	//
	// It refuses an empty name (ProblemName), the name of another category in the same place, in
	// either kind and without regard to case and spaces (ProblemNameTaken), a kind that does not
	// exist or differs from that of PartOfID (ProblemKind), a PartOfID that is gone (ProblemPart), and
	// a TaxLine that is not on the form (ProblemTaxLine).
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Edit replaces a category's details. A new kind is given to everything in it as well.
	//
	// It refuses what Add refuses, but a name that was already taken only when the name or the place
	// changes; a PartOfID that is the category itself or in it (ProblemPart); and a new kind while a
	// budget counts the category or one in it (ProblemKindBudget, with the budget's name).
	Edit(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Merge moves everything that names a category to another one and deletes it, in one commit. The
	// subcategories move into the other one. When that one is inside the category that goes, it
	// first takes its place. A budget or a rule that then names a category twice names it once; two
	// budgets stay two. Nothing is left that names the deleted category.
	//
	// It refuses a category that is gone, the same one twice, two of different kinds, and an Into with
	// both fields or neither (ProblemInto). It refuses a NewName that exactly one other category of
	// that kind has, wherever that is, without regard to case and spaces, with a NameInUseError; one
	// that two or more have (ProblemIntoSeveral, with the name); one that a category of the other
	// kind has in the same place (ProblemNameTaken); and an empty one (ProblemName). All are at the
	// field "into".
	Merge(ctx context.Context, merge Merge) (Merged, error)
	// Remove deletes a category nothing uses. What is in it moves up to where it was. It refuses a
	// category that is in use (ProblemUsed) and a move that would put two of one name in one place
	// (ProblemNameTaken).
	Remove(ctx context.Context, id string, stamp kernel.Stamp) (Removed, error)
	// RemoveUnused deletes several categories nothing uses, all or none, as Remove does. Ids that are
	// gone are passed over.
	RemoveUnused(ctx context.Context, ids []string) (kernel.Receipt, error)
	// SetIcons sets the glyphs of several categories in one commit with one undo. Each entry carries
	// the stamp it was loaded with: if any category changed or was removed meanwhile, or any icon is
	// unknown (ProblemIcon), nothing is saved.
	SetIcons(ctx context.Context, choices []IconChoice) (kernel.Receipt, error)
	// OfferIcons says who would receive which category names and what it costs, or why nothing can
	// be sent now. Empty ids covers every category without a chosen glyph; otherwise only the named
	// ones without a chosen glyph, up to aidesk.MostLines. It sends nothing.
	OfferIcons(ctx context.Context, ids []string) (Offer, error)
	// ProposeIcons sends the category names named by agreed to the AI service and returns its glyph
	// proposals without saving anything. Unknown answer words are ignored and hand-chosen icons are
	// never proposed.
	ProposeIcons(ctx context.Context, ids []string, agreed Agreed) ([]IconProposal, error)
	// RepairMissing removes only references that are safe to drop (essentials and ignored
	// subscriptions when no surviving category or transaction still holds the id), in one
	// transaction with one undo. Uncertain references are left untouched in Remaining. Running it
	// twice changes nothing.
	RepairMissing(ctx context.Context) (Repaired, error)
}

// View says what to show.
type View struct {
	// Search keeps the categories whose name contains it, without regard to case and accents,
	// everything in them, and the ones they are in. It changes no figure. Empty shows all.
	Search string
	// By is the order of the categories, and of those in each of them.
	By By
}

// By is an order of categories.
type By string

// The orders.
const (
	// ByAmount has the largest first, then those with more money back than spent, and those without
	// anything in the last 12 months last, by name.
	ByAmount By = ""
	ByName   By = "name"
)

// Page is what the page shows.
type Page struct {
	// Since and Today are the first and last day of the figures.
	Since, Today time.Time
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// CanAsk is true when an AI service is set up to propose category glyphs.
	CanAsk   bool
	Standing Standing
	// Missing are the currencies without an exchange rate that a figure on the page leaves out,
	// sorted and without repeats.
	Missing []string
	// Count is the number of categories, Matching how many of them the search finds by their own
	// name, and Unused how many Choices offers for deleting.
	Count, Matching, Unused int
	Spending, Income        Side
	// Twins are pairs with the same name in the same place, at most three, in the order of the lists.
	Twins []Twin
	// Uneven is about the split transactions in the figures that count whole. A search changes nothing
	// about it.
	Uneven Uneven
}

// Uneven is about split transactions whose parts do not add up to them. Each counts whole under its own
// category, and its parts count nowhere.
type Uneven struct {
	// Count is how many there are, of spending and income together, and Total what they count for.
	// Like the figures, Total is without money that came back.
	Count int
	Total kernel.Total
	// The rest is about the only one, and empty when there are several. Category is the name of its
	// own category, and empty when it has none or one that is gone.
	ID, Payee, Category string
	// Income reports that it is money that came in.
	Income bool
	// Amount is what the transaction itself says, and Gap how far its parts are from that. Both are
	// in its own currency and not below zero.
	Amount, Gap money.Money
	// Over reports that the parts are more than the transaction. Otherwise they are short of it.
	Over bool
}

// Standing is what the page says first.
type Standing struct {
	Case Case
	// Without is how many transactions have no category: those of the last 12 months without
	// transfers, a split when any of its lines has none. A category that is gone counts as none.
	Without int
	// Categories is the number of categories.
	Categories int
}

// Case is which sentence applies.
type Case string

// The cases, checked in this order.
const (
	// NoCategories means that there are none, whatever the ledger holds.
	NoCategories Case = "noCategories"
	// Waiting means that there are no transactions in the last 12 months, without counting transfers.
	Waiting Case = "waiting"
	// SomeWithout means that Without is not 0.
	SomeWithout Case = "someWithout"
	// AllFiled means that every transaction has a category.
	AllFiled Case = "allFiled"
)

// Side is all spending or all income.
type Side struct {
	// Total is the household's spending or income. It is the sum of the Total of Categories, Without
	// and Elsewhere, whatever is searched for.
	Total kernel.Total
	// Categories are those on their own in the order of View.By, with the others inside them in the
	// same order.
	Categories []Category
	// Without is what has no category, and Elsewhere what is filed in a category of the other kind,
	// such as wages in Groceries. Each is nil when there is none of it, and during a search.
	Without, Elsewhere *Rest
}

// Rest is an amount that belongs to no category of a side.
type Rest struct {
	// Count is the number of transactions, a split once.
	Count int
	Total kernel.Total
}

// Category is one category with its figures.
type Category struct {
	ID, Name string
	// Stamp is that of the category itself.
	Stamp kernel.Stamp
	Kind  Kind
	// Activity says how to read Total.
	Activity Activity
	// Total is never negative. Own is the part filed in the category itself, read the same way, so it
	// is below zero when it went against the rest. It is nil unless both the category itself and one
	// in it have something in the last 12 months.
	Total kernel.Total
	Own   *kernel.Total
	// Count is the number of transactions Total is made of, a split once.
	Count int
	// AllBack reports that Activity is Active with Count 0 because own-side spending or income in
	// the last 12 months was fully offset by linked refunds, not only excluded, transfer, zero, or
	// opposite-kind entries.
	AllBack bool
	// LastUsed is the day of the latest transaction up to today, transfers included, however long
	// ago. It is the zero time when there never was one.
	LastUsed time.Time
	// Used reports that something names the category itself: a transaction or a line of a split of any
	// day, or anything in Details.Uses. Subcategories do not count, nor does what the app has
	// learned about payees, which moves along or goes with the category.
	Used       bool
	Deductible bool
	// Color is the one it was given, else that of the nearest category it is in that has one, as it
	// is stored. It is empty when there is none.
	Color string
	// Icon is the glyph name to show for this category, always non-empty: chosen, guessed, parent's,
	// or the default for spending or income.
	Icon string
	// IconChosen reports that a person chose Icon. False when it was chosen automatically.
	IconChosen bool
	// Twin reports that another one in the same place has this name.
	Twin bool
	// Percent is Total as a share of Side.Total in whole percent, at most 100. It is 0 unless Activity
	// is Active, and when a missing rate would make it untrue.
	Percent int
	// Parts is what Total is made of: Own, and then the subcategories with something in the last 12
	// months, the largest first. It is empty when only the category itself has something. A search
	// changes nothing about it.
	Parts []Part
	// In are its subcategories. InNames are the names of all of them by name, also of those a search
	// leaves out.
	In      []Category
	InNames []string
}

// Part is a part of a category's total: the category itself, or one in it with everything in that.
type Part struct {
	ID, Name, Color string
	// Percent is a share of Side.Total. Those of all parts add up to that of the category; one that
	// went against the rest has 0.
	Percent int
	// Total is below zero when it went against the rest.
	Total kernel.Total
}

// Kind is which way the money of a category goes.
type Kind string

// The kinds.
const (
	Spending Kind = "spending"
	Income   Kind = "income"
)

// Need says whether a spending category is a need or a want in a 50/30/20 plan.
// NeedAuto lets CashFlux decide from bills and fixed/non-monthly categories.
type Need string

// The need/want choices.
const (
	NeedAuto Need = ""
	NeedNeed Need = "need"
	NeedWant Need = "want"
)

// Activity is how a category was used.
type Activity string

// The activities.
const (
	// Active means that Total is what was spent or earned. It is zero when all of it came back, and
	// when there are only transfers, amounts of the other kind or ones left out of reports.
	Active Activity = "active"
	// CameBack means that more came back than was spent, or was given back than was earned. Total is
	// the difference.
	CameBack Activity = "cameBack"
	// Dormant means nothing in the last 12 months, but something before; LastUsed says when.
	Dormant Activity = "dormant"
	// Untouched means that nothing was ever filed in it up to today.
	Untouched Activity = "untouched"
)

// Twin is a pair of categories with the same name in the same place.
type Twin struct {
	// ID is the one with fewer transactions, which is to be merged into IntoID.
	ID, IntoID, Name string
	// Parent is the name of the category they are in, or empty.
	Parent string
}

// Details is one category with everything that uses it.
type Details struct {
	Category
	// Since and Today are the first and last day of the figures.
	Since, Today time.Time
	CanEdit      bool
	// PartOf is the category it is in, or nil.
	PartOf *Choice
	// Other is what went the other way in this category and its subcategories in the last 12 months
	// (income in a spending category, or spending in an income category), matching Transactions. Nil
	// when there is none.
	Other *kernel.Total
	// Uses is what names the category itself, apart from transactions, in the order of the kinds
	// below, then by name.
	Uses []Use
	// Budgeted reports that a budget counts the category itself, also through one it is in. It is
	// true for income.
	Budgeted bool
	// Tax is nil for income.
	Tax *Tax
}

// Use is something that names a category.
type Use struct {
	Kind UseKind
	// ID and Name are empty for kinds that are one thing: rules, income of the budgets, income of the
	// tax estimate, essentials and ignored subscriptions.
	ID, Name string
	// Count is how many there are, for the rules, which come as one entry. It is 1 for the others.
	Count int
}

// UseKind is the kind of thing that names a category.
type UseKind string

// The kinds of use, in the order they are listed. They are every place in the saved data that can
// hold the id of a category, besides transactions, their lines and other categories. What the app has
// learned about payees, the lines of imports and the filter that was last open hold it too: they move
// along or go with the category without a word. The history and the runs of a workflow stay as they
// are, because they say what happened.
const (
	UsedByBudget       UseKind = "budget"
	UsedByGoal         UseKind = "goal"
	UsedByBill         UseKind = "bill"
	UsedByRules        UseKind = "rules"
	UsedByFavorite     UseKind = "favorite"
	UsedByWorkflow     UseKind = "workflow"
	UsedByFilter       UseKind = "filter"
	UsedByTile         UseKind = "tile"
	UsedByIncome       UseKind = "income"
	UsedByTaxes        UseKind = "taxes" // the income of an estimate on Reports
	UsedByEssentials   UseKind = "essentials"
	UsedByIgnored      UseKind = "ignored"
	UsedByTransactions UseKind = "transactions"
)

// Tax is what a category means for taxes.
type Tax struct {
	Deductible bool
	// Line is the line of Schedule C, or the zero TaxLine.
	Line TaxLine
	// Sum is the deductible spending from January 1 to today, of the category itself. It is nil when
	// the category is not deductible.
	Sum *kernel.Total
}

// TaxLine is a line of Schedule C that a category can go on.
type TaxLine struct {
	// Key is what a category saves. It stays the same when the form numbers the line differently.
	Key string
	// Number is what stands before the line, such as "24b", on the form for the year of Today.
	Number string
}

// Draft is a category as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens for a new one. Form leaves it empty then.
	ID string
	// Stamp is the one the form was opened with, and empty for a new category.
	Stamp kernel.Stamp
	Name  string
	Kind  Kind
	// PartOfID is the category it is in, or empty.
	PartOfID   string
	Deductible bool
	// TaxLine is the Key of one of Form.TaxLines, or empty. It and Deductible are saved as empty for
	// income, and TaxLine for a category that is not deductible.
	TaxLine string
	// Icon is the chosen glyph name from the fixed list, or empty to choose automatically.
	Icon string
	// Need marks a spending category as a need or a want for 50/30/20 planning, or NeedAuto to let
	// bills and fixed/non-monthly classes decide. Saved as NeedAuto for income.
	Need Need
}

// Form is what the form shows.
type Form struct {
	Draft   Draft
	CanEdit bool
	// CanAsk is true when an AI service can propose a glyph: one is set up, and nobody chose a glyph.
	CanAsk bool
	// Glyphs are the valid glyph names in display order.
	Glyphs []string
	// TaxLines are the lines of Schedule C for this year that a category can go on, in its order.
	TaxLines []TaxLine
}

// Ask says which categories to choose from.
type Ask struct {
	For Purpose
	// Kind limits PartOf to one kind.
	Kind Kind
	// ID is the category that is being moved or merged. PartOf leaves out this one and everything in
	// it, Into leaves out only this one and offers its kind.
	ID string
}

// Purpose is what a category is chosen for.
type Purpose string

// The purposes.
const (
	// PartOf offers the categories another one can be put in.
	PartOf Purpose = "partOf"
	// From offers every category, to be merged into another.
	From Purpose = "from"
	// Into offers the categories that can take over from ID.
	Into Purpose = "into"
	// Unused offers the categories nothing uses and that have no subcategories.
	Unused Purpose = "unused"
)

// Choice is a category to pick.
type Choice struct {
	ID, Name string
	Kind     Kind
	// Path are the names of the categories it is in, outermost first.
	Path []string
	// Stamp is that of the category, for merging it.
	Stamp kernel.Stamp
}

// EditEffects is what saving a draft changes besides the category itself.
type EditEffects struct {
	// Along are the names of the categories in it that get the new kind too.
	Along []string
	// Double are the budgets that count the same spending after the move and did not before.
	Double []string
	// Earlier are the running budgets whose finished months change after the move.
	Earlier []EarlierBudget
	Tax     TaxShift
}

// EarlierBudget is a running budget whose spending in a finished month changes after a move or merge.
type EarlierBudget struct {
	Name   string
	Month  time.Time // first day of the latest finished month that changes
	Before money.Money
	After  money.Money
	// Missing lists currencies without an exchange rate when the amounts cannot be compared.
	Missing []string
}

// TaxShift is by how much the deductible spending from January 1 to today changes. At most one of
// them is set, and only when it is not zero.
type TaxShift struct {
	Adds, Drops *money.Money
	// Missing are the currencies without an exchange rate in the spending that changes sides. Then the amount is not
	// known, not even whether it goes up or down, and neither of the two is set.
	Missing []string
}

// Merge is a category that goes and the one that takes over.
type Merge struct {
	FromID string
	// Stamp is that of the category that goes.
	Stamp kernel.Stamp
	Into  MergeTarget
	// NewID is the id of a new category. It comes from kernel.NewID when the form opens.
	NewID string
}

// MergeTarget is the category that takes over. Exactly one of the two is filled.
type MergeTarget struct {
	// ID is that of a category there is.
	ID string
	// NewName is the name of a new one, which gets the kind, place, marks for tax and class for
	// budgets of the one that goes.
	NewName string
}

// NameInUseError refuses a merge into a new category whose name one other category of that kind has.
// It is a kernel.InvalidError as well, with ProblemIntoName and the name.
type NameInUseError struct {
	// By is the category that has the name, to be offered instead.
	By Choice
}

// Error names the problem code. It is meant for logs, not for people.
func (e *NameInUseError) Error() string { return e.Unwrap().Error() }

// Unwrap returns the problem of the field "into".
func (e *NameInUseError) Unwrap() error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "into", Code: ProblemIntoName, Args: []any{e.By.Name}}}}
}

// Effects is what a merge changes. Its lists are names, in the order of the lists they come from.
type Effects struct {
	// From and Into are the names of the two. Both are empty while the choice is unfinished.
	From, Into string
	// Nothing reports that nothing uses the category that goes, so it is only deleted.
	Nothing bool
	// Transactions is how many move, those of any day and those with only a line in the category
	// included. Rules is how many file into the other one from then on.
	Transactions, Rules int
	Budgets             []string
	// Children are the subcategories that move into the other one.
	Children []string
	// Others are the remaining kinds of Details.Uses that change.
	Others []Use
	// Double are the budgets that count the same spending afterwards and did not before.
	Double []string
	// Earlier are the running budgets whose finished months change after the merge.
	Earlier []EarlierBudget
	// Twins are the names that then stand twice in the category that takes over.
	Twins []string
	// TakesPlace reports that Into was inside the category that goes and moves to where it was.
	TakesPlace bool
	Tax        TaxShift
}

// Merged is the outcome of a merge.
type Merged struct {
	kernel.Receipt
	// ID and Name are those of the category that took over.
	ID, Name string
}

// Removed is the outcome of deleting a category.
type Removed struct {
	kernel.Receipt
	// MovedUp are the names of the categories that were in it.
	MovedUp []string
}

// MissingRef is a saved reference to a category id that no longer exists.
type MissingRef struct {
	CategoryID string
	Use
	// Repairable reports that RepairMissing removes this reference safely because no surviving
	// category or transaction still holds the id.
	Repairable bool
}

// Repaired is the outcome of RepairMissing.
type Repaired struct {
	kernel.Receipt
	// Removed is how many gone category references were removed.
	Removed int
	// Remaining are the references left untouched for the person to review.
	Remaining []MissingRef
}

// The problems the commands report. The fields are "name", "kind", "partOf", "taxLine" and "into".
const (
	ProblemName         = "categories.problem.name"
	ProblemNameTaken    = "categories.problem.nameTaken" // with the name
	ProblemKind         = "categories.problem.kind"
	ProblemKindBudget   = "categories.problem.kindBudget" // with the name of the budget
	ProblemKindExpenses = "categories.problem.kindExpenses"
	ProblemKindUsed     = "categories.problem.kindUsed" // with the name of the bill or goal that spends from it
	ProblemKindIncome   = "categories.problem.kindIncome"
	ProblemPart         = "categories.problem.part"
	ProblemTaxLine      = "categories.problem.taxLine"
	ProblemInto         = "categories.problem.into"
	ProblemIntoName     = "categories.problem.intoName"    // with the name; comes as a NameInUseError
	ProblemIntoSeveral  = "categories.problem.intoSeveral" // with the name
	ProblemUsed         = "categories.problem.used"        // with the name of the category
)
