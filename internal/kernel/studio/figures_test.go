// SPDX-License-Identifier: MIT

package studio_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func (h *home) figure(t *testing.T, name string) studio.FigureDetails {
	t.Helper()
	details, err := h.Figure(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	return details
}

func (h *home) change(t *testing.T, name string, change func(*studio.FigureEdit)) error {
	t.Helper()
	d := h.figure(t, name)
	edit := studio.FigureEdit{FigureDraft: studio.FigureDraft{Name: name, Title: d.Title.Text, Formula: d.Formula, Shown: d.Shown, About: d.About.Text}, Stamp: d.Stamp}
	change(&edit)
	_, err := h.EditFigure(t.Context(), edit)
	return err
}

func TestSearchingFigures(t *testing.T) {
	h := household(t)
	find := func(search string) string {
		found, err := h.Figures(t.Context(), search)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, group := range found.Groups {
			for _, row := range group.Figures {
				out = append(out, string(group.Subject)+"/"+row.Name+" "+value(row.Value))
			}
		}
		return strings.Join(out, ", ")
	}
	for search, want := range map[string]string{
		"kept EVERYTHING": "yours/kept 1875.00", "net_worth": "money/net_worth 3675.00", "goal_car_saved": "goals/goal_car_saved 250.00", "no such thing": "",
	} {
		if got := find(search); got != want {
			t.Errorf("%q finds %s, want %s", search, got, want)
		}
	}
}

func TestOneFigure(t *testing.T) {
	h := household(t)
	d := h.figure(t, "kept")
	var parts []string
	for _, part := range d.Parts {
		parts = append(parts, part.Name+" "+value(part.Value))
	}
	if !d.Own || !d.CanEdit || d.Stamp == "" || d.Formula != "income - expense" || d.Title.Text != "What is kept" || d.About.Text != "After everything." || !slices.Equal(d.Missing, []string{"CHF"}) || !slices.Equal(parts, []string{"income 3000.00", "expense 1125.00"}) {
		t.Errorf("got %+v with %v", d, parts)
	}
	if d := h.figure(t, "net_worth"); d.Own || d.Stamp != "" || d.Formula != "assets - liabilities" || len(d.Parts) != 2 {
		t.Errorf("a built-in one has %+v", d)
	}
	if d := h.figure(t, "income"); d.Formula != "" || d.Parts != nil {
		t.Errorf("one from the records has %+v", d)
	}
	if _, err := h.Figure(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("one that does not exist: %v", err)
	}
}

func TestCheckingAFormula(t *testing.T) {
	h := household(t)
	for formula, want := range map[string]string{
		"": "nothing", "income / 2": "1500.00", "savings_rate": "62.50% without CHF", "kept": "1875.00 without CHF", "income + gone": "nothing studio.problem.unknown 9-13",
		"income + transactions": "nothing studio.problem.mixed 0-21", "1 / (2 - 2)": "nothing studio.problem.zero 0-11", "(income": "nothing studio.problem.formula 0-0", `"a"`: "nothing studio.problem.formula 0-0",
	} {
		checked, err := h.Check(t.Context(), formula)
		if err != nil {
			t.Fatal(err)
		}
		got := value(checked.Value)
		if len(checked.Missing) > 0 {
			got += " without " + strings.Join(checked.Missing, " ")
		}
		if checked.Problem != nil {
			got += fmt.Sprintf(" %s %d-%d", checked.Problem.Code, checked.Start, checked.End)
		}
		if got != want {
			t.Errorf("%q: %s, want %s", formula, got, want)
		}
	}
}

func TestMakingFigures(t *testing.T) {
	h := household(t)
	add := func(d studio.FigureDraft) error {
		_, err := h.AddFigure(t.Context(), d)
		return err
	}
	share := studio.FigureDraft{Title: " Rent share ", Formula: "expense / income * 100", Shown: studio.Percent, About: "Of income"}
	for range 2 {
		if err := add(share); err != nil {
			t.Fatal(err)
		}
	}
	if page := h.page(t); page.OwnFigures != 2 {
		t.Errorf("adding it twice made %d figures", page.OwnFigures)
	}
	if d := h.figure(t, "rent_share"); value(d.Value) != "37.50%" || d.Title.Text != "Rent share" || d.Shown != studio.Percent {
		t.Errorf("got %+v %s", d, value(d.Value))
	}
	for _, c := range []struct {
		draft studio.FigureDraft
		want  string
	}{
		{studio.FigureDraft{Title: "", Formula: ""}, "title title, formula formula"},
		{studio.FigureDraft{Title: strings.Repeat("x", 61), Formula: "1"}, "title titleLong"},
		{studio.FigureDraft{Name: "Not good", Title: "T", Formula: "1"}, "name name"},
		{studio.FigureDraft{Name: "income", Title: "T", Formula: "1"}, "name nameTaken"},
		{studio.FigureDraft{Name: "kept", Title: "T", Formula: "1"}, "name nameTaken"},
		{studio.FigureDraft{Name: "me", Title: "T", Formula: "me + 1"}, "formula circle"},
		{studio.FigureDraft{Title: "T", Formula: "gone"}, "formula unknown"},
		{studio.FigureDraft{Title: "T", Formula: `"words"`}, "formula formula"},
	} {
		if got := problems(add(c.draft)); got != c.want {
			t.Errorf("%+v: %s, want %s", c.draft, got, c.want)
		}
	}
	if err := add(studio.FigureDraft{Title: "Zero now", Formula: "1 / (income - income)"}); err != nil {
		t.Errorf("one without a value today was refused: %v", err)
	}
}

// TestFiguresCarryTheirUnit checks that a number is shown with what it counts, on a tile, in a list and
// in a tile that uses it, and that a text does not say the unit a second time.
func TestFiguresCarryTheirUnit(t *testing.T) {
	h := household(t)
	for _, c := range []struct {
		formula string
		shown   studio.ValueKind
		want    string
	}{
		{"liquid_cash / expense", studio.InMonths, "#3.29 months"},
		{"liquid_cash / expense", "", "#3.29"},
		{"liquid_cash / expense", studio.YesNo, "#3.29"},
		{"liquid_cash / expense", studio.Amount, "#3.29"}, // An amount divided by one is no money.
		{"60 / 4", studio.InDays, "#15.00 days"},
		{"60 / 4", studio.Amount, "15.00"},
		{"60 / 4", "", "#15.00"},
		{"income", studio.InMonths, "3000.00"},
	} {
		name := strings.ReplaceAll("unit "+string(c.shown)+c.formula, "/", "by")
		if _, err := h.AddFigure(t.Context(), studio.FigureDraft{Name: "unit", Title: name, Formula: c.formula, Shown: c.shown}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := value(h.figure(t, "unit").Value); got != c.want {
			t.Errorf("%s is %s, want %s", name, got, c.want)
		}
		if got := text(h.show(t, figure("unit"))); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s stands on a tile as %s, want %s", name, got, c.want)
		}
		if _, err := h.RemoveFigure(t.Context(), "unit"); err != nil {
			t.Fatal(err)
		}
	}
	note := note("{{days_left}} days, {{savings_rate}}")
	if got := text(h.show(t, note)); got != "paragraph: #14.00 days, 62.50%; without CHF" {
		t.Errorf("a note says %s", got)
	}
	if got := text(h.show(t, figure("days_left"))); got != "#14.00 days" {
		t.Errorf("a figure of CashFlux shows %s", got)
	}
}

func TestChangingFigures(t *testing.T) {
	h := household(t)
	h.add(t, figure("kept"))
	if err := h.change(t, "kept", func(e *studio.FigureEdit) {}); err != nil {
		t.Fatal(err)
	}
	stale := h.figure(t, "kept").Stamp
	if err := h.change(t, "kept", func(e *studio.FigureEdit) { e.Formula = "income" }); err != nil {
		t.Fatal(err)
	}
	if shown, err := h.Tile(t.Context(), "us:t", studio.View{}); err != nil || text(shown) != "3000.00" {
		t.Errorf("the tile shows %s, %v", text(shown), err)
	}
	if err := h.change(t, "kept", func(e *studio.FigureEdit) { e.Stamp = stale }); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a form that was open before: %v", err)
	}
	if err := h.change(t, "kept", func(e *studio.FigureEdit) { e.Formula = "kept" }); problems(err) != "formula circle" {
		t.Errorf("one that uses itself: %v", err)
	}
	if err := h.change(t, "income", func(*studio.FigureEdit) {}); problems(err) != " builtIn" {
		t.Errorf("a built-in one: %v", err)
	}
	if _, err := h.EditFigure(t.Context(), studio.FigureEdit{FigureDraft: studio.FigureDraft{Name: "gone"}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("one that is gone: %v", err)
	}
}

// TestWhereAFigureIsUsed checks that a figure which something uses is not deleted under it.
func TestWhereAFigureIsUsed(t *testing.T) {
	h := household(t)
	h.add(t, steps(named("half", studio.Step{Kind: studio.Work, Formula: "kept / 2"}), studio.Step{Kind: studio.Show, Line: studio.Line{Below: "{{half}}"}}))
	kerneltest.Seed(t, h.Fixture, kernel.Workflows, workflow.Workflow{ID: "w", Name: "Warn", Condition: "kept < 0", Trigger: workflow.Trigger{Kind: workflow.TriggerManual}})
	kerneltest.Seed(t, h.Fixture, kernel.CustomPages, domain.CustomPage{ID: "first", Name: "First", Slug: "first", Order: 2, Opening: "You keep {{kept}}"})
	kerneltest.Seed(t, h.Fixture, kernel.Molecules, domain.Molecule{Name: "double", Title: "Double", Formula: "kept * 2"}, domain.Molecule{Name: "bad", Title: "Bad", Formula: "kept +"})
	var got []string
	for _, use := range h.figure(t, "kept").Used {
		got = append(got, string(use.Kind)+" "+use.Title)
	}
	if want := []string{"tile Tile", "workflow Warn", "page First", "figure Bad", "figure Double"}; !slices.Equal(got, want) {
		t.Errorf("it is used in %q", got)
	}
	remove := func(name string) error { _, err := h.RemoveFigure(t.Context(), name); return err }
	if err := remove("kept"); problems(err) != " used" {
		t.Errorf("it was removed: %v", err)
	}
	if err := remove("double"); err != nil {
		t.Error(err)
	}
	if err := remove("double"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("removing it again: %v", err)
	}
	if err := remove("income"); problems(err) != " builtIn" {
		t.Errorf("a built-in one: %v", err)
	}
	page := h.page(t)
	if len(page.Troubles) != 3 || page.Troubles[0].ID != "us:t" || page.Troubles[1].ID != "bad" || !page.Troubles[1].Figure || page.Troubles[1].Kind != studio.BadFormula {
		t.Errorf("the page reports %+v", page.Troubles)
	}
}

// TestFiguresOfEarlierVersions checks that a household's own version of a built-in figure keeps its
// meaning in tiles, workflows and to-dos when figures are first changed.
func TestFiguresOfEarlierVersions(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Molecules, domain.Molecule{Name: "net_worth", Formula: "income"})
	kerneltest.Seed(t, h.Fixture, kernel.Workflows, workflow.Workflow{ID: "w", Name: "Warn", Condition: "net_worth < 0", Trigger: workflow.Trigger{Kind: workflow.TriggerManual},
		Actions: []workflow.Action{{Kind: workflow.ActionNotify, Message: "Only {{net_worth}} left"}}})
	kerneltest.Seed(t, h.Fixture, kernel.Tasks, domain.Task{ID: "watch", Title: "Watch", Status: domain.StatusOpen, Priority: domain.PriorityLow, Resolve: &domain.TaskResolve{Condition: "net_worth > 5"}})
	if got := h.show(t, figure("net_worth", "net_worth_yours")); text(got) != "3675.00; 3000.00; without CHF" {
		t.Errorf("the two show %s", text(got))
	}
	before := h.Store.Dump()
	h.page(t)
	if fmt.Sprint(before) != fmt.Sprint(h.Store.Dump()) {
		t.Error("looking changed something")
	}
	h.add(t, figure("net_worth_yours"))
	var names []string
	for _, m := range kerneltest.All(t, h.Fixture, kernel.Molecules) {
		names = append(names, m.Name+" "+m.Replaced)
	}
	slices.Sort(names)
	if want := []string{"kept ", "net_worth_yours net_worth"}; !slices.Equal(names, want) {
		t.Errorf("stored are %q", names)
	}
	flow := kerneltest.All(t, h.Fixture, kernel.Workflows)[0]
	if flow.Condition != "net_worth_yours < 0" || flow.Actions[0].Message != "Only {{net_worth_yours}} left" {
		t.Errorf("the workflow says %q and %q", flow.Condition, flow.Actions[0].Message)
	}
	for _, task := range kerneltest.All(t, h.Fixture, kernel.Tasks) {
		if task.ID == "watch" && task.Resolve.Condition != "net_worth_yours > 5" {
			t.Errorf("the to-do waits for %q", task.Resolve.Condition)
		}
	}
	copies := h.Store.Dump()["appkv"]["cashflux:studio:before"]
	for _, name := range []string{"figure/net_worth", "workflow/w", "task/watch"} {
		if !strings.Contains(copies, name) {
			t.Errorf("there is no copy of %s", name)
		}
	}
}
