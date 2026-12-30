// SPDX-License-Identifier: MIT

package studio_test

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

func on(d studio.Draft, places ...string) studio.Draft {
	d.Places = places
	return d
}

func (h *home) edit(t *testing.T, id string, change func(*studio.Edit)) error {
	t.Helper()
	form := h.form(t, studio.Seed{TileID: id})
	edit := studio.Edit{Draft: form.Draft, Stamp: form.Stamp}
	change(&edit)
	_, err := h.EditTile(t.Context(), edit)
	return err
}

// TestSavedAsTried checks that every kind of tile shows after it was saved what it showed when it was
// tried, on every board, and that the form gives back what was filled in.
func TestSavedAsTried(t *testing.T) {
	h := household(t)
	picture := studio.Draft{ID: "us:t", Title: "Beach", Kind: studio.Picture, Width: studio.Full, File: studio.File{ID: "photo", Name: "Beach", Picture: true, Describe: "At sea"}}
	table := studio.Draft{ID: "us:t", Title: "Prices", Kind: studio.Table, Width: studio.Half, File: studio.File{ID: "sheet", Name: "Prices"}}
	for i, d := range []studio.Draft{
		figure("income", "savings_rate"), list(studio.List{Of: studio.Transactions, CategoryID: "food", Only: studio.Spent, Rows: 3}), chart(studio.ChartOf{Over: studio.Flow, Months: 12}), note("We have {{income}}"), picture, table,
		steps(transactions, keep("category", studio.Is, "food"), sum(studio.Added, "amount", "month"), as(studio.Chart)),
		steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.Shares, Months: 6}}, draw, named("part", take("income")), studio.Step{Kind: studio.Work, Formula: "part / 2"}, studio.Step{Kind: studio.Show, As: studio.Figure, Line: studio.Line{Shown: studio.Number, Below: "half"}}, from(studio.Step{Kind: studio.Join}, "b", "e")),
	} {
		d.ID, d.Time = "us:"+string(rune('a'+i)), studio.OnPage
		tried := text(h.show(t, d))
		h.add(t, on(d, "home", "trip"))
		shown, err := h.Tile(t.Context(), d.ID, studio.View{})
		if err != nil {
			t.Fatal(err)
		}
		if got := text(shown); got != tried || strings.Contains(got, "trouble") || shown.Steps != nil {
			t.Errorf("%s shows %s\ntried: %s", d.ID, got, tried)
		}
		if got := h.places(t, d.ID); got != "home trip" {
			t.Errorf("%s stands on %s", d.ID, got)
		}
		form := h.form(t, studio.Seed{TileID: d.ID})
		if got, want := form.Draft, on(d, "home", "trip"); !reflect.DeepEqual(got.Lines, want.Lines) || got.Text != want.Text || got.File != want.File || len(got.Steps) != len(want.Steps) || !slices.Equal(got.Places, want.Places) {
			t.Errorf("the form has %+v\nwant %+v", got, want)
		}
	}
	if page := h.page(t); page.Used != 8 || len(page.Tiles) != 8 || len(page.Troubles) == 0 {
		t.Errorf("the page counts %d of %d, troubles %+v", page.Used, len(page.Tiles), page.Troubles)
	}
}

func TestWhatATileNeeds(t *testing.T) {
	h := household(t)
	long := strings.Repeat("é", 61)
	line := func(l studio.Line) studio.Draft {
		d := figure()
		d.Lines = []studio.Line{l}
		return d
	}
	with := func(d studio.Draft, change func(*studio.Draft)) studio.Draft {
		change(&d)
		return d
	}
	for _, c := range []struct {
		name  string
		draft studio.Draft
		want  string
	}{
		{"no title", with(figure("income"), func(d *studio.Draft) { d.Title = " " }), "title title"},
		{"a long title", with(figure("income"), func(d *studio.Draft) { d.Title = long }), "title titleLong"},
		{"no figure", figure(), "lines lines"},
		{"five figures", figure("income", "income", "income", "income", "income"), "lines lines"},
		{"no formula", figure(""), "lines.0.formula formula"},
		{"a bad second formula", figure("income", "income +"), "lines.1.formula formula"},
		{"an unknown figure", figure("gone"), "lines.0.formula unknown"},
		{"an amount and a number", figure("income + transactions"), "lines.0.formula mixed"},
		{"words", figure(`"words"`), "lines.0.formula formula"},
		{"another kind of target", line(studio.Line{Formula: "income", Target: "transactions"}), "lines.0.target mixed"},
		{"a bad target", line(studio.Line{Formula: "income", Target: "gone"}), "lines.0.target unknown"},
		{"a bad line below", line(studio.Line{Formula: "income", Below: "of {{gone}}"}), "lines.0.below unknown"},
		{"divided by zero", figure("1 / 0"), ""},
		{"a small list", with(list(studio.List{Of: studio.Tasks}), func(d *studio.Draft) { d.Width = studio.Small }), "width width"},
		{"a small target", with(line(studio.Line{Formula: "income", Target: "5"}), func(d *studio.Draft) { d.Width = studio.Small }), "width width"},
		{"a small figure", with(figure("income"), func(d *studio.Draft) { d.Width = studio.Small }), ""},
		{"no records", list(studio.List{}), "list.of choose"},
		{"to-dos by size", list(studio.List{Of: studio.Tasks, Order: studio.Largest}), "list.order order"},
		{"accounts by age", list(studio.List{Of: studio.Accounts, Order: studio.Oldest}), "list.order order"},
		{"an unknown side", list(studio.List{Of: studio.Transactions, Only: "back"}), "list.only choose"},
		{"a gone account", list(studio.List{Of: studio.Transactions, AccountID: "gone"}), "list.accountId choose"},
		{"a gone member", list(studio.List{Of: studio.Tasks, MemberID: "gone"}), "list.memberId choose"},
		{"no chart", chart(studio.ChartOf{}), "chart.over choose"},
		{"a chart of nothing", chart(studio.ChartOf{Over: studio.OfFigure}), "chart.formula formula"},
		{"a gone category", chart(studio.ChartOf{Over: studio.Spending, CategoryID: "gone"}), "chart.categoryId choose"},
		{"a gone field", chart(studio.ChartOf{Over: studio.Spending, FieldKey: "gone", FieldValue: "x"}), "chart.fieldKey choose"},
		{"no value of a field", chart(studio.ChartOf{Over: studio.Spending, FieldKey: "shop"}), "chart.fieldValue choose"},
		{"an empty note", note(" "), "text text"},
		{"a note with a gone figure", note("We have {{gone}}"), "text unknown"},
		{"no picture", studio.Draft{ID: "us:t", Title: "T", Kind: studio.Picture, Width: studio.Half}, "file choose, describe describe"},
		{"a table as a picture", studio.Draft{ID: "us:t", Title: "T", Kind: studio.Picture, Width: studio.Half, File: studio.File{ID: "sheet", Describe: "x"}}, "file choose"},
		{"a scan as a table", studio.Draft{ID: "us:t", Title: "T", Kind: studio.Table, Width: studio.Half, File: studio.File{ID: "scan"}}, "file choose"},
		{"another kind", studio.Draft{ID: "us:t", Title: "T", Kind: "odd", Width: studio.Half}, "kind choose"},
		{"no steps", steps(), "steps steps"},
		{"nothing shown", steps(transactions), "steps steps"},
		{"a bad name", steps(named("No good", take("income")), draw), "steps.0.name name"},
		{"the name of a figure", steps(named("income", take("expense")), draw), "steps.0.name nameTaken"},
		{"the same name twice", steps(named("x", take("income")), named("x", take("income")), draw), "steps.1.name nameTaken"},
		{"a step without records", steps(take(""), draw), "steps.0.kind choose"},
		{"a step with a gone account", steps(of(studio.Transactions, studio.List{AccountID: "gone"}), draw), "steps.0.accountId choose"},
		{"a step with a gone column", steps(transactions, keep("gone", studio.Is, "x"), draw), "steps.1.column column"},
		{"a step with a bad formula", steps(take("income"), studio.Step{Kind: studio.Work, Formula: "income + transactions"}, draw), "steps.1.formula mixed"},
		{"steps in a circle", steps(named("x", studio.Step{Kind: studio.Work, Formula: "y"}), named("y", studio.Step{Kind: studio.Work, Formula: "x"}), draw), "steps.0.formula circle"},
		{"a step that divides by zero", steps(take("1 / 0"), draw), ""},
		{"five joined", steps(take("income"), draw, from(studio.Step{Kind: studio.Join}, "b", "b", "b", "b", "b")), "steps.2.from lines"},
		{"another order", steps(transactions, studio.Step{Kind: studio.Show, List: studio.List{Order: "odd"}}), "steps.1.order order"},
		{"a to-do without a title", steps(studio.Step{Kind: studio.Button, Press: studio.AddTask}), "steps.0.value title"},
	} {
		c.draft.ID = "us:" + strings.ReplaceAll(c.name, " ", "")
		_, err := h.AddTile(t.Context(), c.draft)
		if got := problems(err); c.want == "" && err != nil || c.want != "" && got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	for _, id := range []string{"", "t", "goals"} {
		if _, err := h.AddTile(t.Context(), studio.Draft{ID: id, Title: "T", Kind: studio.Figure, Width: studio.Half, Lines: []studio.Line{{Formula: "income"}}}); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("the id %q: %v", id, err)
		}
	}
	twice := steps(take("income"), draw)
	twice.Steps[1].ID = "a"
	if _, err := h.AddTile(t.Context(), twice); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("two steps with one id: %v", err)
	}
	if _, err := h.AddTile(t.Context(), on(figure("income"), "gone")); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a board that does not exist: %v", err)
	}
}

func TestAddingTwice(t *testing.T) {
	h := household(t)
	h.add(t, on(figure("income"), "home"))
	receipt, err := h.AddTile(t.Context(), on(figure("income"), "home"))
	if err != nil || len(receipt.Changes) != 0 {
		t.Errorf("the same tile again: %+v, %v", receipt.Changes, err)
	}
	if _, err := h.AddTile(t.Context(), on(figure("expense"), "home")); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("another tile with the same id: %v", err)
	}
}

func TestChangingTiles(t *testing.T) {
	h := household(t)
	h.add(t, on(figure("income"), "home", "trip"))
	stale := h.form(t, studio.Seed{TileID: "us:t"})
	if err := h.edit(t, "us:t", func(e *studio.Edit) {
		e.Title, e.Lines[0].Formula, e.Places = "Costs", "expense", []string{"trip", "shop"}
	}); err != nil {
		t.Fatal(err)
	}
	if got := h.places(t, "us:t"); got != "trip shop" {
		t.Errorf("it stands on %s", got)
	}
	if shown, err := h.Tile(t.Context(), "us:t", studio.View{}); err != nil || shown.Title != "Costs" || text(shown) != "1125.00; without CHF" {
		t.Errorf("it shows %s %s, %v", shown.Title, text(shown), err)
	}
	if _, err := h.EditTile(t.Context(), studio.Edit{Draft: stale.Draft, Stamp: stale.Stamp}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a form that was open before: %v", err)
	}
	if _, err := h.EditTile(t.Context(), studio.Edit{Draft: studio.Draft{ID: "us:gone"}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a tile that is gone: %v", err)
	}
	if _, err := h.RemoveTile(t.Context(), "us:gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("removing a tile that is gone: %v", err)
	}
	if _, err := h.RemoveTile(t.Context(), "us:t"); err != nil {
		t.Fatal(err)
	}
	if got := h.places(t, "us:t"); got != "gone" {
		t.Errorf("after it was removed it stands on %s", got)
	}
	for _, page := range kerneltest.All(t, h.Fixture, kernel.CustomPages) {
		if len(page.Layout) > 0 {
			t.Errorf("%s still has a place for it", page.Name)
		}
	}
}

// TestABrokenTileCanStillBeMoved checks that somebody can name, move and take off a tile whose member
// was deleted, and that nothing else of it is saved before that is mended.
func TestABrokenTileCanStillBeMoved(t *testing.T) {
	h := household(t)
	h.add(t, on(list(studio.List{Of: studio.Transactions, MemberID: "ben", Rows: 5}), "home"))
	if _, err := h.Do(t.Context(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Members, "ben")
		return err
	}}); err != nil {
		t.Fatal(err)
	}
	h.Broken("the test deletes a member alone")
	if page := h.page(t); len(page.Troubles) == 0 || page.Troubles[0].Kind != studio.GoneRecord || page.Troubles[0].ID != "us:t" {
		t.Errorf("the page reports %+v", page.Troubles)
	}
	if err := h.edit(t, "us:t", func(e *studio.Edit) { e.Title, e.Places = "Old list", []string{"trip"} }); err != nil {
		t.Errorf("it cannot be moved: %v", err)
	}
	if err := h.edit(t, "us:t", func(e *studio.Edit) { e.List.Rows = 3 }); problems(err) != "list.memberId choose" {
		t.Errorf("it was changed: %v", err)
	}
}

func TestOnlyEditorsChangeTiles(t *testing.T) {
	h := household(t)
	h.add(t, figure("income"))
	h.Identity.Become(domain.RoleViewer)
	form := h.form(t, studio.Seed{TileID: "us:t"})
	found, err := h.Figures(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	details, err := h.Figure(t.Context(), "kept")
	if err != nil {
		t.Fatal(err)
	}
	if form.CanEdit || h.page(t).CanEdit || found.CanEdit || details.CanEdit {
		t.Error("somebody who may only look is told that they can edit")
	}
	for name, do := range map[string]func() (kernel.Receipt, error){
		"add": func() (kernel.Receipt, error) { return h.AddTile(t.Context(), figure("income")) },
		"edit": func() (kernel.Receipt, error) {
			return h.EditTile(t.Context(), studio.Edit{Draft: form.Draft, Stamp: form.Stamp})
		},
		"remove": func() (kernel.Receipt, error) { return h.RemoveTile(t.Context(), "us:t") },
		"press":  func() (kernel.Receipt, error) { return h.Press(t.Context(), "us:t", "a", "1") },
		"add figure": func() (kernel.Receipt, error) {
			return h.AddFigure(t.Context(), studio.FigureDraft{Title: "T", Formula: "1"})
		},
		"edit figure":   func() (kernel.Receipt, error) { return h.EditFigure(t.Context(), studio.FigureEdit{}) },
		"remove figure": func() (kernel.Receipt, error) { return h.RemoveFigure(t.Context(), "kept") },
	} {
		if _, err := do(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPressing(t *testing.T) {
	h := household(t)
	h.add(t, steps(studio.Step{Kind: studio.Button, Press: studio.ApplyRules}, studio.Step{Kind: studio.Button, Press: studio.BookDue}, studio.Step{Kind: studio.Button, Press: studio.AddTask, Value: " Buy tea "},
		from(studio.Step{Kind: studio.Join}, "a", "b", "c")))
	for _, id := range []string{"a", "b", "c"} {
		if _, err := h.Press(t.Context(), "us:t", id, "p1"); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"rules", "due", "press:p1 Buy tea"}; !slices.Equal(h.pressed, want) {
		t.Errorf("pressed %q", h.pressed)
	}
	for _, c := range []struct {
		tile, step, press string
		want              error
	}{{"us:t", "d", "p", kernel.ErrNotFound}, {"us:t", "z", "p", kernel.ErrNotFound}, {"us:z", "a", "p", kernel.ErrNotFound}, {"us:t", "a", " ", kernel.ErrInvalid}} {
		if _, err := h.Press(t.Context(), c.tile, c.step, c.press); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestStartingATile(t *testing.T) {
	h := household(t)
	ready, err := h.Ready(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	shows := make(map[string]string)
	for _, one := range ready {
		if got = append(got, one.ID+" "+value(one.Value)); one.ID == "daily" {
			got = got[:0] // What is safe to spend has its own tests.
		}
		form := h.form(t, studio.Seed{From: one.ID, PlaceID: "trip"})
		if form.Draft.Title != "" || form.Draft.Kind != one.Kind || !slices.Equal(form.Draft.Places, []string{"trip"}) || !strings.HasPrefix(form.Draft.ID, "us:") || form.Stamp != "" {
			t.Errorf("%s starts with %+v", one.ID, form.Draft)
		}
		shows[one.ID] = text(h.show(t, form.Draft))
		if got := text(one.Shown); got != shows[one.ID] || one.Shown.Kind != one.Kind || one.Shown.Width != form.Draft.Width {
			t.Errorf("%s is offered with %q and starts with %q", one.ID, got, shows[one.ID])
		}
		form.Draft.Title = "T"
		h.add(t, form.Draft)
	}
	for id, want := range map[string]string{
		"daily":    "253.21 (a day until the end of the month); without CHF", // 3700, less 80 for Power and 75 for the car, over 14 days
		"kept":     "62.50% (of 3000.00); without CHF",
		"flow":     "02-28 1000.00/200.00; 03-18 3000.00/1125.00; kept 2675.00; without CHF",
		"share":    "37.50% (of 3000.00); without CHF",
		"months":   "02-28 200.00; 03-18 1125.00; highest 1125.00; without CHF",
		"category": "02-28 0.00; 03-18 1060.00; highest 1060.00", // House, where most went
		"largest":  "Landlord -1000.00; Market -100.00; Cafe -25.00; Zug -10.00; without CHF",
		"debt":     "0.68% (of 3700.00); without CHF",
	} {
		if shows[id] != want {
			t.Errorf("%s shows %q", id, shows[id])
		}
	}
	if want := []string{"kept 62.50%", "flow nothing", "share 37.50%", "months nothing", "category nothing", "largest nothing", "debt 0.68%"}; !slices.Equal(got, want) {
		t.Errorf("ready are %q", got)
	}
	for _, kind := range []studio.Kind{"", studio.Figure, studio.Records, studio.Chart, studio.Note, studio.Picture, studio.Table, studio.Steps} {
		if form := h.form(t, studio.Seed{From: string(kind)}); kind != "" && form.Draft.Kind != kind {
			t.Errorf("%s starts as %s", kind, form.Draft.Kind)
		}
	}
	if form := h.form(t, studio.Seed{Figure: "savings_rate"}); form.Draft.Lines[0] != (studio.Line{Formula: "savings_rate", Shown: studio.Percent}) {
		t.Errorf("a tile of a figure starts with %+v", form.Draft.Lines)
	}
	h.add(t, on(figure("income"), "home"))
	if form := h.form(t, studio.Seed{From: "us:t"}); form.Draft.ID == "us:t" || form.Draft.Title != "Tile" || form.Draft.Places != nil {
		t.Errorf("a copy starts with %+v", form.Draft)
	}
	for _, seed := range []studio.Seed{{TileID: "us:gone"}, {From: "gone"}, {Figure: "gone"}, {PlaceID: "gone"}} {
		if _, err := h.Form(t.Context(), seed); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%+v: %v", seed, err)
		}
	}
}

func TestWhatFieldsCanChooseFrom(t *testing.T) {
	h := household(t)
	form := h.form(t, studio.Seed{})
	names := func(all []studio.Choice) string {
		var out []string
		for _, one := range all {
			out = append(out, one.Name)
		}
		return strings.Join(out, " ")
	}
	var files []string
	for _, file := range form.Files {
		files = append(files, file.Name)
	}
	for got, want := range map[string]string{
		names(form.Accounts): "Abroad Bank Card", names(form.Members): "Ann Ben", names(form.Categories): "Food Eating out House Pay",
		strings.Join(files, " "): "Beach Prices raw", strings.Join(form.Tags, " "): "Trip",
	} {
		if got != want {
			t.Errorf("the choices are %s, want %s", got, want)
		}
	}
	if len(form.Fields) != 1 || !slices.Equal(form.Fields[0].Values, []string{"North"}) || !reflect.DeepEqual(form.Places, []studio.Place{{ID: "home"}, {ID: "trip", Name: "Trip"}, {ID: "shop", Name: "Shop"}}) {
		t.Errorf("the fields are %+v and the places %+v", form.Fields, form.Places)
	}
	h.add(t, list(studio.List{Of: studio.Transactions, AccountID: "closed"}))
	if form = h.form(t, studio.Seed{TileID: "us:t"}); names(form.Accounts) != "Abroad Bank Card Closed" {
		t.Errorf("the account of a tile is missing: %s", names(form.Accounts))
	}
}

// TestTakingOffKeepsTheTile checks that a tile an earlier version kept on Home outlives being taken off
// there by the dashboard (#631).
func TestTakingOffKeepsTheTile(t *testing.T) {
	h := household(t)
	old := domain.Placement{SchemaVersion: domain.WidgetSpecVersion, ID: "us:old", Surface: "dashboard", Layout: dashlayout.Item{ID: "us:old", ColSpan: 1, RowSpan: 1},
		Spec: domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: "us:old", Kind: domain.KindKPI, Title: "Old", Scalar: &domain.ScalarBind{Expr: "income"}}}
	kerneltest.Seed(t, h.Fixture, kernel.Placements, old)
	if got := h.places(t, "us:old"); got != "home" {
		t.Fatalf("it stands on %s", got)
	}
	if _, err := h.Do(t.Context(), kernel.Command{Name: "dashboard.take", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Placements, "dashboard/us:old")
		return err
	}}); err != nil {
		t.Fatal(err)
	}
	if got := h.places(t, "us:old"); got != "" {
		t.Errorf("after it was taken off it is %s", got)
	}
	if shown, err := h.Tile(t.Context(), "us:old", studio.View{}); err != nil || text(shown) != "3000.00" {
		t.Errorf("it shows %s, %v", text(shown), err)
	}
}

// TestOneBadTileStopsNothing checks that the page still comes when one tile cannot be worked out, and
// that it says so at that tile.
func TestOneBadTileStopsNothing(t *testing.T) {
	h := household(t)
	h.add(t, list(studio.List{Of: studio.Accounts}))
	to := list(studio.List{Of: studio.Tasks})
	to.ID, to.Title = "us:todo", "To do"
	h.add(t, to)
	huge := usd(math.MaxInt64 - 5)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions,
		domain.Transaction{ID: "x", AccountID: "bank", CategoryID: "pay", Payee: "X", Date: day(time.March, 4), Amount: huge},
		domain.Transaction{ID: "y", AccountID: "bank", CategoryID: "pay", Payee: "Y", Date: day(time.March, 4), Amount: huge})
	h.Broken("the balance of an account is larger than any number", integrity.CheckBalance)
	var got []string
	for _, row := range h.page(t).Tiles {
		if row.Trouble != nil {
			got = append(got, row.ID+": "+string(row.Trouble.Kind)+"; "+row.Trouble.Problem.Code)
			continue
		}
		got = append(got, row.ID+": "+text(h.saved(t, row.ID)))
	}
	if want := []string{"us:t: formula; studio.problem.failed", "us:todo: Call the bank; Attic"}; !slices.Equal(got, want) {
		t.Errorf("the tiles show %q", got)
	}
	if own := h.figure(t, "kept"); own.Problem == nil || own.Problem.Code != studio.ProblemFailed || own.Formula == "" {
		t.Errorf("the household's own figure is %+v", own)
	}
	if worth := h.figure(t, "net_worth"); worth.Problem == nil {
		t.Errorf("a figure of CashFlux is %+v", worth)
	}
}

// TestADamagedTileCanOnlyBeDeleted fails when a tile that cannot be read closes Studio, is not named, or
// is written over.
func TestADamagedTileCanOnlyBeDeleted(t *testing.T) {
	h := household(t)
	before := h.page(t)
	kerneltest.Seed(t, h.Fixture, kernel.Placements, domain.Placement{ID: "us:odd", Surface: tiles.Surface, Spec: domain.WidgetSpec{Title: "Odd", Graph: json.RawMessage(`{"lines":5}`)}})
	kerneltest.Seed(t, h.Fixture, kernel.CustomPages, domain.CustomPage{ID: "old", Name: "Old", Slug: "old", Order: 2, Layout: []dashlayout.Item{{ID: "us:odd", ColSpan: 4, RowSpan: 1}}})
	now := h.page(t)
	last := now.Tiles[len(now.Tiles)-1]
	if len(now.Tiles) != len(before.Tiles)+1 || now.Used != before.Used+1 || last.ID != "us:odd" || last.Title != "Odd" || h.places(t, "us:odd") != "old" {
		t.Errorf("Studio has %+v", now)
	}
	if last.Trouble == nil || last.Trouble.Kind != studio.Damaged || last.Trouble.Problem.Code != studio.ProblemDamaged ||
		!slices.ContainsFunc(now.Troubles, func(trouble studio.Trouble) bool { return trouble.ID == "us:odd" && trouble.Title == "Odd" }) {
		t.Errorf("what is wrong with it is %+v, and with all %+v", last.Trouble, now.Troubles)
	}
	list, err := h.Tiles(t.Context(), studio.TilesQuery{Search: "odd"})
	if err != nil || list.Total != len(now.Tiles) || len(list.Boards) != 1 || list.Boards[0].Place.ID != "old" || list.Boards[0].Tiles[0].Width != studio.Full {
		t.Errorf("the wall has %+v, %v", list, err)
	}
	if list, err := h.Tiles(t.Context(), studio.TilesQuery{Search: "odd", Kind: studio.Figure}); err != nil || list.Count != 0 {
		t.Errorf("among the figures are %+v, %v", list.Boards, err)
	}
	if shown := h.saved(t, "us:odd"); shown.Title != "Odd" || shown.Trouble == nil || shown.Trouble.Kind != studio.Damaged {
		t.Errorf("it shows %+v", shown)
	}
	if _, err := h.Form(t.Context(), studio.Seed{TileID: "us:odd"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("its form: %v", err)
	}
	draft := figure("income")
	draft.ID = "us:odd"
	if _, err := h.AddTile(t.Context(), draft); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("a new one with its id: %v", err)
	}
	if _, err := h.RemoveTile(t.Context(), "us:odd"); err != nil {
		t.Fatal(err)
	}
	if now := h.page(t); len(now.Tiles) != len(before.Tiles) || len(now.Troubles) != len(before.Troubles) {
		t.Errorf("after deleting it Studio has %+v", now)
	}
}

// TestAnUnsureTileIsSettledBySavingIt opens a list of an earlier version with an order that lists no
// longer have. It fails when nothing says so, or when saving the tile as it is does not settle it.
func TestAnUnsureTileIsSettledBySavingIt(t *testing.T) {
	h := household(t)
	spec := domain.WidgetSpec{Kind: domain.KindList, Pipeline: &domain.Pipeline{Source: domain.Source{Kind: domain.SourceCollection, Collection: "budgets"},
		Transform: []domain.Transform{{Kind: domain.TransformSort, Arg: "percent"}, {Kind: domain.TransformLimit, N: 8}}}}
	kerneltest.Seed(t, h.Fixture, kernel.CustomPages, domain.CustomPage{ID: "old", Name: "Old", Slug: "old", Order: 2, Widgets: []domain.PageWidget{{ID: "b", Type: "list", Title: "Budgets", Spec: &spec}}})
	const id = "pw:old:b"
	want := []studio.Doubt{{About: studio.DoubtOrder, Was: "percent"}}
	if row := h.page(t).Tiles[0]; row.ID != id || !slices.Equal(row.Doubts, want) {
		t.Errorf("the list has %+v", row)
	}
	if shown := h.saved(t, id); !slices.Equal(shown.Doubts, want) || len(shown.Rows) != 1 {
		t.Errorf("it shows %+v", shown)
	}
	if err := h.edit(t, id, func(e *studio.Edit) {
		if e.List.Rows != 8 {
			t.Errorf("the form says %d rows", e.List.Rows)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if shown := h.saved(t, id); len(shown.Doubts) != 0 || len(h.page(t).Tiles[0].Doubts) != 0 || h.places(t, id) != "old" {
		t.Errorf("after saving it there are still %+v", shown.Doubts)
	}
}

// TestConcurrentBoardPlacementConflict verifies that adding a tile to another board invalidates an
// open form's stamp so a stale title edit returns kernel.ErrConflict instead of dropping the board,
// while resizing/reordering on existing boards still succeeds.
func TestConcurrentBoardPlacementConflict(t *testing.T) {
	h := household(t)
	h.add(t, on(figure("income"), "home"))

	clientA := h.form(t, studio.Seed{TileID: "us:t"})
	clientB := h.form(t, studio.Seed{TileID: "us:t"})

	// Client B places the tile on a second board ("trip") as well as "home".
	editB := studio.Edit{Draft: clientB.Draft, Stamp: clientB.Stamp}
	editB.Places = []string{"home", "trip"}
	if _, err := h.EditTile(t.Context(), editB); err != nil {
		t.Fatalf("client B place: %v", err)
	}
	if got := h.places(t, "us:t"); got != "home trip" {
		t.Fatalf("after client B placed tile: %q, want %q", got, "home trip")
	}

	// Client A changes only the title and saves with the original stamp.
	editA := studio.Edit{Draft: clientA.Draft, Stamp: clientA.Stamp}
	editA.Title = "Renamed"
	if _, err := h.EditTile(t.Context(), editA); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("client A stale edit: got %v, want kernel.ErrConflict", err)
	}
	if got := h.places(t, "us:t"); got != "home trip" {
		t.Errorf("places after conflict = %q, want %q", got, "home trip")
	}
	if shown := h.saved(t, "us:t"); shown.Title != "Tile" {
		t.Errorf("title after conflict = %q, want %q", shown.Title, "Tile")
	}

	// Order/width changes on an existing board (without changing board membership) must not conflict.
	fresh := h.form(t, studio.Seed{TileID: "us:t"})
	kerneltest.Seed(t, h.Fixture, kernel.CustomPages, domain.CustomPage{
		ID: "trip", Name: "Trip", Slug: "trip",
		Layout: []dashlayout.Item{{ID: "us:t", ColSpan: 4, RowSpan: 1}},
	})
	editFresh := studio.Edit{Draft: fresh.Draft, Stamp: fresh.Stamp}
	editFresh.Title = "Still Editable"
	if _, err := h.EditTile(t.Context(), editFresh); err != nil {
		t.Fatalf("edit after width change on existing board: %v", err)
	}
}
