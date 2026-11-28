// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	goalsvc "github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/goalview"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type goalEarmarksProps struct{ App *appstate.App }

// GoalEarmarksManager is the "Earmarks" tab of the goals page: a plain-English,
// glanceable view of virtual cash reservations across accounts and goals.
// Built on shared internal/ui primitives (Card, SectionHeader, Pill, ProgressBar,
// ToolButton) and pure goalview helpers (BuildLiquidBreakdown, AccountClaimsByID).
func GoalEarmarksManager(props goalEarmarksProps) ui.Node {
	return ui.CreateElement(goalEarmarksManager, props)
}

func goalEarmarksManager(props goalEarmarksProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := props.App
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	funding := goalFunding(app)
	v := funding.Earmarks
	accounts := app.Accounts()
	base := v.TotalBalance.Currency
	if base == "" {
		base = "USD"
	}

	// Delete one earmark (goal + account) by persisting the goal's remaining allocations.
	onDelete := func(goalID, acctID string) {
		for _, g := range app.Goals() {
			if g.ID != goalID {
				continue
			}
			kept := make([]domain.GoalAllocation, 0, len(g.Allocations))
			for _, al := range g.Allocations {
				if al.AccountID != acctID {
					kept = append(kept, al)
				}
			}
			if err := app.SetGoalAllocations(goalID, kept); err == nil {
				uistate.BumpDataRevision()
				uistate.PostNotice(uistate.T("goals.earmarkRemoved"), false)
			}
			return
		}
	}

	goalsWithEarmarks := v.Goals
	liq := goalview.BuildLiquidBreakdown(v)
	claimsByAcct := goalview.AccountClaimsByID(goalsWithEarmarks)

	freeTone := ""
	if liq.Free.Amount < 0 {
		freeTone = "is-down"
	}

	// Card 1: Plain-English Explainer + Liquid Cash Split Hero.
	// Leads with spendable liquid cash so the 3 numbers add up cleanly
	// (LiquidTotal = Reserved + Free) and the bar matches the real ratio.
	moneyMap := uiw.Card(uiw.CardProps{
		ClassParts: []any{"goals-sec-card", "ea-hero-card"},
		Attrs:      []any{Attr("data-testid", "earmarks-moneymap")},
		Header: Div(css.Class("ea-hero-head"),
			Div(css.Class("ea-hero-heading"),
				P(css.Class("goals-hero-eyebrow"), uistate.T("goalsEarmarks.heroEyebrow")),
				H2(css.Class("goals-hero-title", tw.FontDisplay), uistate.T("goalsEarmarks.heroTitle")),
				P(css.Class("ea-hero-explain"), uistate.T("goalsEarmarks.heroExplain")),
			),
			uiw.Pill(uiw.PillProps{
				Label: uistate.T("goalsEarmarks.heroBadge"),
				Icon:  icon.Lock,
				Tone:  uiw.PillAccent,
			}),
		),
		Body: Div(css.Class("ea-map"),
			// 3-step visual mental model so a first-time reader immediately gets it.
			Div(css.Class("ea-how-strip"),
				Span(css.Class("ea-how-step"), Span(css.Class("ea-how-num"), "1"), uistate.T("goalsEarmarks.step1")),
				Span(css.Class("ea-how-step"), Span(css.Class("ea-how-num"), "2"), uistate.T("goalsEarmarks.step2")),
				Span(css.Class("ea-how-step"), Span(css.Class("ea-how-num"), "3"), uistate.T("goalsEarmarks.step3")),
			),
			// Clean math KPI cards: Liquid cash = Reserved + Still free.
			Div(css.Class("ea-map-figs"),
				Div(css.Class("goals-hero-kpi"),
					Span(css.Class("goals-hero-kpi-k"), uistate.T("goalsEarmarks.kpiLiquid")),
					Span(css.Class("goals-hero-kpi-v", tw.FontDisplay), fmtMoney(liq.LiquidTotal)),
					Span(css.Class("goals-hero-kpi-sub"), uistate.T("goalsEarmarks.kpiLiquidSub")),
				),
				Div(css.Class("goals-hero-kpi"),
					Span(css.Class("goals-hero-kpi-k"), uistate.T("goalsEarmarks.kpiReserved")),
					Span(css.Class("goals-hero-kpi-v", "is-up", tw.FontDisplay), fmtMoney(liq.Reserved)),
					Span(css.Class("goals-hero-kpi-sub"),
						uistate.T("goalsEarmarks.kpiReservedSub", liq.ReservedLiquidPct, plural(len(goalsWithEarmarks), "goal"))),
				),
				Div(css.Class("goals-hero-kpi"),
					Span(css.Class("goals-hero-kpi-k"), uistate.T("goalsEarmarks.kpiFree")),
					Span(ClassStr("goals-hero-kpi-v "+tw.Fold(tw.FontDisplay)+" "+freeTone), fmtMoney(liq.Free)),
					Span(css.Class("goals-hero-kpi-sub"), uistate.T("goalsEarmarks.kpiFreeSub")),
				),
			),
			// Proportional liquid-cash bar + 2-item swatch legend.
			Div(css.Class("ea-bar-wrap"),
				Div(css.Class("ea-map-bar"), Attr("role", "img"),
					Attr("aria-label", uistate.T("goals.mapBarLabel", fmtMoney(liq.Reserved), fmtMoney(liq.LiquidTotal))),
					Div(css.Class("ea-map-bar-fill"), Attr("style", fmt.Sprintf("width:%d%%", liq.ReservedLiquidPct))),
				),
				Div(css.Class("ea-bar-legend"),
					Span(css.Class("goals-pulse-item"),
						Span(css.Class("goals-pulse-dot", "is-ontrack"), Attr("aria-hidden", "true")),
						uistate.T("goalsEarmarks.legendReserved", fmtMoney(liq.Reserved))),
					Span(css.Class("goals-pulse-item"),
						Span(css.Class("ea-dot-free"), Attr("aria-hidden", "true")),
						uistate.T("goalsEarmarks.legendFree", fmtMoney(liq.Free))),
				),
			),
			If(liq.Held.Amount > 0, P(css.Class("ea-held-note"), Attr("data-testid", "earmarks-held-note"),
				uistate.T("goalsEarmarks.heldNote", fmtMoney(liq.Held)))),
		),
	})

	// G3: starter chips to reserve cash for goals that have nothing set aside yet.
	unearmarked := v.Unearmarked
	var startStrip ui.Node = Fragment()
	if len(unearmarked) > 0 {
		chips := MapKeyed(unearmarked, func(g domain.Goal) any { return g.ID }, func(g domain.Goal) ui.Node {
			return ui.CreateElement(earmarkStartChip, earmarkStartChipProps{GoalID: g.ID, GoalName: g.Name})
		})
		startStrip = Div(css.Class("ea-start"), Attr("data-testid", "earmarks-start-strip"),
			Span(css.Class("gmodal-label"), uistate.T("goalsEarmarks.startTitle")),
			Div(css.Class("ea-start-chips"), chips),
		)
	}

	if len(goalsWithEarmarks) == 0 {
		return Div(css.Class("earmarks-mgr"),
			moneyMap,
			uiw.Card(uiw.CardProps{
				ClassParts: []any{"goals-sec-card"},
				Attrs:      []any{Attr("data-testid", "earmarks-empty")},
				Body: Div(css.Class("ea-empty"),
					uiw.Icon(icon.Lock, css.Class(tw.W5, tw.H5, tw.TextDim)),
					P(css.Class("ea-empty-title"), uistate.T("goals.earmarksEmpty")),
					P(css.Class("budget-sub"), uistate.T("goals.earmarksEmptyHint")),
					startStrip,
				),
			}),
		)
	}

	// Card 2: Where reserved cash lives (per-account breakdown + which goals claimed it).
	var exposureRows []ui.Node
	for _, exposure := range v.Accounts {
		a := exposure.Account
		em, balBase, free := exposure.Reserved.Amount, exposure.Balance.Amount, exposure.Free.Amount
		over, coverPct := exposure.Overbooked, exposure.Percent
		freeCls, barTone := "ea-exp-free", "bg-up"
		if over {
			freeCls += " " + tw.Fold(tw.TextWarn)
			barTone = "bg-down"
		}
		var claimNodes []ui.Node
		for _, cl := range claimsByAcct[a.ID] {
			claimNodes = append(claimNodes, Span(css.Class("ea-claim-chip"),
				Span(css.Class("ea-claim-name"), cl.GoalName),
				Span(css.Class("ea-claim-amt"), fmtMoney(cl.Amount)),
			))
		}
		exposureRows = append(exposureRows, Div(css.Class("ea-acct"), Attr("data-testid", "ea-exp-"+a.ID),
			Div(css.Class("ea-acct-top"),
				Span(css.Class("ea-acct-name"), a.Name),
				Span(css.Class("ea-acct-figs"),
					Span(css.Class("ea-acct-earmarked"), uistate.T("goalsEarmarks.acctReservedFmt", fmtMoney(money.New(em, base)))),
					Span(css.Class(freeCls), uistate.T("goals.earmarksFreeOf", fmtMoney(money.New(free, base)), fmtMoney(money.New(balBase, base)))),
				),
			),
			Div(Attr("role", "img"),
				Attr("aria-label", uistate.T("goalsredesign.earmarkBarLabel", a.Name, fmtMoney(money.New(em, base)), fmtMoney(money.New(balBase, base)))),
				uiw.ProgressBar(uiw.ProgressBarProps{Percent: coverPct, Tone: barTone}),
			),
			If(len(claimNodes) > 0, Div(css.Class("ea-claim-row"), claimNodes)),
		))
	}

	exposureCard := uiw.Card(uiw.CardProps{
		ClassParts: []any{"goals-sec-card"},
		Header: uiw.SectionHeader(uiw.SectionHeaderProps{
			HeadingLevel: 2,
			Title:        uistate.T("goalsEarmarks.accountsTitle"),
			Subtitle:     uistate.T("goalsEarmarks.accountsSub"),
			Badge: uiw.Pill(uiw.PillProps{
				Label: uistate.T("goalsEarmarks.accountsBadge", fmtMoney(liq.Reserved), plural(len(goalsWithEarmarks), "goal")),
				Tone:  uiw.PillPositive,
			}),
		}),
		Body: Div(css.Class("ea-exp-list"), exposureRows),
	})

	overbooked := funding.Overbooked
	rates := goalRates(app)
	now := time.Now()
	groups := MapKeyed(goalsWithEarmarks, func(g domain.Goal) any { return g.ID }, func(g domain.Goal) ui.Node {
		return ui.CreateElement(goalEarmarkGroup, goalEarmarkGroupProps{
			Goal: g, Accounts: accounts, Overbooked: overbooked[g.ID], OnDelete: onDelete,
			Evaluation: goalsvc.EvaluateGoal(g, goalsvc.TaskSummary{}, rates, now),
		})
	})

	// Card 3: Goals with cash set aside + quick-start chips for the rest.
	goalsCard := uiw.Card(uiw.CardProps{
		ClassParts: []any{"goals-sec-card"},
		Header: uiw.SectionHeader(uiw.SectionHeaderProps{
			HeadingLevel: 2,
			Title:        uistate.T("goalsEarmarks.goalsTitle"),
			Subtitle:     uistate.T("goalsEarmarks.goalsSub"),
		}),
		Body: Fragment(Div(css.Class("ea-goals"), groups), startStrip),
	})

	return Div(css.Class("earmarks-mgr"),
		If(v.Incomplete, P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "earmarks-excluded"),
			uistate.T("goals.earmarksIncomplete"),
			If(len(v.ExcludedCurrencies) > 0, Span(uistate.T("goals.earmarksExcludedCurrencies", strings.Join(v.ExcludedCurrencies, ", ")))))),
		moneyMap,
		exposureCard,
		goalsCard,
	)
}

// earmarkStartChipProps drives one "Set aside for <goal>" starter chip.
type earmarkStartChipProps struct {
	GoalID, GoalName string
}

// earmarkStartChip opens a goal's Set-aside modal straight from the Earmarks tab.
func earmarkStartChip(props earmarkStartChipProps) ui.Node {
	open := ui.UseEvent(Prevent(func() {
		uistate.SetGoalEdit(uistate.GoalEdit{ID: props.GoalID, Mode: uistate.GoalEditModeAllocate})
	}))
	return Button(css.Class("ea-start-chip"), Type("button"),
		Attr("data-testid", "earmark-start-"+props.GoalID),
		Title(uistate.T("goals.allocateTitle")), OnClick(open),
		uiw.Icon(icon.Lock, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
		Span(uistate.T("goals.earmarksStartChip", props.GoalName)),
	)
}

// goalEarmarkGroupProps drives one goal's block in the earmarks manager.
type goalEarmarkGroupProps struct {
	Evaluation goalsvc.Evaluation
	Goal       domain.Goal
	Accounts   []domain.Account
	Overbooked bool
	OnDelete   func(goalID, acctID string)
}

// goalEarmarkGroup renders one goal's reservations: header (goal name + coverage
// bar + coverage pill + Manage button) and nested per-account rows.
func goalEarmarkGroup(props goalEarmarkGroupProps) ui.Node {
	g := props.Goal
	manage := ui.UseEvent(Prevent(func() {
		uistate.SetGoalEdit(uistate.GoalEdit{ID: g.ID, Mode: uistate.GoalEditModeAllocate})
	}))
	var warn ui.Node = Fragment()
	if props.Overbooked {
		warn = uiw.Pill(uiw.PillProps{
			Label:  uistate.T("goals.earmarksOverbooked"),
			Tone:   uiw.PillDanger,
			TestID: "ea-over-" + g.ID,
		})
	}
	rows := MapKeyed(g.Allocations, func(al domain.GoalAllocation) any { return al.AccountID }, func(al domain.GoalAllocation) ui.Node {
		name := accountName(props.Accounts, al.AccountID)
		if name == "" {
			name = al.AccountID
		}
		return ui.CreateElement(goalEarmarkRow, goalEarmarkRowProps{
			GoalID: g.ID, AccountID: al.AccountID, AccountName: name,
			AmountStr: fmtMoney(al.Amount), OnDelete: props.OnDelete,
		})
	})
	cov := props.Evaluation.Coverage.CoveragePercent
	covFill := cov
	if covFill > 100 {
		covFill = 100
	}
	var coverage ui.Node = Div(css.Class("ea-cover-wrap"),
		Div(css.Class("ea-cover-bar"), Attr("role", "img"), Attr("aria-label", uistate.T("goalsredesign.coverageBarLabel", cov)),
			uiw.ProgressBar(uiw.ProgressBarProps{Percent: covFill, Tone: "bg-up"})),
		uiw.Pill(uiw.PillProps{Label: uistate.T("goals.coverageChip", cov), Tone: uiw.PillPositive}),
	)
	if props.Evaluation.Err != nil {
		coverage = uiw.Pill(uiw.PillProps{Label: uistate.T("goals.coverageUnavailableShort"), Tone: uiw.PillNeutral})
	}
	return Div(css.Class("ea-goal"), Attr("data-testid", "ea-goal-"+g.ID),
		Div(css.Class("ea-goal-head"),
			Span(css.Class("ea-goal-name"), g.Name),
			coverage,
			warn,
			uiw.ToolButton(uiw.ToolButtonProps{
				Label:  uistate.T("goals.earmarksManage"),
				Icon:   icon.Pencil,
				TestID: "ea-manage-" + g.ID,
			}, OnClick(manage)),
		),
		Div(css.Class("ea-goal-rows"), rows),
	)
}

// goalEarmarkRowProps drives one account earmark row inside a goal's block.
type goalEarmarkRowProps struct {
	GoalID, AccountID, AccountName, AmountStr string
	OnDelete                                  func(goalID, acctID string)
}

// goalEarmarkRow is one account · amount · Remove row.
func goalEarmarkRow(props goalEarmarkRowProps) ui.Node {
	del := ui.UseEvent(Prevent(func() { props.OnDelete(props.GoalID, props.AccountID) }))
	return Div(css.Class("ea-row"),
		Span(css.Class("ea-row-acct"), props.AccountName),
		Span(css.Class("ea-row-amt"), props.AmountStr),
		Button(css.Class("ea-row-del"), Type("button"), Attr("data-testid", "ea-del-"+props.GoalID+"-"+props.AccountID),
			Attr("aria-label", uistate.T("goals.earmarksDelete")), Title(uistate.T("goals.earmarksDelete")), OnClick(del),
			uiw.Icon(icon.Close, css.Class(tw.W35, tw.H35))),
	)
}
