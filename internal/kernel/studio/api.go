// SPDX-License-Identifier: MIT

// Package studio holds the business logic of what a household makes itself: tiles for Home and its
// own pages, and figures with a formula.
//
// There is one calculation of a tile and one set of figures. Boards, the preview while a tile is
// made, notes, formulas and the conditions of workflows all use them, so that what is tried is what
// is shown later.
//
// api.go holds the interface, wall.go the tiles by their boards, draft.go what is filled in for a tile,
// shown.go what a tile shows and figures.go the types of figures.
package studio

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// API is everything a page can do with tiles and figures. They belong to the household and not to a
// member: everybody sees the same ones, and every command needs kernel.EditRecords. A command or
// query that names a tile or a figure that does not exist reports kernel.ErrNotFound.
type API interface {
	// Page returns the tiles, how many are used, and what no longer works. Values are of today, for
	// the whole household, each over the time its tile says.
	Page(ctx context.Context) (Page, error)
	// Tiles returns the household's tiles by the boards they stand on.
	Tiles(ctx context.Context, q TilesQuery) (TileList, error)
	// Ready returns the tiles that can be added as they are, in a fixed order, each with its value
	// of today. One that has nothing to show yet, such as a share of no income, has no value.
	Ready(ctx context.Context) ([]Ready, error)
	// Form returns the tile to change or a new one to start with, and what its fields can choose from.
	Form(ctx context.Context, seed Seed) (Form, error)
	// Tile returns what a saved tile shows.
	Tile(ctx context.Context, tileID string, view View) (Shown, error)
	// ShowTiles returns what the named saved and unread tiles show from one query moment.
	ShowTiles(ctx context.Context, ids []string, view View) (map[string]Shown, error)
	// Preview returns what a tile would show if it were saved as it is in the draft, by the same
	// calculation as Tile. A draft in which something still has to be chosen is Shown.Waiting and
	// no error.
	Preview(ctx context.Context, draft Draft, view View) (Shown, error)
	// ToSteps returns the same tile made of steps. It shows the same figures as before. Notes,
	// pictures and tables have no steps and are refused with ProblemSteps.
	ToSteps(ctx context.Context, draft Draft) (Draft, error)

	// AddTile saves a new tile and puts it last on each board in Draft.Places, in one command.
	AddTile(ctx context.Context, draft Draft) (kernel.Receipt, error)
	// EditTile replaces a tile, which then shows the change everywhere, and puts it on and takes it
	// off boards so that it stands on those in Draft.Places. Where it stood already it keeps its
	// place and its width there.
	EditTile(ctx context.Context, edit Edit) (kernel.Receipt, error)
	// RemoveTile deletes a tile and takes it off every board. Files and figures it uses stay. It is the
	// only command for a tile whose record cannot be read: Form and EditTile do not find that one.
	RemoveTile(ctx context.Context, id string) (kernel.Receipt, error)

	// Press does what a button of a saved tile says, for all records and not only for those the page
	// shows. The caller chooses the id of the press, so that the same press works once.
	Press(ctx context.Context, tileID, stepID, pressID string) (kernel.Receipt, error)

	// Figures returns every figure whose title, explanation or name holds all words of the search,
	// capital and small letters alike. An empty search finds all of them.
	Figures(ctx context.Context, search string) (Figures, error)
	// Figure returns one figure, how it is worked out and where it is used.
	Figure(ctx context.Context, name string) (FigureDetails, error)
	// Check works out a formula without saving it, of today and for the whole household. A formula
	// that cannot be read or worked out is Checked.Problem and no error.
	Check(ctx context.Context, formula string) (Checked, error)

	// AddFigure saves a new figure of the household. It never replaces one.
	AddFigure(ctx context.Context, draft FigureDraft) (kernel.Receipt, error)
	// EditFigure replaces the title, the formula and the explanation of the household's own figure
	// with the draft's name. Everything that uses it follows. Built-in ones are refused with
	// ProblemBuiltIn.
	EditFigure(ctx context.Context, edit FigureEdit) (kernel.Receipt, error)
	// RemoveFigure deletes a figure of the household's own. One that a tile, a workflow, the first
	// sentence of a page or another figure uses is refused with ProblemUsed.
	RemoveFigure(ctx context.Context, name string) (kernel.Receipt, error)
}

// View is what the person is looking at. It decides for tiles whose Time is OnPage.
type View struct {
	// From and To are both included. Both zero is the current calendar month.
	From, To time.Time
	// MemberID limits a tile to the records of one member and the shared ones, unless the tile is
	// about a member itself. Empty is the whole household.
	MemberID string
}

// Page is what a household has made.
type Page struct {
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// Tiles are the household's tiles by title. Those that cannot be read come last, with a Trouble
	// of the kind Damaged and without a Kind.
	Tiles []TileRow
	// Used is how many of them stand on Home or on a page, and OwnFigures how many figures the
	// household has made.
	Used, OwnFigures int
	// Troubles are the tiles and own figures that do not work, tiles first, each by title.
	Troubles []Trouble
}

// TileRow is one tile in a list.
type TileRow struct {
	ID, Title string
	Kind      Kind
	Width     Width
	// Places are the boards it stands on, Home first and then in the order of the pages.
	Places []Place
	// Value is its first figure, nil for a tile without figures or one that cannot be worked out.
	// Missing lists the currencies it leaves out.
	Value   *Value
	Missing []string
	// Trouble is nil for a tile that works.
	Trouble *Trouble
	// Doubts are like Shown.Doubts.
	Doubts []Doubt
}

// DoubtKind says what about a tile of an earlier version is not certain.
type DoubtKind string

const (
	// DoubtRecords is a source that CashFlux does not know. The tile lists transactions.
	DoubtRecords DoubtKind = tiles.DoubtRecords
	// DoubtCondition is a condition that cannot be read. The tile shows everything.
	DoubtCondition DoubtKind = tiles.DoubtCondition
	// DoubtOrder is an order that lists no longer have. The tile has the nearest one.
	DoubtOrder DoubtKind = tiles.DoubtOrder
	// DoubtChart is something charts no longer show. The tile shows net worth.
	DoubtChart DoubtKind = tiles.DoubtChart
	// DoubtAccount is a tile that was about one account, whose name is Was. It counts every account now.
	DoubtAccount DoubtKind = tiles.DoubtAccount
	// DoubtSetting is a setting that tiles no longer have, whose name is Was. The tile does without it.
	DoubtSetting DoubtKind = tiles.DoubtSetting
)

// Doubt is one thing that a tile of an earlier version may show otherwise than before. Was is how it was
// stored, for example "-amount" for an order, and may be empty.
type Doubt struct {
	About DoubtKind
	Was   string
}

// HomeID is the id of Home among the boards. The others have the ids of their pages.
const HomeID = "home"

// Place is a board that tiles can stand on. The name of Home is empty.
type Place struct{ ID, Name string }

// TroubleKind says why something does not work, and with that which field of Trouble explains it.
type TroubleKind string

const (
	// GoneFigure is a formula or note that names a figure that no longer exists.
	GoneFigure TroubleKind = "figure"
	// GoneRecord is a tile about an account, category, member or file that was deleted. The tile
	// then shows nothing instead of counting everything.
	GoneRecord TroubleKind = "record"
	// NoRate is an amount in a currency without an exchange rate: Currencies. The rest is shown.
	NoRate TroubleKind = "rate"
	// BadFormula is a formula that cannot be worked out: Problem.
	BadFormula TroubleKind = "formula"
	// Damaged is a tile whose record cannot be read: Problem is ProblemDamaged. All that can be done is
	// to delete it. The record stays as it is until then.
	Damaged TroubleKind = "damaged"
)

// Trouble is one tile or figure that does not work. ID is the tile's id or the figure's name.
type Trouble struct {
	Kind      TroubleKind
	ID, Title string
	// Figure is true when it is about a figure and not about a tile.
	Figure bool
	// Currencies are sorted and without repeats.
	Currencies []string
	Problem    *kernel.Problem
}

// Kind is what a tile is.
type Kind string

const (
	// Figure is one figure, or up to four.
	Figure Kind = "figure"
	// Records is a list of records.
	Records Kind = "list"
	// Chart is a figure over time, or what a figure is made of.
	Chart Kind = "chart"
	// Note is a text with figures in it.
	Note Kind = "note"
	// Picture is an image from the household's files.
	Picture Kind = "picture"
	// Table is the first rows of a file with columns.
	Table Kind = "table"
	// Steps is worked out one step after another.
	Steps Kind = "steps"
)

// Width is how much of a wide board a tile takes, in quarters, as on Home and in pages. On a phone
// every tile takes all of it.
type Width int

const (
	// Small suits only a single figure without a target.
	Small Width = 1
	// Half is half of the board.
	Half Width = 2
	// Full is all of it.
	Full Width = 4
)

// Time is which days a tile is about.
type Time string

const (
	// OnPage is the time the page shows. Home and Studio show the current calendar month.
	OnPage Time = "page"
	// ThisMonth is the current calendar month up to today.
	ThisMonth Time = "month"
	// LastMonth is the calendar month before it, all of it.
	LastMonth Time = "last"
	// ThisYear is January 1 up to today.
	ThisYear Time = "year"
	// AnyTime is every day up to today.
	AnyTime Time = "any"
)

// Ready is a tile that can be added as it is. Its id is the seed's From, and names its title.
type Ready struct {
	ID   string
	Kind Kind
	// Missing lists the currencies without an exchange rate that Value leaves out.
	Value   *Value
	Missing []string
	// Shown is the whole tile as the household would get it now, without a title.
	Shown Shown
}

// Seed says what a form starts with.
type Seed struct {
	// TileID is the tile to change. The other fields are then ignored.
	TileID string
	// From is where a new tile starts: the id of a Ready, a Kind, or the id of a tile to copy. A
	// copy stands on no board. Empty is Figure.
	From string
	// Figure is the name of the figure a new tile shows.
	Figure string
	// PlaceID is the board a new tile is for.
	PlaceID string
}

// Form is what the form of a tile needs.
type Form struct {
	// Draft is the tile to change, or a new one with a new id. The title of a new one is empty
	// unless it is a copy.
	Draft Draft
	// Stamp is empty for a new tile.
	Stamp kernel.Stamp
	// CanEdit is false for a member who may only look.
	CanEdit bool
	// The records that fields can name, each in the order its own page has. Archived accounts are left
	// out unless the draft names them.
	Places                        []Place
	Accounts, Categories, Members []Choice
	// Files are pictures for the kind Picture and files with columns for Table.
	Files []File
	Tags  []string
	// Fields are the household's own fields of transactions, with the values that are in use.
	Fields []Field
	// Figures are all figures by title, for a choice that is searched.
	Figures []Choice
}

// Choice is a record that a field can name. Label is used instead of Name for a built-in figure.
type Choice struct {
	ID, Name string
	Label    Label
}

// Label is a name that the page translates: a copy key and what stands in it. The key is empty when
// Text holds the household's own words.
type Label struct {
	Code string
	Args []any
	Text string
}

// Field is one of the household's own fields.
type Field struct {
	Key, Label string
	Values     []string
}

// The problems the commands and Check report.
const (
	// ProblemTitle is a title that is empty, and ProblemTitleLong one of more than 60 characters.
	ProblemTitle     = "studio.problem.title"
	ProblemTitleLong = "studio.problem.titleLong"
	// ProblemFormula is a formula that cannot be read.
	ProblemFormula = "studio.problem.formula"
	// ProblemUnknown is a name in a formula that no figure has. Its argument is the name.
	ProblemUnknown = "studio.problem.unknown"
	// ProblemMixed is an amount and a number added, compared or measured against each other.
	ProblemMixed = "studio.problem.mixed"
	// ProblemZero is a division by zero. It is refused by no command: another month it may work.
	ProblemZero = "studio.problem.zero"
	// ProblemCircle is a figure or a step that uses itself, also through others.
	ProblemCircle = "studio.problem.circle"
	// ProblemNoValue is a figure that has no value now, or one with more digits than anybody needs. It
	// is refused by no command. Its argument is the name of the figure, if it is about one.
	ProblemNoValue = "studio.problem.noValue"
	// ProblemFailed is a tile whose records could not be read. The others are shown.
	ProblemFailed = "studio.problem.failed"
	// ProblemDamaged is a tile whose record cannot be read. No command reports it.
	ProblemDamaged = "studio.problem.damaged"
	// ProblemLines is a tile with no figures or more than four.
	ProblemLines = "studio.problem.lines"
	// ProblemWidth is Small for a tile that is more than one figure without a target.
	ProblemWidth = "studio.problem.width"
	// ProblemOrder is an order that does not fit the records.
	ProblemOrder = "studio.problem.order"
	// ProblemChoose is a field in which a category, a tag, a field or a file has to be chosen.
	ProblemChoose = "studio.problem.choose"
	// ProblemDescribe is a picture without a description.
	ProblemDescribe = "studio.problem.describe"
	// ProblemText is an empty note.
	ProblemText = "studio.problem.text"
	// ProblemSteps is a tile that cannot be made of steps, or whose steps show nothing.
	ProblemSteps = "studio.problem.steps"
	// ProblemColumn is a step with a column that it does not get, or that does not hold what the step needs.
	ProblemColumn = "studio.problem.column"
	// ProblemName is a name for formulas with other characters, and ProblemNameTaken one that a
	// figure has already.
	ProblemName      = "studio.problem.name"
	ProblemNameTaken = "studio.problem.nameTaken"
	// ProblemBuiltIn is a change of a figure that belongs to CashFlux.
	ProblemBuiltIn = "studio.problem.builtIn"
	// ProblemUsed is a figure that something uses. Its argument is the number of places.
	ProblemUsed = "studio.problem.used"
)
