// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// allocTile wraps a tile body in the shared Widget chrome + the full-width bento column.
func allocTile(id string, body ui.Node) ui.Node {
	return uiw.Widget(uiw.WidgetProps{
		ID: id, Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
}

// allocSection wraps a tile body with a serif section title + optional action, reusing the
// debt-section chrome so /allocate matches /debt and /investments.
func allocSection(id, title string, action, body ui.Node) ui.Node {
	args := []any{css.Class("debt-section")}
	if id != "" {
		args = append(args, Attr("id", id))
	}
	if title != "" {
		args = append(args, Div(css.Class("debt-section-head"),
			H2(css.Class("debt-section-title"), title),
			If(action != nil, action),
		))
	}
	args = append(args, body)
	return Div(args...)
}

// allocStatChip renders one headline figure (reuses the debt-stat chrome).
func allocStatChip(label, value, valueCls string) ui.Node {
	return uiw.StatTile(uiw.StatTileProps{
		Label:      label,
		Value:      value,
		Class:      "debt-stat",
		LabelClass: "debt-stat-label " + tw.Fold(tw.TextDim),
		ValueClass: "debt-stat-value " + tw.Fold(tw.FontDisplay) + valueCls,
	})
}

// --- alloc-hero ------------------------------------------------------------------

type allocHeroProps struct {
	View      allocView
	AmountStr string
	OnAmount  ui.Handler
	// OfferFree shows what is free, to fill it in.
	OfferFree     bool
	OnUseFree     any
	OnDismissFree any
}

// allocAmountIsZero reports whether the hero amount string carries no value — an
// empty field or one whose digits are all zero (e.g. "", "0", "0.00"). Used to dim
// the inert zero-state hero so it doesn't read as "nothing to allocate."
func allocAmountIsZero(s string) bool {
	for _, r := range s {
		if r >= '1' && r <= '9' {
			return false
		}
	}
	return true
}

// allocHeroTile is the command center: the amount to put to work (a prominent input) with an
// offer to fill in what is free, and the derived split figures (allocatable / reserve / destinations).
func allocHeroTile(props allocHeroProps) ui.Node {
	v := props.View

	var offer ui.Node = Fragment()
	if props.OfferFree {
		offer = Div(css.Class("alloc-income-nudge"), Attr("data-testid", "free-offer"), Attr("role", "group"),
			Attr("aria-label", uistate.T("allocate.freeLabel")),
			P(css.Class("muted"), uistate.T("allocate.freeDesc", fmtMoney(v.Available))),
			Div(css.Class(tw.Flex, tw.Gap2, tw.ItemsCenter),
				Button(css.Class("btn btn-primary btn-sm"), Type("button"), Attr("data-testid", "free-offer-use"),
					OnClick(props.OnUseFree), uistate.T("allocate.freeApply", fmtMoney(v.Available))),
				Button(css.Class("btn btn-sm"), Type("button"), OnClick(props.OnDismissFree), uistate.T("allocate.incomeNudgeDismiss")),
			),
		)
	}

	var kept ui.Node = Fragment()
	if v.split() && v.Kept > 0 {
		kept = P(css.Class("muted alloc-kept"), uistate.T("allocate.keptBack", v.in(v.Kept)))
	}

	figs := Div(css.Class("debt-chips"),
		allocStatChip(uistate.T("allocate.figAllocatable"), v.in(v.Shared), " "+tw.ColorClass("text-up")),
		// QA M4: the chip must state the money ACTUALLY held back from the plan —
		// v.Kept (reserve buffer + what no place can take), the same figure
		// the "Kept back" sentence and the destination totals reconcile against.
		// Showing only the configured reserve read "Held back $0.00" beside
		// "Kept back: $0.10".
		allocStatChip(uistate.T("allocate.figReserve"), v.in(v.Kept), ""),
		allocStatChip(uistate.T("allocate.figDestinations"), fmt.Sprintf("%d", len(v.Places)), ""),
	)

	// When the amount is still zero, dim the hero figure so an inert "$0.00" doesn't
	// read as "nothing to do here" — the offer to use what is free
	// should carry the eye instead. The field stays fully editable.
	fieldCls := "alloc-amount-field"
	if allocAmountIsZero(props.AmountStr) {
		fieldCls += " is-zero"
	}
	body := Div(css.Class("alloc-hero"), Attr("id", "sec-plan"),
		Div(css.Class("alloc-hero-main"),
			Div(css.Class("alloc-hero-label", tw.TextDim), uistate.T("allocate.heroLabel")),
			Div(ClassStr(fieldCls),
				Span(css.Class("alloc-amount-affix", tw.FontDisplay), Attr("aria-hidden", "true"), currency.Symbol(v.Base)),
				Input(css.Class("alloc-amount-input", tw.FontDisplay), Type("number"), Attr("min", "0"), Step("0.01"),
					Attr("data-testid", "allocate-amount"), Attr("aria-label", uistate.T("allocate.heroLabel")),
					Placeholder(uistate.T("allocate.amountFieldPlaceholder")), OnInput(props.OnAmount), uiw.FieldValue(props.AmountStr)),
			),
			offer,
			If(v.Unavailable, P(css.Class("t-caption text-down"), Attr("role", "alert"), uistate.T("allocate.dataUnavailable"))),
			If(v.Unreadable, P(css.Class("t-caption text-down"), Attr("role", "alert"), uistate.T("allocate.invalidAmount"))),
			If(allocConcern(v) != "", P(css.Class("muted"), Attr("data-testid", "alloc-concern"), allocConcern(v))),
			kept,
		),
		figs,
	)
	return allocTile("alloc-hero", body)
}

// --- alloc-strategy (compact summary; edited in the flip modal) ------------------

type allocStrategyProps struct {
	View             allocView
	Profile          string
	Mode             string
	ShowFormulas     bool
	OnEditStrategy   any
	OnToggleFormulas any
}

// allocStrategyTile is the compact strategy summary on the main surface: the active profile +
// split mode (and any buffer/cap) as read-only chips, an "Adjust strategy" button that opens the
// flip modal where they're edited, a plan-metrics toggle, and a Manage-accounts link.
func allocStrategyTile(props allocStrategyProps) ui.Node {
	v := props.View
	metricsCls := "strip-toggle"
	if props.ShowFormulas {
		metricsCls += " is-on"
	}

	chips := []any{css.Class("alloc-strategy-chips")}
	chips = append(chips,
		allocStrategyChip(uistate.T("allocate.profileLabel"), allocProfileLabel(props.Profile)),
		allocStrategyChip(uistate.T("allocate.modeLabel"), allocModeLabel(props.Mode)),
	)
	if v.Reserve > 0 {
		chips = append(chips, allocStrategyChip(uistate.T("allocate.reserveFieldLabel"), v.in(v.Reserve)))
	}
	if v.Most > 0 {
		chips = append(chips, allocStrategyChip(uistate.T("allocate.maxPerFieldLabel"), v.in(v.Most)))
	}

	editBtn := Button(css.Class("btn btn-sm", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
		Attr("data-testid", "allocate-edit-strategy"), OnClick(props.OnEditStrategy),
		uiw.Icon(icon.Settings, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("allocate.adjustStrategy")))

	toolbar := Div(css.Class("filter-strip"),
		Div(css.Class("filter-strip-controls"),
			Button(css.Class(metricsCls), Type("button"), Attr("aria-pressed", ariaBool(props.ShowFormulas)),
				Attr("data-testid", "allocate-toggle-formulas"), Title(uistate.T("allocate.metricsTitle")),
				OnClick(props.OnToggleFormulas), Text(allocMetricsLabel(props.ShowFormulas))),
			A(css.Class("btn btn-ghost"), Href(uistate.RoutePath("/accounts")), uistate.T("debt.linkAccounts")),
		),
	)

	body := allocSection("sec-strategy", uistate.T("allocate.profileTitle"), editBtn,
		Fragment(
			P(css.Class("muted"), uistate.T("allocate.profileDesc")),
			Div(chips...),
			toolbar,
		))
	return allocTile("alloc-controls", body)
}

// allocStrategyChip is one read-only "label: value" summary chip.
func allocStrategyChip(label, value string) ui.Node {
	return Span(css.Class("alloc-strategy-chip"),
		Span(css.Class("alloc-strategy-chip-label", tw.TextDim), label),
		Span(css.Class("alloc-strategy-chip-val"), value),
	)
}

// allocModeLabel is the display label for a split mode.
func allocModeLabel(mode string) string {
	if mode == "fill" {
		return uistate.T("allocate.modeFillToTarget")
	}
	return uistate.T("allocate.modeWeighted")
}

// allocWeightField is one criterion weight input (a small number field with a caption).
func allocWeightField(label, value string, onInput ui.Handler) ui.Node {
	return labeledField(label,
		Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("0.5"), Attr("aria-label", label), OnInput(onInput), uiw.FieldValue(value)))
}

func allocMetricsLabel(on bool) string {
	if on {
		return uistate.T("allocate.metricsHide")
	}
	return uistate.T("allocate.metricsShow")
}

// --- alloc-plan ------------------------------------------------------------------

type allocPlanProps struct {
	View         allocView
	OnLeaveOut   func(placeID string, out bool)
	OnViewSource func(route string)
}

// allocPlanTile is the ranked, explainable list of destinations — the core output.
func allocPlanTile(props allocPlanProps) ui.Node {
	v := props.View

	var listBody ui.Node
	if len(v.Places) == 0 {
		listBody = P(css.Class("empty"), Attr("data-testid", "alloc-empty"), uistate.T("allocate.emptyRanked"))
	} else {
		cards := make([]any, 0, len(v.Places)+1)
		cards = append(cards, css.Class("alloc-plan-list"))
		for i, p := range v.Places {
			amount := ""
			if v.split() && p.Gets != nil {
				amount = fmtMoney(*p.Gets)
			}
			cards = append(cards, ui.CreateElement(allocDestRow, allocDestRowProps{
				P: p, Rank: i + 1, Amount: amount, CanEdit: v.CanEdit, OnLeaveOut: props.OnLeaveOut, OnViewSource: props.OnViewSource,
			}))
		}
		listBody = Div(cards...)
	}
	var left []ui.Node
	for _, l := range v.LeftOut {
		if l.Why == allocation.Chosen {
			left = append(left, ui.CreateElement(excludedChip, excludedChipProps{
				ID: l.ID, Name: allocPlaceName(l.Kind, l.Name), CanEdit: v.CanEdit, OnLeaveOut: props.OnLeaveOut,
			}))
		}
	}

	extras := Fragment(
		If(len(left) > 0, Div(css.Class("alloc-excluded"),
			Div(css.Class("alloc-excluded-label", tw.TextDim), uistate.T("allocate.excludedLabel")),
			Div(css.Class("alloc-excluded-list"), left),
		)),
		If(v.Amount == 0, P(css.Class("muted alloc-apply-hint"), uistate.T("allocate.applyHint"))),
	)

	body := allocSection("sec-ranked", uistate.T("allocate.rankedTitle"),
		investOwnerLink("/accounts", uistate.T("debt.linkAccounts")),
		Fragment(listBody, extras))
	return allocTile("alloc-plan", body)
}

// --- alloc-explain ---------------------------------------------------------------

type allocExplainProps struct {
	HasRanked      bool
	AiResult       string
	AiLoading      bool
	AiErr          string
	AlgoSummary    string
	OnExplain      any
	OnGoToSettings any
}

// allocExplainTile explains the ranking: a no-key algorithmic summary plus an opt-in AI narrative.
func allocExplainTile(props allocExplainProps) ui.Node {
	if !props.HasRanked {
		return Fragment()
	}
	var aiBody ui.Node = Fragment()
	switch {
	case props.AiLoading:
		aiBody = P(css.Class("muted"), uistate.T("allocate.aiLoading"))
	case props.AiErr != "":
		// The whole notice carries role="alert" so the message AND its "Open settings"
		// action are announced/scoped together (the no-key error links to Settings).
		aiBody = Div(css.Class("err alloc-ai-err"), Attr("role", "alert"),
			P(css.Class("muted"), props.AiErr),
			If(props.AiErr == uistate.T("allocate.needKey"),
				Button(css.Class("btn btn-sm"), Type("button"), OnClick(props.OnGoToSettings), uistate.T("allocate.openSettings"))),
		)
	case props.AiResult != "":
		aiBody = P(css.Class("alloc-ai-result"), props.AiResult)
	}

	body := allocSection("sec-why", uistate.T("allocate.whyTitle"), Fragment(),
		Fragment(
			If(props.AlgoSummary != "", P(css.Class("alloc-algo"), props.AlgoSummary)),
			Div(css.Class("alloc-ai"),
				Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "allocate-explain"),
					OnClick(props.OnExplain), uistate.T("allocate.aiExplain"),
					// R24: an AI-gated control says so before it is pressed. The
					// per-criterion breakdown beside it is the no-key sibling and
					// answers the same question without a provider.
					KeyGateMark(AIKeyConfigured())),
				aiBody,
			),
		))
	return allocTile("alloc-explain", body)
}

// --- alloc-apply -----------------------------------------------------------------

type allocApplyProps struct {
	HasAmount     bool
	Confirming    bool
	Msg           string
	Err           string
	DidApply      bool
	ConfirmLabels []string
	OnOpenConfirm any
	OnConfirm     any
	OnCancel      any
	OnUndo        any
}

// allocApplyTile is the commit step: it earmarks / funds the plan (with a confirm step) and can
// undo the last application. Hidden until an amount is entered.
func allocApplyTile(props allocApplyProps) ui.Node {
	if !props.HasAmount {
		return Fragment()
	}

	var confirmRows []ui.Node
	for _, l := range props.ConfirmLabels {
		confirmRows = append(confirmRows, P(css.Class("muted"), l))
	}

	inner := IfElse(props.Confirming,
		Div(css.Class("alloc-confirm"),
			H3(css.Class("set-label"), uistate.T("allocate.applyConfirmTitle")),
			P(css.Class("muted"), uistate.T("allocate.applyConfirmDesc")),
			Div(css.Class("alloc-confirm-rows"), confirmRows),
			Div(css.Class(tw.Flex, tw.Gap2),
				Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "allocate-confirm"), OnClick(props.OnConfirm), uistate.T("allocate.applyConfirm")),
				Button(css.Class("btn"), Type("button"), OnClick(props.OnCancel), uistate.T("allocate.applyCancel")),
			),
		),
		If(!props.DidApply, Button(css.Class("btn btn-primary alloc-apply-btn"), Type("button"),
			Attr("aria-label", uistate.T("allocate.applyTitle")), Attr("data-testid", "allocate-apply-btn"),
			OnClick(props.OnOpenConfirm), uistate.T("allocate.applyButton"))),
	)

	body := allocSection("sec-apply", uistate.T("allocate.applyTitle"), Fragment(),
		Fragment(
			P(css.Class("muted"), uistate.T("allocate.applyDesc")),
			If(props.Err != "", P(css.Class("err"), Attr("role", "alert"), props.Err)),
			If(props.Msg != "", Div(css.Class(tw.Flex, tw.Gap2, tw.ItemsCenter),
				P(css.Class("muted"), props.Msg),
				If(props.DidApply, Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "allocate-undo"),
					Attr("aria-label", uistate.T("allocate.undoTitle")), OnClick(props.OnUndo), uistate.T("allocate.undoButton"))),
			)),
			inner,
		))
	return allocTile("alloc-apply", body)
}

// --- alloc-formula ---------------------------------------------------------------

// allocFormulaTile is the opt-in FormulaBuilder over the alloc_* plan variables.
func allocFormulaTile() ui.Node {
	body := Fragment(
		P(css.Class("t-caption", tw.TextDim), Style(map[string]string{"margin": "0 0 var(--space-2)"}), uistate.T("allocate.formulaHint")),
		ui.CreateElement(FormulaBuilder, FormulaBuilderProps{Title: uistate.T("allocate.metricsTitle"), ShowSaved: true}),
	)
	return allocTile("alloc-formula", body)
}
