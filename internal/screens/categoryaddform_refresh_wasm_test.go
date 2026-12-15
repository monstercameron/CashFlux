// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strconv"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"

	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
)

// categoryCountHost stands in for the Categories page: it repaints only when
// the shared data revision moves, which is how the page learns of new rows.
func categoryCountHost(struct{}) ui.Node {
	_ = uistate.UseDataRevision().Get()
	return Div(
		Span(Attr("data-testid", "category-count"), Text(strconv.Itoa(len(appstate.Default.Categories())))),
		ui.CreateElement(CategoryAddForm, CategoryAddFormProps{}),
	)
}

// TestCategoryAddFormRefreshesTheList checks that a new category shows up in
// the list right away. The form saved it but never moved the data revision, so
// the page kept showing the old list until something else repainted it.
func TestCategoryAddFormRefreshesTheList(t *testing.T) {
	app := primaryAccountsGoalsApp(t)
	before := len(app.Categories())

	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(categoryCountHost, struct{}{}))
	f.Stabilize()

	byTestID(f, "input", "").Input("Pet care")
	f.Stabilize()
	byTestID(f, "form", "category-add-form").Submit()
	f.Stabilize()

	if len(app.Categories()) != before+1 {
		t.Fatalf("categories = %d, want %d after adding one", len(app.Categories()), before+1)
	}
	if got, want := byTestID(f, "span", "category-count").Text(), strconv.Itoa(before+1); got != want {
		t.Fatalf("list shows %s categories after adding one, want %s", got, want)
	}
}
