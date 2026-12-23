// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strconv"

	"github.com/monstercameron/CashFlux/internal/icon"
	rulekernel "github.com/monstercameron/CashFlux/internal/kernel/rules"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type ruleRowProps struct {
	Rule rulekernel.Row
	// Precedence is the rule's place, from 1.
	Precedence int
	// MaxMatchCount is what the heaviest rule decides; it is the full length of the bar.
	MaxMatchCount  int
	ShowMatchCount bool // there are transactions to count
	OnDragStart    func()
	OnDrop         func()
	// OnApply uses the rule on saved transactions and OnUndo takes the last time back (WF7).
	OnApply func(rulekernel.Since)
	OnUndo  func()
	// UndoableCount is how many transactions the last time changed, 0 without one.
	UndoableCount int
	// Matches returns the newest transactions the rule decided and how many there are. It is asked
	// only once the row is open.
	Matches func(ruleID string, limit int) ([]ruleMatchLine, int)
}

// ruleMatchLine is one transaction a rule decided.
type ruleMatchLine struct {
	Date, Desc, Amount string
}

// RuleRow is one rule: what it fits, what it does, and how much it decides.
func RuleRow(props ruleRowProps) ui.Node {
	r := props.Rule
	open := ui.UseState(false)
	toggle := ui.UseEvent(Prevent(func() { open.Set(!open.Get()) }))
	edit := ui.UseEvent(Prevent(func() { uistate.SetRuleEdit(r.ID) }))
	undo := ui.UseEvent(Prevent(func() { props.OnUndo() }))
	return Fragment(
		Div(css.Class("row"), Attr("draggable", "true"),
			OnDragStart(func() { props.OnDragStart() }),
			OnDragOver(Prevent(func() {})), // allow the drop
			OnDrop(Prevent(func() { props.OnDrop() })),
			Span(css.Class("rule-grip"), Attr("aria-hidden", "true"), Title(uistate.T("rules.dragTitle")), uiw.Icon(icon.MoreH, css.Class(tw.W4, tw.H4))),
			Span(css.Class("rule-prec", tw.TextFaint),
				Attr("aria-hidden", "true"), Attr("data-testid", "rule-prec-"+r.ID), strconv.Itoa(props.Precedence)),
			Div(css.Class("row-main"),
				Span(css.Class("row-desc"), Span(css.Class("rule-match"), ruleIdentity(r.Text, r.Limits))),
				Span(css.Class("row-meta"), ruleDoes(r.Does)),
				If(r.Trouble != nil, Span(css.Class("row-meta", tw.TextWarn), ruleTrouble(r.Trouble))),
				If(props.ShowMatchCount && r.Decided > 0, uiw.ProgressBar(uiw.ProgressBarProps{
					Percent: r.Decided * 100 / max(props.MaxMatchCount, 1), Tone: "bg-accent", Class: "share-bar share-bar-thin"})),
			),
			ruleFigure(props, open.Get(), toggle),
			Button(css.Class("btn", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"), Title(uistate.T("rules.editTitle")), OnClick(edit),
				uiw.Icon(icon.Pencil, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("action.edit"))),
			ui.CreateElement(ruleMenu, props),
		),
		If(open.Get(), ruleMatchList(props, open.Get())),
		// The way back stands on the rule that made the change, where the person is looking (WF7).
		If(props.UndoableCount > 0, P(css.Class("t-caption"), Attr("data-testid", "rule-undo-"+r.ID),
			uistate.T("rules.undoOffer", plural(props.UndoableCount, "transaction")),
			Text(" "),
			Button(css.Class("btn", "btn-quiet"), Type("button"),
				Attr("data-testid", "rule-undo-btn-"+r.ID), OnClick(undo), uistate.T("rules.undoApply")))),
	)
}

// ruleFigure is how many transactions the rule decides something about, and opens their list.
func ruleFigure(props ruleRowProps, open bool, toggle ui.Handler) ui.Node {
	if !props.ShowMatchCount {
		return Fragment()
	}
	inner := Fragment(
		Span(css.Class("rule-figure-n"), plural(props.Rule.Decided, "transaction")),
		Span(css.Class("rule-figure-sub"), uistate.T("rules.caughtSub")),
	)
	if props.Rule.Decided == 0 {
		return Div(css.Class("rule-figure"), inner)
	}
	return Button(css.Class("rule-figure"), Type("button"),
		Attr("data-testid", "rule-matches-btn-"+props.Rule.ID),
		Attr("aria-expanded", ariaBool(open)),
		Title(uistate.T("rules.matchesTitle")), OnClick(toggle),
		Style(map[string]string{"cursor": "pointer", "background": "none", "border": "none", "text-align": "inherit"}),
		inner)
}

func ruleMatchList(props ruleRowProps, open bool) ui.Node {
	if !open {
		return Fragment()
	}
	const sample = 8
	lines, total := props.Matches(props.Rule.ID, sample)
	kids := []any{css.Class("rule-matches"), Attr("data-testid", "rule-matches-list-"+props.Rule.ID),
		Style(map[string]string{"margin": "0 0 var(--space-2) var(--space-6)", "display": "grid", "gap": "var(--space-1)"})}
	for _, l := range lines {
		kids = append(kids, Div(css.Class("t-caption"),
			Style(map[string]string{"display": "flex", "gap": "var(--space-4)"}),
			Span(css.Class(tw.TextDim), l.Date),
			Span(Style(map[string]string{"flex": "1 1 auto", "min-width": "0", "overflow": "hidden", "text-overflow": "ellipsis", "white-space": "nowrap"}), l.Desc),
			Span(l.Amount)))
	}
	if more := total - len(lines); more > 0 {
		kids = append(kids, Div(css.Class("t-caption", tw.TextDim), uistate.T("rules.matchesMore", more)))
	}
	return Div(kids...)
}

// ruleMenu holds what is done with a rule now and then. Its moves are the way to order rules
// without a mouse.
func ruleMenu(props ruleRowProps) ui.Node {
	r := props.Rule
	item := func(name, label string, do func()) ui.Node {
		return Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
			Attr("data-testid", "rule-"+name+"-"+r.ID), OnClick(ui.UseEvent(Prevent(do))), uistate.T(label))
	}
	return uiw.KebabMenu(uiw.KebabMenuProps{
		ID:           "rule-menu-" + r.ID,
		AriaLabel:    uistate.T("rules.menuAria"),
		ToggleTestID: "rule-menu-btn-" + r.ID,
		Items: []ui.Node{
			item("moveup", "rules.moveUp", func() { moveRule(r.ID, r.Up) }),
			item("movedown", "rules.moveDown", func() { moveRule(r.ID, r.Down) }),
			item("apply-all", "rules.applyAllHistory", func() { props.OnApply(rulekernel.Always) }),
			item("apply-year", "rules.applyThisYear", func() { props.OnApply(rulekernel.ThisYear) }),
			item("delete", "rules.deleteTitle", func() { removeRule(r.ID) }),
		},
	})
}
