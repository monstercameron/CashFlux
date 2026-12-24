// SPDX-License-Identifier: MIT

//go:build js && wasm

// Shared category picker (C499). Inline "quick-add a category" was copy-pasted
// into four forms — transaction edit, budget add, the Smart+ modal and the chat
// agent — and every one of them built domain.Category{ID, Name, Kind} with NO
// ParentID, so every category ever created inline was top level. This is the one
// implementation, and it can create a child.
package screens

import (
	"sort"
	"strings"

	uiw "github.com/monstercameron/CashFlux/internal/ui"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// The option TEXT must carry the parent whenever a bare leaf would be ambiguous:
// a CLOSED select shows only the option, and "Gas" says nothing once Auto and
// Utilities both have one — the same collision C489 fixes in the AI contract.
//
// C619 kept that requirement and moved it to catname.Label, which applies it
// app-wide and with ONE separator; this file's private " › " was the second
// convention that made Review and the ledger disagree.

// catOption is one row of the category list: a real category with its display
// path and depth.
type catOption struct {
	ID    string
	Path  string
	Depth int
	Kind  domain.CategoryKind
}

// categoryOptions flattens the tree into display order (parent before children),
// filtered to kind. Sorted deterministically by categorytree.Flatten.
func categoryOptions(cats []domain.Category, kind domain.CategoryKind) []catOption {
	// C619: one naming rule for the whole app. This used to qualify EVERY nested
	// category ("Transportation › Gas") while the ledger showed the bare leaf
	// ("Gas"), so the same category read as two different things depending on the
	// screen — and with a different separator than catname.Path used elsewhere.
	// catname.Label qualifies only when the leaf name is genuinely ambiguous, so
	// the label now depends on the DATA rather than on which surface is asking.
	out := make([]catOption, 0, len(cats))
	for _, f := range categorytree.Flatten(cats) {
		if f.Category.Kind != kind {
			continue
		}
		out = append(out, catOption{
			ID: f.Category.ID, Path: catname.Label(cats, f.Category),
			Depth: f.Depth, Kind: f.Category.Kind,
		})
	}
	return out
}

// catSelectNew is the signal a row sends to open the picker. It is NOT an option
// inside the select: a <select> is a controlled input the browser also mutates,
// so a sentinel option could be committed as the element's live value and left
// displayed as though it were a category. The escape hatch is a separate button,
// which cannot be selected by accident.
const catSelectNew = "__new__"

// categorySelectNodes renders the <option> set for an inline category select:
// every category as a full path, then the create escape hatch. Used by the bulk
// rows, where switching a category must not cost a trip through a modal.
func categorySelectNodes(cats []domain.Category, kind domain.CategoryKind, selected string) []any {
	out := []any{Option(Value(""), SelectedIf(selected == ""), uistate.T("review.choose"))}
	for _, o := range categoryOptions(cats, kind) {
		out = append(out, Option(Value(o.ID), SelectedIf(selected == o.ID), o.Path))
	}
	return out
}

// CreateCategory makes a category, optionally nested under an existing parent,
// and returns its id. Kind is inherited from the parent when there is one, so a
// child can never contradict its parent (the tree validation would reject it).
// Errors are surfaced as a notice and reported by ok=false.
func CreateCategory(app *appstate.App, name, parentID string, kind domain.CategoryKind) (string, bool) {
	name = strings.TrimSpace(name)
	if app == nil || name == "" {
		return "", false
	}
	if parentID != "" {
		for _, p := range app.Categories() {
			if p.ID == parentID {
				kind = p.Kind
				break
			}
		}
	}
	c := domain.Category{ID: id.New(), Name: name, Kind: kind, ParentID: parentID}
	if err := app.PutCategory(c); err != nil {
		uistate.PostNotice(err.Error(), true)
		return "", false
	}
	uistate.RequestPersist()
	uistate.BumpDataRevision()
	uistate.PostNotice(uistate.T("categories.addedToast", name), false)
	return c.ID, true
}

// CategoryPickerProps drives the shared picker overlay.
type CategoryPickerProps struct {
	// Kind filters the list and is the kind a newly created top-level category
	// gets — inferred by the caller from the transaction's sign.
	Kind domain.CategoryKind
	// Selected is the currently chosen category id, if any.
	Selected string
	// InitialQuery pre-fills the search field when the picker mounts.
	InitialQuery string
	// ContextSummary optionally shows the transaction being categorized above
	// the search and create controls so users keep context while picking.
	ContextSummary string
	// OnPick receives the chosen (or newly created) category id.
	OnPick func(categoryID string)
	// Target is where the picker portals. It is the page body unless a test supplies its root.
	Target ui.PortalTarget
	// OnClose dismisses the picker without choosing.
	OnClose func()
}

// categoryPickerPortal is where the picker's panel portals when its caller gives no target. It is
// the page body in the app. A test swaps in its fixture root so the panel is visible to it.
var categoryPickerPortal = ui.PortalTarget{Selector: "body"}

// CategoryPicker is a search-and-create overlay over the category tree. It is
// mounted by whichever surface needs it and dismissed via OnClose.
func CategoryPicker(props CategoryPickerProps) ui.Node {
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	return ui.CreateElement(categoryPickerComponent, categoryPickerComponentProps{Props: props, App: app})
}

type categoryPickerComponentProps struct {
	Props CategoryPickerProps
	App   *appstate.App
}

func categoryPickerComponent(componentProps categoryPickerComponentProps) ui.Node {
	props := componentProps.Props
	target := props.Target
	if target.Selector == "" && target.Node == nil {
		target = categoryPickerPortal
	}
	app := componentProps.App
	defer txnPerfStart("category-picker")()
	_ = uistate.UseDataRevision().Get()

	query := ui.UseState(props.InitialQuery)
	parentID := ui.UseState("")
	creditSpending := ui.UseState(false)
	activeKind := props.Kind
	if props.Kind == domain.KindIncome && creditSpending.Get() {
		activeKind = domain.KindExpense
	}

	onQuery := ui.UseEvent(func(v string) { query.Set(v) })
	onParent := ui.UseEvent(func(e ui.Event) { parentID.Set(e.GetValue()) })
	onToggleRefund := ui.UseEvent(Prevent(func() {
		creditSpending.Set(!creditSpending.Get())
		parentID.Set("")
	}))
	// doCreate is a plain closure so both the button and the Enter key run it
	// without Enter submitting any enclosing form.
	doCreate := func() {
		if newID, ok := CreateCategory(app, query.Get(), parentID.Get(), activeKind); ok {
			if props.OnPick != nil {
				props.OnPick(newID)
			}
			query.Set("")
			parentID.Set("")
		}
	}
	create := ui.UseEvent(Prevent(func() { doCreate() }))
	onKey := ui.UseEvent(func(e ui.KeyboardEvent) {
		switch e.GetKey() {
		case "Enter":
			e.PreventDefault()
			doCreate()
		case "Escape":
			e.PreventDefault()
			if props.OnClose != nil {
				props.OnClose()
			}
		}
	})

	q := strings.ToLower(strings.TrimSpace(query.Get()))
	all := categoryOptions(app.Categories(), activeKind)
	matches := make([]catOption, 0, len(all))
	for _, o := range all {
		if q == "" || strings.Contains(strings.ToLower(o.Path), q) {
			matches = append(matches, o)
		}
	}

	// Parent choices for the create block: top-level categories of this kind, so
	// the tree stays two deep and legible.
	parents := make([]domain.Category, 0)
	for _, c := range app.Categories() {
		if c.ParentID == "" && c.Kind == activeKind {
			parents = append(parents, c)
		}
	}
	// C544: catname.Less, not a raw byte compare — a byte compare is
	// case-sensitive ("Zoo" before "apple") and non-natural ("Item 10" before
	// "Item 9"), so this select disagreed with every other category list.
	sort.SliceStable(parents, func(i, j int) bool { return catname.Less(parents[i].Name, parents[j].Name) })
	parentOpts := []any{css.Class("field"), Attr("data-testid", "catpick-parent"),
		Attr("aria-label", uistate.T("catpick.parentLabel")), OnChange(onParent),
		Option(Value(""), SelectedIf(parentID.Get() == ""), uistate.T("catpick.topLevel"))}
	for _, p := range parents {
		parentOpts = append(parentOpts, Option(Value(p.ID), SelectedIf(parentID.Get() == p.ID),
			uistate.T("catpick.inside", p.Name)))
	}

	typed := strings.TrimSpace(query.Get())
	dismiss := func() {
		if props.OnClose != nil {
			props.OnClose()
		}
	}
	createLabel := uistate.T("catpick.create")
	if strings.TrimSpace(props.ContextSummary) != "" {
		createLabel = "Create & assign"
	}
	// The picker is a standard flip panel over the page, so it sits above the form it was opened
	// from, with a title, a scrolling list and a pinned footer like the other editors.
	return uiw.PortalFlipPanel(uiw.FlipPanelProps{
		Title: uistate.T("catpick.title"), Width: uiw.FlipSmallW, Height: uiw.FlipMediumH,
		NoFooter: true, FlushBody: true, OnClose: dismiss,
		Back: Div(css.Class("modal-scroll"), Attr("data-testid", "catpick"),
			If(strings.TrimSpace(props.ContextSummary) != "",
				Div(css.Class("tx-ed-note"), Attr("data-testid", "catpick-context"),
					Style(map[string]string{
						"padding":       "var(--space-2) var(--space-3)",
						"margin":        "var(--space-3) var(--space-3) 0",
						"border-radius": "var(--radius-sm)",
						"background":    "var(--bg-subtle, rgba(255,255,255,0.04))",
						"border":        "1px solid var(--border, rgba(255,255,255,0.08))",
						"font-size":     "var(--font-size-xs)",
						"line-height":   "1.4",
					}),
					Span(css.Class("k-label"), Style(map[string]string{"display": "block", "font-size": "var(--font-size-xs)", "opacity": "0.75"}), uistate.T("catpick.contextLabel")),
					Strong(Style(map[string]string{"display": "block", "font-weight": "var(--font-weight-semibold)"}), strings.TrimSpace(props.ContextSummary)),
				)),
			If(props.Kind == domain.KindIncome,
				Div(Style(map[string]string{"padding": "var(--space-2) var(--space-3) 0", "display": "flex", "flex-direction": "column", "gap": "var(--space-1)"}),
					Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "catpick-toggle-refund"), OnClick(onToggleRefund),
						IfElse(creditSpending.Get(), Text(uistate.T("catpick.showIncome")), Text(uistate.T("catpick.creditSpending")))),
					If(creditSpending.Get(), Span(css.Class("t-caption"), Style(map[string]string{"font-size": "var(--font-size-xs)", "opacity": "0.8"}),
						uistate.T("catpick.creditSpendingHint"))),
				)),
			Div(css.Class("catpick-search"),
				Input(css.Class("field"), Type("text"), Attr("data-testid", "catpick-search"),
					Attr("aria-label", uistate.T("catpick.searchPlaceholder")),
					Attr("placeholder", uistate.T("catpick.searchPlaceholder")), OnInput(onQuery), OnKeyDown(onKey), uiw.FieldValue(query.Get())),
			),
			Div(css.Class("catpick-list"),
				If(len(matches) == 0, P(css.Class("catpick-empty"), uistate.T("catpick.noMatch", typed))),
				MapKeyed(matches, func(o catOption) any { return o.ID }, func(o catOption) ui.Node {
					// Own component: its OnClick hook must never be registered
					// inside a variable-length loop (the framework's top gotcha).
					return ui.CreateElement(catPickRow, catPickRowProps{
						ID: o.ID, Path: o.Path, Depth: o.Depth,
						Selected: o.ID == props.Selected, OnPick: props.OnPick,
					})
				}),
			),
			If(typed != "",
				Div(css.Class("catpick-make"), Attr("data-testid", "catpick-make"),
					Div(css.Class("catpick-make-t"), uistate.T("catpick.makeTitle", typed)),
					Div(css.Class("catpick-make-row"),
						Select(parentOpts...),
						Button(css.Class("btn btn-primary btn-sm"), Type("button"),
							Attr("data-testid", "catpick-create"), OnClick(create),
							createLabel),
					),
				)),
			Div(css.Class("modal-foot"),
				Button(css.Class("btn"), Type("button"), Attr("data-testid", "catpick-close"),
					OnClick(dismiss), uistate.T("catpick.close")),
			),
		),
	}, "catpick-surface", target)
}

// catPickRowProps drives one selectable category row.
type catPickRowProps struct {
	ID       string
	Path     string
	Depth    int
	Selected bool
	OnPick   func(string)
}

// catPickRow is one row of the picker list, its own component so the click
// handler is registered at a stable hook position.
func catPickRow(props catPickRowProps) ui.Node {
	pick := ui.UseEvent(func() {
		if props.OnPick != nil {
			props.OnPick(props.ID)
		}
	})
	cls := "catpick-opt"
	if props.Depth > 0 {
		cls += " is-child"
	}
	if props.Selected {
		cls += " is-sel"
	}
	return Button(css.Class(cls), Type("button"), Attr("data-testid", "catpick-opt-"+props.ID),
		OnClick(pick), props.Path)
}
