// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package custom_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/custom"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func seedOldPage(t *testing.T, app *webuitest.App, withTile bool) []pages.Left {
	t.Helper()
	component := func(id, title, source string) domain.PageWidget {
		return domain.PageWidget{ID: id, Type: "component", Title: title, Binding: domain.WidgetBinding{Source: source}}
	}
	widgets := []domain.PageWidget{
		component("loose", "", "forecast"),
		component("b", " Look here ", "smart-digest"),
		component("a", "", "attention"),
		{ID: "gap", Type: "component", Spec: &domain.WidgetSpec{Kind: domain.KindSpacer}},
		{ID: "native", Type: "component", Spec: &domain.WidgetSpec{Kind: domain.KindNative, NativeID: "freshness", Title: "Fresh"}},
		{ID: "card", Type: "kpi", Spec: &domain.WidgetSpec{Kind: domain.KindBuilder, Graph: json.RawMessage("7")}},
	}
	layout := []dashlayout.Item{{ID: "a"}, {ID: "gap"}, {ID: "native"}, {ID: "card"}, {ID: "b"}}
	if withTile {
		widgets = append(widgets, component("kept", "Kept bills", "bills"))
		layout = append(layout, dashlayout.Item{ID: "kept"})
	}
	kerneltest.Seed(t, app.Fixture, kernel.CustomPages, domain.CustomPage{
		ID: "old", Name: "Old", Slug: "old", Order: 3, Widgets: widgets, Layout: layout,
	})
	return []pages.Left{
		{Part: "attention"},
		{Title: "Fresh", Part: "freshness"},
		{Part: "builder"},
		{Title: "Look here", Part: "smart-digest"},
		{Part: "forecast"},
	}
}

func leftOrder(s *webuitest.Screen) []string {
	var out []string
	for _, el := range s.QueryAll("li[data-row]") {
		if id, ok := el.Attr("data-row"); ok && strings.HasPrefix(id, "left-") {
			out = append(out, el.Text())
		}
	}
	return out
}

func TestLeftPartsShownInOrderAndRemovedWithUndo(t *testing.T) {
	app := webuitest.New(t)
	api := pages.New(app.Kernel)
	want := seedOldPage(t, app, true)

	s := openOn(t, app, api, "/p/old")
	s.WaitFor("the left-out parts notice", has(s, "5 parts from an earlier version can't be shown here"))
	if text := s.Text(); !strings.Contains(text, "A copy of this page is kept.") {
		t.Errorf("notice does not reassure about copy:\n%s", text)
	}
	rows := leftOrder(s)
	if len(rows) != 5 {
		t.Fatalf("got %d left rows, want 5: %v", len(rows), rows)
	}
	wantInOrder := []string{"Needs attention", "Fresh", "builder", "Look here", "Cash forecast"}
	for i, sub := range wantInOrder {
		if !strings.Contains(rows[i], sub) {
			t.Errorf("row %d = %q, want %q in order", i, rows[i], sub)
		}
	}
	if strings.Contains(strings.Join(rows, "\n"), "spacer") {
		t.Error("spacer should not be listed")
	}
	if len(s.QueryAll(`a[href="/studio?edit=new&on=old"]`)) == 0 {
		t.Error("missing link to build a replacement tile on this page")
	}
	for _, href := range []string{"/", "/accounts", "/assistant?view=insights", "/planning"} {
		if len(s.QueryAll(`a[href="`+href+`"]`)) == 0 {
			t.Errorf("missing link to %s", href)
		}
	}
	// Regular tile on the same page is shown beside the notice.
	s.WaitFor("the converted tile", func() bool { return order(s) != "" })
	beforeTiles := order(s)

	s.Press("button", "Remove from page")
	s.WaitFor("the removal message", has(s, "Old parts removed"))
	s.WaitFor("the notice to disappear", func() bool { return len(s.QueryAll("[data-left]")) == 0 })

	got, err := api.Page(t.Context(), "old")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Left) != 0 {
		t.Errorf("after RemoveLeft, kernel still has %+v", got.Left)
	}
	if order(s) != beforeTiles {
		t.Errorf("tiles changed from %q to %q", beforeTiles, order(s))
	}
	if kept := app.Store.Dump()["appkv"]["cashflux:studio:before"]; !strings.Contains(kept, "Look here") {
		t.Errorf("copy of the page was not kept: %s", kept)
	}

	s.Press("button", "Undo")
	s.WaitFor("the notice to return after Undo", has(s, "5 parts from an earlier version can't be shown here"))
	got, err = api.Page(t.Context(), "old")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Left, want) {
		t.Errorf("after Undo, kernel has %+v, want %+v", got.Left, want)
	}
	if gotRows := leftOrder(s); len(gotRows) != 5 {
		t.Errorf("after Undo, got %d left rows, want 5", len(gotRows))
	}
}

func TestLeftPartsEmptyPage(t *testing.T) {
	app := webuitest.New(t)
	api := pages.New(app.Kernel)
	seedOldPage(t, app, false)

	s := openOn(t, app, api, "/p/old")
	s.WaitFor("the notice", has(s, "5 parts from an earlier version can't be shown here"))
	s.WaitFor("the empty board", has(s, "There are no tiles on this page"))

	s.Press("button", "Remove from page")
	s.WaitFor("the notice to clear", func() bool { return len(s.QueryAll("[data-left]")) == 0 })
	s.WaitFor("the empty board to stay", has(s, "There are no tiles on this page"))
}

func TestLeftPartsForViewers(t *testing.T) {
	with := func(p *pages.Page) error {
		p.CanEdit = false
		p.Left = []pages.Left{
			{Part: "anomaly-hub"},
			{Part: "highlight"},
			{Part: "monthly-recap"},
			{Part: "clock"},
			{Title: "Mystery", Part: ""},
		}
		return nil
	}
	s := open(t, changed{page.Example(), with}, "/p/side-hustle")
	s.WaitFor("the viewer notice", has(s, "5 parts from an earlier version can't be shown here"))
	if !strings.Contains(s.Text(), "They stay saved here until someone who can edit removes them.") {
		t.Errorf("viewer notice text is wrong:\n%s", s.Text())
	}
	rows := leftOrder(s)
	if len(rows) != 5 {
		t.Fatalf("got %d rows, want 5: %v", len(rows), rows)
	}
	for i, sub := range []string{"Flagged activity", "Spending highlight", "Monthly recap", "clock", "Mystery"} {
		if !strings.Contains(rows[i], sub) {
			t.Errorf("row %d = %q, want %q", i, rows[i], sub)
		}
	}
	if len(s.QueryAll(`a[href="/assistant?view=insights"]`)) == 0 || len(s.QueryAll(`a[href="/reports"]`)) == 0 {
		t.Error("viewer should still see links to Insights and Reports")
	}
	if len(s.QueryAll(`a[href^="/studio?edit=new"]`)) > 0 {
		t.Error("viewer should not be offered Build a tile")
	}
	for _, button := range s.QueryAll("button") {
		t.Errorf("a viewer is offered %q", button.Text())
	}
}

func TestSingleLeftPartAndSameTitle(t *testing.T) {
	with := func(p *pages.Page) error {
		p.Left = []pages.Left{{Title: "Cash forecast", Part: "forecast"}}
		return nil
	}
	s := open(t, changed{page.Example(), with}, "/p/side-hustle")
	s.WaitFor("the singular notice", has(s, "1 part from an earlier version can't be shown here"))
	rows := leftOrder(s)
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}
	if strings.Contains(rows[0], "Was Cash forecast.") {
		t.Errorf("row repeats identical title and name: %q", rows[0])
	}
	if !strings.Contains(rows[0], "Moved to Cash ahead on Home and Planning.") {
		t.Errorf("row missing destination: %q", rows[0])
	}
}

func TestNoLeftPartsOnCleanPage(t *testing.T) {
	s := open(t, page.Example(), "/p/side-hustle")
	s.WaitFor("the sentence", has(s, "The shop kept"))
	if len(s.QueryAll("[data-left]")) > 0 {
		t.Error("clean page should not render left-parts notice")
	}
}

type refusingRemoveLeft struct{ pages.API }

func (refusingRemoveLeft) Page(ctx context.Context, slug string) (pages.Page, error) {
	out, err := page.Example().Page(ctx, slug)
	out.Left = []pages.Left{{Part: "attention"}}
	return out, err
}

func (refusingRemoveLeft) RemoveLeft(context.Context, string) (kernel.Receipt, error) {
	return kernel.Receipt{}, kernel.ErrForbidden
}

func TestLeftRemoveFails(t *testing.T) {
	s := open(t, refusingRemoveLeft{}, "/p/side-hustle")
	s.WaitFor("the notice", has(s, "1 part from an earlier version can't be shown here"))
	s.Press("button", "Remove from page")
	s.WaitFor("the failure alert", has(s, "You can look at this household's records, but not change them."))
	if len(s.QueryAll("[data-left]")) != 1 {
		t.Error("left-parts notice should remain when RemoveLeft fails")
	}
}

func TestLeftRowActionLabels(t *testing.T) {
	with := func(p *pages.Page) error {
		p.Left = []pages.Left{
			{Title: "Budget overview", Part: "highlight"},
			{Title: "My widget", Part: "custom"},
		}
		return nil
	}
	s := open(t, changed{page.Example(), with}, "/p/side-hustle")
	s.WaitFor("the left-parts notice", has(s, "2 parts from an earlier version can't be shown here"))
	got := map[string]string{}
	for _, el := range s.QueryAll("li[data-row] a[aria-label]") {
		if label, ok := el.Attr("aria-label"); ok {
			got[label] = el.Text()
		}
	}
	for _, want := range []string{"Open Reports: Budget overview", "Build a tile: My widget"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing aria-label %q in %v", want, got)
		}
	}
}
