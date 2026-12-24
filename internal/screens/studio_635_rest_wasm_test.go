// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"errors"
	"strings"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/cardgraph"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestWidgetBuilderUndoDragTypingAndSize(t *testing.T) {
	app := widgetBuilderHostApp(t)
	if err := app.Store().PutSettings(store.Settings{BaseCurrency: "USD"}); err != nil {
		t.Fatalf("PutSettings: %v", err)
	}
	initial := cardgraph.Graph{
		Cols: 2,
		Rows: 1,
		Nodes: []cardgraph.Node{
			{ID: "n1", Kind: "kpi", Props: map[string]string{"title": "Start"}},
			{ID: "n2", Kind: "filter", Props: map[string]string{}},
		},
	}
	vbSaveGraph(initial)

	f := render.New(t, render.WithQueuedScheduler())
	defer f.Cleanup()
	f.Render(ui.CreateElement(func(struct{}) ui.Node { return VisualBuilder() }, struct{}{}))

	// 1. Resizing (Cols) is undoable and redoable.
	wider := buttonWithAriaLabel(f, uistate.T("vbld.wider"))
	if wider == nil {
		t.Fatal("wider stepper button not found")
	}
	wider.Click()
	if got := vbLoadGraph().Cols; got != 3 {
		t.Fatalf("after wider Cols = %d, want 3", got)
	}
	byTestID(f, "button", "vb-undo").Click()
	if got := vbLoadGraph().Cols; got != 2 {
		t.Fatalf("after undo resize Cols = %d, want 2", got)
	}
	byTestID(f, "button", "vb-redo").Click()
	if got := vbLoadGraph().Cols; got != 3 {
		t.Fatalf("after redo resize Cols = %d, want 3", got)
	}

	// 2. Drag-to-wire (__wbConnect) and disconnect (__wbDisconnect) are undoable.
	connect := js.Global().Get("__wbConnect")
	if !connect.Truthy() {
		t.Fatal("__wbConnect bridge not registered")
	}
	connect.Invoke("n1", "n2", "in")
	if got := len(vbLoadGraph().Edges); got != 1 {
		t.Fatalf("after drag connect edges = %d, want 1", got)
	}
	byTestID(f, "button", "vb-undo").Click()
	if got := len(vbLoadGraph().Edges); got != 0 {
		t.Fatalf("after undo drag connect edges = %d, want 0", got)
	}
	byTestID(f, "button", "vb-redo").Click()
	if got := len(vbLoadGraph().Edges); got != 1 {
		t.Fatalf("after redo drag connect edges = %d, want 1", got)
	}
	js.Global().Get("__wbDisconnect").Invoke("n2", "in")
	if got := len(vbLoadGraph().Edges); got != 0 {
		t.Fatalf("after disconnect edges = %d, want 0", got)
	}
	byTestID(f, "button", "vb-undo").Click()
	if got := len(vbLoadGraph().Edges); got != 1 {
		t.Fatalf("after undo disconnect edges = %d, want 1", got)
	}

	// 3. Typing multiple letters in one field collapses into a single undo step.
	var nodeEl *render.QueryNode
	for _, el := range f.AllByTag("div") {
		if el.Attr("data-node-id") == "n1" {
			nodeEl = el
			break
		}
	}
	if nodeEl == nil {
		// Fall back to selecting by clicking the rendered node label if data-node-id is absent.
		for _, el := range f.AllByTag("div") {
			if strings.Contains(el.Attr("class"), "wb-node") {
				nodeEl = el
				break
			}
		}
	}
	if nodeEl == nil {
		t.Fatal("canvas node n1 not found")
	}
	nodeEl.Click()

	var varInput *render.QueryNode
	for _, el := range f.AllByTag("input") {
		if el.Attr("placeholder") == uistate.T("vbld.varPH") {
			varInput = el
			break
		}
	}
	if varInput == nil {
		t.Fatal("variable name input not found in inspector")
	}
	for _, s := range []string{"m", "my", "my_v"} {
		varInput.Dispatch("oninput", render.Event{Value: s})
	}
	if got := vbLoadGraph().Nodes[0].Var; got != "my_v" {
		t.Fatalf("after typing Var = %q, want my_v", got)
	}
	byTestID(f, "button", "vb-undo").Click()
	if got := vbLoadGraph().Nodes[0].Var; got != "" {
		t.Fatalf("one undo after typing 3 steps gave Var = %q, want empty string", got)
	}
}

func TestStudioErrorsArePlainAndTranslated(t *testing.T) {
	formulaCases := []struct {
		err  error
		want string
	}{
		{errors.New(`appstate: molecule "x" references itself`), uistate.T("studio.errMolSelfRef", "x")},
		{errors.New(`appstate: molecule "a" would create a reference cycle (a → b → a)`), uistate.T("studio.errMolCycle", "a", "a → b → a")},
		{errors.New(`appstate: "income" is a built-in variable — pick another name`), uistate.T("studio.errMolReserved", "income")},
		{errors.New(`appstate: molecule needs a name and a formula`), uistate.T("studio.errMolNeedBoth")},
		{errors.New(`appstate: molecule name is required`), uistate.T("studio.errMolNameRequired")},
		{errors.New(`appstate: "base" is still used by dep — update or delete those formulas first`), uistate.T("studio.errMolInUse", "base", "dep")},
		{errors.New(`appstate: molecule "bad" has an invalid formula: syntax`), uistate.T("studio.errMolInvalid")},
		{errors.New(`unexpected internal detail`), uistate.T("studio.errSaveGeneric")},
		{kernel.ErrForbidden, uistate.KernelProblem(kernel.ErrForbidden)},
	}
	for _, tc := range formulaCases {
		got := studioFormulaError(tc.err)
		if got != tc.want {
			t.Errorf("studioFormulaError(%q) = %q, want %q", tc.err, got, tc.want)
		}
		if strings.Contains(got, "appstate:") {
			t.Errorf("studioFormulaError(%q) leaked raw prefix: %q", tc.err, got)
		}
	}

	cfCases := []struct {
		err  error
		want string
	}{
		{errors.New(`key "k" is already used by "Other" on account`), uistate.T("cf.errDuplicateKey")},
		{errors.New(`customField: label is required`), uistate.T("cf.errInvalid")},
		{errors.New(`sql failure`), uistate.T("studio.errSaveGeneric")},
		{kernel.ErrForbidden, uistate.KernelProblem(kernel.ErrForbidden)},
	}
	for _, tc := range cfCases {
		if got := customFieldError(tc.err); got != tc.want {
			t.Errorf("customFieldError(%q) = %q, want %q", tc.err, got, tc.want)
		}
	}

	for _, tc := range []struct {
		err  error
		want string
	}{
		{errors.New("scalar required"), uistate.T("studio.errScalar")},
		{errors.New("pipeline missing"), uistate.T("studio.errPipeline")},
		{errors.New("block empty"), uistate.T("studio.errBlock")},
		{errors.New("other"), uistate.T("studio.errIncomplete")},
	} {
		if got := studioFriendlyError(tc.err); got != tc.want {
			t.Errorf("studioFriendlyError(%q) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
