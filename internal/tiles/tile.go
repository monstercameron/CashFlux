// SPDX-License-Identifier: MIT

// Package tiles holds the tiles a household makes for Home and its own pages, as they are stored, and
// turns those of earlier versions into them: tiles from the designer, cards from the builder and the
// widgets of custom pages. It says what a tile is and not what it shows.
package tiles

import (
	"encoding/json"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Tile is one tile. Kind says which of the fields after Width count.
type Tile struct {
	ID    string `json:"-"`
	Title string `json:"-"`
	Kind  Kind
	Time  Time
	// Width is how wide it is on a board it is new on, in quarters.
	Width int
	Lines []Line `json:",omitempty"`
	List  List   `json:",omitzero"`
	Chart Chart  `json:",omitzero"`
	Text  string `json:",omitempty"`
	File  File   `json:",omitzero"`
	Steps []Step `json:",omitempty"`
	// Doubts are what an earlier version showed otherwise or said in a way that cannot be taken over
	// for certain. They stay until somebody saves the tile.
	Doubts []Doubt `json:",omitempty"`
}

// Doubt is one thing that a tile of an earlier version may show differently now. Was is how it was
// stored, for example the condition.
type Doubt struct{ About, Was string }

// What there can be doubts about.
const (
	// DoubtRecords is a source that nobody knows. The tile lists transactions in its place.
	DoubtRecords = "records"
	// DoubtCondition is a condition that cannot be read. The tile shows everything without it.
	DoubtCondition = "condition"
	// DoubtOrder is an order that lists no longer have.
	DoubtOrder = "order"
	// DoubtChart is something a chart no longer shows. The chart is about net worth in its place.
	DoubtChart = "chart"
	// DoubtAccount is a tile that was about one account and now counts every one of them.
	DoubtAccount = "account"
	// DoubtSetting is a setting that tiles no longer have. Was is what the setting was called.
	DoubtSetting = "setting"
)

func (t *Tile) doubt(about, was string) { t.Doubts = append(t.Doubts, Doubt{About: about, Was: was}) }

// Kind is what a tile is.
type Kind string

// The kinds of tiles.
const (
	Figure  Kind = "figure"
	Records Kind = "list"
	Charted Kind = "chart"
	Note    Kind = "note"
	Picture Kind = "picture"
	Table   Kind = "table"
	Stepped Kind = "steps"
)

// Time is which days a tile is about.
type Time string

// The times of a tile. OnPage is the time the page shows, and AnyTime every day up to today.
const (
	OnPage    Time = "page"
	ThisMonth Time = "month"
	LastMonth Time = "last"
	ThisYear  Time = "year"
	AnyTime   Time = "any"
)

// The widths of a tile, in quarters of a board.
const (
	Small = 1
	Half  = 2
	Full  = 4
)

// Line is one figure of a tile.
type Line struct {
	Formula string
	Shown   string `json:",omitempty"`
	Below   string `json:",omitempty"`
	Target  string `json:",omitempty"`
	Compare bool   `json:",omitempty"`
}

// How a value that is no amount is shown.
const (
	AsPercent = "percent"
	AsNumber  = "number"
)

// List is which records a tile lists.
type List struct {
	Of         string
	AccountID  string `json:",omitempty"`
	CategoryID string `json:",omitempty"`
	MemberID   string `json:",omitempty"`
	Tag        string `json:",omitempty"`
	Only       string `json:",omitempty"` // which transactions: "spent", "earned" or all
	Order      string `json:",omitempty"`
	Rows       int
}

// The records a tile can list.
const (
	Transactions = "transactions"
	Accounts     = "accounts"
	Budgets      = "budgets"
	Goals        = "goals"
	Bills        = "bills"
	Tasks        = "tasks"
	Categories   = "categories"
)

// Chart is what a chart is about.
type Chart struct {
	Over       string
	Formula    string `json:",omitempty"`
	CategoryID string `json:",omitempty"`
	Tag        string `json:",omitempty"`
	FieldKey   string `json:",omitempty"`
	FieldValue string `json:",omitempty"`
	Months     int
}

// What a chart can be about.
const (
	OverWorth    = "worth"
	OverFlow     = "flow"
	OverSpending = "spending"
	OverIncome   = "income"
	OverLeft     = "left"
	OverFigure   = "figure"
	OverShares   = "shares"
)

// File is the file a tile shows.
type File struct {
	ID       string
	Describe string `json:",omitempty"`
}

// Step is one step of a tile that is worked out step by step.
type Step struct {
	ID      string
	Name    string   `json:",omitempty"`
	Kind    string   // one of the constants below
	From    []string `json:",omitempty"`
	Of      string   `json:",omitempty"`
	Formula string   `json:",omitempty"`
	Column  string   `json:",omitempty"`
	Test    string   `json:",omitempty"`
	Value   string   `json:",omitempty"`
	Sum     string   `json:",omitempty"`
	By      string   `json:",omitempty"`
	As      Kind     `json:",omitempty"`
	Press   string   `json:",omitempty"`
	// List narrows down what Take takes, and says how Show orders a list and how long it is. Line says
	// how Show shows a figure, and Chart is a chart that Take takes as it is.
	List  List  `json:",omitzero"`
	Line  Line  `json:",omitzero"`
	Chart Chart `json:",omitzero"`
	// Old is a step of an earlier version that no kind of today can say.
	Old *Old `json:",omitempty"`
}

// The kinds of steps.
const (
	Take   = "take"
	Keep   = "keep"
	AddUp  = "sum"
	Work   = "work"
	Choose = "choose"
	Show   = "show"
	Join   = "join"
	Button = "button"
	Former = "former"
)

// Old is what a step of an earlier version was: its kind, its settings, and which step feeds each
// of its inputs.
type Old struct {
	Kind   string
	Props  map[string]string `json:",omitempty"`
	Inputs map[string]string `json:",omitempty"`
}

// Widths returns the widths that suit the tile, narrowest first. Only a single figure without a
// target can be small.
func (t Tile) Widths() []int {
	if t.Kind == Figure && len(t.Lines) == 1 && t.Lines[0].Target == "" {
		return []int{Small, Half, Full}
	}
	return []int{Half, Full}
}

// Nearest returns the widest width that suits the tile and is not above a number of quarters, or the
// narrowest one that suits it.
func (t Tile) Nearest(quarters int) int { return t.fit(quarters) }

// Surface is where tiles are stored, beside the boards of the dashboard and of pages.
const Surface = "studio"

// Record returns the tile as it is stored.
func (t Tile) Record() (domain.Placement, error) {
	raw, err := json.Marshal(t)
	if err != nil {
		return domain.Placement{}, fmt.Errorf("tiles: write %s: %w", t.ID, err)
	}
	return domain.Placement{
		SchemaVersion: domain.WidgetSpecVersion, ID: t.ID, Surface: Surface,
		Spec:   domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: t.ID, Kind: domain.KindBuilder, Title: t.Title, Graph: raw},
		Layout: dashlayout.Item{ID: t.ID, ColSpan: t.Width, RowSpan: 1},
	}, nil
}

// FromRecord returns a stored tile.
func FromRecord(p domain.Placement) (Tile, error) {
	var t Tile
	if err := json.Unmarshal(p.Spec.Graph, &t); err != nil {
		return Tile{}, fmt.Errorf("tiles: read %s: %w", p.ID, err)
	}
	t.ID, t.Title = p.ID, p.Spec.Title
	return t, nil
}

// OnHome returns what the dashboard keeps of a tile that stands on it. What the tile shows is not
// in it: that is in its Record.
func (t Tile) OnHome(width int) domain.Placement {
	return domain.Placement{
		SchemaVersion: domain.WidgetSpecVersion, ID: t.ID, Surface: "dashboard",
		Spec:   domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: t.ID, Kind: domain.KindText, Title: t.Title},
		Layout: dashlayout.Item{ID: t.ID, ColSpan: width, RowSpan: 1},
	}
}

// Kept reports whether a placement of the dashboard is one that OnHome made, and holds no content.
func Kept(p domain.Placement) bool {
	return p.Spec.Kind == domain.KindText && p.Spec.Content.Mode == "" && p.Spec.Settings == nil
}
