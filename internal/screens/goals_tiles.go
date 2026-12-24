// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	goalsvc "github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/goalview"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/smart"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type goalSummaryProps struct{ App *appstate.App }
type goalToolbarProps struct{ App *appstate.App }
type goalListProps struct{ App *appstate.App }

// --- goal-summary ----------------------------------------------------------------

// goalSummaryWidget is the glanceable status hero at the top of /goals: an
// instant verdict headline ("4 of 5 goals need a plan" / "All 5 goals are on
// track"), a proportional health pulse bar, 4 balanced KPI cards (On track,
// Needs a plan, Funded so far, Overall progress with a dedicated progress
// track), and quiet scope/explainer notes underneath. Renders nothing when
// there are no goals (the list tile owns the empty CTA).
func goalSummaryWidget(props goalSummaryProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := props.App
	activeMemberID := uistate.UseActiveMember().Get()
	v := computeGoalView(app, activeMemberID)
	if len(v.All) == 0 {
		return Fragment()
	}
	smartSettings := uistate.LoadSmartSettings()
	hero := goalview.BuildHeroSummary(v)

	saved := v.SavedTotal
	setAside := v.SetAsideMin
	funded := v.FundedTotal
	target := v.TargetTotal
	fillW := v.OverallPct

	needsTone := "is-up"
	needsSub := uistate.T("goalsGlance.kpiNeedsPlanZero")
	if hero.NeedsPlanCount > 0 {
		if len(hero.Unknown) > 0 {
			needsSub = uistate.T("goalsGlance.kpiNeedsPlanSubUnknown", hero.RiskCount, hero.WatchCount, len(hero.Unknown))
		} else {
			needsSub = uistate.T("goalsGlance.kpiNeedsPlanSub", hero.RiskCount, hero.WatchCount)
		}
		if hero.RiskCount > 0 {
			needsTone = "is-down"
		} else {
			needsTone = "is-warn"
		}
	} else if len(hero.Unknown) > 0 {
		needsSub = uistate.T("goalsGlance.kpiNeedsPlanUnknown", len(hero.Unknown))
		needsTone = "is-warn"
	}
	onTrackTone := ""
	if hero.OnTrackCount > 0 {
		onTrackTone = "is-up"
	}

	var pulseStrip ui.Node = Fragment()
	if hero.TotalOpen > 0 {
		pulseAria := uistate.T("goalsGlance.pulseAria", hero.OnTrackCount, hero.WatchCount, hero.RiskCount)
		if len(hero.Unknown) > 0 {
			pulseAria = uistate.T("goalsGlance.pulseAriaUnknown", hero.OnTrackCount, hero.WatchCount, hero.RiskCount, len(hero.Unknown))
		}
		pulseStrip = Div(css.Class("goals-pulse"),
			Div(css.Class("goals-pulse-bar"),
				Attr("role", "img"),
				Attr("aria-label", pulseAria),
				If(hero.OnTrackPct > 0, Div(css.Class("goals-pulse-seg", "is-ontrack"), Style(map[string]string{"width": fmt.Sprintf("%d%%", hero.OnTrackPct)}))),
				If(hero.WatchPct > 0, Div(css.Class("goals-pulse-seg", "is-watch"), Style(map[string]string{"width": fmt.Sprintf("%d%%", hero.WatchPct)}))),
				If(hero.RiskPct > 0, Div(css.Class("goals-pulse-seg", "is-risk"), Style(map[string]string{"width": fmt.Sprintf("%d%%", hero.RiskPct)}))),
			),
			Div(css.Class("goals-pulse-legend"),
				Span(css.Class("goals-pulse-item"), Span(css.Class("goals-pulse-dot", "is-ontrack"), Attr("aria-hidden", "true")), uistate.T("goalsGlance.pulseOnTrack", hero.OnTrackCount)),
				Span(css.Class("goals-pulse-item"), Span(css.Class("goals-pulse-dot", "is-watch"), Attr("aria-hidden", "true")), uistate.T("goalsGlance.pulseWatch", hero.WatchCount)),
				Span(css.Class("goals-pulse-item"), Span(css.Class("goals-pulse-dot", "is-risk"), Attr("aria-hidden", "true")), uistate.T("goalsGlance.pulseRisk", hero.RiskCount)),
				If(len(hero.Unknown) > 0, Span(css.Class("goals-pulse-item"), Span(css.Class("goals-pulse-dot", "is-unknown"), Attr("aria-hidden", "true")), uistate.T("goalsGlance.pulseUnknown", len(hero.Unknown)))),
				If(hero.HasMonthlyNeeded, Span(css.Class("goals-pulse-pace"), uistate.T("goalsGlance.kpiMonthlyPace")+": ", Strong(fmtMoney(hero.MonthlyNeededTotal)))),
			),
		)
	}

	pillTone := uiw.PillNeutral
	switch hero.Tone {
	case goalview.HeroTonePositive:
		pillTone = uiw.PillPositive
	case goalview.HeroToneAttention:
		pillTone = uiw.PillAttention
	case goalview.HeroToneDanger:
		pillTone = uiw.PillDanger
	}

	body := Div(ClassStr("goals-hero goals-hero-"+string(hero.Tone)), Attr("data-testid", "goals-hero"),
		Div(css.Class("goals-hero-top"),
			Div(css.Class("goals-hero-heading"),
				P(css.Class("goals-hero-eyebrow"), uistate.T("goalsGlance.eyebrow")),
				H2(css.Class("goals-hero-title", tw.FontDisplay), uistate.T(hero.HeadlineKey, hero.HeadlineArgs...)),
				P(css.Class("goals-hero-sub"), uistate.T(hero.SubKey, hero.SubArgs...)),
			),
			uiw.Pill(uiw.PillProps{
				Label:  uistate.T(hero.StatusPillKey),
				Tone:   pillTone,
				TestID: "goals-hero-pill",
			}),
		),
		pulseStrip,
		Div(css.Class("goals-hero-kpis"),
			Div(css.Class("goals-hero-kpi"),
				Span(css.Class("goals-hero-kpi-k"), uistate.T("goalsGlance.kpiOnTrack")),
				Span(ClassStr("goals-hero-kpi-v "+tw.Fold(tw.FontDisplay)+" "+onTrackTone), fmt.Sprintf("%d", hero.OnTrackCount)),
				Span(css.Class("goals-hero-kpi-sub"), uistate.T("goalsGlance.kpiOnTrackSub", hero.TotalOpen)),
			),
			Div(css.Class("goals-hero-kpi"),
				Span(css.Class("goals-hero-kpi-k"), uistate.T("goalsGlance.kpiNeedsPlan")),
				Span(ClassStr("goals-hero-kpi-v "+tw.Fold(tw.FontDisplay)+" "+needsTone), fmt.Sprintf("%d", hero.NeedsPlanCount)),
				Span(css.Class("goals-hero-kpi-sub"), needsSub),
			),
			Div(css.Class("goals-hero-kpi"),
				Span(css.Class("goals-hero-kpi-k"), uistate.T("goals.fundedSoFar")),
				Span(css.Class("goals-hero-kpi-v", "is-up", tw.FontDisplay), Attr("data-testid", "goal-summary-funded"), fmtMoney(funded)),
				Span(css.Class("goals-hero-kpi-sub"), Attr("data-testid", "goal-summary-split"),
					uistate.T("goals.fundedSplit", fmtMoney(saved), fmtMoney(setAside))),
			),
			Div(css.Class("goals-hero-kpi"),
				Div(css.Class("goals-hero-kpi-k "+tw.Fold(tw.InlineFlex, tw.ItemsCenter, tw.Gap1)),
					uistate.T("goals.overallProgress"),
					smartTooltipFor(smartSettings, "goal-progress", uistate.T("goals.overallProgress"), uistate.T("smart.tipGoalProgress")),
				),
				Span(css.Class("goals-hero-kpi-v", tw.FontDisplay), fmt.Sprintf("%d%%", v.OverallPct)),
				Span(css.Class("goals-hero-kpi-sub"), uistate.T("goalsGlance.kpiOfTarget", fmtMoney(target))),
				Div(css.Class("goals-hero-progress-track"),
					Div(css.Class("goals-hero-progress-fill"),
						Attr("role", "img"),
						Attr("aria-label", fmt.Sprintf("%s: %d%%", uistate.T("goals.overallProgress"), fillW)),
						Attr("style", fmt.Sprintf("width:%d%%", fillW)))),
			),
		),
		Div(css.Class("goals-hero-foot"),
			fundScopeNote(v),
			If(len(v.ExcludedCurrencies) > 0,
				P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "goal-summary-excluded-currencies"),
					uistate.T("goals.summaryExcludedCurrencies", strings.Join(v.ExcludedCurrencies, ", ")))),
			P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "goals-saved-explainer"),
				uistate.T("goals.savedVsSetAside")),
		),
	)
	return uiw.Widget(uiw.WidgetProps{
		ID: "goal-summary", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
}

// --- goal-toolbar ----------------------------------------------------------------

// goalToolbarWidget is the structured command bar:
//   - Row 1 (.goals-bar-head): Goals/Earmarks view switcher on the left, primary &
//     secondary actions (Compare, Round-ups, Add goal) pinned cleanly to the right.
//   - Row 2 (.goals-bar-sub, Goals view only): status filter segmented rail on the
//     left and "Sort by" picker pinned to the right — unified control geometry with
//     no awkward mid-row wrapping.
func goalToolbarWidget(props goalToolbarProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	sortAtom := uistate.UseGoalSort()
	viewAtom := uistate.UseGoalsView()
	filterAtom := uistate.UseGoalHealthFilter()
	activeMemberID := uistate.UseActiveMember().Get()
	addGoal := ui.UseEvent(Prevent(func() { uistate.SetAddTarget("goal") }))
	onSort := ui.UseEvent(func(e ui.Event) { sortAtom.Set(e.GetValue()) })
	compareAtom := uistate.UseGoalCompareOpen()
	openCompare := ui.UseEvent(Prevent(func() { compareAtom.Set(true) }))
	sortVal := sortAtom.Get()
	view := viewAtom.Get()
	activeFilter := goalview.NormalizeHealthFilter(filterAtom.Get())

	var totalOpen, needsCount, onTrackCount int
	var hasCounts bool
	if props.App != nil {
		v := computeGoalView(props.App, activeMemberID)
		if len(v.All) > 0 {
			hero := goalview.BuildHeroSummary(v)
			totalOpen = hero.TotalOpen
			needsCount = hero.NeedsPlanCount
			onTrackCount = hero.OnTrackCount
			hasCounts = hero.TotalOpen > 0
		}
	}

	toolbar := Div(css.Class("goals-toolbar-card"),
		Attr("role", "region"), Attr("aria-label", uistate.T("goals.toolbarLabel")),
		Div(css.Class("goals-bar-head"),
			uiw.SegmentedControl(uiw.SegmentedControlProps{
				Tabs: true, Label: uistate.T("goals.toolbarLabel"), Class: "goals-tabs",
				ButtonClass: "goals-tab", ActiveClass: "is-active", Selected: view,
				Options: []uiw.SegmentOption{
					{Key: uistate.GoalsViewGoals, Label: uistate.T("goals.viewGoals"), TestID: "goals-tab-goals"},
					{Key: uistate.GoalsViewEarmarks, Label: uistate.T("goals.viewEarmarks"), TestID: "goals-tab-earmarks"},
				},
				OnSelect: viewAtom.Set,
			}),
			Div(css.Class("goals-bar-actions"),
				// Goal-vs-goal comparison (flip modal): pick two goals, read the figures
				// side by side.
				uiw.ToolButton(uiw.ToolButtonProps{
					Label: uistate.T("goalcompare.button"), Icon: icon.Scale,
					Title: uistate.T("goalcompare.title"), TestID: "goals-compare-btn",
				}, Attr("aria-haspopup", "dialog"), OnClick(openCompare)),
				// TX11: round-up config lives in the goals toolbar (flip modal, staged Save/Cancel).
				roundupConfigToolbarButton(),
				uiw.ToolButton(uiw.ToolButtonProps{
					Label: uistate.T("goals.addGoal"), Icon: icon.Plus, Variant: "primary",
					Title: uistate.T("goals.add"), TestID: "goals-add",
				}, OnClick(addGoal)),
			),
		),
		If(view == uistate.GoalsViewGoals, Div(css.Class("goals-bar-sub"),
			Div(css.Class("goals-filter-row"),
				Span(css.Class("goals-filter-label"), uistate.T("goalsGlance.filterShow")),
				uiw.SegmentedControl(uiw.SegmentedControlProps{
					Tabs: false, Label: uistate.T("goalsGlance.filterAria"),
					Class: "goals-filter-group", ButtonClass: "goals-filter-pill",
					ActiveClass: "is-on", CountClass: "goals-filter-count",
					Selected: string(activeFilter),
					Options: []uiw.SegmentOption{
						{Key: string(goalview.FilterAll), Label: uistate.T("goalsGlance.filterAll"), TestID: "goals-filter-all", Count: totalOpen, ShowCount: hasCounts},
						{Key: string(goalview.FilterNeedsPlan), Label: uistate.T("goalsGlance.filterNeedsPlan"), TestID: "goals-filter-needs-plan", Class: "is-tone-warn", Count: needsCount, ShowCount: hasCounts},
						{Key: string(goalview.FilterOnTrack), Label: uistate.T("goalsGlance.filterOnTrack"), TestID: "goals-filter-on-track", Class: "is-tone-up", Count: onTrackCount, ShowCount: hasCounts},
					},
					OnSelect: filterAtom.Set,
				}),
			),
			Label(css.Class("fctrl", "goals-sort-ctrl"),
				uiw.Icon(icon.List, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
				Span(css.Class("fctrl-label"), uistate.T("goals.sortLabel")),
				Select(css.Class("fctrl-select"), Attr("data-testid", "goals-sort"),
					Attr("aria-label", uistate.T("goals.sortLabel")), Title(uistate.T("goals.sortLabel")), OnChange(onSort),
					Option(Value(uistate.GoalSortActionable), SelectedIf(sortVal == uistate.GoalSortActionable), uistate.T("goals.sortActionable")),
					Option(Value(uistate.GoalSortClosest), SelectedIf(sortVal == uistate.GoalSortClosest), uistate.T("goals.sortClosest")),
					Option(Value(uistate.GoalSortFarthest), SelectedIf(sortVal == uistate.GoalSortFarthest), uistate.T("goals.sortFarthest")),
					Option(Value(uistate.GoalSortComplexity), SelectedIf(sortVal == uistate.GoalSortComplexity), uistate.T("goals.sortComplexity")),
					Option(Value(uistate.GoalSortDeadline), SelectedIf(sortVal == uistate.GoalSortDeadline), uistate.T("goals.sortDeadline")),
					Option(Value(uistate.GoalSortName), SelectedIf(sortVal == uistate.GoalSortName), uistate.T("goals.sortName")),
					Option(Value(uistate.GoalSortPriority), SelectedIf(sortVal == uistate.GoalSortPriority), uistate.T("goals.sortPriority")),
				),
			),
		)),
	)
	return uiw.Widget(uiw.WidgetProps{
		ID: "goal-toolbar", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: toolbar,
	})
}

// --- goal-list -------------------------------------------------------------------

// goalListWidget is the rows tile: the sinking-funds card, the active-goals list (or
// the first-run empty-state CTA), and the collapsible achieved card. It owns the goal
// mutation closures (delete/archive/save/contribute) and the drill/redirect nav.
func goalListWidget(props goalListProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := props.App
	nav := router.UseNavigate()
	txFilter := uistate.UseTxFilter()
	activeMemberID := uistate.UseActiveMember().Get()
	errMsg := ui.UseState("")
	achievedOpen := ui.UseState(true)
	toggleAchieved := ui.UseEvent(Prevent(func() { achievedOpen.Set(!achievedOpen.Get()) }))
	goalSort := uistate.UseGoalSort().Get()
	goalsView := uistate.UseGoalsView().Get()
	filterAtom := uistate.UseGoalHealthFilter()
	healthFilter := goalview.NormalizeHealthFilter(filterAtom.Get())
	clearFilter := ui.UseEvent(Prevent(func() { filterAtom.Set(string(goalview.FilterAll)) }))
	pr := uistate.UsePrefs().Get()

	if goalsView == uistate.GoalsViewEarmarks {
		return uiw.Widget(uiw.WidgetProps{
			ID: "goal-list", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
			Body: ui.CreateElement(goalEarmarksManager, goalEarmarksProps{App: app}),
		})
	}

	v := computeGoalView(app, activeMemberID)

	viewAccountTxns := func(accountID string) {
		f := uistate.TxFilter{Account: accountID}.Normalize()
		txFilter.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}
	redirectToAllocate := func() { nav.Navigate(uistate.RoutePath("/allocate")) }

	deleteGoal := func(goalID string) {
		name := uistate.T("goals.thisGoal")
		for _, g := range app.Goals() {
			if g.ID == goalID && g.Name != "" {
				name = g.Name
				break
			}
		}
		uistate.ConfirmModal(uistate.T("goals.deleteConfirm", name), true, func(ok bool) {
			if !ok {
				return
			}
			focusIdx := consumeRowDeleteFocus()
			if err := app.DeleteGoal(goalID); err != nil {
				errMsg.Set(err.Error())
				return
			}
			uistate.BumpDataRevision()
			// Reversible in one click even after the confirm (global snapshot undo).
			uistate.PostUndoable(uistate.T("goals.deletedToast", name))
			focusRowAfterDelete(".goal-list", "[data-testid^='goal-row-']", focusIdx)
		})
	}
	archiveGoal := func(goalID string, archive bool) {
		if err := app.ArchiveGoal(goalID, archive); err != nil {
			errMsg.Set(err.Error())
			return
		}
		uistate.BumpDataRevision()
	}
	// C401: move a goal's deadline to a date it could actually be met by. One
	// write, undoable through the normal edit path, and it posts a notice naming
	// the new date — a silent date change on a click would be the app deciding
	// something on the household's behalf without telling them.
	retargetGoal := func(goalID string, to time.Time) {
		for _, g := range app.Goals() {
			if g.ID != goalID {
				continue
			}
			was := g.TargetDate
			g.TargetDate = to
			if err := app.PutGoal(g); err != nil {
				errMsg.Set(err.Error())
				return
			}
			pr := uistate.LoadPrefs()
			uistate.PostNotice(uistate.T("goals.retargetedNotice",
				g.Name, pr.FormatDate(was), pr.FormatDate(to)), false)
			uistate.BumpDataRevision()
			return
		}
	}
	undoContribution := func(goalID string) {
		host, err := uistate.Kernel()
		if err != nil {
			errMsg.Set(uistate.KernelProblem(err))
			return
		}
		back, err := host.OldGoals.TakeBackLast(context.Background(), goalID)
		if err != nil {
			errMsg.Set(uistate.KernelProblem(err))
			return
		}
		if back.Amount != nil {
			uistate.PostNotice(uistate.T("goals.undoneToast", fmtMoney(*back.Amount)), false)
		}
	}
	resetGoal := func(goalID string) {
		name := uistate.T("goals.thisGoal")
		for _, g := range app.Goals() {
			if g.ID == goalID && g.Name != "" {
				name = g.Name
				break
			}
		}
		uistate.ConfirmModal(uistate.T("goals.resetConfirm", name), true, func(ok bool) {
			if !ok {
				return
			}
			for _, g := range app.Goals() {
				if g.ID != goalID {
					continue
				}
				if err := app.ResetGoalToZero(g); err != nil {
					errMsg.Set(err.Error())
					return
				}
				uistate.BumpDataRevision()
				// Resetting wipes the contribution history — make it one-click reversible.
				uistate.PostUndoable(uistate.T("goals.resetToast", name))
				return
			}
		})
	}
	overbooked := v.Overbooked
	rowForU := func(g domain.Goal, fundSetAside int64, catName string, urgency goalsvc.PlanUrgency) ui.Node {
		model := v.Rows[g.ID]
		return ui.CreateElement(GoalRow, goalRowProps{
			Goal: g, Accounts: v.Accounts, Members: v.Members, Model: &model,
			OnDelete:       deleteGoal,
			OnDrillAccount: viewAccountTxns, OnArchive: archiveGoal, OnRetarget: retargetGoal,
			OnRedirect:         redirectToAllocate,
			OnUndoContribution: undoContribution, OnResetGoal: resetGoal,
			FundSetAside: fundSetAside, LinkedCategoryName: catName,
			EarmarkOverbooked: overbooked[g.ID],
			Health:            v.Health[g.ID],
			Base:              v.Base,
			PlanUrgency:       urgency,
		})
	}
	rowFor := func(g domain.Goal, fundSetAside int64, catName string) ui.Node {
		return rowForU(g, fundSetAside, catName, goalsvc.UrgencyNone)
	}

	now := time.Now()
	smartSettings := uistate.LoadSmartSettings()

	// "Needs a plan" partitioning (2026-07-19 Watch-first ordering): the goals that
	// need a decision now — missed deadlines, plus the Watch / At-risk pace verdicts
	// pulled up out of the active and sinking-fund lists — lead the page so the
	// actionable items are in the first viewport instead of sitting below healthy
	// funds. This ONLY reorders: each card is the same GoalRow with the same pace
	// badge and reason; the verdicts come straight from v.Health (goalview.Health),
	// never recomputed. Pulled goals are filtered OUT of the healthy sections below so
	// nothing renders twice.
	type planEntry struct {
		g      domain.Goal
		missed bool
	}
	var planEntries []planEntry
	missedByID := make(map[string]bool, len(v.Missed))
	for _, g := range v.Missed {
		missedByID[g.ID] = true
		planEntries = append(planEntries, planEntry{g: g, missed: true})
	}
	for _, g := range v.Active {
		if healthNeedsPlan(v.Health[g.ID].Health) {
			planEntries = append(planEntries, planEntry{g: g})
		}
	}
	for _, g := range v.Fund {
		if healthNeedsPlan(v.Health[g.ID].Health) {
			planEntries = append(planEntries, planEntry{g: g})
		}
	}
	// Lifecycle sections belong to the default actionable view. An explicit
	// sort spans every open goal, rather than pinning a differently named section
	// ahead of the user's selected ordering.
	if goalSort != uistate.GoalSortActionable {
		planEntries = nil
	} else {
		// Within the default "Most actionable" sort: missed → at risk → watch (the coarse
		// verdict rank), then — crucially, since a whole cluster can share the Watch
		// verdict — by the finer how-far-behind grade so the worst stretch leads instead
		// of an arbitrary order. Both are pure reads of figures already on v.Health.
		urgencyOf := func(e planEntry) goalsvc.PlanUrgency {
			if e.missed {
				return goalsvc.UrgencyNone
			}
			p := v.Health[e.g.ID]
			return goalsvc.ClassifyPlanUrgency(p.RequiredMinor, p.SurplusMinor, p.FairMinor)
		}
		sort.SliceStable(planEntries, func(i, j int) bool {
			ri := needsPlanRank(planEntries[i].missed, v.Health[planEntries[i].g.ID].Health)
			rj := needsPlanRank(planEntries[j].missed, v.Health[planEntries[j].g.ID].Health)
			if ri != rj {
				return ri < rj
			}
			ui, uj := urgencyOf(planEntries[i]).Rank(), urgencyOf(planEntries[j]).Rank()
			if ui != uj {
				return ui < uj
			}
			return goalsvc.LessForList(planEntries[i].g, planEntries[j].g)
		})
	}

	// Healthy remainders for the default sections below.
	var healthyActive []domain.Goal
	for _, g := range v.Active {
		if !healthNeedsPlan(v.Health[g.ID].Health) {
			healthyActive = append(healthyActive, g)
		}
	}
	var healthyFund []domain.Goal
	for _, g := range v.Fund {
		if !healthNeedsPlan(v.Health[g.ID].Health) {
			healthyFund = append(healthyFund, g)
		}
	}
	knownOnly := func(list []domain.Goal) []domain.Goal {
		out := list[:0]
		for _, g := range list {
			if v.Rows[g.ID].Evaluation.Err == nil {
				out = append(out, g)
			}
		}
		return out
	}
	if goalSort != uistate.GoalSortActionable {
		healthyActive = goalview.OrderedOpen(v, goalSort, now)
		if healthFilter != goalview.FilterAll {
			filtered := healthyActive[:0]
			for _, g := range healthyActive {
				if healthFilter == goalview.FilterOnTrack && v.Rows[g.ID].Evaluation.Err != nil {
					continue
				}
				if goalview.MatchesHealthFilter(healthFilter, missedByID[g.ID], v.Health[g.ID].Health) {
					filtered = append(filtered, g)
				}
			}
			healthyActive = filtered
		}
		healthyFund = nil
	} else {
		if healthFilter == goalview.FilterNeedsPlan {
			healthyActive = nil
			healthyFund = nil
		} else if healthFilter == goalview.FilterOnTrack {
			planEntries = nil
			healthyActive = knownOnly(healthyActive)
			healthyFund = knownOnly(healthyFund)
		}
	}

	rowForPlan := func(e planEntry) ui.Node {
		g := e.g
		// The urgency grade drives the differentiated badge; missed goals keep their
		// own "Overdue" badge (UrgencyNone), so only behind-schedule stretch goals get
		// the Far behind / Slipping / Watch label.
		urgency := goalsvc.UrgencyNone
		if !e.missed {
			p := v.Health[g.ID]
			urgency = goalsvc.ClassifyPlanUrgency(p.RequiredMinor, p.SurplusMinor, p.FairMinor)
		}
		if g.IsSinkingFund {
			return rowForU(g, v.Rows[g.ID].Evaluation.MonthlyNeeded.Amount, categoryNameByID(v.Categories, g.CategoryID), urgency)
		}
		return rowForU(g, 0, "", urgency)
	}

	// The "Needs a plan" lead card.
	var needsPlanSection ui.Node = Fragment()
	if len(planEntries) > 0 {
		planRows := MapKeyed(planEntries, func(e planEntry) any { return e.g.ID }, func(e planEntry) ui.Node {
			return rowForPlan(e)
		})
		needsPlanSection = uiw.Card(uiw.CardProps{
			ClassParts: []any{"goals-sec-card", "goals-sec-needsplan"},
			Attrs:      []any{Attr("aria-label", uistate.T("goals.needsPlanSection")), Attr("data-testid", "goals-needsplan-section")},
			Header: H2(css.Class("card-title", "goals-needsplan-title"),
				uistate.T("goals.needsPlanSection"),
				Span(css.Class("goal-count-inline"), Attr("data-testid", "goals-needsplan-count"), fmt.Sprintf(" · %d", len(planEntries))),
			),
			Body: Fragment(
				P(css.Class("goals-sec-hint"), uistate.T("goals.needsPlanHint")),
				Div(css.Class("goal-list"), planRows),
			),
		})
	}

	// Sinking funds card (healthy funds only — the rest lead in "Needs a plan").
	var fundsSection ui.Node = Fragment()
	if len(healthyFund) > 0 {
		fundRows := MapKeyed(healthyFund, func(g domain.Goal) any { return g.ID }, func(g domain.Goal) ui.Node {
			return rowFor(g, v.Rows[g.ID].Evaluation.MonthlyNeeded.Amount, categoryNameByID(v.Categories, g.CategoryID))
		})
		fundsSection = uiw.Card(uiw.CardProps{
			ClassParts: []any{"goals-sec-card", "goals-sec-funds"},
			Attrs:      []any{Attr("aria-label", uistate.T("goals.fundsSection"))},
			Header: H2(css.Class("card-title"),
				uistate.T("goals.fundsSection"),
				Span(css.Class("goal-count-inline"), Attr("data-testid", "goals-funds-count"), fmt.Sprintf(" · %d", len(healthyFund))),
			),
			Body: Fragment(
				P(css.Class("goals-sec-hint"), uistate.T("goalsGlance.fundsSectionSub")),
				Div(css.Class("goal-list"), fundRows),
			),
		})
	}

	// Active goals list (healthy actives), or the first-run empty state. When every
	// active goal has been pulled up into "Needs a plan", the main list section is
	// omitted rather than showing an empty "Goals" heading.
	var listSection ui.Node = Fragment()
	hasAnyOpen := len(v.Active) > 0 || len(v.Fund) > 0 || len(v.Missed) > 0
	if !hasAnyOpen {
		in := buildSmartInput(app, pr.WeekStartWeekday())
		listSection = uiw.EntityListSection(uiw.EntityListSectionProps{
			Title: uistate.T("nav.goals"),
			Body: Fragment(
				ui.CreateElement(EmptyStateCTA, emptyCTAProps{Message: uistate.T("goals.empty"), CTALabel: uistate.T("goals.addFirst"), AddTarget: "goal", Icon: icon.Goals}),
				smartEmptyStateFor(smartSettings, smart.PageGoals, in),
			),
		})
	} else if len(healthyActive) > 0 {
		rows := MapKeyed(healthyActive, func(g domain.Goal) any { return g.ID }, func(g domain.Goal) ui.Node {
			if goalSort != uistate.GoalSortActionable {
				return rowForPlan(planEntry{g: g, missed: missedByID[g.ID]})
			}
			return rowFor(g, 0, "")
		})
		var secHint ui.Node = Fragment()
		if goalSort == uistate.GoalSortActionable {
			hintKey := "goalsGlance.healthySectionSub"
			for _, g := range healthyActive {
				if v.Rows[g.ID].Evaluation.Err != nil {
					hintKey = "goalsGlance.healthySectionSubUnknown"
					break
				}
			}
			secHint = P(css.Class("goals-sec-hint"), uistate.T(hintKey))
		}
		listSection = uiw.Card(uiw.CardProps{
			ClassParts: []any{"goals-sec-card", "goals-sec-healthy"},
			Attrs:      []any{Attr("aria-label", uistate.T("nav.goals"))},
			Header: H2(css.Class("card-title"),
				uistate.T("nav.goals"),
				Span(css.Class("goal-count-inline"), fmt.Sprintf(" · %d", len(healthyActive))),
			),
			Body: Fragment(
				secHint,
				Div(css.Class("goal-list"), rows),
			),
		})
	} else if len(planEntries) == 0 && len(healthyFund) == 0 && healthFilter != goalview.FilterAll {
		listSection = uiw.Card(uiw.CardProps{
			ClassParts: []any{"goals-sec-card"},
			Body: Div(css.Class("goals-filter-empty"),
				P(css.Class("t-body", tw.TextDim), uistate.T("goalsGlance.filterEmpty")),
				Button(css.Class("btn btn-tool"), Type("button"), Attr("data-testid", "goals-filter-reset"),
					OnClick(clearFilter), uistate.T("goalsGlance.filterShowAll")),
			),
		})
	}

	// Collapsible achieved card.
	var achievedSection ui.Node = Fragment()
	if len(v.Achieved) > 0 {
		achievedSection = uiw.Card(uiw.CardProps{
			ClassParts: []any{"goals-sec-card"},
			Attrs:      []any{Attr("aria-label", uistate.T("goals.achieved"))},
			Header: H2(css.Class("card-title"),
				Button(css.Class("btn"), Type("button"),
					Attr("aria-expanded", fmt.Sprintf("%t", achievedOpen.Get())),
					Attr("aria-controls", "goals-achieved-list"), OnClick(toggleAchieved),
					uistate.T("goals.achieved"),
					Span(css.Class("goal-count-inline"), uistate.T("goals.achievedCount", len(v.Achieved))),
				),
			),
			Body: ui.If(achievedOpen.Get(), func() ui.Node {
				achievedRows := MapKeyed(v.Achieved, func(g domain.Goal) any { return g.ID }, func(g domain.Goal) ui.Node {
					return rowFor(g, 0, "")
				})
				return Div(css.Class("goal-list"), Attr("id", "goals-achieved-list"), achievedRows)
			}),
		})
	}

	var body ui.Node = Div(css.Class("goals-stack"),
		Div(css.Class("goals-ops-strip"),
			ui.CreateElement(goalsWaterfallCard),
			// #65: shared-claim conflicts, the next-paycheck preview, and the payday
			// funding-order control (each self-gates to nothing when not applicable).
			ui.CreateElement(goalConflictStrip, struct{}{}),
			ui.CreateElement(goalsPaycheckPreviewCard, struct{}{}),
			ui.CreateElement(goalsFundingOrderCard, struct{}{}),
		),
		// "Needs a plan" leads — missed deadlines plus the Watch / At-risk goals pulled
		// up from the active and fund lists, most-severe first — so the goals needing a
		// decision (re-date, re-fund, or archive) never hide below the healthy list.
		needsPlanSection,
		fundsSection,
		listSection,
		If(errMsg.Get() != "", P(css.Class("err"), Attr("role", "alert"), errMsg.Get())),
		achievedSection,
	)
	return uiw.Widget(uiw.WidgetProps{
		ID: "goal-list", Title: "", GridColumn: "1 / span 4", Draggable: false, Resizable: false, Preview: true,
		Body: body,
	})
}

// fundScopeNote is the one-line scope statement under the goals headline: which
// cards the totals count, and the sinking funds' own target when any exist.
func fundScopeNote(v goalView) ui.Node {
	if len(v.Fund) == 0 {
		return Fragment()
	}
	return P(css.Class("budget-sub"), Attr("data-testid", "goal-headline-scope"),
		Style(map[string]string{"margin": "var(--space-2) 0 0"}),
		uistate.T("goals.headlineScope", fmtMoney(v.FundTargetTotal)),
		If(len(v.FundExcludedCurrencies) > 0, Span(Attr("data-testid", "goal-funds-excluded"),
			uistate.T("goals.fundExcludedCurrencies", strings.Join(v.FundExcludedCurrencies, ", ")))))
}
