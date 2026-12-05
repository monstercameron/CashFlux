// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/budgetview"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/period"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type budgetListRowsProps struct {
	App         *appstate.App
	View        budgetView
	Statuses    []budgeting.Status
	Members     []domain.Member
	BudgetDefs  []customfields.Def
	Compact     bool
	OnDrill     func(budgeting.Status, budgeting.Scope, string, string)
	OnViewTodos func()
}

func budgetListRows(props budgetListRowsProps) ui.Node {
	cbs := buildBudgetRowCallbacks(props.App, props.View.Base, props.View.CatName)
	todoCounts := ui.UseMemo(func() map[string]int {
		return budgetTodoCounts(props.App.Tasks())
	}, revKey(props.App))
	return Fragment(MapKeyed(props.Statuses,
		func(s budgeting.Status) any { return s.Budget.ID },
		func(s budgeting.Status) ui.Node {
			return ui.CreateElement(BudgetRow, budgetRowPropsForList(props, s, cbs, todoCounts[s.Budget.ID]))
		},
	))
}

func budgetTodoCounts(tasks []domain.Task) map[string]int {
	counts := make(map[string]int)
	for _, task := range tasks {
		if task.RelatedType == domain.RelatedBudget && task.RelatedID != "" {
			counts[task.RelatedID]++
		}
	}
	return counts
}

func budgetRowPropsForList(props budgetListRowsProps, status budgeting.Status, cbs budgetRowCallbacks, todoCount int) budgetRowProps {
	b := status.Budget
	tracked := make([]string, 0, len(b.CategoryIDs))
	for _, id := range b.CategoryIDs {
		if name := props.View.CatName[id]; name != "" {
			tracked = append(tracked, name)
		}
	}
	id := b.ID
	last := lastMonthOverlay(props.View, id)
	_, hasCommitted := props.View.Committed[id]
	return budgetRowProps{
		Status: status, Category: props.View.CatName[b.CategoryID], TrackedCats: strings.Join(tracked, ", "), Members: props.Members, BudgetDefs: props.BudgetDefs,
		Envelope: props.View.EnvAvail[id], EnvelopeNeg: props.View.EnvNeg[id], EnvelopeDebtStart: props.View.EnvDebtStart[id], PaceOver: props.View.PaceOver[id],
		PaceMarkerPct: props.View.PaceMark[id].MarkerPct, PaceCaption: props.View.PaceMark[id].Caption, PaceHot: props.View.PaceMark[id].Hot,
		RolloverCarry: props.View.RollCarry[id], RolloverNeg: props.View.RollNeg[id], EffectiveCap: props.View.RollEffCap[id], EffectiveCapMath: props.View.RollEffCapMath[id],
		ProratedRest: props.View.ProratedRest[id], EffectiveMethod: props.View.EffMethod[id], Covered: props.View.Covered[id],
		LastMonthSpent: last.Spent, LastMonthDelta: last.Delta, LastMonthOver: last.Over, LastMonthPct: last.Pct, LastMonthFill: last.Fill,
		PeriodEarly: props.View.EarlyPeriod[id], PriorSpent: props.View.LastMonth[id].Spent, PriorDelta: props.View.LastMonth[id].Delta, PriorOver: props.View.LastMonth[id].Over,
		OnDelete: cbs.OnDelete, OnRemoveRecurring: cbs.OnRemoveRecurring,
		OnDrill:    func(scope budgeting.Scope, from, to string) { props.OnDrill(status, scope, from, to) },
		PeriodFrom: props.View.PeriodFrom[id], PeriodTo: props.View.PeriodTo[id], LinkedTodos: todoCount, OnViewTodos: props.OnViewTodos,
		Anchor: props.View.Anchor, Committed: props.View.Committed[id], HasCommitted: hasCommitted, Compact: props.Compact,
	}
}

type budgetListFilledProps struct {
	App               *appstate.App
	View              budgetView
	Period            period.Window
	ActiveMemberID    string
	Compact           bool
	Glance            bool
	OnToggleGlance    func()
	Search            string
	OnSearch          func(string)
	Attention         string
	OnSelectAttention func(string)
	OnClearAttention  func()
	OnDrill           func(budgeting.Status, budgeting.Scope, string, string)
	OnViewTodos       func()
}

func budgetListFilled(props budgetListFilledProps) ui.Node {
	visible := filterBudgetStatuses(props.View.Statuses, props.View.CatName, props.Search, props.Attention)
	searchBar := ui.CreateElement(budgetListSearchField, budgetListSearchFieldProps{
		Count: len(props.View.Statuses), Value: props.Search, OnSearch: props.OnSearch,
	})
	filterBar := ui.CreateElement(budgetHealthFilterBar, budgetHealthFilterBarProps{
		Statuses:       props.View.Statuses,
		Active:         props.Attention,
		OnSelect:       props.OnSelectAttention,
		Glance:         props.Glance,
		OnToggleGlance: props.OnToggleGlance,
	})
	var attentionChip ui.Node = Fragment()
	if props.Attention == string(budgetview.FilterNeedsAttention) {
		attentionChip = ui.CreateElement(budgetAttentionChip, budgetAttentionChipProps{OnClear: props.OnClearAttention})
	}
	var matchNote ui.Node = Fragment()
	if query := strings.TrimSpace(props.Search); query != "" && len(visible) == 0 {
		if props.Attention != "" && len(filterBudgetStatuses(props.View.Statuses, props.View.CatName, query, "")) > 0 {
			matchNote = ui.CreateElement(budgetSearchHiddenByFilter, budgetSearchHiddenByFilterProps{
				Query:   query,
				Filter:  budgetHealthFilterLabel(props.Attention),
				OnClear: props.OnClearAttention,
			})
		} else {
			matchNote = Div(css.Class("budget-search-empty"), Attr("data-testid", "budgets-search-empty"),
				Attr("role", "status"), uistate.T("budgets.searchNoMatch", query))
		}
	} else if props.Attention != "" && len(visible) == 0 {
		matchNote = ui.CreateElement(budgetFilterEmpty, budgetAttentionChipProps{OnClear: props.OnClearAttention})
	}
	members := ui.UseMemo(func() []domain.Member {
		return props.App.Members()
	}, revKey(props.App))
	budgetDefs := ui.UseMemo(func() []customfields.Def {
		return props.App.CustomFieldDefsFor("budget")
	}, revKey(props.App))
	start, end := props.Period.Range()
	unbudgeted := ui.CreateElement(unbudgetedStrip, unbudgetedStripProps{
		App: props.App, Base: props.View.Base, CatName: props.View.CatName,
		From: start, To: end, Label: props.Period.Label(), Historical: budgetWindowIsHistorical(end, time.Now()),
	})
	head := Div(css.Class("budlist-head"), searchBar,
		budgetMemberScopeNote(props.App, props.ActiveMemberID, len(props.View.Statuses)),
		ui.CreateElement(budgetToolbarContent, budgetToolbarProps{App: props.App}))

	var listNode ui.Node
	if props.Glance {
		glanceNode := ui.CreateElement(budgetGlanceTable, budgetGlanceTableProps{
			View: props.View, Statuses: visible, OnDrill: props.OnDrill,
		})
		listNode = WithKey(Div(css.Class("budget-glance-wrap"), Attr("data-testid", "budgets-list"), glanceNode),
			"bud-list-glance-"+props.Attention)
	} else {
		rows := ui.CreateElement(budgetListRows, budgetListRowsProps{
			App: props.App, View: props.View, Statuses: visible, Members: members,
			BudgetDefs: budgetDefs, Compact: props.Compact,
			OnDrill: props.OnDrill, OnViewTodos: props.OnViewTodos,
		})
		listClass := "budget-grid"
		if props.Compact {
			listClass = "budget-clist"
		}
		listNode = WithKey(Div(ClassStr(listClass), Attr("data-testid", "budgets-list"), rows),
			"bud-list-"+props.Attention)
	}
	return Div(css.Class("bud-list-body"), head, filterBar, budgetIncompleteNotice(props.View.Incomplete), attentionChip, matchNote,
		listNode, unbudgeted)
}

type budgetHealthFilterBarProps struct {
	Statuses       []budgeting.Status
	Active         string
	OnSelect       func(string)
	Glance         bool
	OnToggleGlance func()
}

func budgetHealthFilterBar(props budgetHealthFilterBarProps) ui.Node {
	selectAll := ui.UseEvent(Prevent(func() {
		if props.OnSelect != nil {
			props.OnSelect(string(budgetview.FilterAll))
		}
	}))
	selectAttn := ui.UseEvent(Prevent(func() {
		if props.OnSelect != nil {
			props.OnSelect(string(budgetview.FilterNeedsAttention))
		}
	}))
	selectOver := ui.UseEvent(Prevent(func() {
		if props.OnSelect != nil {
			props.OnSelect(string(budgetview.FilterOver))
		}
	}))
	selectOK := ui.UseEvent(Prevent(func() {
		if props.OnSelect != nil {
			props.OnSelect(string(budgetview.FilterOnTrack))
		}
	}))
	toggleGlance := ui.UseEvent(Prevent(func() {
		if props.OnToggleGlance != nil {
			props.OnToggleGlance()
		}
	}))

	onAll, onAttention := OnClick(selectAll), OnClick(selectAttn)
	onOver, onOnTrack := OnClick(selectOver), OnClick(selectOK)
	onGlance := OnClick(toggleGlance)
	sortAtom := uistate.UseBudgetSort()
	sortKey := sortAtom.Get()
	onListSort := ui.UseEvent(func(v string) {
		sortAtom.Set(v)
	})
	onListSortChange := OnChange(onListSort)

	summary := budgetview.BuildHeroSummary(props.Statuses, 0, 0, 0, false, false)
	if summary.Total == 0 {
		return Fragment()
	}
	active := budgetview.NormalizeHealthFilter(props.Active)
	pill := func(id, label, tone string, count int, isOn bool, onClick PropOption) ui.Node {
		cls := "bud-filter-pill"
		if isOn {
			cls += " is-on"
		}
		if tone != "" {
			cls += " is-tone-" + tone
		}
		return Button(ClassStr(cls), Type("button"),
			Attr("data-testid", id),
			Attr("aria-pressed", ariaBool(isOn)),
			onClick,
			Span(label),
			Span(css.Class("bud-filter-count"), strconv.Itoa(count)),
		)
	}
	var filterCluster ui.Node = Fragment()
	if summary.Total >= 2 {
		filterCluster = Div(css.Class("bud-filter-left"),
			Span(css.Class("bud-filter-label"), uistate.T("budgetsGlance.filterLabel")),
			Div(css.Class("bud-filter-group"), Attr("role", "group"), Attr("aria-label", uistate.T("budgetsGlance.filterAria")),
				pill("budgets-filter-all", uistate.T("budgetsGlance.filterAll"), "", summary.Total, active == budgetview.FilterAll, onAll),
				If(summary.NeedsAttention > 0, pill("budgets-filter-attention", uistate.T("budgetsGlance.filterAttention"), "warn", summary.NeedsAttention, active == budgetview.FilterNeedsAttention, onAttention)),
				If(summary.OverBudget > 0, pill("budgets-filter-over", uistate.T("budgetsGlance.filterOver"), "danger", summary.OverBudget, active == budgetview.FilterOver, onOver)),
				pill("budgets-filter-ontrack", uistate.T("budgetsGlance.filterOnTrack"), "up", summary.OnTrack, active == budgetview.FilterOnTrack, onOnTrack),
			),
		)
	}
	glanceCls := "bud-glance-toggle"
	if props.Glance {
		glanceCls += " is-on"
	}
	glanceBtn := Button(ClassStr(glanceCls), Type("button"),
		Attr("data-testid", "budgets-glance-toggle"),
		Attr("aria-pressed", ariaBool(props.Glance)),
		Title(uistate.T("budgetsGlance.glanceToggleTitle")),
		onGlance,
		uiw.Icon(icon.Reports, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
		Span(uistate.T("budgetsGlance.glanceToggle")),
	)
	sortInline := Label(css.Class("bud-sort-inline"),
		Span(css.Class("bud-filter-label"), uistate.T("budgets.sortLabel")),
		Select(css.Class("fctrl-select bud-sort-select"), Attr("data-testid", "budgets-list-sort"),
			Attr("aria-label", uistate.T("budgets.sortLabel")), onListSortChange,
			Option(Value(uistate.BudgetSortHealth), SelectedIf(sortKey == uistate.BudgetSortHealth), uistate.T("budgets.sortRiskBR2TB")),
			Option(Value(uistate.BudgetSortOverage), SelectedIf(sortKey == uistate.BudgetSortOverage), uistate.T("budgets.sortOverage")),
			Option(Value(uistate.BudgetSortNearOverage), SelectedIf(sortKey == uistate.BudgetSortNearOverage), uistate.T("budgets.sortNear")),
			Option(Value(uistate.BudgetSortUnderutilized), SelectedIf(sortKey == uistate.BudgetSortUnderutilized), uistate.T("budgets.sortUnderused")),
			Option(Value(uistate.BudgetSortAmount), SelectedIf(sortKey == uistate.BudgetSortAmount), uistate.T("budgets.sortAmount")),
			Option(Value(uistate.BudgetSortName), SelectedIf(sortKey == uistate.BudgetSortName), uistate.T("budgets.sortName")),
		),
	)
	return Div(css.Class("bud-filter-bar"), filterCluster, Div(css.Class("bud-filter-right"), sortInline, glanceBtn))
}

func budgetFilterEmpty(props budgetAttentionChipProps) ui.Node {
	clear := ui.UseEvent(Prevent(props.OnClear))
	return Div(css.Class("bud-filter-empty"), Attr("role", "status"), Attr("data-testid", "budgets-filter-empty"),
		P(css.Class(tw.TextDim), uistate.T("budgetsGlance.filterEmpty")),
		Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "budgets-filter-reset"),
			OnClick(clear), uistate.T("budgetsGlance.filterReset")),
	)
}

type budgetSearchHiddenByFilterProps struct {
	Query   string
	Filter  string
	OnClear func()
}

func budgetSearchHiddenByFilter(props budgetSearchHiddenByFilterProps) ui.Node {
	clear := ui.UseEvent(Prevent(props.OnClear))
	return Div(css.Class("bud-filter-empty", "budget-search-empty"), Attr("role", "status"), Attr("data-testid", "budgets-search-hidden-by-filter"),
		P(css.Class(tw.TextDim), uistate.T("budgets.searchHiddenByFilter", props.Filter, props.Query)),
		Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "budgets-search-show-all"),
			OnClick(clear), uistate.T("budgets.searchShowInAll", props.Query)),
	)
}

func budgetHealthFilterLabel(active string) string {
	switch budgetview.HealthFilter(active) {
	case budgetview.FilterNeedsAttention:
		return uistate.T("budgetsGlance.filterAttention")
	case budgetview.FilterOver:
		return uistate.T("budgetsGlance.filterOver")
	case budgetview.FilterOnTrack:
		return uistate.T("budgetsGlance.filterOnTrack")
	default:
		return active
	}
}

type budgetListSearchFieldProps struct {
	Count    int
	Value    string
	OnSearch func(string)
}

func budgetListSearchField(props budgetListSearchFieldProps) ui.Node {
	onInput := ui.UseEvent(func(value string) { props.OnSearch(value) })
	onInputProp := OnInput(onInput)
	if !budgetListSearchVisible(props.Count) {
		return Fragment()
	}
	return Div(css.Class("budget-search"),
		uiw.Icon(icon.Search, css.Class("budget-search-icon", tw.ShrinkO, tw.W4, tw.H4)),
		Input(css.Class("field budget-search-input"), Type("text"), Attr("data-testid", "budgets-search"),
			Attr("aria-label", uistate.T("budgets.searchLabel")), Placeholder(uistate.T("budgets.searchPlaceholder")),
			onInputProp, uiw.FieldValue(props.Value)))
}

type budgetAttentionChipProps struct{ OnClear func() }

func budgetAttentionChip(props budgetAttentionChipProps) ui.Node {
	clear := ui.UseEvent(Prevent(props.OnClear))
	clearOnClick := OnClick(clear)
	return Div(css.Class("budget-search-empty", tw.Flex, tw.ItemsCenter, tw.Gap2),
		Attr("data-testid", "budgets-attention-chip"), Attr("role", "status"),
		Span(uistate.T("bud2.attentionFilter")),
		Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "budgets-attention-clear"),
			Title(uistate.T("budgets.attentionClear")), clearOnClick, uistate.T("budgets.attentionClear")))
}
