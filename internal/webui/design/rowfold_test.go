// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// tree is a list with rows below rows, whose folding works.
type tree struct {
	*webuitest.Screen
	rows *rx.Signal[[]design.Row]
	did  []string
}

func drawTree(t *testing.T, rows ...design.Row) *tree {
	t.Helper()
	l := &tree{rows: rx.NewEqual(rows, func(_, _ []design.Row) bool { return false })}
	note := func(what string) func(string) { return func(id string) { l.did = append(l.did, what+" "+id) } }
	l.Screen = draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Categories"), Rows: l.rows.Get, Keys: map[string]func(string){"e": note("edit"), "x": note("remove")},
			OnFold: func(id string, folded bool) {
				l.change(func(rows []design.Row) {
					rows[slices.IndexFunc(rows, func(r design.Row) bool { return r.ID == id })].Folded = folded
				})
			}})
	})
	return l
}

func (l *tree) change(edit func(rows []design.Row)) {
	rows := slices.Clone(l.rows.Peek())
	edit(rows)
	l.rows.Set(rows)
}

func (l *tree) press(data testkit.EventData) {
	l.QueryAll("#" + l.FocusedID())[0].DispatchEventData("keydown", data)
	l.Flush()
}

func categories() []design.Row {
	below := func(titles ...string) []design.Row {
		var out []design.Row
		for _, title := range titles {
			out = append(out, design.Row{ID: title, Title: title, Href: "?open=" + title})
		}
		return out
	}
	food := below("Food")[0]
	food.Rows, food.FoldLabel = below("Groceries", "Dining out"), "Subcategories of Food"
	return append([]design.Row{food}, below("Rent")...)
}

func TestRowsBelowARowFold(t *testing.T) {
	l := drawTree(t, categories()...)
	if got := l.Text(); got != "FoodGroceriesDining outRent" {
		t.Errorf("the list reads %q", got)
	}
	arrow := l.Find("button", "Subcategories of Food")
	l.User.Click(arrow)
	l.Flush()
	if open, _ := arrow.Attr("aria-expanded"); open != "false" || l.Text() != "FoodRent" {
		t.Errorf("folded it reads %q, and the arrow says %q", l.Text(), open)
	}
	if n := len(l.QueryAll("button")); n != 1 {
		t.Errorf("%d arrows for one row with others below it", n)
	}
	l.User.Click(arrow)
	l.Flush()
	if !strings.Contains(l.Text(), "Groceries") {
		t.Error("the rows do not come back")
	}
}

func TestArrowKeysInATree(t *testing.T) {
	l := drawTree(t, categories()...)
	l.User.Click(l.Find("link", "Food"))
	for _, step := range []struct{ key, want, text string }{
		{"ArrowDown", "Groceries", "FoodGroceriesDining outRent"},
		{"ArrowUp", "Food", "FoodGroceriesDining outRent"},
		{"ArrowLeft", "Food", "FoodRent"},
		{"ArrowDown", "Rent", "FoodRent"},
		{"ArrowLeft", "Rent", "FoodRent"},
		{"ArrowUp", "Food", "FoodRent"},
		{"ArrowRight", "Food", "FoodGroceriesDining outRent"},
	} {
		l.press(testkit.EventData{Key: step.key})
		if got := focused(l.Screen); got != step.want || l.Text() != step.text {
			t.Errorf("after %s the focus is on %q and the list reads %q", step.key, got, l.Text())
		}
	}
}

func TestFocusLeavesARowThatFoldsAway(t *testing.T) {
	l := drawTree(t, categories()...)
	l.User.Click(l.Find("link", "Dining out"))
	l.change(func(rows []design.Row) { rows[0].Folded = true })
	l.Flush()
	if got := focused(l.Screen); got != "Rent" {
		t.Errorf("the focus is on %q", got)
	}
}

func TestLettersActOnTheRow(t *testing.T) {
	l := drawTree(t, categories()...)
	l.User.Click(l.Find("link", "Groceries"))
	for _, data := range []testkit.EventData{{Key: "e"}, {Key: "e", CtrlKey: true}, {Key: "x", Repeat: true}, {Key: "q"}, {Key: "x"}} {
		l.press(data)
	}
	if want := []string{"edit Groceries", "remove Groceries"}; !slices.Equal(l.did, want) {
		t.Errorf("it did %v, want %v", l.did, want)
	}
}

func TestRowKeysOnALink(t *testing.T) {
	var did []string
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return h.Button(h.Type("button"), h.T("Coffee"), design.RowKeys(ctx, "coffee", map[string]func(string){"e": func(id string) { did = append(did, id) }}))
	})
	s.Find("button", "Coffee").DispatchEventData("keydown", testkit.EventData{Key: "e"})
	if !slices.Equal(did, []string{"coffee"}) {
		t.Errorf("it did %v", did)
	}
}

func TestRowSwitch(t *testing.T) {
	var asked []bool
	row := func(on bool) design.Row {
		return design.Row{ID: "rule", Title: "Coffee is food", Switch: &design.Switch{On: on, Label: "Use Coffee is food", Set: func(want bool) { asked = append(asked, want) }}}
	}
	l := drawTree(t, row(true))
	control := l.Find("switch", "Use Coffee is food")
	checked := func() string { got, _ := control.Attr("aria-checked"); return got }
	l.User.Click(control)
	l.Flush()
	if !slices.Equal(asked, []bool{false}) || checked() != "true" {
		t.Errorf("asked %v and shows %s before the data says so", asked, checked())
	}
	l.change(func(rows []design.Row) { rows[0] = row(false) })
	l.Flush()
	if checked() != "false" {
		t.Error("the switch does not follow the data")
	}
}

func TestRowBodyIsOneRecord(t *testing.T) {
	food := categories()[0]
	food.Reading, food.Actions = "$38 over", []widgets.Action{{ID: "move", Label: kit.Lit("Move money")}}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return design.RowBody(ctx, food) })
	if got := s.Text(); !strings.HasPrefix(got, "Food") || !strings.Contains(got, "$38 over") || strings.Contains(got, "Groceries") {
		t.Errorf("the card reads %q", got)
	}
	s.Find("button", "Move money")
}

func TestFoldArrowIsHiddenOnPrint(t *testing.T) {
	l := drawTree(t, categories()...)
	arrow := l.Find("button", "Subcategories of Food")
	if len(l.QueryAll(`[data-screen]`)) == 0 {
		t.Fatalf("fold arrow wrapper must carry data-screen so print hides it; arrow=%s", arrow.Text())
	}
}
