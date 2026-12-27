// SPDX-License-Identifier: MIT

package design

import (
	"fmt"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// oldShape is how shapeOf was put together before it had to be fast.
func oldShape(r Row) string {
	var entries func([]widgets.MenuEntry) string
	entries = func(list []widgets.MenuEntry) (shape string) {
		for _, e := range list {
			shape += fmt.Sprintf(" %s %s %t %t %t %t %t(%s)", e.ID, e.Tone, e.Heading, e.Separator, e.Radio, e.Checked != nil, e.Disabled != nil, entries(e.Children))
		}
		return shape
	}
	missing := r.Total != nil && len(r.Total.Missing) > 0
	shape := fmt.Sprint(r.Brief, r.Href != "", r.Tick != nil, r.Picture != nil, r.Detail != "", len(r.Facts), missing, r.Note != "", r.Total != nil, r.Reading != "", r.Meter != nil, len(r.Shares) > 0, r.hasCourse(), r.Switch != nil, len(r.Rows) > 0, len(r.ActionLabels))
	for _, a := range r.Actions {
		shape += " " + fmt.Sprintf("%s %s %d %t %t", a.ID, a.Href, a.Variant, a.Disabled != nil, a.Busy != nil)
	}
	return shape + entries(r.Menu)
}

func shapedRows() []Row {
	on := func(*rx.Track) bool { return true }
	total := kernel.Total{Amount: money.New(100, "USD")}
	missing := kernel.Total{Missing: []string{"CHF"}}
	return []Row{
		{}, {Title: "A"}, {Title: "B"}, {Brief: true}, {Href: "?open=1"}, {Href: "?open=2"}, {Tick: &Tick{}}, {Tick: &Tick{Done: true}},
		{Picture: &RowPicture{}}, {Detail: "x"}, {Detail: "y"}, {Note: "x"}, {Reading: "$38 over"}, {Total: &total}, {Total: &missing},
		{Facts: make([]Fact, 1)}, {Facts: make([]Fact, 2)}, {Facts: make([]Fact, 11)}, {Meter: &Meter{}}, {Shares: make([]Share, 1)}, {Switch: &Switch{}},
		{Rows: []Row{{ID: "a"}}}, {ActionLabels: make([]kit.Text, 1)}, {Facts: make([]Fact, 1), ActionLabels: make([]kit.Text, 1)},
		{Actions: []widgets.Action{{ID: "a"}}}, {Actions: []widgets.Action{{ID: "b"}}}, {Actions: []widgets.Action{{ID: "a", Href: "/x"}}},
		{Actions: []widgets.Action{{ID: "a", Disabled: on}}}, {Actions: []widgets.Action{{ID: "a", Busy: on}}}, {Actions: []widgets.Action{{ID: "a", Variant: kit.Ghost}}},
		{Actions: []widgets.Action{{ID: "a"}, {ID: "b"}}},
		{Menu: []widgets.MenuEntry{{ID: "a"}}}, {Menu: []widgets.MenuEntry{{ID: "a", Tone: widgets.ToneDanger}}}, {Menu: []widgets.MenuEntry{{ID: "a", Heading: true}}},
		{Menu: []widgets.MenuEntry{{ID: "a", Separator: true}}}, {Menu: []widgets.MenuEntry{{ID: "a", Radio: true}}}, {Menu: []widgets.MenuEntry{{ID: "a", Checked: on}}},
		{Menu: []widgets.MenuEntry{{ID: "a", Disabled: on}}}, {Menu: []widgets.MenuEntry{{ID: "a"}, {ID: "b"}}},
		{Menu: []widgets.MenuEntry{{ID: "a", Children: []widgets.MenuEntry{{ID: "b"}}}}}, {Menu: []widgets.MenuEntry{{ID: "a", Children: []widgets.MenuEntry{{ID: "c"}}}}},
	}
}

// TestShapeOfTellsTheSameRowsApart shows that a row is drawn again exactly when it was before.
func TestShapeOfTellsTheSameRowsApart(t *testing.T) {
	rows := shapedRows()
	for i, a := range rows {
		for j, b := range rows {
			if was, is := oldShape(a) == oldShape(b), shapeOf(a) == shapeOf(b); was != is {
				t.Errorf("rows %d and %d: same shape %t, was %t", i, j, is, was)
			}
		}
	}
}

func BenchmarkShapeOf(b *testing.B) {
	row := Row{Title: "Groceries", Href: "?open=1", Facts: make([]Fact, 4), Total: &kernel.Total{}, Actions: []widgets.Action{{ID: "approve"}},
		Menu: []widgets.MenuEntry{{ID: "edit"}, {ID: "split"}, {ID: "copy"}, {ID: "delete", Tone: widgets.ToneDanger}}}
	for name, shape := range map[string]func(Row) string{"old": oldShape, "new": shapeOf} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				shape(row)
			}
		})
	}
}
