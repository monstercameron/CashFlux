// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/assistantview"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/smartai"
	"github.com/monstercameron/CashFlux/internal/smartengine"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// liveSmartCounts summarizes the persisted Smart settings by tier for the
// smart_* engine variables (and this surface's hero) — the single derivation
// both read, so the hero figure and the formula variable can never disagree.
func liveSmartCounts() engineenv.SmartCounts {
	settings := uistate.LoadSmartSettings()
	var c engineenv.SmartCounts
	for _, code := range settings.EnabledCodes() {
		switch {
		case smartengine.HasEngine(code):
			c.FreeOn++
		case smartai.Implemented(code):
			c.AIOn++
		}
	}
	return c
}

// smartHeroVoice picks the hero's agent-voiced line for the current posture.
func smartHeroVoice(counts engineenv.SmartCounts, openInsights int) string {
	switch {
	case counts.FreeOn+counts.AIOn == 0:
		return uistate.T("smart.heroVoiceOff")
	case openInsights > 0:
		return uistate.T("smart.heroVoiceFindings", openInsights)
	default:
		return uistate.T("smart.heroVoiceQuiet")
	}
}

type smartSurfaceMemo struct {
	insights []smart.Insight
	capped   []smart.Insight
	findings int
}

var smartSurfaceCache = newViewCache[smartSurfaceMemo](8)

// SmartSurface is the redesigned Smart panel (the /assistant Smart tab and the
// /smart route): ONE flattened bento surface instead of nested tabs — an
// agent-voiced hero tile (how many features are watching, split by tier with
// honest cost chips, the same counts the smart_* engine variables expose),
// then the live insight feed, the AI features and digest pair, and the full
// opt-in catalog — all visible on one scroll, each section keeping its proven
// internals (toggles, pager, cadence, density dial).
func SmartSurface() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get() // re-render on data or settings change
	// Defer the below-the-fold opt-in catalog + digest config off the initial mount;
	// the findings feed (the reason people open this page) paints immediately.
	catalogReady := useAfterSettle("smart-hub")

	pr := uistate.UsePrefs().Get()
	weekStart := pr.WeekStartWeekday()
	backendAI := uistate.BackendAIActive(pr)
	hasProvider := aiProviderConfigured(app, backendAI)
	conn := resolveAIConn(app, backendAI, pr.ServerURL, pr.ServerToken)

	settings := uistate.LoadSmartSettings()
	surfaceKey := fmt.Sprintf("%s|%d|%s|%s|%v", revKey(app), weekStart, time.Now().Format("2006-01-02"), uistate.ActiveLanguage(), settings)
	computed := memoByRev(smartSurfaceCache, surfaceKey, func() smartSurfaceMemo {
		ins := runSmart(app, weekStart, settings)
		// Reconcile overlapping findings: two engines can reach the same conclusion,
		// and showing it twice reads as noise. Dedupe once, up front, so both the hero
		// count and every downstream section work off the same reconciled set.
		ins = smart.DedupeInsights(ins)
		smart.SortInsights(ins)
		capped := smart.CapPerRule(ins, 3)
		findings := 0
		for _, item := range capped {
			if smart.NeedsAttention(item) {
				findings++
			}
		}
		return smartSurfaceMemo{insights: ins, capped: capped, findings: findings}
	})
	insights, findings := computed.insights, computed.findings
	watchingFindings := len(computed.capped) - findings
	if watchingFindings < 0 {
		watchingFindings = 0
	}
	counts := liveSmartCounts()
	density := settings.DensityOrDefault()
	spendSummary := app.AISpendThisMonth()
	heroModel := assistantview.BuildAutomationsHeroModel(counts.FreeOn, counts.AIOn, findings, watchingFindings, spendSummary.Recorded)

	heroTitle := uistate.T(heroModel.TitleKey)
	if heroModel.HasTitleArg {
		heroTitle = uistate.T(heroModel.TitleKey, heroModel.TitleArg)
	}
	heroVoice := uistate.T(heroModel.VoiceKey)
	if heroModel.HasVoiceArg {
		heroVoice = uistate.T(heroModel.VoiceKey, heroModel.VoiceArg)
	}

	heroPills := []ui.Node{}
	if heroModel.HasAnyEnabled {
		heroPills = append(heroPills, uiw.Pill(uiw.PillProps{
			Label:  uistate.T("auto.heroPillActive", heroModel.TotalEnabled),
			Tone:   uiw.PillPositive,
			TestID: "smt-hero-count",
		}))
	} else {
		heroPills = append(heroPills, uiw.Pill(uiw.PillProps{
			Label:  uistate.T("auto.heroPillOff"),
			Tone:   uiw.PillNeutral,
			TestID: "smt-hero-count",
		}))
	}
	if counts.AIOn > 0 {
		heroPills = append(heroPills, uiw.Pill(uiw.PillProps{
			Label: uistate.T("auto.heroPillAIBilled", counts.AIOn),
			Tone:  uiw.PillAccent,
		}))
	} else {
		heroPills = append(heroPills, uiw.Pill(uiw.PillProps{
			Label: uistate.T("auto.heroPillFreeOnly"),
			Tone:  uiw.PillNeutral,
		}))
	}

	spendVal := uistate.T("auto.pipelineSpendNone")
	if spendSummary.Recorded {
		spendVal = ai.FormatCostUSD(spendSummary.CostUSD)
	}
	pipeline := uiw.Pipeline(uiw.PipelineProps{
		AriaLabel: uistate.T("auto.pipelineAria"),
		TestID:    "smart-posture",
		Nodes: []uiw.PipelineNode{
			{
				Label:  uistate.T("auto.pipelineWatching"),
				Value:  uistate.T("auto.pipelineWatchingV", heroModel.TotalEnabled),
				Detail: uistate.T("auto.pipelineWatchingD", uistate.T("smart.density."+string(density))),
				Tone:   heroModel.WatchingTone,
			},
			{
				Label:  uistate.T("auto.pipelineFindings"),
				Value:  uistate.T("auto.pipelineFindingsV", findings),
				Detail: uistate.T("auto.pipelineFindingsD", watchingFindings),
				Tone:   heroModel.FindingsTone,
			},
			{
				Label:  uistate.T("auto.pipelineSpend"),
				Value:  spendVal,
				Detail: uistate.T("auto.pipelineSpendSub"),
				Tone:   heroModel.SpendTone,
			},
		},
	})

	scrollToManage := func() {
		if doc := js.Global().Get("document"); doc.Truthy() {
			if el := doc.Call("querySelector", `[data-testid="smart-manage"]`); el.Truthy() {
				el.Call("scrollIntoView", map[string]any{"behavior": "smooth", "block": "start"})
			}
		}
	}

	hero := Div(Attr("id", "sec-smart-hero"),
		uiw.StatusHero(uiw.StatusHeroProps{
			Tone:     heroModel.HeroTone,
			Title:    heroTitle,
			Subtitle: heroVoice,
			Pills:    heroPills,
			Action: uiw.ActionButton(uiw.ActionButtonProps{
				Label:   uistate.T("auto.heroActionManage"),
				Kind:    uiw.ActionQuiet,
				Class:   "btn-sm",
				TestID:  "smart-jump-manage",
				OnClick: scrollToManage,
			}),
			Meta:   []ui.Node{Span(Attr("data-testid", "smt-hero-voice"), css.Class("smt-fine"), uistate.T("smart.heroEyebrow"))},
			Footer: pipeline,
			TestID: "smart-hero",
		}),
	)

	var freeEnabled int
	for _, code := range settings.EnabledCodes() {
		if smartengine.HasEngine(code) {
			freeEnabled++
		}
	}
	// Cap the feed above the fold on mount; the rest of the findings render after
	// first paint (catalogReady). The hero count still reflects the full set.
	feedInsights := insights
	if !catalogReady && len(feedInsights) > 5 {
		feedInsights = feedInsights[:5]
	}
	blocks := []ui.Node{
		hero,
		smartInsightsSection(feedInsights, freeEnabled, counts.FreeOn+counts.AIOn > 0),
	}
	// AI feature outputs follow the findings feed when AI rules are turned on.
	if counts.AIOn > 0 {
		blocks = append(blocks, smartAISection(settings, conn, hasProvider))
	}
	// Opt-in catalog + digest + AI spend meter mount right after first paint so
	// they never block the findings feed's initial render.
	if catalogReady {
		blocks = append(blocks, ui.CreateElement(smartCatalogDeferred, smartCatalogDeferredProps{
			Settings: settings, HasProvider: hasProvider,
		}))
	}

	return Div(css.Class("smt-deck cf-stack"), Attr("data-testid", "smart-hub"), blocks)
}

// smartCatalogDeferredProps carries what the deferred catalog needs.
type smartCatalogDeferredProps struct {
	Settings    smart.Settings
	HasProvider bool
}

// smartCatalogDeferred renders the opt-in automations catalog plus the
// two-column Digest & AI Usage pair in an isolated child component so its DOM
// stays off the mount critical path without shifting parent hooks.
func smartCatalogDeferred(props smartCatalogDeferredProps) ui.Node {
	return Div(css.Class("cf-stack cf-reveal"),
		smartManageSection(props.Settings, props.HasProvider),
		Div(css.Class("card-grid-2"),
			SmartDigestSection(props.Settings),
			ui.CreateElement(AISpendMeter),
		),
	)
}
