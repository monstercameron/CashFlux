// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// dashPresetPicker is the dashboard "Focus" select: applying a preset replaces
// the layout with a curated widget set for the moment (daily / payday / month
// end / debt / goals), or restores the default arrangement. Later changes start
// from the set; it is not a lock.
func dashPresetPicker(props struct{}) ui.Node {
	cur := uistate.UseDashboard().Focus
	onPick := ui.UseEvent(func(e ui.Event) { applyDashFocus(e.GetValue()) })
	// C366: the picker names each view but never said what changes when you pick one
	// (a reviewer couldn't tell if Focus altered layout, content, or only emphasis).
	// A standing subtitle spells out that a view swaps the widget set AND compacts the
	// hero, and a live description line describes the CURRENT selection. Each option
	// also carries its description as a native tooltip.
	return Div(css.Class("dash-preset-picker"), Attr("data-testid", "dash-preset-picker"),
		Label(css.Class("fctrl"), Attr("data-testid", "dash-preset-wrap"),
			Span(css.Class("fctrl-label"), uistate.T("dashboard.presetLabel")),
			Select(css.Class("fctrl-select"), Attr("data-testid", "dash-preset"),
				Attr("aria-label", uistate.T("dashboard.presetLabel")), Title(uistate.T("dashboard.presetTitle")),
				OnChange(onPick),
				Option(Value("default"), SelectedIf(cur == dashboard.FocusEverything), Title(uistate.T("dashboard.presetDescDefault")), uistate.T("dashboard.presetChoose")),
				Option(Value("daily"), SelectedIf(cur == "daily"), Title(uistate.T("dashboard.presetDescDaily")), uistate.T("dashboard.presetDaily")),
				Option(Value("payday"), SelectedIf(cur == "payday"), Title(uistate.T("dashboard.presetDescPayday")), uistate.T("dashboard.presetPayday")),
				Option(Value("monthend"), SelectedIf(cur == "monthend"), Title(uistate.T("dashboard.presetDescMonthEnd")), uistate.T("dashboard.presetMonthEnd")),
				Option(Value("debt"), SelectedIf(cur == "debt"), Title(uistate.T("dashboard.presetDescDebt")), uistate.T("dashboard.presetDebt")),
				Option(Value("goals"), SelectedIf(cur == "goals"), Title(uistate.T("dashboard.presetDescGoals")), uistate.T("dashboard.presetGoals")),
			),
		),
		// Live one-line description of the active view, then the standing subtitle.
		Span(css.Class("dash-preset-desc"), Attr("data-testid", "dash-preset-desc"), uistate.T(dashPresetDescKey(cur))),
		Span(css.Class("dash-preset-sub"), uistate.T("dashboard.presetSubtitle")),
	)
}

// dashPresetDescKey maps a preset key to its one-line description i18n key.
func dashPresetDescKey(key string) string {
	switch key {
	case "daily":
		return "dashboard.presetDescDaily"
	case "payday":
		return "dashboard.presetDescPayday"
	case "monthend":
		return "dashboard.presetDescMonthEnd"
	case "debt":
		return "dashboard.presetDescDebt"
	case "goals":
		return "dashboard.presetDescGoals"
	default:
		return "dashboard.presetDescDefault"
	}
}

// applyDashFocus replaces the tiles with a ready-made set and says so.
func applyDashFocus(focus string) {
	if uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) { return api.Focus(ctx, focus) }) {
		uistate.PostNotice(uistate.T("dashboard.presetApplied", uistate.T(dashPresetLabelKey(focus))), false)
	}
}

// layoutEditToggle flips the dashboard's edit-layout mode (#76): outside it the
// tiles hide their drag grips and resize handles and pointer drag is off, so
// the everyday surface stays calm; inside it the rearranging chrome returns.
func layoutEditToggle(_ struct{}) ui.Node {
	editAtom := uistate.UseLayoutEdit()
	onToggle := ui.UseEvent(func() { editAtom.Set(!editAtom.Get()) })
	editing := editAtom.Get()
	label := uistate.T("dashboard.editLayout")
	cls := "btn"
	if editing {
		label = uistate.T("dashboard.editLayoutDone")
		cls = "btn btn-primary"
	}
	pressed := "false"
	if editing {
		pressed = "true"
	}
	return Button(css.Class(cls), Type("button"),
		Attr("data-testid", "dash-edit-layout"),
		Attr("aria-pressed", pressed),
		Attr("title", uistate.T("dashboard.editLayoutTitle")),
		OnClick(onToggle),
		label,
	)
}

// dashPresetLabelKey maps a preset key to its display-label i18n key.
func dashPresetLabelKey(key string) string {
	switch key {
	case "daily":
		return "dashboard.presetDaily"
	case "payday":
		return "dashboard.presetPayday"
	case "monthend":
		return "dashboard.presetMonthEnd"
	case "debt":
		return "dashboard.presetDebt"
	case "goals":
		return "dashboard.presetGoals"
	default:
		return "dashboard.presetDefault"
	}
}
