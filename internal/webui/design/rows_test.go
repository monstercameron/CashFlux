// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// drawRows opens a page at an address of /t with one list, whose rows the test changes.
func drawRows(t *testing.T, address string, first ...design.Row) (*webuitest.Screen, *rx.Signal[[]design.Row], *router.Context) {
	t.Helper()
	rows := rx.NewEqual(first, func(_, _ []design.Row) bool { return false })
	var at *router.Context
	s := webuitest.New(t).Open(t, "/t", address, func(ctx context.Context, rc *router.Context) h.Node {
		at = rc
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Records"), Rows: rows.Get})
	}, copyText)
	return s, rows, at
}

func action(id, label string, press func()) widgets.Action {
	return widgets.Action{ID: id, Label: kit.Lit(label), OnClick: press}
}

func TestRowTitleOpensTheRecordHere(t *testing.T) {
	s, _, at := drawRows(t, "/t?month=2026-03&open=old", design.Row{ID: "food", Title: "Groceries", Href: "?open=food"})
	title := s.Find("link", "Groceries")
	if href, _ := title.Attr("href"); href != "/t?month=2026-03&open=food" {
		t.Errorf("the link goes to %q", href)
	}
	if _, current := title.Attr("aria-current"); current {
		t.Error("a record says it is the current page")
	}
	s.User.Click(title)
	if got := at.Location(rx.Untracked()); got.Path != "/t" || got.RawQuery != "month=2026-03&open=food" {
		t.Errorf("went to %+v", got)
	}
	at.SetQuery("month", "2026-04")
	s.Flush()
	if href, _ := title.Attr("href"); !strings.Contains(href, "month=2026-04") {
		t.Errorf("the link does not follow the page: %q", href)
	}
}

func TestRowTick(t *testing.T) {
	var asked []bool
	row := func(done bool) design.Row {
		return design.Row{ID: "rent", Title: "Pay the rent", Tick: &design.Tick{Done: done, Label: "Mark Pay the rent as done", Set: func(want bool) { asked = append(asked, want) }}}
	}
	s, rows, _ := drawRows(t, "/t", row(false))
	box := s.Find("checkbox", "Mark Pay the rent as done")
	checked := func() string { got, _ := box.Attr("aria-checked"); return got }
	s.User.Click(box)
	if len(asked) != 1 || !asked[0] || checked() != "false" {
		t.Errorf("asked %v and shows %s before the data says so", asked, checked())
	}
	rows.Set([]design.Row{row(true)})
	s.Flush()
	if checked() != "true" {
		t.Error("the box does not follow the data")
	}
}

func TestRowTexts(t *testing.T) {
	row := design.Row{ID: "fund", Title: "Swiss fund", Detail: "Two holdings", Note: "Last confirmed Nov 2", NoteTone: design.Watch,
		Facts: []design.Fact{{Text: "Over its limit", Tone: design.Bad}, {Text: "For Maria"}},
		Total: &kernel.Total{Amount: money.New(120050, "USD"), Missing: []string{"CHF", "JPY"}}}
	s, rows, _ := drawRows(t, "/t", row)
	for _, want := range []string{"Swiss fund", "Two holdings", "Last confirmed Nov 2", "Over its limit", "For Maria", "$1,200.50", "Without CHF and JPY, which have no exchange rate"} {
		if !strings.Contains(s.Text(), want) {
			t.Errorf("%q is missing from %q", want, s.Text())
		}
	}
	row.Reading, row.Tone = "$38 over", design.Bad
	rows.Set([]design.Row{row})
	s.Flush()
	if text := s.Text(); !strings.Contains(text, "$38 over") || strings.Contains(text, "$1,200.50") {
		t.Errorf("words do not replace the amount: %q", text)
	}
}

// A brief row says the same with the detail in the line of the title, and draws no lines below it.
func TestBriefRow(t *testing.T) {
	row := design.Row{ID: "e", Title: "Event added: Wedding", Detail: "Mar 22, 2027", Facts: []design.Fact{{Text: "Alex"}, {Text: "2:05 PM"}}, Brief: true,
		Href: "?open=e", Actions: []widgets.Action{action("undo", "Undo", func() {})}}
	s, rows, _ := drawRows(t, "/t", row)
	if got := s.Text(); !strings.Contains(got, "Event added: Wedding Mar 22, 2027") || strings.Count(got, "Mar 22") != 1 || strings.Count(got, "2:05 PM") != 1 {
		t.Errorf("got %q", got)
	}
	if s.Find("link", "Event added: Wedding") == nil || s.Find("button", "Undo") == nil {
		t.Error("the link or the button is gone")
	}
	row.Detail, row.Facts = "Mar 23, 2027", nil
	rows.Set([]design.Row{row})
	s.Flush()
	if got := s.Text(); !strings.Contains(got, "Wedding Mar 23, 2027") || strings.Contains(got, "Alex") {
		t.Errorf("got %q", got)
	}
}

func TestRowMeter(t *testing.T) {
	meter := func(percent, marker int) design.Row {
		return design.Row{ID: "food", Title: "Groceries", Meter: &design.Meter{Percent: percent, Marker: marker, MarkerText: "Day 22 of 31"}}
	}
	s, rows, _ := drawRows(t, "/t", meter(106, 71))
	bar := s.QueryAll(`[role="meter"]`)[0]
	for name, want := range map[string]string{"aria-valuenow": "100", "aria-valuetext": "106%", "aria-description": "Day 22 of 31"} {
		if got, _ := bar.Attr(name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if len(s.QueryAll("[data-marker]")) != 1 {
		t.Error("the marker is missing")
	}
	rows.Set([]design.Row{meter(-5, 0)})
	s.Flush()
	if got, _ := bar.Attr("aria-valuenow"); got != "0" || len(s.QueryAll("[data-marker]")) != 0 {
		t.Errorf("shows %s with %d markers", got, len(s.QueryAll("[data-marker]")))
	}
}

// The controls stay where they are when the data changes, and use the newest of it.
func TestRowControlsUseTheNewestData(t *testing.T) {
	var got []string
	row := func(version string) design.Row {
		did := func(what string) func() { return func() { got = append(got, what+version) } }
		return design.Row{ID: "food", Title: "Groceries " + version,
			Actions: []widgets.Action{action("move", "Move "+version, did("move")), action("b", "Second", nil), action("c", "Third", nil)},
			Menu:    []widgets.MenuEntry{{ID: "edit", Label: kit.Lit("Edit " + version), OnSelect: did("edit")}}, OnMenu: func(id string) { got = append(got, id+"!"+version) }}
	}
	s, rows, _ := drawRows(t, "/t", row("1"))
	move := s.Find("button", "Move 1")
	rows.Set([]design.Row{row("2")})
	s.Flush()
	if move.Text() != "Move 2" {
		t.Errorf("the button says %q", move.Text())
	}
	s.User.Click(move)
	s.Press("button", "More for Groceries 2")
	s.Press("menuitem", "Edit 2")
	if want := "move2 edit2 edit!2"; strings.Join(got, " ") != want {
		t.Errorf("got %v, want %s", got, want)
	}
	if strings.Contains(s.Text(), "Third") {
		t.Error("a row shows more than two buttons")
	}
}

func TestRowsTotal(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Bills"), Plain: true, Rows: rx.Const([]design.Row{{ID: "a", Title: "Rent"}}),
			Total: rx.Const(&kernel.Total{Amount: money.New(140000, "USD"), Missing: []string{"CHF"}})})
	})
	if text := s.Text(); !strings.HasPrefix(text, "Bills$1,400.00Without CHF, which has no exchange rate") || len(s.QueryAll("h3")) != 1 {
		t.Errorf("got %q", text)
	}
}

func TestTheOpenMenuOfARowStaysAsItIs(t *testing.T) {
	chosen := ""
	row := func(ids ...string) design.Row {
		r := design.Row{ID: "rent", Title: "Rent", OnMenu: func(id string) { chosen = id }}
		for _, id := range ids {
			r.Menu = append(r.Menu, widgets.MenuEntry{ID: id, Label: kit.Lit("Do " + id)})
		}
		return r
	}
	s, rows, _ := drawRows(t, "/t", row("edit"))
	s.Press("button", "More for Rent")
	rows.Set([]design.Row{row("pay", "edit")})
	s.Flush()
	s.Press("menuitem", "Do edit")
	if chosen != "edit" {
		t.Errorf("chose %q", chosen)
	}
	s.Press("button", "More for Rent")
	s.Press("menuitem", "Do pay")
}

// Facts abreast are said once, and one without words keeps its column.
func TestRowFactsAbreast(t *testing.T) {
	s := webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Payments"), Abreast: true, Rows: rx.Const([]design.Row{
			{ID: "a", Title: "Corner shop", Note: "To check", Facts: []design.Fact{{Text: "Groceries"}, {}, {Text: "Dec 3"}}},
		})})
	}, copyText)
	if got := s.Text(); strings.Count(got, "Groceries") != 1 || !strings.Contains(got, "To check") || !strings.Contains(got, "Dec 3") {
		t.Errorf("got %q", got)
	}
	if got := s.Text(); strings.Index(got, "Dec 3") > strings.Index(got, "To check") {
		t.Errorf("the note stands before the facts: %q", got)
	}
	if empty := s.QueryAll(`[data-none="true"]`); len(empty) != 1 {
		t.Errorf("%d facts have no words", len(empty))
	}
}

// On a phone the button of a short row stands beside its only line of details, so that the row takes
// two lines and not three.
func TestButtonsShareTheLineOfAShortRow(t *testing.T) {
	pay := []widgets.Action{action("pay", "Pay", nil)}
	rate := []design.Fact{{Text: "24.99% a year"}}
	for _, c := range []struct {
		name   string
		row    design.Row
		beside bool
	}{
		{"one line", design.Row{Facts: rate, Actions: pay}, true},
		{"two lines", design.Row{Facts: rate, Note: "Due Friday", Actions: pay}, false},
		{"nothing below the title", design.Row{Actions: pay}, false},
		{"a meter between them", design.Row{Facts: rate, Meter: &design.Meter{Percent: 5}, Actions: pay}, false},
	} {
		c.row.ID, c.row.Title = "card", "Travel card"
		s, _, _ := drawRows(t, "/t", c.row)
		if got := len(s.QueryAll("[data-row] div > [role=group]")) == 1; got != c.beside {
			t.Errorf("%s: the button is beside the details: %t, want %t", c.name, got, c.beside)
		}
	}
}

// A row that is near the window reads its picture.
func TestARowReadsItsPicture(t *testing.T) {
	asked := make(chan string, 1)
	row := design.Row{ID: "a", Title: "Receipt", Picture: &design.RowPicture{ID: "file", Icon: design.IconPicture, Load: func(_ context.Context, id string) (design.PickedFile, error) {
		asked <- id
		return design.PickedFile{}, nil
	}}}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Lit("Files"), Rows: rx.Const([]design.Row{row})})
	})
	if id := <-asked; id != "file" {
		t.Errorf("the row asked for %q", id)
	}
	if len(s.QueryAll("[data-picture] svg")) != 1 {
		t.Error("nothing stands in for what is not a picture")
	}
}

// On paper, a short row keeps its facts and notes while hiding its action buttons.
func TestRowShortLineKeepsFactsInPrint(t *testing.T) {
	s, _, _ := drawRows(t, "/t", design.Row{
		ID: "loan", Title: "Car Loan",
		Facts:   []design.Fact{{Text: "7.4% a year"}},
		Actions: []widgets.Action{action("pay", "Pay", nil)},
	})
	wrappers := s.QueryAll("[data-row] [data-abreast]")
	if len(wrappers) != 1 {
		t.Fatalf("expected 1 short-line wrapper, got %d", len(wrappers))
	}
	wrapper := wrappers[0]
	if _, hidden := wrapper.Attr("data-screen"); hidden {
		t.Errorf("short-line wrapper around facts must not have data-screen")
	}
	if !strings.Contains(wrapper.Text(), "7.4% a year") {
		t.Errorf("short-line wrapper should still contain facts, got %q", wrapper.Text())
	}
	groups := s.QueryAll("[data-row] [data-abreast] > [role=group]")
	if len(groups) != 1 {
		t.Fatalf("expected 1 short-row action group, got %d", len(groups))
	}
	if _, hidden := groups[0].Attr("data-screen"); !hidden {
		t.Errorf("action group must have data-screen so print hides buttons")
	}
}

func TestGhostRowActionMarksDataGhost(t *testing.T) {
	ghost := widgets.Action{ID: "bal", Label: kit.Lit("Update balance"), Variant: kit.Ghost}
	outline := widgets.Action{ID: "pay", Label: kit.Lit("Pay"), Variant: kit.Outline}
	s, _, _ := drawRows(t, "/t", design.Row{ID: "a", Title: "Car", Actions: []widgets.Action{ghost, outline}})
	if _, ok := s.Find("button", "Update balance").Attr("data-ghost"); !ok {
		t.Errorf("ghost row action must carry data-ghost for High Contrast border")
	}
	if _, ok := s.Find("button", "Pay").Attr("data-ghost"); ok {
		t.Errorf("outline row action must not carry data-ghost")
	}
}
