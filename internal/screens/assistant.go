// SPDX-License-Identifier: MIT

//go:build js && wasm

// Package screens holds the CashFlux screen registry.
//
// This file implements AssistantHub — the tabbed /assistant page that merges
// /insights (AI chat) and /smart (Free-engine cards + catalog) into a single
// surface with three distinct panels:
//
//   - Ask      — the full AI chat surface (delegates to the Insights component)
//   - Insights — the agent's briefing, a widgetized bento surface: the
//     month-to-date spending story (hero), flagged activity + category shifts
//     (the attention pair), the spending trend, top merchants + pinned
//     insights, and an opt-in FormulaBuilder over the assistant_* variables
//   - Smart    — the Free-insight cards, AI feature panel, and manage catalog
//     (delegates to the SmartHub component)
package screens

import (
	"fmt"
	"sort"
	"strings"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/assistantview"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/flagverdict"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/insightsperiod"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/scope"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// Assistant returns the top-level node for the /assistant hub. It is the
// View func the route registry references.
func Assistant() ui.Node {
	return ui.CreateElement(AssistantHub)
}

// AssistantHub is the registered component for the /assistant page. It owns
// the tab state and renders one of three isolated panel components — Ask,
// Insights, or Automations — via ui.CreateElement so each panel's hook tree is
// fully isolated from the tab-switching logic (GWC hook rule: no On* /
// UseState in variable-length loops or conditional parent positions).
//
// The three tabs were previously Ask / Insights / Smart, which a reviewer read
// as "conceptually overlapping" — and they were, because two of the three names
// described a technology rather than a job. Each tab now answers a different
// question, stated under the bar so the difference is on the page and not just
// in the designer's head (C392):
//
//	Ask         — you have a question
//	Insights    — the app noticed something you did not ask about
//	Automations — what is running by itself
//
// Tab defaults to Ask on first mount so returning users land in the chat.
var (
	capturedAssistantTab state.Atom[string]
	assistantTabCaptured bool
)

// SyncAssistantTab updates the live Assistant hub tab atom from a router
// callback or tab click so AssistantHub re-renders cleanly while staying
// mounted under ContentKey "/assistant".
func SyncAssistantTab(tab string) {
	norm := assistantview.NormalizeAssistantTab(tab)
	if assistantTabCaptured && capturedAssistantTab.Get() != norm {
		capturedAssistantTab.Set(norm)
	}
}

func currentAssistantLogicalPath() string {
	loc := js.Global().Get("location")
	if !loc.Truthy() {
		return ""
	}
	return uistate.LogicalPath(loc.Get("pathname").String())
}

func liveAssistantTab() string {
	tab, _ := assistantview.ParseAssistantTabPath(currentAssistantLogicalPath())
	return tab
}

var assistantTabOrder = []string{
	uistate.AssistantTabAsk,
	uistate.AssistantTabInsights,
	uistate.AssistantTabAutomations,
}

func normalizeAssistantTab(tab string) string {
	return assistantview.NormalizeAssistantTab(tab)
}

type assistantTabBodyProps struct {
	Tab        string
	PanelClass string
}

// assistantTabBody mounts the active Assistant tab inside the shared
// directional TabPanel container under a per-tab key so each panel owns its
// own hook lifecycle and cleanly replays its entrance transition.
func assistantTabBody(p assistantTabBodyProps) ui.Node {
	var body ui.Node
	switch p.Tab {
	case uistate.AssistantTabInsights:
		body = ui.CreateElement(assistantInsightsDataPanel)
	case uistate.AssistantTabAutomations:
		body = ui.CreateElement(SmartHub)
	default:
		body = ui.CreateElement(Insights)
	}
	return uiw.TabPanel(uiw.TabPanelProps{
		Class:  p.PanelClass,
		TestID: "assistant-tab-panel",
		Tab:    p.Tab,
		Body:   body,
	})
}

func AssistantHub() ui.Node {
	// Subscribe to the shared Assistant tab atom so SyncAssistantTab (called by
	// /assistant/:tab routes and browser back/forward) triggers a reactive update
	// while AssistantHub and its TabStrip remain mounted.
	activeTab := uistate.UseAssistantTab()
	capturedAssistantTab = activeTab
	assistantTabCaptured = true
	_ = activeTab.Get()

	// Canonicalize bare /assistant, /insights, or /smart URLs to /assistant/<tab>
	// without interfering with a newer navigation. The entry is replaced, not
	// pushed: navigating here re-rendered the hub while the open tab's mount
	// effects were still waiting, so Enter did not send and the saved chat did
	// not load. It is keyed by the path because the hub stays mounted when one
	// legacy URL follows another.
	ui.UseEffect(assistantview.DefaultAssistantTabRedirect(currentAssistantLogicalPath, uistate.ReplacePath),
		"assistant-default-tab-redirect|"+currentAssistantLogicalPath())

	tab := liveAssistantTab()

	prevTabRef := ui.UseRef("")
	panelClassRef := ui.UseRef("cf-tab-panel is-enter-fade")
	if prevTabRef.Get() != tab {
		panelClassRef.Set(uiw.TabPanelClass(assistantTabOrder, prevTabRef.Get(), tab))
		prevTabRef.Set(tab)
	}

	tabBar := Div(css.Class("asst-hub-header"),
		uiw.TabStrip(uiw.TabStripProps{
			Label:      uistate.T("assistant.tabGroupLabel"),
			Selected:   tab,
			TestID:     "assistant-tabs",
			ClassParts: []any{"asst-tab-strip", tw.Pb2, tw.BorderB, tw.BorderLine},
			OnSelect: func(v string) {
				if doc := js.Global().Get("document"); doc.Truthy() {
					if main := doc.Call("getElementById", "main"); main.Truthy() && main.Get("scrollTop").Float() > 0 {
						main.Set("scrollTop", 0)
					}
				}
				uistate.NavigateTo(assistantview.AssistantTabPath(v))
				SyncAssistantTab(v)
			},
			Options: []uiw.SegOption{
				{Value: uistate.AssistantTabAsk, Label: uistate.T("assistant.tabAsk")},
				{Value: uistate.AssistantTabInsights, Label: uistate.T("assistant.tabInsights")},
				{Value: uistate.AssistantTabAutomations, Label: uistate.T("assistant.tabAutomations")},
			},
		}),
		P(css.Class("asst-tab-job"), Attr("data-testid", "assistant-tab-job"),
			assistantTabJob(tab)),
	)

	return Div(
		css.Class("cf-tab-view"),
		Attr("data-testid", "assistant-hub"),
		tabBar,
		WithKey(
			ui.CreateElement(assistantTabBody, assistantTabBodyProps{
				Tab:        tab,
				PanelClass: panelClassRef.Get(),
			}),
			"assistant-body-"+tab,
		),
	)
}

// assistantTabJob returns the one-line statement of what the active tab is for.
// It sits under the tab bar rather than in a tooltip because the confusion it
// answers ("which of these three do I want?") happens before anything is hovered.
func assistantTabJob(tab string) string {
	switch tab {
	case uistate.AssistantTabInsights:
		return uistate.T("assistant.jobInsights")
	case uistate.AssistantTabAutomations:
		return uistate.T("assistant.jobAutomations")
	default:
		return uistate.T("assistant.jobAsk")
	}
}

type insightsPeriodPickerProps struct {
	Selected string
	OnPick   func(string)
}

// insightsPeriodPicker chooses the briefing's time range (G2-C8) via a sliding
// Segmented control so switching ranges is a single click with visual continuity.
func insightsPeriodPicker(p insightsPeriodPickerProps) ui.Node {
	shortLabel := func(x insightsperiod.Period) string {
		switch x {
		case insightsperiod.LastMonth:
			return uistate.T("insights1.periodShortLast")
		case insightsperiod.Last3Months:
			return uistate.T("insights1.periodShort3M")
		case insightsperiod.Last12Months:
			return uistate.T("insights1.periodShort12M")
		default:
			return uistate.T("insights1.periodShortMonth")
		}
	}
	opts := make([]uiw.SegOption, 0, len(insightsperiod.All()))
	for _, x := range insightsperiod.All() {
		opts = append(opts, uiw.SegOption{Value: string(x), Label: shortLabel(x)})
	}
	return Div(css.Class("cf-period-seg"), Attr("data-testid", "assistant-period"),
		uiw.Segmented(uiw.SegmentedProps{
			Label:    uistate.T("assistant.periodPick"),
			Selected: p.Selected,
			Options:  opts,
			OnSelect: p.OnPick,
		}),
	)
}

// insightsCard wraps a section body in the shared ui.Card + ui.SectionHeader
// pattern matching Settings and Automations.
func insightsCard(sid, title, subtitle string, badge ui.Node, body ui.Node) ui.Node {
	return Div(Attr("id", sid),
		uiw.Card(uiw.CardProps{
			Header: uiw.SectionHeader(uiw.SectionHeaderProps{
				Title:        title,
				Subtitle:     subtitle,
				HeadingLevel: 3,
				Badge:        badge,
			}),
			Body: body,
		}),
	)
}

// assistantBriefLine composes the hero's agent-voiced briefing sentence without
// repeating the headline spend total already displayed above it. When spending
// is ahead of pace and a rising category exists, it names what is pushing it;
// otherwise it summarizes the overall pace cleanly.
func assistantBriefLine(mtd, pace int64, base string, anomalies []insights.Anomaly) string {
	_ = base
	if mtd == 0 {
		return uistate.T("assistant.briefQuiet")
	}
	if mtd > pace {
		for _, a := range anomalies {
			if a.Direction == insights.Up {
				return uistate.T("assistant.briefPush", a.Category)
			}
		}
		return uistate.T("assistant.briefAbovePace")
	}
	if mtd < pace {
		return uistate.T("assistant.briefBelowPace")
	}
	return uistate.T("assistant.briefOnPace")
}

// assistantInsightsDataPanel is the Insights tab body for AssistantHub — the
// agent's briefing, rendered as a widgetized bento surface in the app's
// redesigned-page pattern: a hero tile (the month-to-date spend in the display
// serif, a pace delta pill, the briefing sentence, and figure chips), a
// toolbar (custom-values toggle + report/transaction drills), the attention
// pair (flagged activity and category shifts, each with a designed all-clear
// state), the spending trend (theme-accent chart + takeaway), the top-merchant
// and pinned-insight pair, and an opt-in FormulaBuilder tile. The same figures
// are exposed as assistant_* engine variables (engineenv.addAssistantVars) via
// the shared AssistantSpendStory/AssistantHighlights helpers, so a formula
// figure always matches the page.
func assistantInsightsDataPanel() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}

	// Hooks — all called unconditionally at stable positions, before any
	// data-dependent early return.
	_ = uistate.UseDataRevision().Get()
	nav := router.UseNavigate()
	txFilterAtom := uistate.UseTxFilter()
	scopeAtom := uistate.UseActiveScope()
	pr := uistate.UsePrefs().Get()
	rev := ui.UseState(0)
	showFormulas := ui.UseState(false)
	// WF-SM1: flags the household has already judged are hidden, but never
	// silently — showJudged is the way back to them, and every suppression this
	// app grants has to have one.
	showJudged := ui.UseState(false)
	toggleFormulas := ui.UseEvent(Prevent(func() { showFormulas.Set(!showFormulas.Get()) }))
	// G2-C8: the briefing was fixed to month-to-date, so the tab called Insights
	// could only ever show one insight. The selection is an atom rather than local
	// state so it survives a trip to another tab and back.
	periodAtom := uistate.UseInsightsPeriod()

	// ── Data setup ────────────────────────────────────────────────────────────

	settings := app.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	rates := settings.RatesIn(base)

	accounts := app.Accounts()
	sc := scopeAtom.Get()
	cats := app.Categories()
	now := time.Now()
	uncategorized := uistate.T("insights.uncategorized")
	data := useAssistantBriefing(app, sc, insightsperiod.Period(periodAtom.Get()), now, uncategorized)
	catsByName := categoryNameToIDMap(cats)
	attributions := ui.UseMemo(func() map[string]string {
		return anomalyAttributionTexts(data.Anomalies, catsByName, data.Transactions, rates, base, now)
	}, data, uistate.ActiveLanguage())
	habits := ui.UseMemo(func() []string {
		return spendHabitLines(data.Transactions, rates, base, now)
	}, data, uistate.ActiveLanguage())
	if len(accounts) == 0 {
		return ui.CreateElement(EmptyStateCTA, emptyCTAProps{
			Message: uistate.T("assistant.emptyData"), CTALabel: uistate.T("accounts.addFirst"), AddTarget: "account",
		})
	}
	accent := chartLineColor(uistate.CurrentAccent())

	// ── Drill callbacks ────────────────────────────────────────────────────────

	viewCategoryTransactions := func(catName string) {
		catID := catsByName[catName]
		f := uistate.TxFilter{Category: catID}.Normalize()
		txFilterAtom.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}

	viewMerchantTransactions := func(merchantName string) {
		f := uistate.TxFilter{Text: merchantName}.Normalize()
		txFilterAtom.Set(f)
		uistate.PersistTxFilter(f)
		nav.Navigate(uistate.RoutePath("/transactions"))
	}

	// ── Briefing figures — the SAME derivations as the assistant_* variables ──

	window := data.Window
	mtd, prev := data.Spent, data.Prior
	// Every selected range is compared with the matching prior span.
	pace := prev
	anomalies, merchants := data.Anomalies, data.Merchants
	flaggedIns := runAnomalyDetectors(app, pr.WeekStartWeekday())

	// ── Hero card: StatusHero + 3-node Pipeline + sliding period selector ─────

	spendMissing := strings.Join(data.SpentTotal.Missing, ", ")
	priorMissing := strings.Join(data.PriorTotal.Missing, ", ")
	monthMerchantMissing := strings.Join(data.MonthMerchantsMissing, ", ")
	merchantsMissing := strings.Join(data.MerchantsMissing, ", ")
	briefText := assistantBriefLine(mtd, pace, base, anomalies)
	if data.SpendError != nil {
		briefText = uistate.T("assistant.spendUnavailable")
	} else if !data.SpentTotal.Complete() {
		briefText = uistate.T("assistant.missingRates", spendMissing)
	}

	heroTone := uiw.StatusHeroAccent
	heroPills := []ui.Node{}
	if data.SpendError == nil && data.SpentTotal.Complete() && data.PriorTotal.Complete() {
		if delta := mtd - pace; delta != 0 {
			arrow, pillTone, key := "▲", uiw.PillDanger, "assistant.paceAhead"
			mag := delta
			heroTone = uiw.StatusHeroWarn
			if delta < 0 {
				arrow, pillTone, key, mag = "▼", uiw.PillPositive, "assistant.paceBehind", -delta
				heroTone = uiw.StatusHeroPositive
			}
			heroPills = append(heroPills, uiw.Pill(uiw.PillProps{
				Label:  arrow + " " + uistate.T(key, fmtMoney(money.New(mag, base))),
				Title:  uistate.T(insightsperiod.ComparisonKey(window.Period)),
				Tone:   pillTone,
				TestID: "ast-pace-delta",
			}))
		}
	}

	priorVal := fmtMoney(money.New(prev, base))
	priorDetail := uistate.T(insightsperiod.ComparisonKey(window.Period))
	if data.SpendError != nil || (!data.PriorTotal.Complete() && prev == 0) {
		priorVal = uistate.T("assistant.figureUnavailable")
	}
	if data.SpendError == nil && !data.PriorTotal.Complete() {
		priorDetail += " · " + uistate.T("assistant.missingRates", priorMissing)
	}

	merchantVal := uistate.T("insights1.pipelineMerchant0")
	merchantSub := uistate.T("insights1.pipelineMerchant")
	merchantTone := uiw.PipelineNeutral
	switch {
	case data.MonthMerchantsError != nil:
		merchantVal = uistate.T("assistant.figureUnavailable")
	case len(data.MonthMerchants) > 0:
		merchantVal = fmtMoney(money.New(data.MonthMerchants[0].Amount, base))
		merchantSub = data.MonthMerchants[0].Name
		if monthMerchantMissing != "" {
			merchantSub += " · " + uistate.T("assistant.missingRates", monthMerchantMissing)
		}
		merchantTone = uiw.PipelineAccent
	case monthMerchantMissing != "":
		merchantVal = uistate.T("assistant.figureUnavailable")
		merchantSub = uistate.T("assistant.missingRates", monthMerchantMissing)
	}
	flaggedVal := uistate.T("insights1.pipelineFlagged0")
	flaggedNodeTone := uiw.PipelinePositive
	if len(flaggedIns) > 0 {
		flaggedVal = uistate.T("insights1.pipelineFlaggedN", len(flaggedIns))
		flaggedNodeTone = uiw.PipelineWarn
	}

	heroPipeline := uiw.Pipeline(uiw.PipelineProps{
		AriaLabel: uistate.T("insights1.pipelineAria"),
		TestID:    "ast-hero-pipeline",
		Nodes: []uiw.PipelineNode{
			{
				Label:  uistate.T("insights1.pipelinePrior"),
				Value:  priorVal,
				Detail: priorDetail,
				Tone:   uiw.PipelineNeutral,
			},
			{
				Label:  uistate.T("insights1.pipelineMerchant"),
				Value:  merchantVal,
				Detail: merchantSub,
				Tone:   merchantTone,
			},
			{
				Label:  uistate.T("insights1.pipelineFlagged"),
				Value:  flaggedVal,
				Detail: uistate.T("insights1.flaggedSub"),
				Tone:   flaggedNodeTone,
			},
		},
	})

	heroValueText := fmtMoney(money.New(mtd, base))
	if data.SpendError != nil || (!data.SpentTotal.Complete() && mtd == 0) {
		heroValueText = uistate.T("assistant.figureUnavailable")
	}

	periodControl := ui.CreateElement(insightsPeriodPicker, insightsPeriodPickerProps{
		Selected: string(window.Period),
		OnPick:   func(v string) { periodAtom.Set(v) },
	})
	heroTile := Div(Attr("id", "sec-ast-hero"),
		uiw.StatusHero(uiw.StatusHeroProps{
			Tone:     heroTone,
			Title:    uistate.T(insightsperiod.LabelKey(window.Period)),
			Subtitle: briefText,
			Pills:    heroPills,
			Action:   periodControl,
			Meta: []ui.Node{
				P(css.Class("cf-hero-range"), Attr("data-testid", "ast-hero-range"),
					uistate.T("assistant.heroRange",
						pr.FormatDate(window.Start),
						pr.FormatDate(window.End.AddDate(0, 0, -1)))),
				Div(css.Class("cf-hero-figure"), Attr("data-countup", ""), Attr("data-testid", "ast-hero-value"),
					heroValueText),
				Span(Attr("data-testid", "ast-brief"), css.Class("sr-only"), briefText),
			},
			Footer: heroPipeline,
			TestID: "ast-hero",
		}),
	)

	// ── Toolbar strip ──────────────────────────────────────────────────────────

	metricsCls := "strip-toggle"
	metricsLabel := uistate.T("assistant.metricsShow")
	if showFormulas.Get() {
		metricsCls += " is-on"
		metricsLabel = uistate.T("assistant.metricsHide")
	}
	toolbar := uiw.ControlStrip(uiw.ControlStripProps{
		Controls: []ui.Node{
			Button(ClassStr(metricsCls), Type("button"), Attr("aria-pressed", ariaBool(showFormulas.Get())),
				Attr("data-testid", "ast-toggle-formulas"), Title(uistate.T("assistant.metricsTitle")),
				OnClick(toggleFormulas), Text(metricsLabel)),
		},
		Actions: []ui.Node{
			A(css.Class("btn btn-sm btn-ghost"), Href(uistate.RoutePath("/reports")), Attr("data-testid", "ast-reports-link"), uistate.T("assistant.viewReports")),
			A(css.Class("btn btn-sm btn-ghost"), Href(uistate.RoutePath("/transactions")), Attr("data-testid", "ast-transactions-link"), uistate.T("assistant.viewTransactions")),
		},
	})

	// ── Attention pair: flagged activity + category shifts ────────────────────

	var flaggedBody ui.Node
	if len(flaggedIns) == 0 {
		flaggedBody = Div(css.Class("ast-clear"), Attr("data-testid", "ast-all-clear"),
			Span(css.Class("ast-clear-mark"), "✓"),
			P(css.Class("muted"), uistate.T("assistant.flaggedClear")))
	} else {
		gotoSource := func(route string) { nav.Navigate(uistate.RoutePath(route)) }
		reviewBills := func() { nav.Navigate(uistate.RoutePath("/recurring")) }
		rows := make([]ui.Node, 0, len(flaggedIns))
		for _, run := range groupInsightRuns(flaggedIns) {
			if len(run.Items) < flaggedGroupMin {
				for _, ins := range run.Items {
					capturedIns := ins
					capturedRoute, capturedAcct, capturedText := smartInsightTarget(ins)
					rows = append(rows, ui.CreateElement(SmartAnomalyInsightRow, smartAnomalyInsightRowProps{
						Insight: capturedIns,
						Route:   capturedRoute,
						OnClick: func() {
							if capturedRoute == "/transactions" && (capturedAcct != "" || capturedText != "") {
								f := uistate.TxFilter{Account: capturedAcct, Text: capturedText}.Normalize()
								txFilterAtom.Set(f)
								uistate.PersistTxFilter(f)
							}
							nav.Navigate(uistate.RoutePath(capturedRoute))
						},
					}))
				}
				continue
			}
			props := smartAnomalyGroupRowProps{
				Run:        run,
				Heading:    flaggedGroupHeading(run.Feature, len(run.Items)),
				OnNavigate: gotoSource,
			}
			if run.Feature == "SMART-T7" { // missing / expected payments → the bills surface
				props.ReviewLabel = uistate.T("detail5.reviewBills")
				props.ReviewAria = uistate.T("detail5.reviewBillsAria")
				props.OnReview = reviewBills
			}
			rows = append(rows, ui.CreateElement(SmartAnomalyGroupRow, props))
		}
		flaggedBody = Div(css.Class("insight-list"), rows)
	}
	flaggedBadgeTone := uiw.PillPositive
	if len(flaggedIns) > 0 {
		flaggedBadgeTone = uiw.PillAttention
	}
	flaggedTile := insightsCard("sec-ast-flagged", uistate.T("insights.flaggedTitle"), uistate.T("insights1.flaggedSub"),
		uiw.Pill(uiw.PillProps{Label: fmt.Sprintf("%d", len(flaggedIns)), Tone: flaggedBadgeTone}), flaggedBody)

	knownCatIDs := make(map[string]bool, len(cats))
	for _, cat := range cats {
		knownCatIDs[cat.ID] = true
	}
	verdicts := uistate.LoadFlagVerdicts()
	shown := make([]insights.Anomaly, 0, len(anomalies))
	judged := make([]insights.Anomaly, 0, len(anomalies))
	for _, a := range anomalies {
		if verdicts.SuppressedForCategory(a.CategoryID, a.Category, knownCatIDs, now) {
			judged = append(judged, a)
			continue
		}
		shown = append(shown, a)
	}
	if showJudged.Get() {
		shown = append(shown, judged...)
	}
	highlightRow := func(a insights.Anomaly) ui.Node {
		subject := anomalyFlagSubject(a)
		key := flagVerdictKey(subject, now)
		cur, _ := verdicts.For(key)
		return ui.CreateElement(insightsHighlightRow, insightsHighlightRowProps{
			Anomaly:     a,
			Base:        base,
			Attribution: attributions[a.Category],
			Verdict:     cur.Verdict,
			OnJudge: func(v flagverdict.Verdict) {
				if v == "" {
					uistate.ForgetFlagVerdict(key)
				} else {
					uistate.RecordFlagVerdict(key, subject, v, now)
				}
				rev.Set(rev.Get() + 1)
			},
			OnDrill: viewCategoryTransactions,
		})
	}

	var highlightsBody ui.Node
	switch {
	case len(shown) == 0 && len(judged) == 0:
		highlightsBody = P(css.Class("empty"), Attr("data-testid", "ast-highlights-empty"), uistate.T("assistant.highlightsEmpty"))
	default:
		rows := MapKeyed(shown, func(a insights.Anomaly) any { return anomalyFlagSubject(a) }, highlightRow)
		highlightsBody = Fragment(
			uiw.ExpandableList(uiw.ExpandableListProps{
				Items:         rows,
				Limit:         4,
				ShowMoreLabel: insightsShowMore,
				ShowLessLabel: uistate.T("insights1.showLess"),
				ListClass:     "insight-list",
				TestID:        "ast-highlights-more",
			}),
			If(len(judged) > 0, ui.CreateElement(judgedFlagsNote, judgedFlagsNoteProps{
				Count: len(judged), Shown: showJudged.Get(),
				OnToggle: func() { showJudged.Set(!showJudged.Get()) },
			})),
		)
	}
	highlightsTile := insightsCard("sec-ast-highlights", uistate.T("insights.highlightsTitle"), uistate.T("insights1.highlightsSub"),
		uiw.Pill(uiw.PillProps{Label: fmt.Sprintf("%d", len(shown)), Tone: uiw.PillNeutral}), highlightsBody)

	// ── Trend card: the last six complete months ──────────────────────────────

	trendTile := insightsCard("sec-ast-trend", uistate.T("insights.spendTrendTitle"), uistate.T("insights1.trendSub"), nil,
		assistantSpendTrendData(data.Trend, data.TrendError, base, accent))

	// ── Merchants + pinned pair ────────────────────────────────────────────────

	var merchantsBody ui.Node
	switch {
	case data.MerchantsError != nil:
		merchantsBody = P(css.Class("empty"), Attr("role", "status"), uistate.T("assistant.merchantsUnavailable"))
	case len(merchants) == 0 && merchantsMissing != "":
		merchantsBody = P(css.Class("empty"), Attr("role", "status"), uistate.T("assistant.missingRates", merchantsMissing))
	case len(merchants) == 0:
		merchantsBody = P(css.Class("empty"), uistate.T("assistant.merchantsEmpty"))
	default:
		ms := make([]merchantSpend, len(merchants))
		for i, s := range merchants {
			ms[i] = merchantSpend{Name: s.Name, Total: s.Amount, Count: s.Count}
		}
		rows := make([]ui.Node, 0, len(ms))
		for i, merchant := range ms {
			rows = append(rows, WithKey(ui.CreateElement(insightsMerchantRow, insightsMerchantRowProps{
				Merchant: merchant, Base: base, Rank: i + 1, OnDrill: viewMerchantTransactions,
			}), merchant.Name))
		}
		merchantsBody = Fragment(
			If(merchantsMissing != "", P(css.Class("muted"), Attr("role", "status"), uistate.T("assistant.missingRates", merchantsMissing))),
			uiw.ExpandableList(uiw.ExpandableListProps{
				Items:         rows,
				Limit:         5,
				ShowMoreLabel: insightsShowMore,
				ShowLessLabel: uistate.T("insights1.showLess"),
				ListClass:     "insight-list",
				TestID:        "ast-merchants-more",
			}),
		)
	}
	merchantsTile := insightsCard("sec-ast-merchants", uistate.T("insights.topMerchantsTitle"), uistate.T("insights1.merchantsSub"), nil, merchantsBody)

	pins := app.SavedInsights()
	sort.Slice(pins, func(i, j int) bool { return pins[i].CreatedAt.After(pins[j].CreatedAt) })
	deletePinned := func(pid string) {
		if restore, err := app.DeleteSavedInsightUndo(pid); err == nil && restore != nil {
			uistate.PostUndoableAction(uistate.T("insights.pinDeleted"), func() {
				if err := restore(); err == nil {
					rev.Set(rev.Get() + 1)
				}
			})
		}
		rev.Set(rev.Get() + 1)
	}
	var pinnedBody ui.Node
	if len(pins) == 0 {
		pinnedBody = P(css.Class("empty"), uistate.T("assistant.pinnedEmpty"))
	} else {
		pinRows := MapKeyed(pins,
			func(p domain.SavedInsight) any { return p.ID },
			func(p domain.SavedInsight) ui.Node {
				return ui.CreateElement(PinnedInsightRow, pinnedInsightRowProps{
					Insight:  p,
					OnDelete: deletePinned,
				})
			},
		)
		pinnedBody = uiw.ExpandableList(uiw.ExpandableListProps{
			Items:         pinRows,
			Limit:         3,
			ShowMoreLabel: insightsShowMore,
			ShowLessLabel: uistate.T("insights1.showLess"),
			ListClass:     "rows",
			TestID:        "ast-pinned-more",
		})
	}
	pinnedTile := insightsCard("sec-ast-pinned", uistate.T("insights.pinnedTitle"), uistate.T("insights1.pinnedSub"),
		uiw.Pill(uiw.PillProps{Label: fmt.Sprintf("%d", len(pins)), Tone: uiw.PillNeutral}), pinnedBody)

	// ── Habits: what repeats, as opposed to what happened once (WF-SM2) ───────
	var habitsBody ui.Node
	if len(habits) == 0 {
		habitsBody = P(css.Class("empty"), Attr("data-testid", "ast-habits-empty"), uistate.T("habits.empty"))
	} else {
		rows := make([]ui.Node, 0, len(habits))
		for _, line := range habits {
			rows = append(rows, P(css.Class("insight-row"), Attr("data-testid", "ast-habit"), line))
		}
		habitsBody = uiw.ExpandableList(uiw.ExpandableListProps{
			Items:         rows,
			Limit:         4,
			ShowMoreLabel: insightsShowMore,
			ShowLessLabel: uistate.T("insights1.showLess"),
			ListClass:     "insight-list",
			TestID:        "ast-habits-more",
		})
	}
	habitsTile := insightsCard("sec-ast-habits", uistate.T("habits.title"), uistate.T("insights1.habitsSub"), nil, habitsBody)

	// ── What to do next, and why it is in that order (WF-SM3) ─────────────────
	nextRows, nextSkipped := rankNextActions(runActionableFindings(app, pr.WeekStartWeekday()))
	var nextBody ui.Node
	if len(nextRows) == 0 {
		nextBody = P(css.Class("empty"), Attr("data-testid", "ast-next-empty"), uistate.T("nextact.empty"))
	} else {
		rows := make([]ui.Node, 0, len(nextRows))
		for _, r := range nextRows {
			rows = append(rows, Div(css.Class("insight-row"), Attr("data-testid", "ast-next-row"),
				Span(css.Class(tw.Flex1),
					Span(ClassStr(tw.Fold(tw.Block, tw.FontMedium)), r.Title),
					Span(ClassStr("muted "+tw.Fold(tw.Block, tw.TextXs)),
						Attr("data-testid", "ast-next-impact"), r.Impact),
					If(r.Why != "", Span(ClassStr("muted "+tw.Fold(tw.Block, tw.TextXs)),
						Attr("data-testid", "ast-next-why"), r.Why)),
				)))
		}
		nextBody = Fragment(
			uiw.ExpandableList(uiw.ExpandableListProps{
				Items:         rows,
				Limit:         4,
				ShowMoreLabel: insightsShowMore,
				ShowLessLabel: uistate.T("insights1.showLess"),
				ListClass:     "insight-list",
				TestID:        "ast-next-more",
			}),
			If(nextSkipped > 0, P(ClassStr("muted "+tw.Fold(tw.TextXs, tw.Mt2)),
				Attr("data-testid", "ast-next-skipped"),
				uistate.TN("nextact.skippedOne", "nextact.skippedMany", nextSkipped))),
		)
	}
	nextTile := insightsCard("sec-ast-next", uistate.T("nextact.title"), uistate.T("insights1.nextSub"),
		uiw.Pill(uiw.PillProps{Label: fmt.Sprintf("%d", len(nextRows)), Tone: uiw.PillAccent}), nextBody)

	// ── Assemble the compact, scannable briefing stack ────────────────────────
	// Lead with the visual 6-month trend right below the hero, then pair compact
	// start-aligned cards (no stretched empty voids, capped previews + Show more).
	sections := []ui.Node{
		heroTile,
		toolbar,
		trendTile,
		Div(css.Class("card-grid-2 is-start"), flaggedTile, nextTile),
		Div(css.Class("card-grid-2 is-start"), highlightsTile, merchantsTile),
		Div(css.Class("card-grid-2 is-start"), pinnedTile, habitsTile),
	}
	if showFormulas.Get() {
		sections = append(sections, Div(css.Class("cf-reveal"),
			uiw.Card(uiw.CardProps{
				Header: uiw.SectionHeader(uiw.SectionHeaderProps{
					Title:        uistate.T("assistant.metricsShow"),
					Subtitle:     uistate.T("assistant.formulaHint"),
					HeadingLevel: 3,
				}),
				Body: ui.CreateElement(FormulaBuilder, FormulaBuilderProps{Title: uistate.T("assistant.metricsShow"), ShowSaved: true}),
			}),
		))
	}
	return Div(css.Class("cf-stack"), Attr("data-testid", "assistant-insights-surface"),
		ui.CreateElement(MonthlyReviewCard),
		sections,
	)
}

// useAssistantBriefing retains one scoped financial snapshot while presentation
// state changes. Quoted scope values distinguish institution names containing
// spaces from multiple selected institutions.
func useAssistantBriefing(app *appstate.App, sc scope.ReportScope, selected insightsperiod.Period, now time.Time, uncategorized string) *assistantview.Briefing {
	return ui.UseMemo(func() *assistantview.Briefing {
		settings := app.Settings()
		base := settings.BaseCurrency
		if base == "" {
			base = "USD"
		}
		value := assistantview.DeriveBriefing(assistantview.BriefingInput{
			Accounts: app.Accounts(), Transactions: budgetLedgerForApp(app), Categories: app.Categories(),
			Scope: sc, Period: selected, Rates: settings.RatesIn(base),
			Now: now, Uncategorized: uncategorized,
		})
		return &value
	}, revKey(app), fmt.Sprintf("%#v", sc), selected, now.Format("2006-01-02"), uncategorized)
}

// assistantSpendTrendData shows total expense outflow for each of the last six
// complete months as an area chart, with a takeaway comparing the latest complete
// month to their average, and a quiet note with fewer than 2 points. UI-only toggles
// and flag verdicts reuse the cached series instead of rescanning the ledger.
func assistantSpendTrendData(data assistantview.Trend, err error, base, accent string) ui.Node {
	if err != nil {
		return P(css.Class("empty"), Attr("role", "status"), uistate.T("assistant.spendUnavailable"))
	}
	if len(data.Flows) < 2 {
		return P(css.Class("empty"), uistate.T("assistant.trendEmpty"))
	}
	valueLabels := make([]string, len(data.Flows))
	for i, flow := range data.Flows {
		valueLabels[i] = fmtMoney(money.New(flow.Expense, base))
	}
	takeaway := ""
	switch {
	case data.Delta > 0:
		takeaway = uistate.T("assistant.trendAbove", data.LastMonth, fmtMoney(money.New(data.Delta, base)))
	case data.Delta < 0:
		takeaway = uistate.T("assistant.trendBelow", data.LastMonth, fmtMoney(money.New(-data.Delta, base)))
	default:
		takeaway = uistate.T("assistant.trendEven", data.LastMonth)
	}
	return Fragment(
		P(ClassStr("rpt-takeaway "+tw.Fold(tw.FontDisplay)), Attr("data-testid", "ast-trend-takeaway"), takeaway),
		P(css.Class("muted"), uistate.T("insights.spendTrendHint")),
		uiw.AreaChart(uiw.AreaChartProps{
			Values: data.Values, Stroke: accent, GradientID: "cf-assistant-spend",
			Label: uistate.T("insights.spendTrendTitle"), Labels: data.Labels, ValueLabels: valueLabels,
		}),
	)
}

// insightsShowMore labels the collapsed toggle on the Assistant insight lists.
func insightsShowMore(hidden int) string { return uistate.T("insights1.showMore", hidden) }
