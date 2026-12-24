// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/cardgraph"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func selectWithAriaLabel(f *render.Fixture, label string) *render.QueryNode {
	for _, el := range f.AllByTag("select") {
		if el.Attr("aria-label") == label {
			return el
		}
	}
	return nil
}

func buttonWithAriaLabel(f *render.Fixture, label string) *render.QueryNode {
	for _, el := range f.AllByTag("button") {
		if el.Attr("aria-label") == label {
			return el
		}
	}
	return nil
}

// Saving refuses a name already used by another card (keeping typed text and showing
// an error beside the name), allows saving the card being edited, and deletes the
// chosen card rather than whatever name is typed (#635).
func TestWidgetBuilderSavedCardsRefuseDuplicatesAndDeleteChosen(t *testing.T) {
	app := widgetBuilderHostApp(t)
	if err := app.Store().PutSettings(store.Settings{BaseCurrency: "USD"}); err != nil {
		t.Fatalf("PutSettings: %v", err)
	}
	vbSaveCards(map[string]cardgraph.Graph{
		"Cash":    {Root: "cash-root", Cols: 2, Rows: 1},
		"Savings": {Root: "savings-root", Cols: 3, Rows: 2},
	})

	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(func(struct{}) ui.Node { return VisualBuilder() }, struct{}{}))

	nameInput := func() *render.QueryNode { return inputWithAriaLabel(f, uistate.T("vbld.cardName")) }
	myCards := func() *render.QueryNode { return selectWithAriaLabel(f, uistate.T("vbld.myCards")) }
	saveBtn := func() *render.QueryNode { return byTestID(f, "button", "vb-save") }
	delBtn := func() *render.QueryNode { return buttonWithAriaLabel(f, uistate.T("vbld.deleteTitle")) }
	errSpan := func() *render.QueryNode { return byTestID(f, "span", "vb-name-err") }

	// Attempting to save a new card under an existing card's name (different case) refuses it.
	nameInput().Dispatch("oninput", render.Event{Value: "cash"})
	saveBtn().Click()
	if errSpan() == nil || !strings.Contains(errSpan().Text(), "cash") {
		t.Fatalf("expected inline name error beside input, got %v", errSpan())
	}
	if got := nameInput().Attr("data-cf-value"); got != "cash" {
		t.Errorf("typed name was cleared: got %q, want %q", got, "cash")
	}
	if got := vbLoadCards()["Cash"].Root; got != "cash-root" {
		t.Fatalf("existing card Cash was overwritten: root=%q", got)
	}

	// Choosing Savings loads it; typing Cash and saving is refused.
	myCards().Dispatch("onchange", render.Event{Value: "Savings"})
	if got := nameInput().Attr("data-cf-value"); got != "Savings" {
		t.Fatalf("loading Savings did not populate name: got %q", got)
	}
	nameInput().Dispatch("oninput", render.Event{Value: "Cash"})
	saveBtn().Click()
	if errSpan() == nil || !strings.Contains(errSpan().Text(), "Cash") {
		t.Fatalf("expected inline name error when saving Savings as Cash, got %v", errSpan())
	}
	if got := nameInput().Attr("data-cf-value"); got != "Cash" {
		t.Errorf("typed name was lost: got %q, want Cash", got)
	}
	if got := vbLoadCards()["Cash"].Root; got != "cash-root" {
		t.Fatalf("Cash was replaced by Savings: root=%q", got)
	}

	// Deleting removes the chosen card (Savings), not the typed name (Cash).
	delBtn().Click()
	lib := vbLoadCards()
	if _, ok := lib["Savings"]; ok {
		t.Error("chosen card Savings was not deleted")
	}
	if got := lib["Cash"].Root; got != "cash-root" {
		t.Fatalf("typed card Cash was deleted instead of chosen Savings: lib=%v", lib)
	}

	// Loading Cash and saving under its own name still succeeds.
	myCards().Dispatch("onchange", render.Event{Value: "Cash"})
	saveBtn().Click()
	if errSpan() != nil {
		t.Fatalf("saving the edited card under its own name failed: %q", errSpan().Text())
	}
	if _, ok := vbLoadCards()["Cash"]; !ok {
		t.Fatal("edited card Cash disappeared after saving")
	}
}
