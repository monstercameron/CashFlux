// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/smartai"
	"github.com/monstercameron/CashFlux/internal/smartengine"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// SmartHub is the Smart screen (/smart): a tabbed home for the optional
// per-page intelligence layer. The "Insights" tab (default) shows the active
// insights from every enabled Free feature, the AI feature panel, and the
// digest controls. The "Manage" tab shows the full opt-in catalog with honest
// cost labels — Free (on-device, $0) or AI (billed per call). Everything is
// opt-in; nothing runs or costs anything until the user turns it on.
func SmartHub() ui.Node {
	// The redesigned surface: one flattened bento (hero + feed + AI/digest +
	// catalog) — no nested tabs. Kept as the registered name both the /smart
	// route and the /assistant Smart tab reference.
	return SmartSurface()
}

// insightsPagerProps carries the capped insight list into the pager component.
type insightsPagerProps struct {
	Insights []smart.Insight
}

// insightsPageSize is the number of insights shown per page in the Insights tab.
const insightsPageSize = 10

// smartInsightsTriage wraps the findings feed with the triage controls the
// 100-plus-finding scale demands (2026-07-18 assessment): a text search over
// title/detail, an urgency floor, a page filter, and a sort mode (urgency /
// biggest amounts / by page). Filtering runs over the FULL set, then the
// per-rule cap and pagination apply — so a search can surface a finding the
// uncontrolled feed would have capped away.
func smartInsightsTriage(props insightsPagerProps) ui.Node {
	// triage is the coarse bucket the feed defaults to: "needs" (Warn + Alert —
	// a decision or an action) or "watching" (the calm Nudge/Info remainder). It
	// leads the controls so the surface opens on a short "Needs you" list, not the
	// full catalog. The finer search / severity-floor / page / sort controls still
	// refine within the chosen bucket.
	triage := ui.UseState("needs")
	query := ui.UseState("")
	minSev := ui.UseState("")   // "" = all, else "nudge" | "warn" | "alert"
	pageF := ui.UseState("")    // "" = all pages
	sortMode := ui.UseState("") // "" = severity default
	onQuery := ui.UseEvent(func(v string) { query.Set(v) })
	onSev := ui.UseEvent(func(e ui.Event) { minSev.Set(e.GetValue()) })
	onPage := ui.UseEvent(func(e ui.Event) { pageF.Set(e.GetValue()) })
	onSort := ui.UseEvent(func(e ui.Event) { sortMode.Set(e.GetValue()) })

	// Partition to the active bucket first, while counting both buckets so the
	// Needs-you / Watching switch shows live totals up front.
	wantNeeds := triage.Get() != "watching"
	needsCount, watchingCount := 0, 0
	bucket := make([]smart.Insight, 0, len(props.Insights))
	for _, ins := range props.Insights {
		isNeeds := smart.NeedsAttention(ins)
		if isNeeds {
			needsCount++
		} else {
			watchingCount++
		}
		if isNeeds == wantNeeds {
			bucket = append(bucket, ins)
		}
	}

	sevOf := map[string]smart.Severity{"nudge": smart.SeverityNudge, "warn": smart.SeverityWarn, "alert": smart.SeverityAlert}
	filtered := smart.FilterInsights(bucket, query.Get(), sevOf[minSev.Get()], smart.Page(pageF.Get()))
	smart.SortInsightsBy(filtered, smart.SortMode(sortMode.Get()))
	capped := smart.CapPerRule(filtered, 3)

	needsLabel := uistate.T("smart.triageNeedsYou")
	if needsCount > 0 {
		needsLabel = fmt.Sprintf("%s (%d)", needsLabel, needsCount)
	}
	watchingLabel := uistate.T("smart.triageWatching")
	if watchingCount > 0 {
		watchingLabel = fmt.Sprintf("%s (%d)", watchingLabel, watchingCount)
	}
	triageVal := "needs"
	if !wantNeeds {
		triageVal = "watching"
	}
	triageSeg := Div(Attr("data-testid", "smart-triage-view"),
		uiw.Segmented(uiw.SegmentedProps{
			Label:    uistate.T("smart.triageViewLabel"),
			Selected: triageVal,
			OnSelect: func(v string) { triage.Set(v) },
			Options: []uiw.SegOption{
				{Value: "needs", Label: needsLabel},
				{Value: "watching", Label: watchingLabel},
			},
		}),
	)

	pageOpts := []ui.Node{Option(Value(""), SelectedIf(pageF.Get() == ""), uistate.T("smart.triageAllPages"))}
	for _, p := range smart.Pages() {
		p := p
		pageOpts = append(pageOpts, Option(Value(string(p)), SelectedIf(pageF.Get() == string(p)), p.Label()))
	}

	controls := Div(css.Class("filter-strip-controls", tw.FlexWrap), Attr("data-testid", "smart-triage"),
		Input(css.Class("field"), Type("search"), Attr("data-testid", "smart-triage-search"),
			Attr("aria-label", uistate.T("smart.triageSearch")), Placeholder(uistate.T("smart.triageSearch")), OnInput(onQuery), uiw.FieldValue(query.Get())),
		Select(css.Class("fctrl-select"), Attr("data-testid", "smart-triage-sev"),
			Attr("aria-label", uistate.T("smart.triageSevLabel")), Title(uistate.T("smart.triageSevLabel")), OnChange(onSev),
			Option(Value(""), SelectedIf(minSev.Get() == ""), uistate.T("smart.triageSevAll")),
			Option(Value("nudge"), SelectedIf(minSev.Get() == "nudge"), uistate.T("smart.triageSevNudge")),
			Option(Value("warn"), SelectedIf(minSev.Get() == "warn"), uistate.T("smart.triageSevWarn")),
			Option(Value("alert"), SelectedIf(minSev.Get() == "alert"), uistate.T("smart.triageSevAlert")),
		),
		Select(append([]any{css.Class("fctrl-select"), Attr("data-testid", "smart-triage-page"),
			Attr("aria-label", uistate.T("smart.triagePageLabel")), Title(uistate.T("smart.triagePageLabel")), OnChange(onPage)},
			nodesToAny(pageOpts)...)...),
		Select(css.Class("fctrl-select"), Attr("data-testid", "smart-triage-sort"),
			Attr("aria-label", uistate.T("smart.triageSortLabel")), Title(uistate.T("smart.triageSortLabel")), OnChange(onSort),
			Option(Value(""), SelectedIf(sortMode.Get() == ""), uistate.T("smart.triageSortSeverity")),
			Option(Value(string(smart.SortByAmount)), SelectedIf(sortMode.Get() == string(smart.SortByAmount)), uistate.T("smart.triageSortAmount")),
			Option(Value(string(smart.SortByPage)), SelectedIf(sortMode.Get() == string(smart.SortByPage)), uistate.T("smart.triageSortPage")),
		),
	)

	var list ui.Node
	if len(capped) == 0 {
		// With no finer filter active, an empty bucket gets a calm, bucket-specific
		// line (an empty "Needs you" is a win); a filter that matches nothing keeps
		// the "no match" copy.
		msg := uistate.T("smart.triageNoMatch")
		if query.Get() == "" && minSev.Get() == "" && pageF.Get() == "" {
			if wantNeeds {
				msg = uistate.T("smart.needsClear")
			} else {
				msg = uistate.T("smart.watchingEmpty")
			}
		}
		list = P(ClassStr(tw.Fold(tw.FontMD, tw.TextDim)), Attr("data-testid", "smart-triage-empty"), msg)
	} else {
		list = ui.CreateElement(smartInsightsPager, insightsPagerProps{Insights: capped})
	}
	return Fragment(Div(css.Class("smart-triage-bar"), triageSeg, controls), list)
}

// nodesToAny widens a node slice for variadic element constructors.
func nodesToAny(in []ui.Node) []any {
	out := make([]any, len(in))
	for i, n := range in {
		out[i] = n
	}
	return out
}

// smartInsightsPager renders the paginated insight list. It is its own component
// so the pagination On* hooks sit at stable positions (no hooks in loops rule).
func smartInsightsPager(props insightsPagerProps) ui.Node {
	page := ui.UseState(0) // 0-based current page

	all := props.Insights
	total := len(all)
	totalPages := (total + insightsPageSize - 1) / insightsPageSize
	if totalPages < 1 {
		totalPages = 1
	}

	cur := page.Get()
	if cur >= totalPages {
		cur = totalPages - 1
		page.Set(cur)
	}

	start := cur * insightsPageSize
	end := start + insightsPageSize
	if end > total {
		end = total
	}
	pageInsights := all[start:end]

	onPrev := ui.UseEvent(func() {
		if p := page.Get(); p > 0 {
			page.Set(p - 1)
		}
	})
	onNext := ui.UseEvent(func() {
		if p := page.Get(); p < totalPages-1 {
			page.Set(p + 1)
		}
	})

	var pager ui.Node = Fragment()
	if totalPages > 1 {
		prevBtn := Button(css.Class("btn btn-sm btn-ghost"), Type("button"),
			Attr("data-testid", "smart-insights-prev"),
			Attr("aria-label", uistate.T("smart.prevPage")),
			OnClick(onPrev),
			uistate.T("smart.prevPage"),
		)
		if cur == 0 {
			prevBtn = Button(css.Class("btn btn-sm btn-ghost"), Type("button"),
				Attr("data-testid", "smart-insights-prev"),
				Attr("disabled", "true"),
				uistate.T("smart.prevPage"),
			)
		}
		nextBtn := Button(css.Class("btn btn-sm btn-ghost"), Type("button"),
			Attr("data-testid", "smart-insights-next"),
			Attr("aria-label", uistate.T("smart.nextPage")),
			OnClick(onNext),
			uistate.T("smart.nextPage"),
		)
		if cur >= totalPages-1 {
			nextBtn = Button(css.Class("btn btn-sm btn-ghost"), Type("button"),
				Attr("data-testid", "smart-insights-next"),
				Attr("disabled", "true"),
				uistate.T("smart.nextPage"),
			)
		}
		pager = Div(ClassStr(tw.Fold(tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Gap2, tw.Mt2)),
			Attr("data-testid", "smart-insights-pager"),
			prevBtn,
			Span(ClassStr(tw.Fold(tw.FontXS, tw.TextDim)),
				uistate.T("smart.pageOf", cur+1, totalPages),
			),
			nextBtn,
		)
	}

	return Fragment(
		smartInsightList(pageInsights),
		pager,
	)
}

// smartInsightsSection renders the active Free-engine insights, or a calm
// empty/onboarding state. anyEnabled covers AI features too, so the onboarding
// copy only shows when nothing at all is on; when only AI features are enabled
// the section steps aside (the AI section carries the value). Insights are
// capped to 3 per rule (highest-severity kept) and then paginated.
func smartInsightsSection(insights []smart.Insight, freeEnabled int, anyEnabled bool) ui.Node {
	var body ui.Node
	switch {
	case !anyEnabled:
		body = P(ClassStr(tw.Fold(tw.FontMD, tw.TextDim)), uistate.T("smart.onboard"))
	case freeEnabled == 0:
		return Fragment() // only AI features on — nothing to show here
	case len(insights) == 0:
		body = P(ClassStr(tw.Fold(tw.FontMD, tw.TextDim)), uistate.T("smart.allClear"))
	default:
		// Wrapped in a plain Div: a bare component as the card's direct child
		// mounts AFTER its header sibling in the DOM (GWC component-sibling
		// ordering quirk), which rendered the "Your insights" title at the
		// card's bottom.
		body = Div(ui.CreateElement(smartInsightsTriage, insightsPagerProps{Insights: insights}))
	}
	badgeTone := uiw.PillNeutral
	if len(insights) > 0 {
		badgeTone = uiw.PillAttention
	}
	return uiw.Card(uiw.CardProps{
		Header: uiw.SectionHeader(uiw.SectionHeaderProps{
			Title:    uistate.T("smart.findingsTitle"),
			Subtitle: uistate.T("auto.findingsSub"),
			Badge: uiw.Pill(uiw.PillProps{
				Label: fmt.Sprintf("%d", len(insights)),
				Tone:  badgeTone,
			}),
		}),
		TestID: "smart-insights",
		Body:   body,
	})
}

// implementedFeaturesForPage returns the page's features that have a working
// engine today, so the manage list never offers a dead toggle.
func implementedFeaturesForPage(p smart.Page) []smart.Feature {
	var out []smart.Feature
	for _, f := range smart.FeaturesForPage(p) {
		if smartengine.HasEngine(f.Code) || smartai.Implemented(f.Code) {
			out = append(out, f)
		}
	}
	return out
}

// pagesWithImplemented returns the pages that have at least one shipped feature.
func pagesWithImplemented() []smart.Page {
	var out []smart.Page
	for _, p := range smart.Pages() {
		if len(implementedFeaturesForPage(p)) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// smartManageSection renders the opt-in catalog grouped by page. Only features
// with a working engine are listed, so every toggle has a real effect. Its
// header carries the global controls: the density dial + bulk enable/disable.
func smartManageSection(settings smart.Settings, hasProvider bool) ui.Node {
	return uiw.Card(uiw.CardProps{
		Header: uiw.SectionHeader(uiw.SectionHeaderProps{
			Title:    uistate.T("auto.manageTitle"),
			Subtitle: uistate.T("smart.manageHint"),
			Badge: uiw.Pill(uiw.PillProps{
				Label: fmt.Sprintf("%d", settings.EnabledCount()),
				Tone:  uiw.PillPositive,
			}),
		}),
		TestID: "smart-manage",
		Body: Div(ClassStr(tw.Fold(tw.FlexCol, tw.Gap3)),
			ui.CreateElement(smartManageControls, struct{}{}),
			Div(ClassStr(tw.Fold(tw.FlexCol, tw.Gap2)),
				// Each page's features fold behind a shared Disclosure accordion
				// carrying its enabled/total pill.
				MapKeyed(pagesWithImplemented(),
					func(p smart.Page) any { return string(p) },
					func(p smart.Page) ui.Node {
						feats := implementedFeaturesForPage(p)
						enabled := 0
						for _, f := range feats {
							if settings.IsEnabled(f.Code) {
								enabled++
							}
						}
						return ui.CreateElement(smartCatalogGroup, smartCatalogGroupProps{
							Page: p, Enabled: enabled, Total: len(feats),
							Settings: settings, HasProvider: hasProvider,
						})
					},
				),
			),
		),
	})
}

type smartCatalogGroupProps struct {
	Page        smart.Page
	Enabled     int
	Total       int
	Settings    smart.Settings
	HasProvider bool
}

// smartCatalogOpen remembers which catalog groups are expanded for the whole
// session (a package-level map, not component state — toggling a feature bumps
// the data revision and can remount the surface, which would otherwise snap
// every group shut mid-interaction).
var smartCatalogOpen = map[string]bool{}

// smartCatalogGroup renders one page's feature group behind a shared accessible
// ui.Disclosure accordion carrying the page label and enabled/total pill.
func smartCatalogGroup(p smartCatalogGroupProps) ui.Node {
	tone := uiw.PillNeutral
	if p.Enabled > 0 {
		tone = uiw.PillPositive
	}
	return uiw.Disclosure(uiw.DisclosureProps{
		ID:     "smart-group-panel-" + string(p.Page),
		TestID: "smart-group-" + string(p.Page),
		Class:  "cf-disclosure-card",
		Open:   smartCatalogOpen[string(p.Page)],
		OnToggle: func(open bool) {
			smartCatalogOpen[string(p.Page)] = open
		},
		Summary: Div(css.Class("cf-disclosure-row-head"),
			Span(css.Class("cf-disclosure-row-title"), p.Page.Label()),
			uiw.Pill(uiw.PillProps{
				Label: fmt.Sprintf("%d / %d", p.Enabled, p.Total),
				Tone:  tone,
			}),
		),
		Body: smartPageGroup(p.Page, p.Settings, p.HasProvider),
	})
}

// smartManageControls renders the global automation controls as a structured
// SettingList: a sliding Segmented density dial plus ActionButton quick-setup
// toggles.
func smartManageControls(_ struct{}) ui.Node {
	rev := uistate.UseDataRevision()
	settings := uistate.LoadSmartSettings()
	density := settings.DensityOrDefault()
	enabledCount := settings.EnabledCount()

	densOpts := make([]uiw.SegOption, 0, len(smart.AllDensities()))
	for _, d := range smart.AllDensities() {
		densOpts = append(densOpts, uiw.SegOption{Value: string(d), Label: d.Label()})
	}

	return uiw.SettingList(
		uiw.SettingRow(uiw.SettingRowProps{
			Title:       uistate.T("auto.densityRowTitle"),
			Description: uistate.T("auto.densityRowDesc"),
			Action: Div(Attr("data-testid", "smart-density"),
				uiw.Segmented(uiw.SegmentedProps{
					Label:    uistate.T("smart.densityLabel"),
					Selected: string(density),
					Options:  densOpts,
					OnSelect: func(v string) {
						uistate.SetSmartDensity(smart.Density(v))
						rev.Set(rev.Get() + 1)
					},
				}),
			),
		}),
		uiw.SettingRow(uiw.SettingRowProps{
			Title:       uistate.T("auto.bulkRowTitle"),
			Description: uistate.T("auto.bulkRowDesc"),
			Action: Div(css.Class("smt-bulk-actions"),
				uiw.ActionButton(uiw.ActionButtonProps{
					Label:     uistate.T("smart.enableFreeOnly"),
					TestID:    "smart-enable-free",
					AriaLabel: uistate.T("smart.enableFreeOnly"),
					Kind:      uiw.ActionQuiet,
					Class:     "btn-sm",
					OnClick: func() {
						uistate.EnableFreeSmart()
						rev.Set(rev.Get() + 1)
					},
				}),
				uiw.ActionButton(uiw.ActionButtonProps{
					Label:     uistate.T("smart.enableAll"),
					TestID:    "smart-enable-all",
					AriaLabel: uistate.T("smart.enableAll"),
					Kind:      uiw.ActionQuiet,
					Class:     "btn-sm",
					OnClick: func() {
						uistate.EnableAllSmart()
						rev.Set(rev.Get() + 1)
					},
				}),
				uiw.ActionButton(uiw.ActionButtonProps{
					Label:     uistate.T("smart.disableAll"),
					TestID:    "smart-disable-all",
					AriaLabel: uistate.T("smart.disableAll"),
					Kind:      uiw.ActionQuiet,
					Class:     "btn-sm btn-ghost",
					Disabled:  enabledCount == 0,
					OnClick: func() {
						uistate.DisableAllSmart()
						rev.Set(rev.Get() + 1)
					},
				}),
			),
		}),
	)
}

// smartPageGroup renders one page's feature toggle rows inside its Disclosure.
func smartPageGroup(page smart.Page, settings smart.Settings, hasProvider bool) ui.Node {
	feats := implementedFeaturesForPage(page)
	return Div(ClassStr(tw.Fold(tw.FlexCol)),
		MapKeyed(feats,
			func(f smart.Feature) any { return f.Code },
			func(f smart.Feature) ui.Node {
				return ui.CreateElement(smartFeatureRow, smartRowProps{F: f, On: settings.IsEnabled(f.Code), HasProvider: hasProvider})
			},
		),
	)
}

// smartRowProps carries one catalog feature and its current opt-in state.
type smartRowProps struct {
	F           smart.Feature
	On          bool
	HasProvider bool
}

// tierBadge renders the Free/AI cost pill for a feature using shared ui.Pill.
func tierBadge(f smart.Feature, hasProvider bool) ui.Node {
	if f.Tier == smart.TierFree {
		return uiw.Pill(uiw.PillProps{
			Label: uistate.T("smart.tierFree"),
			Tone:  uiw.PillPositive,
		})
	}
	cents, ok := smartWorstCaseCostCents(f)
	costText := uistate.T("insights.costUnavailable")
	if ok {
		costText = smart.FormatCents(cents) + uistate.T("smart.perUse")
	}
	label := uistate.T("smart.tierAI") + " · " + costText
	if !hasProvider {
		label += " · " + uistate.T("smart.needsProvider")
	}
	return uiw.Pill(uiw.PillProps{
		Label: label,
		Tone:  uiw.PillAccent,
	})
}

// smartFeatureRow is one feature's management row: the name + cost badge, and —
// when enabled — its run controls (a cadence/schedule picker for AI features, a
// mute/snooze button) plus the on/off switch. Its own component so the On* hooks
// sit at stable positions (the On*-hooks-in-loops rule).
func smartFeatureRow(props smartRowProps) ui.Node {
	rev := uistate.UseDataRevision()
	f := props.F
	settings := uistate.LoadSmartSettings()
	muted := settings.IsMuted(f.Code)
	cad := settings.CadenceFor(f.Code)

	agree := func() { uistate.AgreeToAI(f.Code, uistate.BackendAIActive(uistate.CurrentPrefs().Normalize())) }

	onChange := func(on bool) {
		if on && f.IsAI() {
			agree()
		}
		uistate.SetSmartFeatureEnabled(f.Code, on)
		rev.Set(rev.Get() + 1)
	}
	onMute := ui.UseEvent(func() {
		uistate.SetSmartMuted(f.Code, !muted)
		rev.Set(rev.Get() + 1)
	})
	onCadence := ui.UseEvent(func(v string) {
		if f.IsAI() {
			agree()
		}
		uistate.SetSmartCadence(f.Code, smart.Cadence(v))
		rev.Set(rev.Get() + 1)
	})

	// Run controls — only meaningful when the feature is on.
	var controls ui.Node = Fragment()
	if props.On {
		// Cadence/schedule picker: AI only (Free features are free + instant, so
		// they always run live — scheduling them would be a no-op control).
		var cadencePicker ui.Node = Fragment()
		if f.Tier == smart.TierAI {
			cadencePicker = Select(ClassStr("field "+tw.Fold(tw.FontXS)),
				Attr("data-testid", "smart-cadence-"+f.Code),
				Attr("aria-label", uistate.T("smart.schedule")),
				OnChange(onCadence),
				MapKeyed(smart.AllCadences(),
					func(c smart.Cadence) any { return string(c) },
					func(c smart.Cadence) ui.Node {
						return Option(Value(string(c)), SelectedIf(c == cad), c.Label())
					},
				),
			)
		}
		muteLabel := uistate.T("smart.mute")
		if muted {
			muteLabel = uistate.T("smart.muted")
		}
		controls = Div(ClassStr(tw.Fold(tw.Flex, tw.ItemsCenter, tw.Gap2)),
			cadencePicker,
			Button(css.Class("btn btn-sm btn-ghost"), Type("button"),
				Attr("data-testid", "smart-mute-"+f.Code),
				Attr("aria-pressed", boolAttrStr(muted)),
				OnClick(onMute),
				muteLabel,
			),
		)
	}

	leftCls := tw.Fold(tw.FlexCol, tw.Gap1, tw.MinW0)
	if muted {
		leftCls = tw.Fold(tw.FlexCol, tw.Gap1, tw.MinW0, tw.Opacity60)
	}
	return Div(ClassStr(tw.Fold(tw.Flex, tw.ItemsCenter, tw.JustifyBetween, tw.Gap3, tw.Py2, tw.BorderB, tw.BorderLine)),
		Attr("data-testid", "smart-feature-"+f.Code),
		Div(ClassStr(leftCls),
			Div(ClassStr(tw.Fold(tw.Flex, tw.ItemsCenter, tw.Gap2)),
				Span(ClassStr(tw.Fold(tw.FontMD, tw.FontMedium)), f.Title),
				tierBadge(f, props.HasProvider),
			),
			Span(ClassStr(tw.Fold(tw.FontXS, tw.TextDim)), f.Summary),
		),
		Div(ClassStr(tw.Fold(tw.Flex, tw.ItemsCenter, tw.Gap3)),
			controls,
			uiw.Toggle(uiw.ToggleProps{On: props.On, OnChange: onChange, Label: f.Title}),
		),
	)
}

// boolAttrStr renders a bool as an aria attribute value.
func boolAttrStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
