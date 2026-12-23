// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/fundtradeoff"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// goals_waterfall.go is the UI shell for the payday waterfall (GL1): the quiet,
// dismissible preview-approve card that appears on /goals when income has landed
// since the last handled waterfall. All computation lives in the tested
// internal/waterfall + appstate.WaterfallPlan; this file only renders and, on the
// user's explicit approval, calls appstate.ApplyWaterfall (which writes virtual
// earmarks — never a transaction, never auto-committed).

// waterfallAmount formats a base-currency minor amount for the card in the same
// accounting style as every other figure on screen (symbol + thousands grouping)
// — never the bare-decimal editable-input form.
func waterfallAmount(minor int64, base string) string {
	return fmtMoney(money.New(minor, base))
}

// goalsWaterfallCard renders the payday funding card, or Fragment() when there is
// no fresh income or no fundable goal. One sentence, the priority-ordered plan,
// one primary action ("Fund goals ($X)"), one "Not now" — a low-pressure moment,
// never naggy. Its own component so the approval/dismiss hooks stay at stable
// render positions.
var waterfallPlanCache = newViewCache[appstate.WaterfallProposal](4)

func cachedWaterfallPlan(app *appstate.App, now time.Time) appstate.WaterfallProposal {
	key := revKey(app) + "|" + now.Format("2006-01-02")
	return memoByRev(waterfallPlanCache, key, func() appstate.WaterfallProposal {
		return app.WaterfallPlan(now)
	})
}

func goalsWaterfallCard() ui.Node {
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	_ = uistate.UseDataRevision().Get()

	// Local hide-state so a click hides the card instantly (the handled stamp is
	// also persisted so it never returns for this income).
	hidden := ui.UseState(false)
	if hidden.Get() {
		return Fragment()
	}

	now := time.Now()
	proposal := cachedWaterfallPlan(app, now)
	if !proposal.HasProposal() {
		return Fragment()
	}

	base := proposal.Currency
	incomeStr := waterfallAmount(proposal.IncomeMinor, base)
	fundedStr := waterfallAmount(proposal.FundedMinor, base)

	onApprove := ui.UseEvent(func() {
		if err := app.ApplyWaterfall(proposal, now); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		uistate.BumpDataRevision()
		uistate.RequestPersist()
		uistate.PostNotice(uistate.T("goals.waterfallDone", fundedStr), false)
		hidden.Set(true)
	})
	onDismiss := ui.UseEvent(func() {
		if err := app.DismissWaterfall(now); err != nil {
			uistate.PostNotice(err.Error(), true)
			return
		}
		uistate.RequestPersist()
		hidden.Set(true)
	})
	// The funding plan opens as a single one-line review banner and expands on demand,
	// so a landed paycheck no longer drops a large always-open block onto the page.
	open := ui.UseState(false)
	toggle := ui.UseEvent(Prevent(func() { open.Set(!open.Get()) }))

	// Priority-ordered funding lines. Name on the left, amount right-aligned in its own
	// column (tabular figures) so the dollar amounts line up regardless of goal-name
	// length — no ragged trailing edge.
	lineNodes := make([]ui.Node, 0, len(proposal.Lines))
	for _, l := range proposal.Lines {
		lineNodes = append(lineNodes, Li(css.Class("wf-line"),
			Span(css.Class("wf-line-name"), l.GoalName),
			Span(css.Class("wf-line-amt"), waterfallAmount(l.AmountMinor, base))))
	}

	var missingNode ui.Node = Fragment()
	if len(proposal.IncomeMissing) > 0 {
		missingNode = P(css.Class("t-caption", tw.TextDim), uistate.T("goalsFixes.incomeNoRate", strings.Join(proposal.IncomeMissing, ", ")))
	}
	var remainderNode ui.Node = Fragment()
	if proposal.RemainderMinor > 0 {
		remainderNode = P(css.Class("t-caption", tw.TextDim),
			uistate.T("goals.waterfallRemainder", waterfallAmount(proposal.RemainderMinor, base)))
	}

	chev := icon.ChevronDown
	if open.Get() {
		chev = icon.ChevronUp
	}
	// One-line review banner — always shown; the plan + actions live behind its toggle.
	banner := Button(css.Class("wf-review-banner"), Type("button"),
		Attr("data-testid", "goals-waterfall-toggle"),
		Attr("aria-expanded", ariaBool(open.Get())),
		Title(uistate.T("bgpolish.wfBannerExpand")), OnClick(toggle),
		Span(css.Class("wf-review-icon"), Attr("aria-hidden", "true"),
			uiw.Icon(icon.Sparkles, css.Class(tw.ShrinkO, tw.W35, tw.H35))),
		Span(css.Class("wf-review-title"), uistate.T("bgpolish.wfBannerTitle")),
		uiw.Pill(uiw.PillProps{
			Label: uistate.T("bgpolish.wfBannerReady", fundedStr),
			Tone:  uiw.PillPositive,
		}),
		uiw.Icon(chev, css.Class("wf-review-chev", tw.ShrinkO, tw.W35, tw.H35)),
	)

	outer := func(children ...ui.Node) ui.Node {
		attrs := []any{
			css.Class(tw.FlexCol, tw.Gap2),
			Attr("role", "status"),
			Attr("data-testid", "goals-waterfall-card"),
			Attr("aria-label", uistate.T("goals.waterfallAria")),
			Style(map[string]string{"display": "flex"}),
		}
		for _, c := range children {
			attrs = append(attrs, c)
		}
		return Div(attrs...)
	}

	if !open.Get() {
		return outer(banner)
	}

	return outer(banner,
		Div(css.Class("catchup-card"),
			// ItemsStart: this card lays out as a column, so left-align every row — the shared
			// .catchup-card-body centers children (for its single-row variant), which would
			// otherwise center the plan lines + action buttons against the left-aligned intro.
			Div(css.Class("catchup-card-body", tw.Flex, tw.FlexCol, tw.ItemsStart),
				Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
					Span(css.Class("wf-review-icon"), Attr("aria-hidden", "true"),
						uiw.Icon(icon.Sparkles, css.Class(tw.ShrinkO, tw.W35, tw.H35))),
					Div(css.Class("catchup-card-text"),
						Strong(uistate.T("goals.waterfallTitle")),
						P(waterfallIncomeBody(proposal, incomeStr)),
					),
				),
				Ul(css.Class("wf-lines", tw.Mt2, tw.FlexCol, tw.Gap1), Attr("data-testid", "goals-waterfall-lines"), lineNodes),
				remainderNode,
				missingNode,
				// EC-12: what this order COSTS. The lines above show who was funded;
				// a goal that got nothing does not appear there at all, so without
				// this the preview shows only the winners.
				waterfallTradeOffNotes(proposal, base),
				waterfallSkippedNotes(proposal),
				Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.Mt3),
					Button(css.Class("btn btn-primary btn-sm"), Type("button"),
						Attr("data-testid", "goals-waterfall-approve"), OnClick(onApprove),
						uistate.T("goals.waterfallApprove", fundedStr)),
					Button(css.Class("btn btn-ghost btn-sm"), Type("button"),
						Attr("data-testid", "goals-waterfall-dismiss"), OnClick(onDismiss),
						uistate.T("goals.waterfallDismiss")),
				),
			),
		),
	)
}

// waterfallTradeOffNotes says what this payday's priority order costs the goals
// that came up short (EC-12).
//
func waterfallIncomeBody(p appstate.WaterfallProposal, incomeStr string) string {
	if p.IncomeCount > 1 && !p.IncomeFrom.IsZero() && !p.IncomeTo.IsZero() {
		return uistate.T("goalsFixes.waterfallBodyRange", incomeStr, p.IncomeCount, p.IncomeFrom.Format("Jan 2"), p.IncomeTo.Format("Jan 2"))
	}
	return uistate.T("goals.waterfallBody", incomeStr)
}

func waterfallSkippedNotes(p appstate.WaterfallProposal) ui.Node {
	if len(p.Skipped) == 0 {
		return Fragment()
	}
	items := make([]ui.Node, 0, len(p.Skipped))
	for _, s := range p.Skipped {
		var text string
		switch s.Reason {
		case appstate.SkipNoLinkedAccount:
			text = uistate.T("goalsFixes.skipNoLinked", s.GoalName)
		case appstate.SkipLiabilityAccount:
			text = uistate.T("goalsFixes.skipLiability", s.GoalName, s.AccountName)
		case appstate.SkipNoFreeBalance:
			text = uistate.T("goalsFixes.skipNoFree", s.GoalName, s.AccountName)
		case appstate.SkipNoRate:
			text = uistate.T("goalsFixes.skipNoRate", s.GoalName, s.Currency)
		default:
			text = uistate.T("goalsFixes.skipNoQuota", s.GoalName)
		}
		items = append(items, Li(css.Class("t-caption", tw.TextDim), text))
	}
	return Div(css.Class(tw.Mt2), Attr("data-testid", "goals-waterfall-skipped"),
		Strong(css.Class("t-caption"), uistate.T("goalsFixes.skippedTitle")),
		Ul(css.Class("wf-lines", tw.Mt1, tw.FlexCol, tw.Gap1), items),
	)
}
// The plan lines above are the winners. A goal that received nothing is not in
// them at all, so a reader looking only at the lines cannot tell whether the
// order they chose has a price — and the price is the whole reason the order is
// a decision rather than a formality.
func waterfallTradeOffNotes(p appstate.WaterfallProposal, base string) ui.Node {
	if len(p.Shortfalls) == 0 {
		return Fragment()
	}
	costs := make([]fundtradeoff.Cost, 0, len(p.Shortfalls))
	for _, s := range p.Shortfalls {
		// Each shortfall is that goal losing its own quota for this period, so the
		// delay is computed against what it would have had.
		c := fundtradeoff.Assess(s.ShortMinor, 0, []fundtradeoff.Goal{{
			ID: s.GoalID, Name: s.GoalName,
			RemainingMinor: s.RemainingMinor, MonthlyMinor: s.QuotaMinor,
		}})
		costs = append(costs, c...)
	}
	if len(costs) == 0 {
		return Fragment()
	}
	rows := make([]ui.Node, 0, len(costs))
	for _, c := range costs {
		line := uistate.T("goals.tradeoffDelay", c.GoalName,
			uistate.TN("goals.tradeoffMonthsOne", "goals.tradeoffMonthsMany", c.MonthsDelayed))
		if c.Stalls {
			line = uistate.T("goals.tradeoffStalls", c.GoalName,
				waterfallAmount(c.LostMonthlyMinor, base))
		}
		rows = append(rows, P(css.Class("muted", tw.FontSM),
			Attr("data-testid", "goals-waterfall-tradeoff"), line))
	}
	return Div(css.Class(tw.Mt2), rows)
}
