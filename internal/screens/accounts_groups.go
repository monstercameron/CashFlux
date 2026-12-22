// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountdetail"
	"github.com/monstercameron/CashFlux/internal/accountflow"
	"github.com/monstercameron/CashFlux/internal/accountview"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// --- grouping ---------------------------------------------------------------------

// acctGroupSection is one rendered section on the /accounts list; it is
// accountview.GroupSection under the name the list tiles use.
type acctGroupSection = accountview.GroupSection

// groupSections splits the visible accounts into group sections with
// accountview.Groups, which the list tiles call by this name.
func groupSections(shown []domain.Account, groups []domain.AccountGroup, balances map[string]money.Money, rates currency.Rates, base string) []acctGroupSection {
	return accountview.Groups(shown, groups, balances, rates, base)
}

// --- collapsible group sections ---------------------------------------------------

// ungroupedCollapseID is the stable sentinel key for the "Ungrouped" catch-all,
// whose group ID is the empty string; used so its collapsed state persists too.
const ungroupedCollapseID = "_ungrouped"

// isAcctGroupCollapsed reports whether the group section is collapsed. Read fresh
// on every list render (the toggle bumps the shared data revision to re-render).
func isAcctGroupCollapsed(groupID string) bool {
	return uistate.SettingKVGet(domain.AccountGroupCollapsedKey(groupID)) == "1"
}

// toggleAcctGroupCollapsed flips a group section's collapsed state, then bumps the
// data revision so the list tile (and this header) re-render with the new shape. Collapsing is
// a viewer preference, like the rail's open folders, so it is written with the deferred setter:
// the dataset is saved on the trailing debounce rather than once per click. A plain func — the
// header component owns the click hook.
func toggleAcctGroupCollapsed(groupID string) {
	next := "1"
	if isAcctGroupCollapsed(groupID) {
		next = "0"
	}
	uistate.SettingKVSetDeferred(domain.AccountGroupCollapsedKey(groupID), next)
	uistate.BumpDataRevision()
}

// acctGroupHeaderProps configures one group header. Collapsed is a prop so the
// memoized header re-renders when the collapsed state changes.
type acctGroupHeaderProps struct {
	Section   accountview.GroupSection
	Collapsed bool
}

// acctGroupHeader renders a group's header row: a collapse/expand toggle wrapping
// its name and member count, a net subtotal, and, for a real group (non-empty ID),
// an edit button that opens the group editor. It is its own component so the click
// hooks stay stable across a variable list of groups.
func acctGroupHeader(props acctGroupHeaderProps) ui.Node {
	g := props.Section.Group
	name := g.Name
	isReal := g.ID != ""
	if !isReal {
		name = uistate.T("accounts.ungroupedSection")
	}
	edit := uistate.UseAccountGroupEdit()
	openEdit := ui.UseEvent(Prevent(func() { edit.Set(g.ID) }))
	toggle := ui.UseEvent(Prevent(func() { toggleAcctGroupCollapsed(g.ID) }))

	editBtn := If(isReal, uiw.ToolButton(uiw.ToolButtonProps{
		Icon: icon.Pencil, Title: uistate.T("accounts.editGroupTitle"),
		AriaLabel: uistate.T("accounts.editGroupAria", name), TestID: "acct-group-edit-" + g.ID,
	}, OnClick(openEdit)))

	chevron := icon.ChevronDown
	toggleTitle := uistate.T("accountsGroup.collapse")
	if props.Collapsed {
		chevron = icon.ChevronRight
		toggleTitle = uistate.T("accountsGroup.expand")
	}
	toggleTestID := "acct-group-toggle-" + g.ID
	if !isReal {
		toggleTestID = "acct-group-toggle-" + ungroupedCollapseID
	}
	subtotalNote := ""
	if props.Section.Incomplete {
		subtotalNote = uistate.T("accounts.subtotalExcluded")
		if len(props.Section.ExcludedCurrencies) > 0 {
			subtotalNote = uistate.T("accounts.subtotalMissingRates", strings.Join(props.Section.ExcludedCurrencies, ", "))
		}
	}

	return Div(css.Class("acct-group-header", tw.Flex, tw.ItemsCenter, tw.Gap2),
		Role("heading"), Attr("aria-level", "3"),
		AriaLabel(uistate.T("accounts.groupRowAria", name)),
		// The whole label (chevron, name and count) is the collapse toggle: a wide,
		// keyboard-reachable target that shows or hides the section's rows.
		// aria-expanded reflects the open state. It is styled as bare text with a
		// chevron so it reads as a section header rather than a default button.
		Button(css.Class("acct-group-toggle", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
			Attr("data-testid", toggleTestID), Title(toggleTitle),
			AriaExpanded(!props.Collapsed),
			AriaLabel(uistate.T("accountsGroup.toggleAria", name)),
			OnClick(toggle),
			uiw.Icon(chevron, css.Class("acct-group-chevron", tw.ShrinkO, tw.W4, tw.H4)),
			Span(css.Class("acct-group-name", tw.FontMedium), name),
			Span(css.Class("acct-group-count", tw.TextDim), uistate.TN("accounts.groupCountOne", "accounts.groupCountMany", len(props.Section.Accounts))),
		),
		Span(css.Class("acct-group-subtotal", tw.TextDim, tw.MlAuto),
			uistate.T("accounts.groupSubtotal", fmtMoney(props.Section.Subtotal)),
			If(props.Section.Incomplete, Span(css.Class("t-caption", tw.TextDim),
				Attr("data-testid", "acct-group-incomplete-"+g.ID), Title(subtotalNote), uistate.T("accounts.groupSubtotalNote", subtotalNote)))),
		editBtn,
	)
}

// --- balance sparkline and flow figures -------------------------------------------

// sparklineW / sparklineH are the fixed inline-SVG geometry for a row sparkline.
const sparklineW, sparklineH = 120.0, 24.0

// seriesFlat reports whether every point in the series equals the first — a flat
// run is itself the "nothing has posted since your last update" signal.
func seriesFlat(series []int64) bool {
	for _, v := range series {
		if v != series[0] {
			return false
		}
	}
	return true
}

// sparklineFigure renders a balance series as a captioned inline-SVG polyline, with no
// chart library. ariaLabel names the series for screen readers, and caption is shown
// beneath it so the small line reads as a designed figure. Fewer than two points
// renders nothing.
func sparklineFigure(a domain.Account, series []int64, ariaLabel, caption string) ui.Node {
	if len(series) < 2 {
		return Fragment()
	}
	points := accountflow.Polyline(series, sparklineW, sparklineH, 2)
	if points == "" {
		return Fragment()
	}
	return Div(css.Class("acct-spark-fig"), Attr("data-testid", "acct-spark-fig-"+a.ID),
		Svg(css.Class("acct-spark"), Attr("data-testid", "acct-spark-"+a.ID),
			Attr("viewBox", "0 0 120 24"), Attr("width", "120"), Attr("height", "24"),
			Role("img"), AriaLabel(ariaLabel), Attr("preserveAspectRatio", "none"),
			Polyline(Attr("points", points), Attr("fill", "none"),
				Attr("stroke", "var(--accent)"), Attr("stroke-width", "1.5"),
				Attr("stroke-linejoin", "round"), Attr("stroke-linecap", "round")),
		),
		Span(css.Class("row-meta", tw.TextDim), AriaHidden(true), caption),
	)
}

// accountSparkline renders the account's 90-day balance series as a captioned sparkline.
// It is the plain figure used when the account has no range picker.
func accountSparkline(a domain.Account, series []int64) ui.Node {
	label := uistate.T("accounts.sparklineAria", a.Name)
	if seriesFlat(series) {
		label = uistate.T("accounts.sparklineFlat", a.Name)
	}
	return sparklineFigure(a, series, label, uistate.T("accounts.sparklineCaption"))
}

// accountBalanceChart is the account-detail balance chart with an optional range
// picker: 90 days, 12 months, or all. series is the window selected by sel (a range
// key from the accountdetail package). When hasRange is false (an account with no
// history beyond 90 days) it renders the plain 90-day sparkline. Otherwise a small
// segmented picker sits above the figure and switches the drawn window. onSelect (a
// plain func, safe here) updates the row's range state.
func accountBalanceChart(a domain.Account, series []int64, hasRange bool, sel string, onSelect func(string)) ui.Node {
	if !hasRange {
		return accountSparkline(a, series)
	}
	ariaKey, flatKey, captionKey := "accounts.sparklineAria", "accounts.sparklineFlat", "accounts.sparklineCaption"
	switch sel {
	case accountdetail.Range12m:
		ariaKey, flatKey, captionKey = "accountsRange.aria12m", "accountsRange.flat12m", "accountsRange.caption12m"
	case accountdetail.RangeAll:
		ariaKey, flatKey, captionKey = "accountsRange.ariaAll", "accountsRange.flatAll", "accountsRange.captionAll"
	}
	aria := uistate.T(ariaKey, a.Name)
	if seriesFlat(series) {
		aria = uistate.T(flatKey, a.Name)
	}
	picker := uiw.RadioGroup(uiw.RadioGroupProps{
		Label:    uistate.T("accountsRange.label"),
		Value:    sel,
		OnChange: onSelect,
		Options: []uiw.RadioOption{
			{Value: accountdetail.Range90d, Label: uistate.T("accountsRange.d90"), TestID: "acct-range-90d-" + a.ID},
			{Value: accountdetail.Range12m, Label: uistate.T("accountsRange.m12"), TestID: "acct-range-12m-" + a.ID},
			{Value: accountdetail.RangeAll, Label: uistate.T("accountsRange.all"), TestID: "acct-range-all-" + a.ID},
		},
	})
	return Div(css.Class("acct-spark-ranged"), Attr("data-testid", "acct-spark-ranged-"+a.ID),
		Div(css.Class("acct-spark-range-picker"), picker),
		sparklineFigure(a, series, aria, uistate.T(captionKey)),
	)
}

// accountFlowFigures renders the account's money in, money out and net for this period
// as a compact row line. Transfers are left out, so a move between your own accounts
// never looks like income or spending. It renders only when show is set and there was
// activity this period.
func accountFlowFigures(a domain.Account, f accountflow.Flow, show bool) ui.Node {
	if !show || (f.In.Amount == 0 && f.Out.Amount == 0) {
		return Fragment()
	}
	tone := ""
	if t := figTone(f.Net); t != "" {
		tone = tw.ColorClass(t)
	}
	return Div(css.Class("acct-flow"), Attr("data-testid", "acct-flow-"+a.ID),
		AriaLabel(uistate.T("accounts.flowAria", fmtMoney(f.In), fmtMoney(f.Out), fmtMoney(f.Net))),
		flowFigure("acct-flow-in", uistate.T("accounts.flowIn"), fmtMoney(f.In), ""),
		flowFigure("acct-flow-out", uistate.T("accounts.flowOut"), fmtMoney(f.Out), ""),
		flowFigure("acct-flow-net", uistate.T("accounts.flowNet"), fmtMoney(f.Net), tone),
	)
}

// flowFigure is one period figure: a quiet label above its amount, the amount in the body
// size so the three read as the panel's headline numbers. tone colours the amount and may be empty.
func flowFigure(class, label, amount, tone string) ui.Node {
	value := "acct-flow-value"
	if tone != "" {
		value += " " + tone
	}
	return Div(css.Class("acct-fig", class),
		Span(css.Class("acct-fig-label"), label),
		Span(css.Class(value), amount),
	)
}

// --- group editor -----------------------------------------------------------------

type groupAccountToggleProps struct {
	Choice   accounts.GroupChoice
	Checked  bool
	OnToggle func(string)
}

// groupAccountToggle is one checkable account row in the group editor. Its own
// component so the per-row click hook is stable inside the account list (never an
// On* handler in a loop).
func groupAccountToggle(props groupAccountToggleProps) ui.Node {
	c := props.Choice
	toggle := ui.UseEvent(Prevent(func() { props.OnToggle(c.AccountID) }))
	cls := ClassNames("pool-acct-toggle", When(props.Checked, "is-checked"))
	checkMark := If(props.Checked, uiw.Icon(icon.Check, css.Class(tw.ShrinkO, tw.W4, tw.H4)))
	return Button(ClassStr(cls), Type("button"), Role("checkbox"), Attr("aria-checked", ariaBool(props.Checked)),
		Attr("data-testid", "group-acct-"+c.AccountID), OnClick(toggle),
		Span(css.Class("pool-acct-check"), AriaHidden(true), checkMark),
		Span(css.Class("pool-acct-name"), c.Name),
		Span(css.Class("inv-chip inv-class"), humanizeType(string(c.Type))),
	)
}

// AccountGroupsFormProps configures the create/edit account-group modal form.
type AccountGroupsFormProps struct {
	ID     string // "new" (or "") to create, else the group id to edit
	OnDone func()
}

// AccountGroupsForm is the create/edit account-group modal body: a name field and a
// checkable list of accounts to include, plus a Delete action when editing. Saving
// upserts the group. An account belongs to one group, so selecting it here moves it
// out of any other group. Deleting a group only ungroups its accounts.
func AccountGroupsForm(props AccountGroupsFormProps) ui.Node {
	isNew := props.ID == "" || props.ID == "new"
	groupID := props.ID
	if isNew {
		groupID = ""
	}
	var form accounts.GroupForm
	loadErr := runAccounts(func(ctx context.Context, api accounts.API) (err error) {
		form, err = api.GroupForm(ctx, groupID)
		return err
	})
	newID := form.ID
	if isNew {
		newID = kernel.NewID()
	}
	draftID := ui.UseState(newID)
	stamp := ui.UseState(form.Stamp)

	nameS := ui.UseState(form.Name)
	initSel := map[string]bool{}
	for _, choice := range form.Choices {
		if choice.Included {
			initSel[choice.AccountID] = true
		}
	}
	selS := ui.UseState(initSel)
	firstErr := ""
	if loadErr != nil {
		firstErr = uistate.KernelProblem(loadErr)
	}
	errS := ui.UseState(firstErr)
	onName := func(v string) { nameS.Set(v) }

	toggle := func(aid string) {
		cur := selS.Get()
		next := make(map[string]bool, len(cur)+1)
		for k, v := range cur {
			next[k] = v
		}
		if next[aid] {
			delete(next, aid)
		} else {
			next[aid] = true
		}
		selS.Set(next)
	}

	done := props.OnDone
	if done == nil {
		done = func() {}
	}

	save := ui.UseEvent(Prevent(func() {
		draft := accounts.GroupDraft{ID: draftID.Get(), Name: nameS.Get()}
		selected := selS.Get()
		for _, choice := range form.Choices {
			if selected[choice.AccountID] {
				draft.AccountIDs = append(draft.AccountIDs, choice.AccountID)
			}
		}
		err := runAccounts(func(ctx context.Context, api accounts.API) (err error) {
			if isNew {
				_, err = api.AddGroup(ctx, draft)
			} else {
				_, err = api.EditGroup(ctx, accounts.GroupEdit{GroupDraft: draft, Stamp: stamp.Get()})
			}
			return err
		})
		if err != nil {
			errS.Set(uistate.KernelProblem(err))
			return
		}
		uistate.PostNotice(uistate.T("accounts.groupSaved"), false)
		done()
	}))

	del := ui.UseEvent(Prevent(func() {
		if isNew {
			return
		}
		uistate.ConfirmModal(uistate.T("accounts.groupDeleteConfirm", form.Name), true, func(ok bool) {
			if !ok || !changeAccounts(func(ctx context.Context, api accounts.API) error {
				_, err := api.RemoveGroup(ctx, form.ID)
				return err
			}) {
				return
			}
			uistate.PostNotice(uistate.T("accounts.groupDeleted", form.Name), false)
			done()
		})
	}))

	toggles := MapKeyed(form.Choices, func(c accounts.GroupChoice) any { return c.AccountID }, func(c accounts.GroupChoice) ui.Node {
		return ui.CreateElement(groupAccountToggle, groupAccountToggleProps{Choice: c, Checked: selS.Get()[c.AccountID], OnToggle: toggle})
	})

	deleteRow := If(!isNew, Div(css.Class(tw.Mt3),
		Button(css.Class("btn btn-sm danger"), Type("button"), Attr("data-testid", "group-delete"),
			OnClick(del), uistate.T("accounts.deleteGroup"))))

	return Div(css.Class("inv-pool-modal"),
		Form(css.Class("inv-pool-modal-form"), Attr("id", "account-group-form"), OnSubmit(save),
			uiw.FormField(uistate.T("accounts.groupNameLabel"),
				uiw.TextInput(uiw.TextFieldProps{
					Value: nameS.Get(), Placeholder: uistate.T("accounts.groupNamePh"), OnInput: onName,
					Extra: []any{Attr("data-testid", "group-name"), Attr("autofocus", "true")},
				})),
			Div(css.Class("pool-acct-list-label", tw.TextDim), uistate.T("accounts.groupPickAccounts")),
			If(loadErr == nil && len(form.Choices) == 0, uiw.Callout(uiw.CalloutProps{Body: Span(uistate.T("accounts.groupNoAccounts"))})),
			Div(css.Class("pool-acct-list"), toggles),
			If(errS.Get() != "", uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutDanger, Live: uiw.CalloutLiveAlert, Body: Span(errS.Get())})),
			deleteRow,
		),
	)
}
