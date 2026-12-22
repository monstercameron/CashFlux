// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalcompare"
	goalsvc "github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/goaltrajectory"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// GoalCompareProps drives the goal-vs-goal compare form rendered inside the
// shell-root flip modal (GoalCompareHost). OnDone closes it.
type GoalCompareProps struct {
	App    *appstate.App
	OnDone func()
}

// goalCompareStats is one goal's comparable figures, all derived from the same
// services the goal card itself uses — so the comparison can never disagree
// with the cards.
type goalCompareStats struct {
	target, covered, toGo money.Money
	monthly               money.Money
	monthlySource         goalsvc.AssignmentSource
	pct                   int
	hasMonthly            bool
	unknown               bool
	projected             time.Time
	reachable             bool
	deadline              time.Time
	priority              int
}

type goalCompareOrderProps struct {
	GoalA, GoalB             domain.Goal
	MonthlyA, MonthlyB       money.Money
	RemainingA, RemainingB   money.Money
	HasMonthlyA, HasMonthlyB bool
}

func goalCompareOrderPanel(props goalCompareOrderProps) ui.Node {
	pool := goalcompare.PrepareMonthlyPool(props.MonthlyA, props.MonthlyB, props.HasMonthlyA && props.HasMonthlyB)
	switch {
	case !props.HasMonthlyA || !props.HasMonthlyB:
		return P(css.Class("muted"), Attr("data-testid", "goal-compare-order-none"),
			uistate.T("goalcompare.orderNeedsPlans"))
	case errors.Is(pool.Err, goalcompare.ErrMonthlyCurrencyMismatch):
		return P(css.Class("muted"), Attr("data-testid", "goal-compare-order-none"),
			uistate.T("goalcompare.orderNeedsOneCurrency"))
	case !pool.Available:
		return P(css.Class("muted"), Attr("data-testid", "goal-compare-order-unavailable"),
			uistate.T("goalcompare.orderPoolUnavailable"))
	}

	swap := goalcompare.Compare(pool.Amount.Amount,
		goalcompare.Fund{RemainingMinor: props.RemainingA.Amount, MonthlyCapMinor: props.MonthlyA.Amount},
		goalcompare.Fund{RemainingMinor: props.RemainingB.Amount, MonthlyCapMinor: props.MonthlyB.Amount})
	if !swap.Matters() {
		return P(css.Class("muted"), Attr("data-testid", "goal-compare-order-moot"),
			uistate.T("goalcompare.orderMoot"))
	}
	return Div(css.Class("goal-order-panel"), Attr("data-testid", "goal-compare-order"),
		Div(css.Class("gcmp-order-head"),
			H4(css.Class("gcmp-order-title"), uistate.T("goalcompare.orderTitle")),
			P(css.Class("gcmp-order-lede"), uistate.T("goalcompare.orderLede", fmtMoney(pool.Amount))),
		),
		Div(css.Class("gcmp-table-card"),
			Table(css.Class("goal-compare-table"),
				Thead(Tr(Th(uistate.T("goalsModal.compareMetric")), Th(props.GoalA.Name), Th(props.GoalB.Name))),
				Tbody(
					Tr(Td(css.Class("gcmp-metric"), uistate.T("goalcompare.orderAFirst", props.GoalA.Name)),
						Td(css.Class("gcmp-val"), Attr("data-testid", "goal-order-a-first-a"), landingLabel(swap.AFirst.First)),
						Td(css.Class("gcmp-val"), Attr("data-testid", "goal-order-a-first-b"), landingLabel(swap.AFirst.Second))),
					Tr(Td(css.Class("gcmp-metric"), uistate.T("goalcompare.orderBFirst", props.GoalB.Name)),
						Td(css.Class("gcmp-val"), Attr("data-testid", "goal-order-b-first-a"), landingLabel(swap.BFirst.Second)),
						Td(css.Class("gcmp-val"), Attr("data-testid", "goal-order-b-first-b"), landingLabel(swap.BFirst.First))),
				),
			),
		),
	)
}

func computeGoalCompareStats(g domain.Goal, now time.Time, rates currency.Rates) goalCompareStats {
	e := goalsvc.EvaluateGoal(g, goalsvc.TaskSummary{}, rates, now)
	covered := e.Coverage.Covered.Amount
	st := goalCompareStats{
		target:   g.TargetAmount,
		covered:  e.Coverage.Covered,
		toGo:     e.Coverage.Remaining,
		pct:      e.Coverage.CoveragePercent,
		unknown:  e.Err != nil,
		deadline: g.TargetDate,
		priority: g.Priority,
	}
	if m, src, err := e.AssignmentWithSource(g, rates); err == nil && src != goalsvc.AssignmentNone && m.Amount > 0 {
		st.monthly, st.monthlySource, st.hasMonthly = m, src, true
		res := goaltrajectory.Project(goaltrajectory.Input{
			CurrentMinor: covered, TargetMinor: g.TargetAmount.Amount,
			MonthlyMinor: m.Amount, Start: now, TargetDate: g.TargetDate, PausedUntil: g.PausedUntil,
		})
		st.projected, st.reachable = res.ProjectedDate, res.Reachable
	}
	return st
}

// GoalCompareForm is the goal-vs-goal comparison: pick two financial goals and
// read their figures side by side — target, saved + set aside, to go, monthly
// plan, projected landing, deadline, and priority.
func GoalCompareForm(props GoalCompareProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := props.App

	// C398: the picker used to apply this rule inline and say nothing about it, so
	// a reader who expected four goals and saw two had no way to learn why. The
	// rule is now named in goalcompare, and every exclusion carries a reason the
	// note below the picker can state.
	var goals []domain.Goal
	var excluded []goalcompare.Excluded
	if app != nil {
		goals, excluded = goalcompare.Partition(app.Goals())
	}
	initA, initB := "", ""
	if len(goals) >= 2 {
		initA, initB = goals[0].ID, goals[1].ID
	}
	aS := ui.UseState(initA)
	bS := ui.UseState(initB)
	swapGoals := ui.UseEvent(Prevent(func() {
		a, b := aS.Get(), bS.Get()
		aS.Set(b)
		bS.Set(a)
	}))
	closeDone := ui.UseEvent(Prevent(func() {
		if props.OnDone != nil {
			props.OnDone()
		}
	}))
	byID := func(id string) (domain.Goal, bool) {
		for _, g := range goals {
			if g.ID == id {
				return g, true
			}
		}
		return domain.Goal{}, false
	}
	opts := func(excludeID string) []uiw.SelectOption {
		out := []uiw.SelectOption{{Value: "", Label: uistate.T("goalcompare.pick")}}
		for _, g := range goals {
			if g.ID != excludeID {
				out = append(out, uiw.SelectOption{Value: g.ID, Label: g.Name})
			}
		}
		return out
	}

	now := time.Now()
	ga, okA := byID(aS.Get())
	gb, okB := byID(bS.Get())
	var sa, sb goalCompareStats
	if okA && okB {
		rates := goalRates(app)
		sa, sb = computeGoalCompareStats(ga, now, rates), computeGoalCompareStats(gb, now, rates)
	}

	var table ui.Node = Div(css.Class("gcmp-empty-card"),
		uiw.Icon(icon.Scale, css.Class("gcmp-empty-icon", tw.ShrinkO, tw.W5, tw.H5)),
		P(css.Class("gcmp-empty-text"), Attr("data-testid", "goal-compare-empty"), uistate.T("goalcompare.empty")),
	)
	var verdict ui.Node = Fragment()
	var glanceCards ui.Node = Fragment()
	if okA && okB {
		// One honest verdict sentence above the table, derived only from the figures the
		// table shows (projected landings + monthly plans). The monthly gap is compared
		// only when both goals share a currency (a cross-currency gap is meaningless).
		cin := goaltrajectory.CompareInput{
			AProjected: sa.projected, AReachable: sa.reachable,
			BProjected: sb.projected, BReachable: sb.reachable,
		}
		if sa.hasMonthly && sb.hasMonthly && sa.monthly.Currency == sb.monthly.Currency {
			cin.AMonthlyMinor, cin.BMonthlyMinor, cin.MonthlyKnown = sa.monthly.Amount, sb.monthly.Amount, true
		}
		if cmp := goaltrajectory.Compare(cin); cmp.Meaningful() {
			verdict = uiw.Callout(uiw.CalloutProps{
				Tone:   uiw.CalloutInfo,
				TestID: "goal-compare-verdict",
				Body: Span(css.Class("gcmp-verdict-row"),
					uiw.Icon(icon.Scale, css.Class("gcmp-verdict-svg", tw.ShrinkO, tw.W4, tw.H4)),
					Span(goalCompareVerdict(cmp, ga.Name, gb.Name, sa.monthly.Currency)),
				),
			})
		}
		glanceCard := func(g domain.Goal, s goalCompareStats) ui.Node {
			pct := s.pct
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			pctText := fmt.Sprintf("%d%%", pct)
			if s.unknown {
				pctText = uistate.T("goals.coverageUnavailableShort")
				pct = 0
			}
			return Div(css.Class("gcmp-card"),
				Div(css.Class("gcmp-card-top"),
					Span(css.Class("gcmp-card-name"), g.Name),
					Span(css.Class("gcmp-card-pct", tw.FontDisplay), pctText),
				),
				uiw.ProgressBar(uiw.ProgressBarProps{Percent: pct, Tone: "bg-up"}),
				Span(css.Class("gcmp-card-sub"),
					uistate.T("goalsModal.compareFundedOf", fmtGoalCompareMoney(s.covered, s.unknown), fmtMoney(s.target))),
			)
		}
		glanceCards = Div(css.Class("gcmp-cards"),
			glanceCard(ga, sa),
			glanceCard(gb, sb),
		)

		dash := uistate.T("goalcompare.none")
		fmtDate := func(t time.Time, ok bool) string {
			if !ok || t.IsZero() {
				return dash
			}
			return t.Format("Jan 2006")
		}
		fmtPriority := func(p int) string {
			if p <= 0 {
				return dash
			}
			return uistate.T(goalPriorityKey(p))
		}
		fmtMonthly := func(s goalCompareStats) string {
			if !s.hasMonthly {
				return dash
			}
			if s.monthlySource == goalsvc.AssignmentRequiredPace {
				return uistate.T("goalsFixes.requiredPaceFmt", fmtMoney(s.monthly))
			}
			return fmtMoney(s.monthly)
		}
		row := func(labelKey, va, vb string) ui.Node {
			return Tr(Td(css.Class("gcmp-metric"), uistate.T(labelKey)), Td(css.Class("gcmp-val"), va), Td(css.Class("gcmp-val"), vb))
		}
		table = Div(css.Class("gcmp-table-card"),
			Table(css.Class("goal-compare-table"), Attr("data-testid", "goal-compare-table"),
				Thead(Tr(Th(uistate.T("goalsModal.compareMetric")), Th(ga.Name), Th(gb.Name))),
				Tbody(
					row("goalcompare.target", fmtMoney(sa.target), fmtMoney(sb.target)),
					row("goalcompare.covered", fmtGoalCompareMoney(sa.covered, sa.unknown), fmtGoalCompareMoney(sb.covered, sb.unknown)),
					row("goalcompare.toGo", fmtGoalCompareMoney(sa.toGo, sa.unknown), fmtGoalCompareMoney(sb.toGo, sb.unknown)),
					row("goalcompare.monthly", fmtMonthly(sa), fmtMonthly(sb)),
					row("goalcompare.projected", fmtDate(sa.projected, sa.reachable), fmtDate(sb.projected, sb.reachable)),
					row("goalcompare.deadline", fmtDate(sa.deadline, true), fmtDate(sb.deadline, true)),
					row("goalcompare.priority", fmtPriority(sa.priority), fmtPriority(sb.priority)),
				),
			),
		)
	}

	// C398: the figures show what each goal costs; they do not show the trade. With
	// one pot and two goals, choosing who goes first moves BOTH dates, and that is
	// the decision this surface exists to support. The pot is the money already
	// committed to these two — no new number to explain, and the question becomes
	// "same money, different order", which is the one the user can actually act on.
	var orderPanel ui.Node = Fragment()
	if okA && okB {
		orderPanel = goalCompareOrderPanel(goalCompareOrderProps{
			GoalA: ga, GoalB: gb, MonthlyA: sa.monthly, MonthlyB: sb.monthly,
			RemainingA: sa.toGo, RemainingB: sb.toGo,
			HasMonthlyA: sa.monthlySource == goalsvc.AssignmentPlanned,
			HasMonthlyB: sb.monthlySource == goalsvc.AssignmentPlanned,
		})
	}

	// The eligibility note. It states the rule unconditionally — a reader seeing a
	// short list needs the rule whether or not anything happened to be excluded —
	// and adds the count of what was left out when there is any.
	eligNote := P(css.Class("gcmp-elig-note"), Attr("data-testid", "goal-compare-eligibility"),
		uistate.T("goalcompare.eligibleRule"))
	if len(excluded) > 0 {
		eligNote = P(css.Class("gcmp-elig-note"), Attr("data-testid", "goal-compare-eligibility"),
			uistate.T("goalcompare.eligibleRule")+" "+goalExcludedNote(excluded))
	}

	return Div(css.Class("acct-edit-form", "gmodal-form", "gcmp-form"), Attr("data-testid", "goal-compare-form"),
		Div(css.Class("modal-scroll", "gmodal-scroll"),
			Div(css.Class("gcmp-pickers"),
				uiw.FormField(uistate.T("goalcompare.goalA"),
					uiw.SelectInput(uiw.SelectInputProps{Options: opts(bS.Get()), Selected: aS.Get(),
						TestID: "goal-compare-a", OnChange: func(v string) { aS.Set(v) },
						AriaLabel: uistate.T("goalcompare.goalA")})),
				Button(css.Class("gcmp-swap-btn"), Type("button"),
					Attr("data-testid", "goal-compare-swap"),
					Attr("aria-label", uistate.T("goalsModal.compareSwap")),
					Title(uistate.T("goalsModal.compareSwap")),
					OnClick(swapGoals),
					Span(css.Class("gcmp-swap-vs"), uistate.T("goalsModal.compareVs")),
					uiw.Icon(icon.Refresh, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
				),
				uiw.FormField(uistate.T("goalcompare.goalB"),
					uiw.SelectInput(uiw.SelectInputProps{Options: opts(aS.Get()), Selected: bS.Get(),
						TestID: "goal-compare-b", OnChange: func(v string) { bS.Set(v) },
						AriaLabel: uistate.T("goalcompare.goalB")})),
			),
			verdict,
			glanceCards,
			table,
			orderPanel,
			eligNote,
		),
		Div(css.Class("modal-foot", "gmodal-foot"),
			Button(css.Class("btn btn-primary"), Type("button"),
				Attr("data-testid", "goal-compare-done"), OnClick(closeDone),
				uistate.T("goalsModal.compareClose")),
		),
	)
}

// landingLabel renders one funding-order outcome. An unreached goal is NOT
// rendered as its month cap: the simulation stopped, it did not finish, and
// printing "600 months" would be a fabricated date rather than an honest
// "this order never gets there".
func landingLabel(l goalcompare.Landing) string {
	switch {
	case !l.Reached:
		return uistate.T("goalcompare.orderNever")
	case l.Months == 0:
		return uistate.T("goalcompare.orderAlready")
	case l.Months == 1:
		return uistate.T("goalcompare.orderOneMonth")
	}
	return uistate.T("goalcompare.orderMonths", l.Months)
}

// goalExcludedNote summarizes what the picker left out, grouped by reason, so
// the count and the cause arrive together.
func goalExcludedNote(ex []goalcompare.Excluded) string {
	var archived, notFinancial, noTarget int
	for _, e := range ex {
		switch e.Reason {
		case goalcompare.ReasonArchived:
			archived++
		case goalcompare.ReasonNotFinancial:
			notFinancial++
		case goalcompare.ReasonNoTarget:
			noTarget++
		}
	}
	var parts []string
	if notFinancial > 0 {
		parts = append(parts, uistate.T("goalcompare.exclNotFinancial", notFinancial))
	}
	if noTarget > 0 {
		parts = append(parts, uistate.T("goalcompare.exclNoTarget", noTarget))
	}
	if archived > 0 {
		parts = append(parts, uistate.T("goalcompare.exclArchived", archived))
	}
	if len(parts) == 0 {
		return ""
	}
	return uistate.T("goalcompare.exclLead", strings.Join(parts, ", "))
}

// goalCompareVerdict renders the one-sentence Compare verdict from the computed
// Comparison. Every branch draws only on figures already shown in the table, so the
// sentence can never disagree with the rows. gapCurrency formats the monthly gap (both
// goals share it whenever a monthly gap exists).
func goalCompareVerdict(c goaltrajectory.Comparison, aName, bName, gapCurrency string) string {
	nameOf := func(s goaltrajectory.CompareSide) string {
		if s == goaltrajectory.SideA {
			return aName
		}
		return bName
	}
	otherOf := func(s goaltrajectory.CompareSide) string {
		if s == goaltrajectory.SideA {
			return bName
		}
		return aName
	}
	dur := func(n int) string {
		if n == 1 {
			return uistate.T("goalcompare.vMonthsOne")
		}
		return uistate.T("goalcompare.vMonths", n)
	}
	gap := ""
	if c.Costlier != goaltrajectory.SideNone {
		gap = fmtMoney(money.New(c.MonthlyGapMinor, gapCurrency))
	}

	switch {
	case c.Sooner != goaltrajectory.SideNone:
		sooner, other, d := nameOf(c.Sooner), otherOf(c.Sooner), dur(c.MonthsApart)
		switch {
		case c.Costlier == c.Sooner:
			// The faster goal is also the more expensive — a trade-off.
			return uistate.T("goalcompare.vLeadSoonerCostMore", sooner, d, other, gap)
		case c.Costlier != goaltrajectory.SideNone:
			// The faster goal is the cheaper one — a clean win.
			return uistate.T("goalcompare.vLeadSoonerCostLess", sooner, d, other, gap)
		default:
			return uistate.T("goalcompare.vLeadSoonerOnly", sooner, d, other)
		}
	case c.SameTiming:
		if c.Costlier != goaltrajectory.SideNone {
			return uistate.T("goalcompare.vLeadSameCost", aName, bName, nameOf(c.Costlier), gap)
		}
		return uistate.T("goalcompare.vLeadSameOnly", aName, bName)
	default: // only the monthly plans are comparable
		return uistate.T("goalcompare.vLeadCostOnly", nameOf(c.Costlier), gap, otherOf(c.Costlier))
	}
}

func fmtGoalCompareMoney(amount money.Money, unknown bool) string {
	if unknown {
		return uistate.T("goals.coverageUnavailableShort")
	}
	return fmtMoney(amount)
}
