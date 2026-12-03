// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// ---------------------------------------------------------------------------
// Card
// ---------------------------------------------------------------------------

// CardProps configures a titled section card.
type CardProps struct {
	// Title is optional. When non-empty a styled <h2 class="card-title"> is rendered.
	Title string
	// HeaderAction is an optional node placed to the right of the title row
	// (e.g. an IconButton for a section-level action). Ignored when Title is empty.
	HeaderAction uic.Node
	// TestID, when non-empty, is rendered as data-testid on the section root so a
	// hand-rolled Section(.card) carrying a test id can be ported without losing it.
	TestID string
	// Attrs holds any extra attributes/nodes to place on the section root (e.g. an
	// aria-label or a second data-* attribute) — appended right after the class.
	// NOTE: do NOT pass a css.Class() here for extra classes — a second class prop
	// overrides the first. Use ClassParts instead, which merges into one css.Class.
	Attrs []any
	// ClassParts are extra class names/rules merged into the SINGLE root css.Class
	// next to "card" (e.g. "card-alert", tw.Mb3) so they compose instead of override.
	ClassParts []any
	// Header, when non-nil, is rendered as the card's header verbatim INSTEAD of the
	// auto-generated H2/.card-head. Use it to port a bespoke header unchanged — an
	// H3 title, a flex header div, a .budget-head/.card-head with custom controls —
	// so the DOM stays byte-identical. Title/HeaderAction are ignored when set.
	Header uic.Node
	// Body is the card's content area.
	Body uic.Node
}

// Card renders a titled section card (.card + optional .card-title + body).
// It matches the Section(ClassStr("card"), H2(ClassStr("card-title"), …), …) pattern
// repeated across screens so callers need only supply title and body.
func Card(props CardProps) uic.Node {
	classParts := append([]any{"card"}, props.ClassParts...)
	args := []any{css.Class(classParts...)}
	if props.TestID != "" {
		args = append(args, Attr("data-testid", props.TestID))
	}
	if len(props.Attrs) > 0 {
		args = append(args, props.Attrs...)
	}
	if props.Header != nil {
		args = append(args, props.Header)
	} else if props.Title != "" {
		if props.HeaderAction != nil {
			// .card-head is the existing flex header class (title left, actions right)
			// used across screens; match it so a hand-rolled header ports unchanged.
			args = append(args, Div(css.Class("card-head"),
				H2(css.Class("card-title"), props.Title),
				props.HeaderAction,
			))
		} else {
			args = append(args, H2(css.Class("card-title"), props.Title))
		}
	}
	if props.Body != nil {
		args = append(args, props.Body)
	}
	return Section(args...)
}

// ---------------------------------------------------------------------------
// FormField
// ---------------------------------------------------------------------------

// FormField renders a labeled field — a visible caption above the control.
// The <label> element associates the caption with the control for a11y.
func FormField(label string, control uic.Node) uic.Node {
	return Label(css.Class("labeled-field"),
		Span(css.Class("t-caption", tw.TextDim), label),
		control,
	)
}

// FormFieldTight renders a compact stacked labeled field (.labeled-field.labeled-field-tight),
// used across forms and dialogs where a persistent caption sits tightly over its control.
func FormFieldTight(label string, control uic.Node) uic.Node {
	return Label(css.Class("labeled-field", "labeled-field-tight"),
		Span(css.Class("t-caption", tw.TextDim), label),
		control,
	)
}

// FormGroup renders a fieldset+legend wrapper for a group of controls (checkboxes,
// radios) so assistive tech names the group without hijacking the first control.
func FormGroup(label string, control uic.Node) uic.Node {
	return Fieldset(css.Class("labeled-field", "labeled-group"),
		Legend(css.Class("t-caption", tw.TextDim), label),
		control,
	)
}

// Divider renders a thin top-border section divider (a styled <hr>). Use this
// instead of hand-writing the <hr>: the border utilities MUST be wrapped in
// css.Class — passing tw.* css.Rule values as direct Hr children dumps them into
// the DOM as literal text ("{[{border-top-width 1px}] { []} []}…"), a footgun
// that bit the settings + appearance panels twice. Centralizing it here means the
// correct form is the only form callers can reach.
func Divider() uic.Node {
	return Hr(css.Class(tw.BorderT, tw.BorderLine),
		Style(map[string]string{"border-bottom": "none", "margin": "var(--space-4) 0 0"}))
}

// ---------------------------------------------------------------------------
// IconButton
// ---------------------------------------------------------------------------

// IconButtonProps configures an icon-only button.
type IconButtonProps struct {
	// Icon is the glyph to render inside the button.
	Icon icon.Name
	// Label is the accessible name (aria-label + title). Required — icon-only
	// buttons must always have an explicit label (WCAG 4.1.2).
	Label string
	// OnClick is the click handler. May be nil (button renders but does nothing).
	OnClick func()
	// Class is extra CSS classes to append to the base class string.
	Class string
	// Danger styles the button as a destructive action (.btn-del).
	Danger bool
	// TestID is an optional data-testid attribute for e2e selectors.
	TestID string
}

// IconButton renders an accessible icon-only button by delegating to ActionButton.
// Safe inside variable-length loops because ActionButton owns its click hook.
func IconButton(props IconButtonProps) uic.Node {
	cls := props.Class
	if props.Danger {
		if cls != "" {
			cls = "btn-del " + cls
		} else {
			cls = "btn-del"
		}
	}
	return ActionButton(ActionButtonProps{
		Icon:      props.Icon,
		AriaLabel: props.Label,
		Title:     props.Label,
		Class:     cls,
		TestID:    props.TestID,
		OnClick:   props.OnClick,
	})
}

// ---------------------------------------------------------------------------
// EntityRow
// ---------------------------------------------------------------------------

// EntityRowProps configures a generic list row.
type EntityRowProps struct {
	// Leading is an optional node placed before the text block (e.g. avatar, color swatch).
	Leading uic.Node
	// Title is the primary row descriptor (.row-desc).
	Title string
	// Meta are secondary descriptor lines (.row-meta). Each entry is rendered as a
	// separate span so callers can pass formatted strings or node-like strings.
	Meta []string
	// Value is an optional trailing node placed between the text block and Actions, such as a
	// balance or an amount. A nil Value renders nothing. It is wrapped in .row-value, which keeps
	// it from shrinking and sets tabular numerals.
	Value uic.Node
	// Badges, when set, sit on the same line as the Meta lines, after them, so the metadata and
	// the badges read as one horizontal line. Nil keeps the Meta lines on their own lines.
	Badges uic.Node
	// Actions are pre-built interactive nodes placed in the trailing slot.
	// Because they are already-constructed nodes (not callbacks), EntityRow itself
	// registers no per-row hooks and is safe to call inside a MapKeyed loop.
	// Per-row interactive elements (IconButton, etc.) must be built as their own
	// components by the caller before being passed here.
	Actions []uic.Node
	// TestID is the data-testid of the row root. Empty adds none.
	TestID string
	// Attrs are extra attributes or classes added to the row root, such as an id or a data
	// attribute. They are appended after the row's own class.
	Attrs []any
}

// EntityRow renders a generic list row (.row) with a leading slot, a .row-main
// text block (.row-desc + .row-meta lines), an optional trailing value slot, and a trailing
// actions slot.
// EntityRow owns no click hooks itself — all interactivity is passed as pre-built
// action nodes — so it is safe to call directly inside a variable-length loop.
func EntityRow(props EntityRowProps) uic.Node {
	mainArgs := []any{css.Class("row-main")}
	mainArgs = append(mainArgs, Span(css.Class("row-desc"), props.Title))
	if props.Badges != nil {
		metaArgs := []any{css.Class("row-meta-line")}
		for _, m := range props.Meta {
			metaArgs = append(metaArgs, Span(css.Class("row-meta"), m))
		}
		metaArgs = append(metaArgs, props.Badges)
		mainArgs = append(mainArgs, Div(metaArgs...))
	} else {
		for _, m := range props.Meta {
			mainArgs = append(mainArgs, Span(css.Class("row-meta"), m))
		}
	}

	rowArgs := []any{css.Class("row")}
	if props.TestID != "" {
		rowArgs = append(rowArgs, Attr("data-testid", props.TestID))
	}
	rowArgs = append(rowArgs, props.Attrs...)
	if props.Leading != nil {
		rowArgs = append(rowArgs, props.Leading)
	}
	rowArgs = append(rowArgs, Div(mainArgs...))
	if props.Value != nil {
		rowArgs = append(rowArgs, Div(css.Class("row-value"), props.Value))
	}
	for _, a := range props.Actions {
		rowArgs = append(rowArgs, a)
	}
	return Div(rowArgs...)
}

// ---------------------------------------------------------------------------
// DeleteButton
// ---------------------------------------------------------------------------

// DeleteButtonProps configures a DeleteButton.
type DeleteButtonProps struct {
	// AriaLabel is the accessible name of the button (required — WCAG 4.1.2).
	// Example: "Delete transaction".
	AriaLabel string
	// Title is the tooltip text shown on hover. Defaults to AriaLabel when empty.
	Title string
	// OnClick is the click handler. May be nil (button renders but does nothing).
	OnClick func()
	// TestID is an optional data-testid attribute for e2e selectors.
	TestID string
}

// DeleteButton renders a destructive icon-only button (.btn-del + Close/Trash icon).
// It consolidates the 18× hand-rolled `.btn-del` + `icon.Close` + `aria-label` pattern
// DeleteButton renders the compact icon-delete button by delegating to ActionButton.
func DeleteButton(props DeleteButtonProps) uic.Node {
	title := props.Title
	if title == "" {
		title = props.AriaLabel
	}
	return ActionButton(ActionButtonProps{
		Kind:      ActionDelete,
		Icon:      icon.Close,
		AriaLabel: props.AriaLabel,
		Title:     title,
		TestID:    props.TestID,
		OnClick:   props.OnClick,
	})
}

// ---------------------------------------------------------------------------
// ExportButton
// ---------------------------------------------------------------------------

// ExportButtonProps configures an ExportButton.
type ExportButtonProps struct {
	// Label is the visible button text.
	Label string
	// Title is the tooltip / aria-label. Defaults to Label when empty.
	Title string
	// OnClick is called when the button is clicked.
	OnClick func()
	// TestID is an optional data-testid attribute for e2e selectors.
	TestID string
}

// ExportButton renders a labeled export/download button by delegating to ActionButton.
func ExportButton(props ExportButtonProps) uic.Node {
	title := props.Title
	if title == "" {
		title = props.Label
	}
	return ActionButton(ActionButtonProps{
		Label:   props.Label,
		Icon:    icon.FileText,
		Title:   title,
		Class:   string(css.New(tw.InlineFlex, tw.ItemsCenter, tw.Gap15)),
		TestID:  props.TestID,
		OnClick: props.OnClick,
	})
}

// ---------------------------------------------------------------------------
// EntityListSection
// ---------------------------------------------------------------------------

// EntityListSectionProps configures an EntityListSection.
type EntityListSectionProps struct {
	// Title is the section heading (.card-title). Required.
	Title string
	// HeaderAction is an optional node placed to the right of the title (e.g. add button).
	HeaderAction uic.Node
	// Header, when non-nil, replaces the auto title header verbatim (H3 titles, flex
	// headers, .budget-head/.card-head with custom controls) for a byte-identical port.
	Header uic.Node
	// ClassParts are extra class names/rules merged into the single root css.Class.
	ClassParts []any
	// TestID, when non-empty, lands as data-testid on the section root (preserves a
	// hand-rolled card's test id during a port).
	TestID string
	// Attrs holds extra attributes/nodes for the section root (e.g. aria-label).
	Attrs []any
	// Empty is rendered when Body is nil and EmptyState is non-nil. If both Body
	// and EmptyState are nil, nothing is rendered inside the card body area.
	EmptyState uic.Node
	// Rows, when non-nil, is wrapped in the canonical Div(.rows) list container by
	// the primitive — so screens stop hand-writing the `Div(css.Class("rows"), …)`
	// scaffold. Takes precedence over Body. Renders byte-identically to the
	// hand-rolled list div.
	Rows []uic.Node
	// Body is the list content when you need full control (non-list bodies, or a
	// pre-built Div(.rows)). Used when Rows is nil. EmptyState is ignored when set.
	Body uic.Node
	// CountLabel, when non-empty, is announced through a visually-hidden polite
	// live region inside the card so screen-reader users hear the row count change
	// on filter/add/delete — bringing every list to parity with Transactions (§6.9).
	CountLabel string
}

// EntityListSection renders the canonical Card + title + (empty-state OR rows body)
// scaffold that appears on every CRUD screen. It absorbs the
// Section(.card) > H2(.card-title) + optional Div(.card-head) + (empty | Div(.rows))
// pattern so screens only supply title, header action, and list body.
func EntityListSection(props EntityListSectionProps) uic.Node {
	var content uic.Node
	switch {
	case props.Rows != nil:
		args := []any{css.Class("rows")}
		for _, r := range props.Rows {
			args = append(args, r)
		}
		content = Div(args...)
	case props.Body != nil:
		content = props.Body
	case props.EmptyState != nil:
		content = props.EmptyState
	}
	if props.CountLabel != "" {
		region := Div(css.Class(tw.SrOnly), Attr("role", "status"), Attr("aria-live", "polite"), Attr("aria-atomic", "true"), props.CountLabel)
		if content != nil {
			content = Fragment(region, content)
		} else {
			content = region
		}
	}
	return Card(CardProps{
		Title:        props.Title,
		HeaderAction: props.HeaderAction,
		Header:       props.Header,
		TestID:       props.TestID,
		Attrs:        props.Attrs,
		ClassParts:   props.ClassParts,
		Body:         content,
	})
}

// ---------------------------------------------------------------------------
// StatGrid
// ---------------------------------------------------------------------------

// Stat is a single figure in a stat grid: a label, a formatted value, an
// optional tone class (e.g. "pos", "neg", "dim") applied to the value element,
// and an optional muted subtitle line.
type Stat struct {
	Label  string
	Value  string
	Sub    string
	Tone   string
	Class  string
	TestID string
}

// StatTileProps configures a single headline KPI / metric tile.
// One prop-driven tile covers report chips, recap stats, debt/budget/goal
// summary cards, and StatGrid items without per-screen duplication.
type StatTileProps struct {
	Label      string
	Value      string
	Sub        string
	Tone       string    // optional value tone class ("pos", "neg", "dim", "up", "down", etc.)
	Class      string    // optional root class (defaults to "stat")
	LabelClass string    // optional label class (defaults to "stat-label")
	ValueClass string    // optional value class (defaults to "stat-value")
	TestID     string    // optional data-testid on root
	Extra      []uic.Node // optional trailing nodes (e.g. delta pills, sparklines)
}

// StatTile renders a single metric tile with label, formatted figure, optional
// subtitle, and optional trailing nodes. Display-only (no hooks).
func StatTile(props StatTileProps) uic.Node {
	rootCls := props.Class
	if rootCls == "" {
		rootCls = "stat"
	}
	labelCls := props.LabelClass
	if labelCls == "" {
		labelCls = "stat-label"
	}
	valueCls := props.ValueClass
	if valueCls == "" {
		valueCls = "stat-value"
	}
	if props.Tone != "" {
		valueCls += " " + props.Tone
	}
	args := []any{ClassStr(rootCls)}
	if props.TestID != "" {
		args = append(args, Attr("data-testid", props.TestID))
	}
	args = append(args,
		Div(ClassStr(labelCls), props.Label),
		Div(ClassStr(valueCls), props.Value),
	)
	if props.Sub != "" {
		args = append(args, Div(css.Class("stat-sub", tw.TextDim), props.Sub))
	}
	for _, e := range props.Extra {
		if e != nil {
			args = append(args, e)
		}
	}
	return Div(args...)
}

// StatGrid renders a .stat-grid of figures, delegating each item to StatTile.
func StatGrid(stats []Stat) uic.Node {
	children := make([]any, 0, len(stats))
	for _, s := range stats {
		children = append(children, StatTile(StatTileProps{
			Label:  s.Label,
			Value:  s.Value,
			Sub:    s.Sub,
			Tone:   s.Tone,
			Class:  s.Class,
			TestID: s.TestID,
		}))
	}
	return Div(append([]any{css.Class("stat-grid")}, children...)...)
}
