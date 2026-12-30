// SPDX-License-Identifier: MIT

// Package pages holds the business logic of pages people build themselves: a name, a first sentence
// and tiles in an order. What a tile shows belongs to the studio area; a page keeps only which tiles
// stand on it and how wide they are.
package pages

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// API is everything a page can do with the pages of a household. They belong to the household and
// not to a member: everybody sees the same ones, and every command needs kernel.EditRecords. A
// command that names a page or a tile that does not exist reports kernel.ErrNotFound.
type API interface {
	// Page returns the page at an address, the part after /p/. Capital and small letters are the
	// same. An address that a page had before it was renamed still leads to it, unless another page
	// has that address now; Page.Slug is then the present one. A hidden page is returned as well.
	// An address that no page has or had is kernel.ErrNotFound.
	Page(ctx context.Context, slug string) (Page, error)
	// List returns every page in the household's order, hidden ones included. The menu shows the
	// others in the same order.
	List(ctx context.Context) (List, error)
	// Address returns the slug that Add or Edit would give the page with this id if it had this
	// name: small letters, digits and hyphens, with a number at the end when a page has it already.
	// A page that keeps its name keeps its slug. An empty name has none.
	Address(ctx context.Context, name, id string) (string, error)
	// PreviewOpening evaluates a draft opening sentence using the same rules as Page.Opening
	// without saving anything, so editors can show live values and flag unknown figures or missing
	// exchange rates before saving.
	PreviewOpening(ctx context.Context, text string) (Opening, error)

	// Add creates a page without tiles, last in the order.
	Add(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// Edit replaces the name, the first sentence and whether the page is hidden. A new name makes a
	// new slug, and the page keeps the one before as a former address.
	Edit(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// Move gives a page the place of another one, which makes room for it. The newest order wins.
	Move(ctx context.Context, id, neighbourID string) (kernel.Receipt, error)
	// Remove deletes a page and its former addresses. Its tiles stay in Studio and on other boards.
	Remove(ctx context.Context, id string) (kernel.Receipt, error)

	// PutTile puts one of the household's tiles last on a page, as wide as Studio says it should
	// be. A tile stands once on a page; one that is there already stays as it is.
	PutTile(ctx context.Context, pageID, tileID string) (kernel.Receipt, error)
	// TakeOff takes a tile off a page. The tile itself is not deleted and stays on other boards.
	TakeOff(ctx context.Context, pageID, tileID string) (kernel.Receipt, error)
	// PlaceTile gives a tile the place of another one on the same page, which makes room for it.
	// The newest order wins.
	PlaceTile(ctx context.Context, pageID, tileID, neighbourID string) (kernel.Receipt, error)
	// ResizeTile changes how wide a tile is on this page only. A width that is not one of the
	// tile's Widths is refused with ProblemWidth, so a damaged tile keeps the one it has.
	ResizeTile(ctx context.Context, pageID, tileID string, width Width) (kernel.Receipt, error)
	// RemoveLeft takes the parts of Page.Left off a page for good. A copy of the page as it was is kept
	// in the household's data, where no page shows it, and the command can be undone. A page without
	// such parts stays as it is.
	RemoveLeft(ctx context.Context, pageID string) (kernel.Receipt, error)
}

// Draft is a page as filled in on a form.
type Draft struct {
	// ID comes from kernel.NewID when the form opens.
	ID string
	// Name is at most 60 characters, without spaces around it. No two pages have
	// the same, capital and small letters apart. Pages from before this rule may; they keep it.
	Name string
	// Opening is the sentence at the top as it was typed, at most 200 characters, with figures in
	// double braces: "The shop kept {{shop_kept}} this month." It uses the same names and formulas
	// as a note made in Studio. Empty is a page without one.
	Opening string
	// Hidden leaves the page out of the menu. It still opens by its address.
	Hidden bool
}

// Edit is a changed page. Stamp is the one the form was opened with.
type Edit struct {
	Draft
	Stamp kernel.Stamp
}

// List is every page of the household.
type List struct {
	Pages []Row
	// CanEdit is false for a member who may only look.
	CanEdit bool
}

// Row is one page in a list.
type Row struct {
	Draft
	Stamp kernel.Stamp
	Slug  string
	// Tiles is how many tiles stand on the page.
	Tiles int
	// Above and Below are the ids of the pages before and after it in the order, empty at the ends.
	Above, Below string
}

// Page is what a page made by people shows. The figures of its tiles are the studio area's.
type Page struct {
	ID, Name string
	// Slug is the present address. It differs from the one asked for when that was a former one.
	Slug    string
	Opening Opening
	// Tiles are the tiles on the page in their order. Studio may delete a tile; it is then gone
	// from here in the same change.
	Tiles []Tile
	// Others are the household's tiles that are not on this page, by title.
	Others []Tile
	// Left are parts that an earlier version showed here and that no tile can show, in the order they
	// had. They stay stored until RemoveLeft. A member who may only look gets them too.
	Left []Left
	// CanEdit is false for a member who may only look.
	CanEdit bool
}

// Left is a part of a page that is no longer shown.
type Left struct {
	// Title is what the household called it, or empty.
	Title string
	// Part is the code of what it was. The parts of the old dashboard have the ids they had there:
	// "anomaly-hub", "attention", "forecast", "freshness", "highlight", "monthly-recap" and
	// "smart-digest". Any other one was damaged or made by hand, and its code is the kind of widget,
	// such as "builder" or "list". It may be any word, so a page needs words for one it does not know.
	Part string
}

// Tile is one of the household's tiles on a page, or one that could be.
type Tile struct {
	ID string
	// Title is what the household calls it. It is never empty.
	Title string
	// Width is how wide it is on this page. For one of Page.Others it is what PutTile would give it.
	Width Width
	// Widths are the ones that suit the tile, narrowest first. Only a tile that shows figures and
	// nothing else can be Small.
	Widths []Width
	// Elsewhere is true when the tile also stands on Home or on another page, where a change of its
	// contents shows as well.
	Elsewhere bool
	// Damaged is true for a tile whose record cannot be read. It keeps its place, and the studio area says
	// what is wrong with it. It can be moved, taken off and deleted, and is never one of Page.Others.
	Damaged bool
}

// Width is how much of a wide board a tile takes, in quarters, as on Home. On a phone every tile
// takes all of it.
type Width int

// The widths of a tile.
const (
	Small Width = 1
	Half  Width = 2
	Full  Width = 4
)

// OpeningState says what became of the sentence at the top.
type OpeningState string

const (
	// NoOpening means that the household wrote none.
	NoOpening OpeningState = "none"
	// Ready means that every figure in it could be worked out, although Missing may name amounts
	// that are not in them.
	Ready OpeningState = "ready"
	// Gone means that it names a figure that no longer exists.
	Gone OpeningState = "gone"
	// Failed means that a figure in it cannot be worked out, for example because it divides by zero.
	Failed OpeningState = "failed"
)

// Opening is the sentence at the top with its figures worked out for the whole household. A figure
// about a time covers this month up to today, both included, unless its own definition says
// otherwise.
type Opening struct {
	State OpeningState
	// Words are the pieces of the sentence in their order, spaces included. They are empty unless
	// the state is Ready: a sentence is never shown with a figure left out.
	Words []Words
	// Missing lists the currencies, sorted and without repeats, without an exchange rate, whose
	// amounts are in none of the figures.
	Missing []string
}

// Words is a piece of a sentence: text as it was typed, or the value of a figure.
type Words struct {
	Text string
	// Value is nil for text.
	Value *Value
}

// ValueKind says what a value is, and with that which field of Value holds it.
type ValueKind string

const (
	// Amount is money: Money.
	Amount ValueKind = "amount"
	// Percent is a percentage: Hundredths, so that 1250 is 12.5%.
	Percent ValueKind = "percent"
	// Number is a number without a unit: Hundredths, so that 300 is 3.
	Number ValueKind = "number"
	// Month is a calendar month: its first day in Day.
	Month ValueKind = "month"
)

// Value is a figure, worked out exactly and rounded once, half away from zero.
type Value struct {
	Kind       ValueKind
	Money      money.Money
	Hundredths int64
	Day        time.Time
}

// The problems the commands report.
const (
	// ProblemName is a name that is empty or only spaces.
	ProblemName = "pages.problem.name"
	// ProblemNameLong is a name of more than 60 characters.
	ProblemNameLong = "pages.problem.nameLong"
	// ProblemNameTaken is the name of another page. A page that keeps its name is not refused.
	ProblemNameTaken = "pages.problem.nameTaken"
	// ProblemOpening is a first sentence with a figure that cannot be read or does not exist. Its
	// argument is what stands between the braces.
	ProblemOpening = "pages.problem.opening"
	// ProblemOpeningLong is a first sentence of more than 200 characters.
	ProblemOpeningLong = "pages.problem.openingLong"
	// ProblemWidth is a width that does not suit the tile.
	ProblemWidth = "pages.problem.width"
)
