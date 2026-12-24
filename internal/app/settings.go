// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditview"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/buildinfo"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/emergencypack"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	settingsk "github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/screens"
	"github.com/monstercameron/CashFlux/internal/settingsinput"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/version"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/interop"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/state"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// backendHost extracts the lowercased host[:port] from a server URL, ignoring
// scheme, path, query, and fragment. Two URLs that differ only in path/query
// share a host, so editing the path of the same server doesn't drop the session;
// pointing at a different host does (§3.4 switch-server flow).
func backendHost(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(s)
}

// settingsPage hosts the tabbed settings form as the routed /settings page —
// the same component the flip-modal host mounts, laid out for the content
// column.
func settingsPage() uic.Node {
	return Div(css.Class("settings-page", "cf-tab-view"), uic.CreateElement(globalSettingsForm))
}

// The screens registry can't import this package (app imports screens), so the
// /settings route's view is injected at boot.
func init() {
	screens.SettingsView = func() uic.Node { return uic.CreateElement(settingsPage) }
}

// SettingsHost mounts at the shell root and renders the active settings panel
// (per-widget or global) as a FlipPanel overlay, driven by the shared settings
// atom. It renders nothing when no panel is open.
func SettingsHost() uic.Node {
	settings := uistate.UseSettings()
	target := settings.Get()
	if !target.Open() {
		return Fragment()
	}
	closePanel := func() { settings.Set(uistate.SettingsTarget{}) }

	switch target.Kind {
	case "global":
		return ui.FlipPanel(ui.FlipPanelProps{
			Title: uistate.T("settings.panelTitle"),
			// FlipLarge width (the standard for global settings); a taller responsive
			// height for this, the densest panel in the app.
			Width:  ui.FlipLargeW,
			Height: "min(90vh, 900px)",
			Back:   uic.CreateElement(globalSettingsForm),
			// Every setting in this panel applies live on change (currency, FX, screens,
			// freshness, prefs, etc.), so a Save/Cancel footer is misleading — use a
			// single Close button instead (§6.17).
			CloseOnly: true,
			OnClose:   closePanel,
		})
	default: // "widget"
		return ui.FlipPanel(ui.FlipPanelProps{
			Title: target.Title,
			Back:  uic.CreateElement(widgetSettingsForm, widgetSettingsFormProps{ID: target.ID, Title: target.Title}),
			// A widget with no settings schema has nothing to save — show a single
			// Close button instead of a misleading Cancel/Save (C11).
			CloseOnly: !widgetcfg.Has(target.ID),
			OnClose:   closePanel,
		})
	}
}

type widgetSettingsFormProps struct {
	ID    string
	Title string
}

// widgetSettingsForm is the per-widget settings back face. It renders the
// widget's registered widgetcfg.Schema generically (toggle/number/select),
// bound to the persisted WidgetConfigs atom so changes survive reloads. Widgets
// with no schema yet show a friendly placeholder.
type notifySettingsProps struct {
	Base          string
	Symbol        string
	Units         currency.Units
	FreshnessRows []uic.Node
}

// notifySettings renders the redesigned Settings → Alerts tab:
//   - StatusHero + 3-node Pipeline (Rules ⇄ Delivery ⇄ Schedule)
//   - 2-column grid: Delivery & schedule (browser notifications, digest cadence
//     Segmented control, quiet hours) + Balance freshness windows (8 account types)
//   - Full-width Alert rules card with a 2-column grid of per-rule cards (toggle,
//     threshold, household member routing, and live "Test this rule" preview).
func notifySettings(props notifySettingsProps) uic.Node {
	on := uic.UseState(uistate.BrowserNotifyEnabled())
	rev := uic.UseState(0)
	_ = rev.Get()
	bumpLocal := func() { rev.Update(func(n int) int { return n + 1 }) }

	// Load the persisted rule config on each render; child rows re-read on write
	// and call bumpLocal so the hero and active-count pill stay live.
	ruleKey := notify.RuleConfigKey()
	cfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(ruleKey))
	rules := notify.DefaultRules()
	enabledCount, totalCount := countEnabledAlerts(cfg, rules)

	heroTone, heroTitleKey, heroSubKey, deliveryPillKey := alertsHeroState(enabledCount, on.Get())
	heroSub := uistate.T(heroSubKey)
	if enabledCount > 0 {
		heroSub = uistate.T(heroSubKey, enabledCount, totalCount)
	}
	deliveryPillTone := ui.PillNeutral
	if heroTone == ui.StatusHeroPositive {
		deliveryPillTone = ui.PillPositive
	}
	rulesPillTone := ui.PillPositive
	if enabledCount == 0 {
		rulesPillTone = ui.PillNeutral
	}

	rulesNodeTone := ui.PipelinePositive
	rulesNodeSub := uistate.T("alerts1.pipelineRulesSub")
	if enabledCount == 0 {
		rulesNodeTone = ui.PipelineNeutral
		rulesNodeSub = uistate.T("alerts1.pipelineRulesMutedSub")
	}
	deliveryVal := uistate.T("alerts1.pipelineInAppVal")
	deliverySub := uistate.T("alerts1.pipelineInAppSub")
	deliveryTone := ui.PipelineNeutral
	if on.Get() {
		deliveryVal = uistate.T("alerts1.pipelineBrowserVal")
		deliverySub = uistate.T("alerts1.pipelineBrowserSub")
		deliveryTone = ui.PipelinePositive
	}
	quietSummary := formatQuietWindow(cfg.QuietStartMin, cfg.QuietEndMin)
	quietTone := ui.PipelineNeutral
	if quietSummary == "" {
		quietSummary = uistate.T("alerts1.pipelineQuietOff")
	} else {
		quietTone = ui.PipelinePositive
	}
	digestLabel := uistate.T("settings.digestWeekly")
	if cfg.EffectiveDigestCadence() == notify.DigestMonthly {
		digestLabel = uistate.T("settings.digestMonthly")
	}

	pipeline := ui.Pipeline(ui.PipelineProps{
		AriaLabel: uistate.T("alerts1.title"),
		TestID:    "alerts-summary-pipeline",
		Nodes: []ui.PipelineNode{
			{
				Label:  uistate.T("alerts1.pipelineRules"),
				Value:  uistate.T("alerts1.pipelineRulesVal", enabledCount, totalCount),
				Detail: rulesNodeSub,
				Tone:   rulesNodeTone,
			},
			{
				Label:  uistate.T("alerts1.pipelineDelivery"),
				Value:  deliveryVal,
				Detail: deliverySub,
				Tone:   deliveryTone,
			},
			{
				Label:  uistate.T("alerts1.pipelineSchedule"),
				Value:  quietSummary,
				Detail: uistate.T("alerts1.pipelineQuietSub", digestLabel),
				Tone:   quietTone,
			},
		},
	})

	deliveryCard := ui.Card(ui.CardProps{
		TestID: "alerts-delivery-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("alerts1.deliveryCardTitle")),
		),
		Body: ui.SettingList(
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.notifyBrowser"),
				Description: uistate.T("alerts1.browserDesc"),
				Action: ui.Toggle(ui.ToggleProps{
					Label: uistate.T("settings.notifyBrowser"),
					On:    on.Get(),
					OnChange: func(v bool) {
						on.Set(v)
						uistate.SetBrowserNotifyEnabled(v)
						if v {
							if N := js.Global().Get("Notification"); N.Truthy() && N.Get("permission").String() == "default" {
								N.Call("requestPermission")
							}
						}
					},
				}),
			}),
			uic.CreateElement(digestCadenceRow, notifySubRowProps{OnChanged: bumpLocal}),
			uic.CreateElement(quietHoursRow, notifySubRowProps{OnChanged: bumpLocal}),
		),
	})

	freshnessCard := ui.Card(ui.CardProps{
		TestID: "alerts-freshness-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("alerts1.freshnessCardTitle")),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontXS, tw.TextDim), uistate.T("settings.freshnessHint")+" "+uistate.T("alerts1.freshnessZeroNote")),
			Div(css.Class("freshness-grid"), props.FreshnessRows),
		),
	})

	base := cmp.Or(props.Base, "USD")
	sym := cmp.Or(props.Symbol, currency.Symbol(base))
	rows := make([]any, 0, len(rules))
	for _, r := range rules {
		rp := alertRowProps{
			RuleID:    r.ID,
			RuleKey:   ruleKey,
			Label:     alertLabel(r.ID),
			Base:      base,
			Units:     props.Units,
			Enabled:   cfg.IsEnabled(r.ID),
			MemberID:  cfg.MemberFor(r.ID),
			OnChanged: bumpLocal,
		}
		// Attach threshold controls for rules that expose a user-tunable threshold.
		switch r.ID {
		case notify.RuleLarge, notify.RuleLowBalance, notify.RulePaycheck, notify.RuleUnusual:
			text, savedMinor, doubt := notify.AlertLimitDisplay(r.ID, base, props.Units, cfg)
			rp.ThresholdLabel = sym
			rp.ThresholdText = text
			rp.ThresholdIsMoney = true
			rp.SavedMinor = savedMinor
			rp.Doubt = doubt
		case notify.RuleBillDue:
			// Days rule: display and store directly as integer days.
			defaultDays := int(r.Threshold)
			overrideDays := cfg.Thresholds[r.ID]
			displayVal := defaultDays
			if overrideDays > 0 {
				displayVal = int(overrideDays)
			}
			rp.ThresholdLabel = "days"
			rp.ThresholdText = strconv.Itoa(displayVal)
			rp.ThresholdIsMoney = false
		}
		rows = append(rows, uic.CreateElement(alertRow, rp))
	}
	alertChildren := make([]any, 0, len(rules)+2)
	alertChildren = append(alertChildren, css.Class("alert-rules-grid"), Attr("data-testid", "settings-manage-alerts"))
	alertChildren = append(alertChildren, rows...)

	rulesCard := ui.Card(ui.CardProps{
		TestID: "alerts-rules-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("alerts1.rulesCardTitle")),
			ui.Pill(ui.PillProps{Label: uistate.T("alerts1.activeRulesPill", enabledCount, totalCount), Tone: rulesPillTone}),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("alerts1.rulesCardSubtitle")),
			Div(alertChildren...),
		),
	})

	return Div(css.Class("alerts-tab", tw.Flex, tw.FlexCol, tw.Gap4), Attr("data-testid", "settings-notifications"),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			H2(css.Class(tw.FontXL, tw.FontSemibold), uistate.T("alerts1.title")),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("alerts1.subtitle")),
		),
		ui.StatusHero(ui.StatusHeroProps{
			Tone:     heroTone,
			Title:    uistate.T(heroTitleKey),
			Subtitle: heroSub,
			Pills: []uic.Node{
				ui.Pill(ui.PillProps{Label: uistate.T(deliveryPillKey), Tone: deliveryPillTone}),
				ui.Pill(ui.PillProps{Label: uistate.T("alerts1.activeRulesPill", enabledCount, totalCount), Tone: rulesPillTone}),
			},
			Footer: pipeline,
			TestID: "alerts-status-card",
		}),
		Div(css.Class("card-grid-2"),
			deliveryCard,
			freshnessCard,
		),
		rulesCard,
	)
}

// alertLabelKey maps a notify rule ID to its i18n key. Unknown IDs fall back to
// the raw ID so a newly added rule is still labelled rather than blank.
func alertLabelKey(ruleID string) string {
	switch ruleID {
	case "default-bill-due":
		return "settings.alert.billDue"
	case "default-budget":
		return "settings.alert.budgetThreshold"
	case "default-stale":
		return "settings.alert.staleBalance"
	case "default-digest":
		return "settings.alert.digest"
	case "default-backup":
		return "settings.alert.backupDue"
	case "default-large":
		return "settings.alert.largeTransaction"
	case "default-low-balance":
		return "settings.alert.lowBalance"
	case "default-paycheck":
		return "settings.alert.paycheckLanded"
	case "default-unusual":
		return "settings.alert.unusualCharge"
	case "default-task-reminder":
		return "settings.alert.taskReminder"
	default:
		return ""
	}
}

// alertLabel is what the settings row actually shows for a rule (C410).
//
// The mapping above covers every rule that ships. The fallback matters for the
// one that does not yet: previously an unmapped id was handed to the translator,
// which returns an unknown key unchanged, so the row rendered the literal string
// "default-unusual" — a raw identifier in a settings list, which is what the
// reviewer saw. A humanized id is not as good as real copy, but it is a label
// rather than a leak, and TestEveryAlertRuleHasALabel keeps it a safety net
// rather than the norm.
func alertLabel(ruleID string) string {
	if key := alertLabelKey(ruleID); key != "" {
		return uistate.T(key)
	}
	return humanizeRuleID(ruleID)
}

// humanizeRuleID turns "default-low-balance" into "Low balance".
func humanizeRuleID(ruleID string) string {
	s := strings.TrimPrefix(ruleID, "default-")
	s = strings.ReplaceAll(s, "-", " ")
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.TrimSpace(s)
	if s == "" {
		return ruleID
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

type alertRowProps struct {
	RuleID  string
	RuleKey string
	Label   string
	Base    string
	Units   currency.Units
	// Enabled is the persisted enabled state for this rule.
	Enabled bool
	// MemberID is the household member this rule's alerts are routed to (C407),
	// empty for household-wide.
	MemberID string
	// ThresholdLabel is the unit label shown next to the threshold input
	// (the base currency symbol for money rules, "days" for bill-due). Empty means no threshold input.
	ThresholdLabel string
	// ThresholdText is the currently persisted threshold in exact display units
	// (decimal string in the base currency's precision for money rules, integer days for bill-due).
	ThresholdText string
	// ThresholdIsMoney indicates the input is a money amount in Base using Units decimals.
	ThresholdIsMoney bool
	// SavedMinor is the raw saved minor-unit override (0 when using the standard default).
	SavedMinor int64
	// Doubt is non-nil when an earlier version saved the threshold without recording its currency
	// in a currency that does not have two decimals.
	Doubt *money.Money
	// OnChanged notifies the parent Alerts pane so summary counts update live.
	OnChanged func()
}

type alertLimitErr struct {
	msg  string
	base string
	text string
}

// alertRow is a single per-alert-type rule card with toggle, optional threshold,
// optional member routing, and live "Test this rule" action. It is its own
// component so hooks stay at stable positions outside the loop.
func alertRow(props alertRowProps) uic.Node {
	base := cmp.Or(props.Base, "USD")
	limitErr := uic.UseState(alertLimitErr{})
	curErr := limitErr.Get()
	shownLimitErr := ""
	if curErr.msg != "" && curErr.base == base && curErr.text == props.ThresholdText {
		shownLimitErr = curErr.msg
	}

	onToggle := func(v bool) {
		// Re-read, mutate, and write back so concurrent toggles compose
		// (each row owns exactly one key).
		cfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(props.RuleKey))
		if cfg.Enabled == nil {
			cfg.Enabled = map[string]bool{}
		}
		cfg.Enabled[props.RuleID] = v
		uistate.SettingKVSet(props.RuleKey, notify.MarshalRuleConfig(cfg))
		// Settings KV only reaches IndexedDB on the autosave ticker — without
		// an immediate persist a toggle followed by a quick reload silently
		// reverts (the C2 landmine; caught by the parity-scan e2e).
		uistate.RequestPersist()
		if props.OnChanged != nil {
			props.OnChanged()
		}
	}
	onThresh := uic.UseEvent(func(v string) {
		if !props.ThresholdIsMoney {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 0 {
				return
			}
			cfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(props.RuleKey))
			if cfg.Thresholds == nil {
				cfg.Thresholds = map[string]int64{}
			}
			cfg.Thresholds[props.RuleID] = int64(n)
			uistate.SettingKVSet(props.RuleKey, notify.MarshalRuleConfig(cfg))
			uistate.RequestPersist() // same landmine as the toggle above
			if props.OnChanged != nil {
				props.OnChanged()
			}
			return
		}
		amt, errKey := notify.ParseAlertLimit(v, base, props.Units)
		if errKey != "" {
			limitErr.Set(alertLimitErr{msg: uistate.T(errKey), base: base, text: props.ThresholdText})
			return
		}
		host, err := uistate.Kernel()
		if err != nil {
			limitErr.Set(alertLimitErr{msg: uistate.KernelProblem(err), base: base, text: props.ThresholdText})
			return
		}
		ctx := context.Background()
		all, err := host.Settings.Alerts(ctx)
		if err != nil {
			limitErr.Set(alertLimitErr{msg: uistate.KernelProblem(err), base: base, text: props.ThresholdText})
			return
		}
		var rule settingsk.AlertRule
		found := false
		for _, each := range all.Rules {
			if string(each.Kind) == props.RuleID {
				rule, found = each, true
				break
			}
		}
		if !found {
			return
		}
		limit := money.Money{Amount: amt, Currency: all.Base}
		receipt, err := host.Settings.SetAlert(ctx, settingsk.AlertEdit{
			Kind: rule.Kind, On: rule.On, Limit: &limit, Days: rule.Days,
			Rhythm: rule.Rhythm, MemberID: rule.MemberID, Stamp: rule.Stamp,
		})
		if err != nil {
			limitErr.Set(alertLimitErr{msg: uistate.KernelProblem(err), base: base, text: props.ThresholdText})
			return
		}
		limitErr.Set(alertLimitErr{})
		if receipt.Changed() {
			uistate.PostKernelUndo(uistate.T("alerts1.limitSaved"), receipt)
		}
		if props.OnChanged != nil {
			props.OnChanged()
		}
	})

	// C408: "Test this rule" shows what the rule finds today without raising it.
	preview := uic.UseState("")
	runTest := func() {
		host, err := uistate.Kernel()
		var found []notifications.Alert
		if err == nil {
			found, err = host.Notifications.Preview(context.Background(), props.RuleID)
		}
		if err != nil {
			preview.Set(uistate.KernelProblem(err))
			return
		}
		n, first := len(found), ""
		if n > 0 {
			first = uistate.ResolveText(found[0].Title)
		}
		switch {
		case n == 0:
			preview.Set(uistate.T("settings.alert.testNone"))
		case n == 1:
			preview.Set(uistate.T("settings.alert.testOne", first))
		default:
			preview.Set(uistate.T("settings.alert.testMany", n, first))
		}
	}

	var threshControl uic.Node = Fragment()
	if props.ThresholdLabel != "" {
		ariaLabel := props.Label + " threshold (" + props.ThresholdLabel + ")"
		inputArgs := []any{
			css.Class("rate-in"),
			Attr("aria-label", ariaLabel),
			Attr("data-testid", "alert-limit-"+props.RuleID),
			ui.FieldValue(props.ThresholdText),
			OnChange(onThresh),
		}
		if props.ThresholdIsMoney {
			inputArgs = append(inputArgs, Type("text"), Attr("inputmode", "decimal"),
				Attr("placeholder", prefsZeroPlaceholder(props.Units.Decimals(base))))
		} else {
			inputArgs = append(inputArgs, Type("number"), Attr("min", "0"), Attr("step", "1"))
		}
		threshControl = Label(css.Class("alert-rule-field"),
			Span(uistate.T("settings.alert.threshold", props.ThresholdLabel)),
			Input(inputArgs...),
		)
	}

	// C407: who this alert belongs to (household-wide by default).
	var memberControl uic.Node = Fragment()
	if app := appstate.Default; app != nil && len(app.Members()) >= 2 {
		memberControl = uic.CreateElement(alertMemberRow, alertMemberRowProps{
			RuleID:  props.RuleID,
			Label:   props.Label,
			Members: app.Members(),
			Current: props.MemberID,
		})
	}

	itemClass := "alert-rule-item"
	if !props.Enabled {
		itemClass = "alert-rule-item is-off"
	}

	var doubtNote uic.Node = Fragment()
	if shownLimitErr == "" && props.Doubt != nil {
		savedText, _ := ui.FormatMoneyFig(money.Money{Amount: props.SavedMinor, Currency: base}, ui.MoneyMagnitude, false)
		doubtText, _ := ui.FormatMoneyFig(*props.Doubt, ui.MoneyMagnitude, false)
		doubtNote = P(css.Class(tw.TextDim, tw.FontXS),
			Attr("data-testid", "alert-limit-doubt-"+props.RuleID),
			Attr("role", "status"), Attr("aria-live", "polite"),
			uistate.T("alerts1.limitDoubt", savedText, doubtText))
	}

	return Div(ClassStr(itemClass), Attr("data-testid", "alert-rule-"+props.RuleID),
		Div(css.Class("alert-rule-head"),
			ui.ToggleRow(ui.ToggleRowProps{
				Label:    props.Label,
				On:       props.Enabled,
				OnChange: onToggle,
			}),
		),
		Div(css.Class("alert-rule-controls"),
			threshControl,
			memberControl,
			ui.ActionButton(ui.ActionButtonProps{
				Label:     uistate.T("settings.alert.test"),
				AriaLabel: uistate.T("settings.alert.testAria", props.Label),
				TestID:    "alert-test-" + props.RuleID,
				Kind:      ui.ActionQuiet,
				Class:     "btn-sm",
				OnClick:   runTest,
			}),
		),
		If(shownLimitErr != "", P(css.Class("form-err", tw.FontXS),
			Attr("data-testid", "alert-limit-error-"+props.RuleID),
			Attr("role", "alert"), shownLimitErr)),
		doubtNote,
		If(preview.Get() != "", P(css.Class(tw.TextFaint, tw.FontXS),
			Attr("data-testid", "alert-test-result-"+props.RuleID),
			Attr("role", "status"), Attr("aria-live", "polite"), preview.Get())),
	)
}

// learnThresholdRow renders a small number-input control (C35) that lets the
// user tune how many payee→category corrections must accumulate before a
// suggestion chip appears in Quick-Add. Writes directly to the preserved KV
// store via uistate.SaveLearnThreshold. Its own component so the input's
// UseEvent hook stays at a stable render position.
func learnThresholdRow() uic.Node {
	cur := uistate.LoadLearnThreshold()
	thresh := uic.UseState(cur)
	onThresh := uic.UseEvent(func(v string) {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 {
			return
		}
		thresh.Set(n)
		uistate.SaveLearnThreshold(n)
	})
	ariaLabel := uistate.T("settings.learnThresholdLabel")
	return ui.SettingRow(ui.SettingRowProps{
		Title:       uistate.T("settings.learnThresholdLabel"),
		Description: uistate.T("settings.learnThresholdHint"),
		Action: Div(css.Class("prefs-compact-input"),
			Input(css.Class("rate-in"), Type("number"), Attr("min", "1"), Attr("step", "1"),
				Attr("aria-label", ariaLabel), Attr("data-testid", "settings-learn-threshold"),
				Value(strconv.Itoa(thresh.Get())),
				OnChange(onThresh)),
			Span(css.Class(tw.FontXS, tw.TextDim), uistate.T("prefs1.learnUnit")),
		),
	})
}

// musicSettings is the Settings-modal control group for the background music: an
// on/off toggle and a volume slider. It writes the shared muzak atoms (the same
// ones the top-bar speaker button uses), so changes apply live and persist. Its
// own component so the slider's input hook stays at a stable position.
func musicSettings() uic.Node {
	enabled := uistate.UseMuzakEnabled()
	vol := uistate.UseMuzakVolume()
	pct := int(vol.Get()*100 + 0.5)
	apply := func(e uic.Event) {
		f, err := strconv.ParseFloat(strings.TrimSpace(e.GetValue()), 64)
		if err != nil {
			return
		}
		v := f / 100
		vol.Set(v)
		uistate.PersistMuzakVolume(v)
	}
	// Live while dragging (no DB write); checkpoint the dataset on release only, so
	// dragging the slider doesn't re-serialize the whole dataset on every step.
	onVol := uic.UseEvent(apply)
	onVolCommit := uic.UseEvent(func(e uic.Event) { apply(e); checkpointMusic() })
	statusPill := ui.Pill(ui.PillProps{Label: uistate.T("app1.musicMutedPill"), Tone: ui.PillNeutral})
	if enabled.Get() {
		statusPill = ui.Pill(ui.PillProps{Label: uistate.T("app1.musicPlayingPill", pct), Tone: ui.PillPositive})
	}
	return ui.Card(ui.CardProps{
		TestID: "appearance-music-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("app1.musicCardTitle")),
			statusPill,
		),
		Body: ui.SettingList(
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.musicOn"),
				Description: uistate.T("app1.musicOnDesc"),
				Action: ui.Toggle(ui.ToggleProps{
					Label:    uistate.T("settings.musicOn"),
					On:       enabled.Get(),
					OnChange: func(on bool) { enabled.Set(on); uistate.PersistMuzakEnabled(on); checkpointMusic() },
				}),
			}),
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.musicVolume"),
				Description: uistate.T("app1.musicVolumeDesc"),
				Action: Div(css.Class("appearance-music-slider"),
					Input(Type("range"), css.Class("set-range"), Attr("min", "0"), Attr("max", "100"), Attr("step", "1"),
						Attr("aria-label", uistate.T("settings.musicVolume")), OnInput(onVol), OnChange(onVolCommit), ui.FieldValue(strconv.Itoa(pct))),
					Span(css.Class(tw.FontXS, tw.TextDim), strconv.Itoa(pct)+"%"),
				),
			}),
		),
	})
}

// minutesToClock formats minutes-since-midnight as a "HH:MM" value for a
// <input type="time">. Out-of-range input clamps to midnight.
func minutesToClock(m int) string {
	if m < 0 || m >= 24*60 {
		m = 0
	}
	pad := func(n int) string {
		s := strconv.Itoa(n)
		if n < 10 {
			return "0" + s
		}
		return s
	}
	return pad(m/60) + ":" + pad(m%60)
}

// clockToMinutes parses a "HH:MM" time-input value into minutes since midnight,
// or -1 when it is malformed / out of range (so the caller ignores it).
func clockToMinutes(s string) int {
	parts := strings.SplitN(strings.TrimSpace(s), ":", 2)
	if len(parts) != 2 {
		return -1
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return -1
	}
	return h*60 + m
}

type notifySubRowProps struct {
	OnChanged func()
}

// quietHoursRow renders the account-wide do-not-disturb window (C416) as a
// structured SettingRow with side-by-side From/Until time inputs.
func quietHoursRow(props notifySubRowProps) uic.Node {
	cfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
	start := uic.UseState(cfg.QuietStartMin)
	end := uic.UseState(cfg.QuietEndMin)
	persist := func(s, e int) {
		c := notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
		c.QuietStartMin = s
		c.QuietEndMin = e
		uistate.SettingKVSet(notify.RuleConfigKey(), notify.MarshalRuleConfig(c))
		uistate.RequestPersist() // Settings KV only reaches IndexedDB on persist (the C2 landmine).
		if props.OnChanged != nil {
			props.OnChanged()
		}
	}
	onStart := uic.UseEvent(func(v string) {
		m := clockToMinutes(v)
		if m < 0 {
			return
		}
		start.Set(m)
		persist(m, end.Get())
	})
	onEnd := uic.UseEvent(func(v string) {
		m := clockToMinutes(v)
		if m < 0 {
			return
		}
		end.Set(m)
		persist(start.Get(), m)
	})
	return ui.SettingRow(ui.SettingRowProps{
		Title:       uistate.T("settings.quietHoursTitle"),
		Description: uistate.T("settings.quietHoursHint"),
		TestID:      "settings-quiet-hours",
		Action: Div(css.Class("quiet-range-inputs"),
			Label(css.Class("quiet-range-field"),
				Span(uistate.T("settings.quietStart")),
				Input(css.Class("set-input"), Type("time"), Attr("data-testid", "settings-quiet-start"),
					Attr("aria-label", uistate.T("settings.quietStart")),
					Value(minutesToClock(start.Get())), OnChange(onStart)),
			),
			Label(css.Class("quiet-range-field"),
				Span(uistate.T("settings.quietEnd")),
				Input(css.Class("set-input"), Type("time"), Attr("data-testid", "settings-quiet-end"),
					Attr("aria-label", uistate.T("settings.quietEnd")),
					Value(minutesToClock(end.Get())), OnChange(onEnd)),
			),
		),
	})
}

// digestCadenceRow renders the spending-digest cadence control (C416) using the
// shared Segmented control (Weekly | Monthly).
func digestCadenceRow(props notifySubRowProps) uic.Node {
	cfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
	cur := uic.UseState(string(cfg.EffectiveDigestCadence()))
	onSelect := func(v string) {
		cur.Set(v)
		c := notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
		c.DigestCadence = notify.DigestCadence(v)
		uistate.SettingKVSet(notify.RuleConfigKey(), notify.MarshalRuleConfig(c))
		uistate.RequestPersist()
		if props.OnChanged != nil {
			props.OnChanged()
		}
	}
	return ui.SettingRow(ui.SettingRowProps{
		Title:       uistate.T("settings.digestCadence"),
		Description: uistate.T("alerts1.digestDesc"),
		TestID:      "settings-digest-cadence",
		Action: ui.Segmented(ui.SegmentedProps{
			Label:    uistate.T("settings.digestCadence"),
			Selected: cur.Get(),
			OnSelect: onSelect,
			Options: []ui.SegOption{
				{Value: string(notify.DigestWeekly), Label: uistate.T("settings.digestWeekly"), TestID: "settings-digest-weekly"},
				{Value: string(notify.DigestMonthly), Label: uistate.T("settings.digestMonthly"), TestID: "settings-digest-monthly"},
			},
		}),
	})
}

func widgetSettingsForm(props widgetSettingsFormProps) uic.Node {
	cfg := uistate.WidgetConfigs(uistate.UseDashboard().Settings).For(props.ID)
	set := func(key, val string) { uistate.SetTileOption(props.ID, key, val) }
	// Every tile can be ranked for the auto-importance layout mode and tinted with
	// a per-widget accent color (B20), so both controls always render — a tile's
	// panel is never empty (C21/C24).
	importance := uic.CreateElement(importanceRow, importanceRowProps{ID: props.ID})
	colorRow := uic.CreateElement(widgetColorRow, widgetColorRowProps{
		Current: cfg.Accent(),
		OnSet:   func(hex string) { set(widgetcfg.AccentKey, hex) },
	})
	schema, ok := widgetcfg.SchemaFor(props.ID)
	if !ok {
		return Div(
			H4(css.Class("set-label"), props.Title),
			colorRow,
			importance,
		)
	}
	rows := make([]any, 0, len(schema.Fields)+3)
	rows = append(rows, H4(css.Class("set-label"), schema.Title))
	for _, f := range schema.Fields {
		rows = append(rows, uic.CreateElement(widgetFieldRow, widgetFieldRowProps{Field: f, Cfg: cfg, OnSet: set}))
	}
	rows = append(rows, colorRow, importance)
	return Div(rows...)
}

type widgetColorRowProps struct {
	Current string
	OnSet   func(string)
}

// widgetColorRow lets the user tint this tile with an accent color (shown as a
// colored top strip) or clear it back to the theme default. Own component so the
// color input's change hook stays at a stable position.
func widgetColorRow(props widgetColorRowProps) uic.Node {
	on := uic.UseEvent(func(e uic.Event) {
		if props.OnSet != nil {
			props.OnSet(e.GetValue())
		}
	})
	val := props.Current
	if val == "" {
		val = "#7c83ff"
	}
	return Div(css.Class("toggle-row"),
		Span(uistate.T("settings.tileColor")),
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
			Input(Type("color"), Style(map[string]string{"width": "2rem", "height": "1.6rem", "padding": "0", "border": "none", "background": "none"}), Attr("aria-label", uistate.T("settings.tileColor")), Value(val), OnChange(on)),
			If(props.Current != "", Button(css.Class("btn"), Type("button"), OnClick(func() {
				if props.OnSet != nil {
					props.OnSet("")
				}
			}), uistate.T("action.clear"))),
		),
	)
}

type importanceRowProps struct {
	ID string
}

// importanceLevels are the choices shown in the per-tile settings panel.
var importanceLevels = []struct {
	Label string // i18n key
	Value dashboard.Importance
}{
	{"widget.importanceHighest", dashboard.Highest},
	{"widget.importanceHigh", dashboard.High},
	{"widget.importanceNormal", dashboard.Normal},
	{"widget.importanceLow", dashboard.Low},
}

// importanceRow lets the user rank this tile for the order by importance. It is its own component
// so the select's change hook stays at a stable position.
func importanceRow(props importanceRowProps) uic.Node {
	cur := uistate.UseDashboard().Importance(props.ID)
	on := uic.UseEvent(func(e uic.Event) {
		n, err := strconv.Atoi(e.GetValue())
		if err != nil {
			return
		}
		uistate.ChangeDashboard(func(ctx context.Context, api dashboard.OldAPI) (kernel.Receipt, error) {
			return api.SetImportance(ctx, props.ID, dashboard.Importance(n))
		})
	})
	opts := []any{css.Class("set-input"), Title(uistate.T("widget.importance")), Attr("aria-label", uistate.T("widget.importance")), OnChange(on)}
	for _, lvl := range importanceLevels {
		opts = append(opts, Option(Value(strconv.Itoa(int(lvl.Value))), SelectedIf(cur == lvl.Value), uistate.T(lvl.Label)))
	}
	return Div(css.Class("toggle-row"), Span(uistate.T("widget.importance")), Select(opts...))
}

type widgetFieldRowProps struct {
	Field widgetcfg.Field
	Cfg   widgetcfg.Config
	OnSet func(key, val string)
}

// widgetFieldRow renders one schema field as the right control. Its own
// component so each field's input hook stays at a stable position (the
// On*-hooks-in-loops rule).
func widgetFieldRow(props widgetFieldRowProps) uic.Node {
	f := props.Field
	switch f.Type {
	case widgetcfg.Toggle:
		return ui.ToggleRow(ui.ToggleRowProps{
			Label: f.Label, On: f.Bool(props.Cfg),
			OnChange: func(v bool) { props.OnSet(f.Key, strconv.FormatBool(v)) },
		})
	case widgetcfg.Number:
		on := uic.UseEvent(func(v string) { props.OnSet(f.Key, strings.TrimSpace(v)) })
		label := f.Label
		if f.Unit != "" {
			label += " (" + f.Unit + ")"
		}
		return Div(css.Class("toggle-row"),
			Span(label),
			// aria-label mirrors the visible Span so the number field has an accessible name (WCAG 4.1.2).
			Input(css.Class("rate-in"), Type("number"), Attr("aria-label", label), OnInput(on), ui.FieldValue(strconv.Itoa(f.Int(props.Cfg)))),
		)
	case widgetcfg.Select:
		on := uic.UseEvent(func(e uic.Event) { props.OnSet(f.Key, e.GetValue()) })
		cur := f.Str(props.Cfg)
		opts := make([]any, 0, len(f.Options)+2)
		// aria-label mirrors the visible Span(f.Label) so the select has an accessible name (WCAG 4.1.2).
		opts = append(opts, css.Class("set-input"), Attr("aria-label", f.Label), OnChange(on))
		for _, o := range f.Options {
			opts = append(opts, Option(Value(o.Value), SelectedIf(cur == o.Value), o.Label))
		}
		return Div(css.Class("toggle-row"), Span(f.Label), Select(opts...))
	case widgetcfg.Text:
		// Free text — e.g. a configurable formula expression. Programmable: the user
		// can rewrite a KPI's formula (over the engine variable surface) right here.
		on := uic.UseEvent(func(v string) { props.OnSet(f.Key, v) })
		return Div(css.Class("toggle-row", tw.FlexCol, tw.ItemsStart, tw.Gap1),
			Span(f.Label),
			Input(css.Class("set-input", tw.WFull), Type("text"), Attr("aria-label", f.Label),
				Attr("spellcheck", "false"), OnInput(on), ui.FieldValue(f.Str(props.Cfg))),
		)
	default:
		return Fragment()
	}
}

// freshnessTypes lists the account types whose staleness window is editable, with
// friendly labels. Keyed by the domain account-type string used in settings.
var freshnessTypes = []struct {
	Key  string // i18n key resolved at render
	Type domain.AccountType
}{
	{"settings.freshCredit", domain.TypeCreditCard},
	{"settings.freshChecking", domain.TypeChecking},
	{"settings.freshSavings", domain.TypeSavings},
	{"settings.freshInvestments", domain.TypeInvestment},
	{"settings.freshRetirement", domain.TypeRetirement},
	{"settings.freshCrypto", domain.TypeCrypto},
	{"settings.freshLoans", domain.TypeLoan},
	{"settings.freshCash", domain.TypeCash},
}

type freshnessRowProps struct {
	Label   string
	TypeKey string
	Days    int
	OnSet   func(typeKey string, days int) string
}

type freshnessFieldErr struct {
	msg   string
	saved string
}

// freshnessRow is one editable staleness-window row. Its own component so the
// number input's change hook stays at a stable position across the list. Edits
// stay local while typing and are checked and saved only when the field commits,
// so clearing it to type a new number never disables reminders.
func freshnessRow(props freshnessRowProps) uic.Node {
	saved := strconv.Itoa(displayFreshnessDays(props.Days))
	draft := uic.UseState(saved)
	errState := uic.UseState(freshnessFieldErr{})
	curErr := errState.Get()
	shownErr := ""
	if curErr.msg != "" && curErr.saved == saved {
		shownErr = curErr.msg
	}
	uic.UseEffect(func() func() {
		draft.Set(saved)
		return nil
	}, saved)
	onInput := uic.UseEvent(func(v string) {
		draft.Set(v)
	})
	revert := func(e uic.Event) {
		draft.Set(saved)
		if target := e.JSValue().Get("target"); target.Truthy() {
			target.Set("value", saved)
			target.Set("__cfTyped", false)
		}
	}
	onChange := uic.UseEvent(func(e uic.Event) {
		days, ok := parseFreshnessDays(e.GetValue())
		if !ok {
			errState.Set(freshnessFieldErr{msg: uistate.T("settings.problem.days"), saved: saved})
			revert(e)
			return
		}
		if props.OnSet != nil {
			if errMsg := props.OnSet(props.TypeKey, days); errMsg != "" {
				errState.Set(freshnessFieldErr{msg: errMsg, saved: saved})
				revert(e)
				return
			}
		}
		errState.Set(freshnessFieldErr{})
		draft.Set(strconv.Itoa(displayFreshnessDays(days)))
	})
	return Div(css.Class("freshness-item"),
		Span(css.Class("freshness-item-label"), props.Label),
		Div(css.Class("freshness-item-input"),
			Input(css.Class("rate-in"), Type("number"), Attr("min", "0"),
				Attr("aria-label", uistate.T("settings.freshnessAria", props.Label)),
				OnInput(onInput), OnChange(onChange), ui.FieldValue(draft.Get())),
			Span(css.Class(tw.TextFaint, tw.FontXS), uistate.T("alerts1.freshnessDaysUnit")),
		),
		If(shownErr != "", P(css.Class("form-err", tw.FontXS),
			Attr("data-testid", "freshness-error-"+props.TypeKey),
			Attr("role", "alert"), shownErr)),
	)
}

// hideableScreens lists the screens a user can show or hide from the sidebar.
// The dashboard is intentionally omitted — it is locked visible in
// internal/modules. Covers every routed main-line screen (primary nav, the Tools
// group, and the System group).
// LabelKey is an i18n key (reuses the nav.* catalog) so screen names localize
// with the active language instead of being hardcoded English (§6.12).
var hideableScreens = []struct{ LabelKey, Path string }{
	{"nav.accounts", "/accounts"},
	{"nav.transactions", "/transactions"},
	{"nav.budgets", "/budgets"},
	{"nav.goals", "/goals"},
	{"nav.todo", "/todo"},
	{"nav.planning", "/planning"},
	{"nav.allocate", "/allocate"},
	{"nav.insights", "/insights"},
	{"nav.documents", "/documents"},
	{"nav.customize", "/customize"},
	{"nav.fields", "/fields"},
	{"nav.members", "/members"},
	{"nav.categories", "/categories"},
	{"nav.rules", "/rules"},
}

var (
	capturedSettingsTab state.Atom[string]
	settingsTabCaptured bool
)

// syncSettingsTab pushes a routed Settings tab slug into the reactive atom so
// globalSettingsForm re-renders in place (keeping the sticky tab strip and its
// sliding .seg-pill highlighter mounted across tab switches).
func syncSettingsTab(tab string) {
	norm := normalizeSettingsTab(tab)
	if settingsTabCaptured && capturedSettingsTab.Get() != norm {
		capturedSettingsTab.Set(norm)
	}
}

// globalSettingsForm renders the persistent Settings tab strip (so its sliding
// .seg-pill highlighter glides smoothly across tab switches) above a per-tab
// keyed settingsTabBody fiber (so each tab owns its own clean hook lifecycle
// and plays its directional entrance transition on mount).
func globalSettingsForm() uic.Node {
	rawTab := liveSettingsTab()
	tabAtom := state.UseAtom("cf.settings.tab", normalizeSettingsTab(rawTab))
	capturedSettingsTab = tabAtom
	settingsTabCaptured = true
	_ = tabAtom.Get()

	// The callback rechecks the browser path when it runs. A passive effect
	// from this render must not redirect after the user has already left.
	uic.UseEffect(defaultSettingsTabRedirect(rawTab, func() string {
		loc := js.Global().Get("location")
		if !loc.Truthy() {
			return ""
		}
		return uistate.LogicalPath(loc.Get("pathname").String())
	}, uistate.NavigateTo), "settings-default-tab-redirect")

	tab := normalizeSettingsTab(rawTab)
	prevTabRef := uic.UseRef("")
	panelClassRef := uic.UseRef("settings-tab-panel is-enter-fade")
	if prevTabRef.Get() != tab {
		panelClassRef.Set(settingsTabTransitionClass(prevTabRef.Get(), tab))
		prevTabRef.Set(tab)
	}

	return Div(
		ui.TabStrip(ui.TabStripProps{
			Label:      uistate.T("settings.tabsAria"),
			Selected:   tab,
			ClassParts: []any{"set-tab-strip", tw.Pb2, tw.BorderB, tw.BorderLine},
			OnSelect: func(v string) {
				if doc := js.Global().Get("document"); doc.Truthy() {
					if main := doc.Call("getElementById", "main"); main.Truthy() && main.Get("scrollTop").Float() > 0 {
						main.Set("scrollTop", 0)
					}
				}
				uistate.NavigateTo("/settings/" + v)
				syncSettingsTab(v)
			},
			Options: []ui.SegOption{
				{Value: "household", Label: uistate.T("settings.tabHousehold")},
				{Value: "prefs", Label: uistate.T("settings.tabPrefs")},
				{Value: "appearance", Label: uistate.T("settings.tabAppearance")},
				{Value: "alerts", Label: uistate.T("settings.tabAlerts")},
				{Value: "ai", Label: uistate.T("settings.tabAI")},
				{Value: "cloud", Label: uistate.T("settings.tabCloud")},
				{Value: "data", Label: uistate.T("settings.tabData")},
				{Value: "advanced", Label: uistate.T("settings.tabAdvanced")},
			},
		}),
		WithKey(
			uic.CreateElement(settingsTabBody, settingsTabBodyProps{
				Tab:        tab,
				PanelClass: panelClassRef.Get(),
			}),
			"settings-body-"+tab,
		),
	)
}

type settingsTabBodyProps struct {
	Tab        string
	PanelClass string
}

// settingsTabBody renders the active Settings tab pane. Mounted under a
// per-tab key so switching tabs cleanly mounts/unmounts each tab's hooks and
// triggers its CSS entrance transition without affecting the tab strip above.
func settingsTabBody(props settingsTabBodyProps) uic.Node {
	tab := props.Tab
	prefsAtom := uistate.UsePrefs()
	periodAtom := uistate.UsePeriod()
	noticeAtom := uistate.UseNotice()
	notify := func(text string, isErr bool) { noticeAtom.Set(noticeAtom.Get().With(text, isErr)) }
	logRev := uic.UseState(0)
	refreshLog := func() { logRev.Set(logRev.Get() + 1) }
	savePrefs := func(p prefs.Prefs) {
		p = p.Normalize()
		if err := uistate.SetPrefs(p); err != nil {
			noticeAtom.Set(noticeAtom.Get().With(uistate.T("settings.budgetPeriodRekeyFailed"), true))
			return
		}
		// Keep the dashboard window's week boundaries in lockstep with the
		// week-start preference (no-op for any non-week-start change).
		if w := periodAtom.Get(); w.WeekStart != p.WeekStartWeekday() {
			uistate.SetPeriod(periodAtom, w.WithWeekStart(p.WeekStartWeekday()))
		}
	}
	onDateStyle := uic.UseEvent(func(e uic.Event) {
		p := prefsAtom.Get()
		p.DateStyle = prefs.DateStyle(e.GetValue())
		savePrefs(p)
	})
	onLang := uic.UseEvent(func(e uic.Event) { uistate.SetActiveLanguage(i18n.Lang(e.GetValue())) })
	onBackupCadence := uic.UseEvent(func(e uic.Event) {
		saveBackupCadence(backup.ParseCadence(e.GetValue()))
	})
	hiddenAtom := uistate.UseHiddenModules()
	toggleModule := func(path string) {
		nh := hiddenAtom.Get().Toggle(path)
		hiddenAtom.Set(nh)
		uistate.PersistHiddenModules(nh)
	}
	dataRev := uistate.UseDataRevision()
	bump := func() { dataRev.Update(func(n int) int { return n + 1 }) }
	nav := router.UseNavigate()
	settingsAtom := uistate.UseSettings()
	goManageMembers := func() { settingsAtom.Set(uistate.SettingsTarget{}); nav.Navigate(uistate.RoutePath("/members")) }

	curKey, curModel := "", ""
	if a := appstate.Default; a != nil {
		s := a.Settings()
		curKey, curModel = s.OpenAIKey, s.OpenAIModel
	}
	aiKey := uic.UseState(curKey)
	onKey := func(v string) {
		if a := appstate.Default; a != nil {
			s := a.Settings()
			s.OpenAIKey = v
			if err := a.PutSettings(s); err != nil {
				notify(uistate.KernelProblem(err), true)
				return
			}
		}
		aiKey.Set(v)
		uistate.AIKeyEntered(v)
		// Entering a key opts into remembering it on this device. It is stored
		// separately from workspace data, encrypted whenever App Lock is active.
		remember := prefsAtom.Get().RememberAIKey || strings.TrimSpace(v) != ""
		queueAICredentialSave(v, remember, func(err error) {
			if err == nil && remember && !prefsAtom.Get().RememberAIKey {
				persistRememberPreference(true)
			}
		})
		// A newly configured key can now drive the lock-screen quote-of-the-day —
		// generate + cache it right away so the user doesn't have to wait for a reload.
		refreshDailyLockQuote()
	}
	selectModel := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		if a := appstate.Default; a != nil {
			s := a.Settings()
			s.OpenAIModel = v
			if err := a.PutSettings(s); err != nil {
				notify(uistate.KernelProblem(err), true)
				return
			}
		}
		bump()
	}
	onModel := uic.UseEvent(func(e uic.Event) {
		selectModel(e.GetValue())
	})
	// AG18: the OpenAI-compatible base-URL override. Persisted in Settings (rides the
	// dataset autosave); blank falls back to OpenAI. Trimmed on write so a stray space
	// doesn't defeat the "blank = default" check.
	curBaseURL := ""
	if a := appstate.Default; a != nil {
		curBaseURL = a.Settings().OpenAIBaseURL
	}
	baseURLState := uic.UseState(curBaseURL)
	onBaseURL := func(v string) {
		if a := appstate.Default; a != nil {
			s := a.Settings()
			s.OpenAIBaseURL = strings.TrimSpace(v)
			if err := a.PutSettings(s); err != nil {
				notify(uistate.KernelProblem(err), true)
				return
			}
		}
		baseURLState.Set(v)
	}
	// Load models from the selected AI route only while the AI settings tab is
	// open. Server mode must never fetch directly with this browser's provider key.
	aiPrefs := prefsAtom.Get().Normalize()
	modelList := uic.UseState([]string{})
	modelsLoaded := uic.UseState(false)
	modelsLoading := uic.UseState(false)
	modelsErr := uic.UseState("")
	modelQuery := uic.UseState("")
	activeModelLookup := uic.UseRef((func())(nil))
	fetchModels := func() func() {
		if tab != "ai" || aiPrefs.AIDisabled {
			return nil
		}
		a := appstate.Default
		if a == nil {
			return nil
		}
		modelList.Set(nil)
		modelsLoaded.Set(false)
		modelsLoading.Set(true)
		modelsErr.Set("")
		done := func(ids []string) { modelsLoading.Set(false); modelList.Set(ids); modelsLoaded.Set(true) }
		fail := func(msg string) { modelsLoading.Set(false); modelsErr.Set(msg) }
		if uistate.BackendAIActive(aiPrefs) {
			return ai.FetchProxyModels(uistate.PressedAI(true), aiPrefs.ServerURL, uistate.EffectiveServerToken(aiPrefs.ServerURL, aiPrefs.ServerToken), done, fail)
		}
		k := strings.TrimSpace(a.Settings().OpenAIKey)
		baseURL := strings.TrimSpace(a.Settings().OpenAIBaseURL)
		if k == "" && !aiprovider.IsLocalEndpoint(baseURL) {
			modelsLoading.Set(false)
			return nil
		}
		return ai.FetchModels(uistate.PressedAI(false), k, done, fail)
	}
	startModels := func() {
		if cancel := activeModelLookup.Get(); cancel != nil {
			cancel()
		}
		activeModelLookup.Set(fetchModels())
	}
	onReloadModels := uic.UseEvent(func() { startModels() })
	onUseCustomModel := uic.UseEvent(func() {
		selectModel(modelQuery.Get())
	})
	directKeyReady := len(strings.TrimSpace(aiKey.Get())) >= 20
	localEndpointReady := aiprovider.IsLocalEndpoint(baseURLState.Get())
	// Route changes, newly configured credentials, and unmounts cancel even a manual reload in progress.
	uic.UseEffect(func() func() {
		startModels()
		return func() {
			if cancel := activeModelLookup.Get(); cancel != nil {
				cancel()
				activeModelLookup.Set(nil)
			}
		}
	}, tab, aiPrefs.ServerURL, aiPrefs.ServerToken, aiPrefs.BackendDisabled, aiPrefs.AIDisabled, aiPrefs.AIProxyDisabled, directKeyReady, localEndpointReady)
	// Device-local opt-in and optional webpage-reader API key for the chat's web tools.
	wsAllowed := uic.UseState(uistate.WebSearchAllowed())
	onWsAllowed := func(v bool) {
		wsAllowed.Set(v)
		uistate.SetWebSearchAllowed(v)
	}
	wsKey := uic.UseState(uistate.LoadWebSearchKey())
	onWsKey := func(v string) {
		wsKey.Set(v)
		uistate.PersistWebSearchKey(v)
	}
	curMethod := budgeting.MethodSimple
	if a := appstate.Default; a != nil {
		curMethod = budgeting.ParseMethodology(a.Settings().BudgetMethodology)
	}
	setMethod := func(val string) {
		if screens.SetBudgetMethod(val) {
			bump() // re-render the budgets view with the new methodology
			// QA L2: auto-saving controls announce the save instead of persisting
			// silently (the QA had to navigate away and back to confirm).
			uistate.PostNotice(uistate.T("settings.methodSaved"), false)
		}
	}
	onMethod := uic.UseEvent(func(e uic.Event) {
		setMethod(e.GetValue())
	})
	// The list shows the currency a person picked until they have decided, and then the one that is saved.
	pickedBase := uic.UseState("")
	onBase := uic.UseEvent(func(e uic.Event) {
		a := appstate.Default
		if a == nil {
			return
		}
		from, code := cmp.Or(a.Settings().BaseCurrency, "USD"), e.GetValue()
		if code == from {
			return
		}
		pickedBase.Set(code)
		changeBaseCurrency(from, code, func() {
			pickedBase.Set("")
			bump()
		})
	})
	// setRate saves one currency's rate against the base as of today, or removes it when the rate is zero.
	setRate := func(code string, rate money.Rate) {
		saveRate(code, rate, time.Time{})
		bump()
	}
	setRateOf := func(code string, rate money.Rate, day time.Time) {
		saveRate(code, rate, day)
		bump()
	}

	var members []domain.Member
	defaultAcctName := ""
	base := "USD"
	var units currency.Units
	var fxRows []uic.Node
	var fxNonBaseCodes []string
	var fxCurrentRates map[string]money.Rate
	fxConfiguredCount := 0
	fxStaleCount := 0
	if app := appstate.Default; app != nil {
		members = app.Members()
		if defID := strings.TrimSpace(app.DefaultAccountID()); defID != "" {
			for _, acct := range app.Accounts() {
				if acct.ID == defID {
					defaultAcctName = acct.Name
					break
				}
			}
		}
		s := app.Settings()
		if s.BaseCurrency != "" {
			base = s.BaseCurrency
		}
		units = s.TwoDecimals
		fxCurrentRates = s.FXRates
		inUse := slices.Collect(maps.Keys(s.FXRates))
		for _, account := range app.Accounts() {
			inUse = append(inUse, account.Currency)
		}
		for _, code := range currency.Offered(inUse...) {
			if code == base {
				continue
			}
			fxNonBaseCodes = append(fxNonBaseCodes, code)
			rate := s.FXRates[code]
			if rate.Sign() > 0 {
				fxConfiguredCount++
			}
			stale := false
			asOf := ""
			if s.FXUpdatedAt != nil {
				if t, ok := s.FXUpdatedAt[code]; ok && !t.IsZero() {
					stale = currency.RateStale(t, time.Now(), currency.DefaultRateMaxAge)
					asOf = uistate.LoadPrefs().FormatDate(t) // C80: respect the user's date format
				}
			}
			if stale {
				fxStaleCount++
			}
			fxRows = append(fxRows, uic.CreateElement(fxRateRow, fxRateRowProps{
				Code: code, Base: base, Rate: rate, Unread: s.UnreadRate(code), OnSet: setRate, Stale: stale, AsOf: asOf,
			}))
		}
	}

	memberChips := make([]uic.Node, 0, len(members)+1)
	for _, m := range members {
		memberChips = append(memberChips, memberChip(m))
	}
	memberChips = append(memberChips, ui.ActionButton(ui.ActionButtonProps{
		Label:   uistate.T("settings.addMember"),
		Kind:    ui.ActionQuiet,
		Class:   "btn-sm member-add",
		OnClick: goManageMembers,
	}))

	pr := prefsAtom.Get().Normalize()

	// Freshness window editor: per-type day inputs validated and saved via the kernel.
	setFreshness := func(typeKey string, days int) string {
		host, err := uistate.Kernel()
		if err == nil {
			_, err = host.Settings.SetAge(context.Background(), typeKey, days)
		}
		if err != nil {
			return uistate.KernelProblem(err)
		}
		bump()
		return ""
	}
	var freshnessRows []uic.Node
	if a := appstate.Default; a != nil {
		fw := a.FreshnessWindows()
		for _, ft := range freshnessTypes {
			freshnessRows = append(freshnessRows, uic.CreateElement(freshnessRow, freshnessRowProps{
				Label: uistate.T(ft.Key), TypeKey: string(ft.Type), Days: fw[ft.Type], OnSet: setFreshness,
			}))
		}
	}

	hidden := hiddenAtom.Get()
	screenToggles := make([]uic.Node, 0, len(hideableScreens))
	visibleScreensCount := 0
	for _, sc := range hideableScreens {
		path := sc.Path
		shown := !hidden.IsHidden(path)
		if shown {
			visibleScreensCount++
		}
		screenToggles = append(screenToggles, ui.ToggleRow(ui.ToggleRowProps{
			Label:    uistate.T("settings.showScreen", uistate.T(sc.LabelKey)),
			On:       shown,
			OnChange: func(bool) { toggleModule(path) },
		}))
	}

	// fxAIFetchNode is the live-rate fetch panel; it owns its async hooks so it
	// must be created via CreateElement (not inlined). Pass the API key
	// directly so the component never reads appstate inside a hook.
	fxAIFetchAPIKey := ""
	if a := appstate.Default; a != nil {
		fxAIFetchAPIKey = a.Settings().OpenAIKey
	}
	fxAIFetchNode := uic.CreateElement(fxAIFetch, fxAIFetchProps{
		APIKey:       fxAIFetchAPIKey,
		Base:         base,
		Codes:        fxNonBaseCodes,
		CurrentRates: fxCurrentRates,
		OnSet:        setRateOf,
	})

	leftProps := settingsLeftProps{
		MemberChips:         memberChips,
		MemberCount:         len(members),
		DefaultAccountName:  defaultAcctName,
		OnManageMembers:     goManageMembers,
		OnBase:              onBase,
		PickedBase:          pickedBase.Get(),
		Base:                base,
		Symbol:              currency.Symbol(base),
		Units:               units,
		OnMethod:            onMethod,
		OnMethodSelect:      setMethod,
		CurMethod:           curMethod,
		FXRows:              fxRows,
		FXConfiguredCount:   fxConfiguredCount,
		FXStaleCount:        fxStaleCount,
		FXAIFetch:           fxAIFetchNode,
		ScreenToggles:       screenToggles,
		VisibleScreensCount: visibleScreensCount,
		TotalScreensCount:   len(hideableScreens),
		FreshnessRows:       freshnessRows,
	}

	activeLang := uistate.ActiveLanguage()
	langOptions := make([]uic.Node, 0)
	for _, l := range uistate.Languages() {
		langOptions = append(langOptions, Option(Value(string(l)), SelectedIf(activeLang == l), langDisplay(l)))
	}

	// Tab panes: Preferences → AI → Cloud → Data → Advanced (plus Household from
	// leftProps). Ordered by usage frequency: everyday preferences first, AI is
	// setup-once, Cloud is power-user.
	rightProps := settingsRightProps{
		Pr:       pr,
		Base:     base,
		Symbol:   leftProps.Symbol,
		Decimals: units.Decimals(base),
		Units:    units,
		// Appearance is its own tab now — the Preferences link just switches to it.
		OnAppearanceLink: func() { uistate.NavigateTo("/settings/appearance") },
		OnDateStyle:      onDateStyle,
		OnWeekStart:      func(v string) { p := prefsAtom.Get(); p.WeekStart = prefs.WeekStart(v); savePrefs(p) },
		OnPayCycleAnchor: func(v string) { p := prefsAtom.Get(); p.PayCycleAnchor = strings.TrimSpace(v); savePrefs(p) },
		OnMonthlyIncome: func(v string) string {
			amt, errKey := settingsinput.ParseMonthlyIncome(v, base, units)
			if errKey != "" {
				return uistate.T(errKey)
			}
			p := prefsAtom.Get()
			p.MonthlyIncomeMinor = amt
			savePrefs(p)
			return ""
		},
		// AC15: the idle-cash benchmark rate. A blank/invalid/negative entry clears it
		// (0 disables the idle_cash_forgone_annual figure — nothing to compare to).
		OnIdleCashBenchmarkAPR: uic.UseEvent(func(v string) {
			apr := settingsinput.ParseIdleCashBenchmarkAPR(v)
			p := prefsAtom.Get()
			p.IdleCashBenchmarkAPR = apr
			savePrefs(p)
		}),

		AiKey: aiKey.Get(),
		OnKey: onKey,
		OnAIMode: func(mode string) {
			p := prefsAtom.Get()
			p.AIDisabled, p.AIProxyDisabled = applyAIMode(mode, p.AIDisabled, p.AIProxyDisabled)
			savePrefs(p)
		},
		OnRememberKey: func(v bool) {
			cancelQueuedAICredentialSave()
			key := ""
			if a := appstate.Default; a != nil {
				key = a.Settings().OpenAIKey
			}
			saveAICredential(key, v, func(err error) {
				if err != nil {
					if appstate.Default != nil {
						appstate.Default.Log().Error("update remembered OpenAI credential failed", "err", err)
					}
					return
				}
				persistRememberPreference(v)
			})
		},
		OnModel:          onModel,
		OnModelSelect:    selectModel,
		OnRefreshModels:  startModels,
		CurModel:         curModel,
		Models:           modelList.Get(),
		ModelsLoaded:     modelsLoaded.Get(),
		ModelQuery:       modelQuery.Get(),
		OnModelQuery:     func(v string) { modelQuery.Set(v) },
		OnUseCustomModel: onUseCustomModel,
		OnReloadModels:   onReloadModels,
		ModelsLoading:    modelsLoading.Get(),
		ModelsErr:        modelsErr.Get(),
		WsAllowed:        wsAllowed.Get(),
		OnWsAllowed:      onWsAllowed,
		WsKey:            wsKey.Get(),
		OnWsKey:          onWsKey,
		BaseURL:          baseURLState.Get(),
		OnBaseURL:        onBaseURL,
		KeyWaits:         uistate.AIKeyWaits(aiKey.Get()),
		OnConfirmKey: func() {
			// The person says that the key they have is for the new address as well.
			onKey(aiKey.Get())
			startModels()
		},

		OnExportJSON:    func() { exportJSON(notify) },
		OnExportCSV:     func() { exportCSV(notify) },
		OnExportSQLite:  func() { exportSQLiteFile(notify) },
		OnRecoverSQLite: func() { exportSQLiteRecovery(notify) },
		OnImportSQLite:  func() { importSQLiteFile(bump, notify) },
		// AC16: confirm before generating — the pack lists account names and balances,
		// so it deserves a deliberate "yes, make this" moment, not a silent click.
		OnExportPack: func() {
			uistate.ConfirmModal(uistate.T("settings.emergencyPackConfirm"), false, func(ok bool) {
				if ok {
					exportEmergencyPack(notify)
				}
			})
		},
		OnBackupAll:     backupEverything,
		OnRestoreAll:    restoreFromBackup,
		OnImportJSON:    func() { importJSON(bump, notify) },
		OnLoadSample:    func() { loadSample(bump, notify) },
		OnResetSample:   func() { resetSampleData(notify) },
		OnWipe:          func() { wipeData(bump, notify) },
		OnBackupCadence: onBackupCadence,

		LangOptions:   langOptions,
		LangCount:     len(langOptions),
		OnLang:        onLang,
		OnExportLangs: func() { exportLanguages(notify) },
		OnImportLangs: func() { importLanguages(notify) },
		Bump:          bump,
	}

	// Debug log viewer (moved here from the old /settings screen): the last entries
	// of the in-app log ring, newest first, with a refresh.
	_ = logRev.Get() // re-render when refreshed
	var logBody uic.Node = P(css.Class("empty"), uistate.T("settings.noLog"))
	if app := appstate.Default; app != nil {
		entries := app.LogRing().Entries()
		if n := len(entries); n > 0 {
			const maxShown = 25
			rows := make([]uic.Node, 0, maxShown)
			for i := n - 1; i >= 0 && len(rows) < maxShown; i-- {
				e := entries[i]
				rows = append(rows, Div(css.Class("row"),
					Div(css.Class("row-main"),
						Span(css.Class("row-desc"), e.Message),
						Span(css.Class("row-meta"), e.Level.String()),
					),
				))
			}
			logBody = Div(css.Class("rows"), rows)
		}
	}
	// Developer debug log behind a collapsed <details> disclosure so it doesn't
	// clutter the user-facing settings panel (§6.12) — power users expand it on demand.
	// Copy a bug report (R34-feedback): bundle the app version + the in-app log ring
	// into the clipboard so the user can paste it into a message. Local-first — it
	// copies to the clipboard, nothing is uploaded.
	copyBugReport := func() {
		var sb strings.Builder
		sb.WriteString("CashFlux " + version.Label() + "\n")
		if a := appstate.Default; a != nil {
			es := a.LogRing().Entries()
			sb.WriteString(strconv.Itoa(len(es)) + " log entries (oldest first):\n")
			for _, e := range es {
				sb.WriteString("[" + e.Level.String() + "] " + e.Message + "\n")
			}
		}
		clip, err := interop.NavigatorClipboard()
		if err != nil {
			notify(uistate.T("creds.clipboardFail"), true)
			return
		}
		text := sb.String()
		go func() {
			if err := clip.WriteText(context.Background(), text); err != nil {
				notify(uistate.T("creds.clipboardFail"), true)
				return
			}
			notify(uistate.T("settings.bugReportCopied"), false)
		}()
	}
	logCount := 0
	if a := appstate.Default; a != nil {
		logCount = len(a.LogRing().Entries())
	}
	logCountLabel := uistate.T("adv1.logEmpty")
	if logCount > 0 {
		logCountLabel = uistate.T("adv1.logEntries", logCount)
	}
	debugLog := ui.Card(ui.CardProps{
		TestID: "advanced-diagnostics-card",
		Body: ui.Disclosure(ui.DisclosureProps{
			TestID: "advanced-debug-log",
			Summary: Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
				Span(css.Class(tw.FontMD, tw.FontSemibold), uistate.T("settings.debugLog")),
				ui.Pill(ui.PillProps{Label: logCountLabel, Tone: ui.PillNeutral}),
			),
			Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3, tw.Mt3),
				Div(css.Class(tw.Flex, tw.FlexWrap, tw.ItemsCenter, tw.Gap2),
					ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.copyReport"), OnClick: copyBugReport}),
					ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.refresh"), OnClick: refreshLog}),
				),
				logBody,
			),
		}),
	})

	activeBuild, activeBuildKnown := buildinfo.Active()
	buildStatus := buildinfo.SummarizeStatus(version.Label(), buildinfo.Running(), activeBuild, activeBuildKnown)
	updateValue := Span(Attr("data-testid", "about-update-status"), uistate.T("adv1.upToDate"))
	if buildStatus.UpdateAvailable {
		updateValue = Span(Attr("data-testid", "about-update-status"), uistate.T("adv1.updateAvailable", buildStatus.AvailableBuild))
	}
	about := ui.Card(ui.CardProps{
		TestID: "advanced-about-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("adv1.aboutTitle")),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			ui.KeyValue(ui.KeyValueProps{
				Facts: []ui.KeyValueFact{
					{Label: uistate.T("adv1.versionLabel"), Value: Span(Attr("data-testid", "about-running-version"), "CashFlux "+buildStatus.RunningVersion)},
					{Label: uistate.T("adv1.buildLabel"), Value: Span(Attr("data-testid", "about-running-build"), buildStatus.RunningBuild)},
					{Label: uistate.T("adv1.updateStatus"), Value: updateValue},
					{Label: uistate.T("adv1.changelogLabel"), Value: A(Attr("href", "https://github.com/monstercameron/CashFlux/blob/main/CHANGELOG.md"), Attr("target", "_blank"),
						Attr("rel", "noopener noreferrer"), css.Class("btn-link"), uistate.T("settings.changelog"))},
				},
			}),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2),
				ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("adv1.checkUpdates"), TestID: "about-check-updates", OnClick: func() { fetchActiveBuild() }}),
				If(buildStatus.UpdateAvailable, ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("adv1.reloadToUpdate"), Kind: ui.ActionPrimary, TestID: "about-reload-update", OnClick: requestSafeSWReload})),
			),
		),
	})

	// One pane at a time behind the tab strip. Panes are pure renderers (their
	// embedded components own their hooks and mount/unmount cleanly per tab).
	var pane uic.Node
	switch tab {
	case "prefs":
		pane = settingsPreferencesPane(rightProps)
	case "appearance":
		pane = Div(css.Class("appearance-tab", tw.Flex, tw.FlexCol, tw.Gap4),
			uic.CreateElement(screens.Appearance),
			uic.CreateElement(musicSettings),
		)
	case "alerts":
		pane = settingsAlertsPane(leftProps)
	case "ai":
		pane = settingsAIPane(rightProps)
	case "cloud":
		pane = settingsCloudPane()
	case "data":
		pane = settingsDataPane(rightProps)
	case "advanced":
		pane = settingsAdvancedPane(rightProps, debugLog, about)
	default: // "household"
		pane = settingsHouseholdPane(leftProps)
	}
	return ui.TabPanel(ui.TabPanelProps{
		Class:  props.PanelClass,
		TestID: "settings-tab-panel",
		Tab:    tab,
		Attrs:  []any{Attr("data-settings-tab", tab)},
		Body:   pane,
	})
}

// langDisplay gives a human label for a language code: English by name, any
// other code uppercased (e.g. "es" → "ES") until it ships a localized name.
func langDisplay(l i18n.Lang) string {
	if l == i18n.English {
		return "English"
	}
	return strings.ToUpper(string(l))
}

// memberChip renders a household member as a colored chip.
func memberChip(m domain.Member) uic.Node {
	color := m.Color
	if color == "" {
		color = "var(--accent)"
	}
	return Span(css.Class("member-chip"),
		Span(css.Class("member-dot"), Style(map[string]string{"background": color})),
		m.Name,
	)
}

func containsString(items []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, item := range items {
		if strings.TrimSpace(item) == target {
			return true
		}
	}
	return false
}

// baseCurrencyOptions builds the base-currency <option> list from the registered
// currencies (code + name), marking the current base selected.
func baseCurrencyOptions(base string) []uic.Node {
	opts := make([]uic.Node, 0)
	for _, code := range currency.Codes() {
		name := code
		if c, ok := currency.Lookup(code); ok {
			name = c.Name
		}
		opts = append(opts, Option(Value(code), SelectedIf(base == code), code+" — "+name))
	}
	return opts
}

type fxRateRowProps struct {
	Code, Base string
	Rate       money.Rate
	Unread     string // what is saved in place of a rate that can't be read
	OnSet      func(code string, rate money.Rate)
	Stale      bool   // the rate hasn't been refreshed in a while (L4)
	AsOf       string // C80: formatted date the rate was last set (empty if never)
}

// fxRateRow is one editable FX rate (1 <code> = <rate> <base>). Its own component
// so the input's change hook stays stable across the currency list. The value
// commits on change (blur), so a decimal like 1.08 isn't mangled mid-typing; an
// empty/zero value clears the rate.
func fxRateRow(props fxRateRowProps) uic.Node {
	on := uic.UseEvent(func(e uic.Event) {
		text := strings.TrimSpace(e.GetValue())
		if text == "" {
			props.OnSet(props.Code, money.Rate{})
			return
		}
		rate, unsure, err := currency.ReadQuote(text)
		if err != nil {
			// The old rate stays. Reading a slip as "no rate" would drop the currency from every total.
			uistate.PostNotice(uistate.T("settings.fxRateWrong", props.Code), true)
			return
		}
		props.OnSet(props.Code, rate)
		if unsure {
			uistate.PostNotice(uistate.T("settings.fxReadAs", rate), false)
		}
	})
	val, inv := rateTexts(props.Rate)
	// C81/C82: when a rate is set, disclose the inverse direction so the user can
	// confirm they entered it the right way round and see the conversion at a glance
	// — e.g. "1 USD = 0.92 EUR" (the row) ⇒ "1 EUR = 1.0870 USD" (this hint).
	var inverseHint uic.Node = Fragment()
	if inv != "" {
		inverseHint = Span(Attr("data-testid", "fx-inverse"),
			uistate.T("settings.fxInverse", props.Base, inv, props.Code))
	}
	hasMeta := props.Rate.Sign() > 0 || props.AsOf != "" || props.Unread != ""
	return Div(css.Class("fx-card", "rate-row"),
		Div(css.Class("fx-card-main"),
			Span(css.Class("fx-code"), props.Code),
			Span(css.Class(tw.TextDim, tw.FontXS), uistate.T("settings.fxRateLabel", props.Code)),
			If(props.Stale, Span(css.Class("fx-stale-badge"), Attr("data-testid", "fx-stale"), Attr("title", uistate.T("settings.fxStaleTitle")), uistate.T("settings.fxStale"))),
			Div(css.Class("fx-card-input"),
				Input(css.Class("rate-in"), Type("text"), Attr("inputmode", "decimal"), Attr("placeholder", "—"), Attr("aria-label", uistate.T("settings.fxRateAria", props.Code, props.Base)), Value(val), OnChange(on)),
				Span(css.Class(tw.TextDim, tw.FontXS), props.Base),
			),
		),
		If(hasMeta, Div(css.Class("fx-card-meta"),
			inverseHint,
			If(props.Unread != "", Span(Attr("data-testid", "fx-unread"), uistate.T("settings.fxUnread", props.Unread))),
			// C80: show when this rate was last set so the user can judge its freshness.
			If(props.AsOf != "", Span(Attr("data-testid", "fx-asof"), uistate.T("settings.fxAsOf", props.AsOf))),
		)),
	)
}

// fxAIFetchProps configures the AI-powered exchange rate fetcher panel.
type fxAIFetchProps struct {
	// APIKey is the user's OpenAI key; empty means no key is configured.
	APIKey string
	// Base is the base currency code (e.g. "USD").
	Base string
	// Codes is the list of non-base currency codes to fetch rates for.
	Codes []string
	// CurrentRates holds the rates already stored (code → current rate).
	CurrentRates map[string]money.Rate
	// OnSet applies a rate of a day, which is zero when the answer names none.
	OnSet func(code string, rate money.Rate, day time.Time)
}

// proposedRate holds one AI-proposed rate and its per-row apply state.
type proposedRate struct {
	Code     string
	Proposed money.Rate
}

// fxAIFetch is the "Fetch live rates with AI" panel inside the Settings FX
// editor. It owns all state for the async request cycle (loading, error,
// proposed rates) so its hooks sit at stable positions and never appear in
// a loop. The button is gated on a configured OpenAI key — when no key is set
// the panel shows a friendly hint instead.
func fxAIFetch(props fxAIFetchProps) uic.Node {
	loading := uic.UseState(false)
	errMsg := uic.UseState("")
	// proposed holds the AI's suggested rates, keyed and ordered for stable render.
	proposed := uic.UseState[[]proposedRate](nil)
	asOf := uic.UseState("")
	costStr := uic.UseState("")

	// cancelRef holds the in-flight abort func; replaced on each new request.
	cancelRef := uic.UseState[func()](nil)

	doFetch := func() {
		// Abort any previous in-flight request.
		if c := cancelRef.Get(); c != nil {
			c()
		}
		loading.Set(true)
		errMsg.Set("")
		proposed.Set(nil)
		asOf.Set("")
		costStr.Set("")

		prompt := currency.BuildFXPrompt(props.Base, props.Codes)
		model := "gpt-5.5"
		cancel := ai.SendResponsesWebSearch(
			uistate.PressedAI(false),
			props.APIKey,
			model,
			prompt,
			func(text string, u ai.Usage) {
				uistate.BookAI("other", model, u)
				loading.Set(false)
				rates, date, err := currency.ParseFXReply(text, props.Base)
				if err != nil {
					errMsg.Set(uistate.T("settings.fxAIError", err.Error()))
					return
				}
				result := make([]proposedRate, 0, len(rates))
				for _, code := range props.Codes {
					if r, ok := rates[code]; ok {
						result = append(result, proposedRate{Code: code, Proposed: r})
					}
				}
				proposed.Set(result)
				asOf.Set(date)
				if cost, ok := ai.EstimateCostUSD(model, u); ok {
					costStr.Set(uistate.T("settings.fxAICost", ai.FormatCostUSD(cost)))
				}
			},
			func(msg string) {
				loading.Set(false)
				errMsg.Set(uistate.T("settings.fxAIError", msg))
			},
		)
		cancelRef.Set(cancel)
	}

	// apply keeps the day the answer gives, so that an old rate does not look new.
	apply := func(r proposedRate) {
		day, err := time.Parse(time.DateOnly, asOf.Get())
		if err != nil {
			day = time.Time{}
		}
		props.OnSet(r.Code, r.Proposed, day)
	}
	doApplyAll := func() {
		for _, r := range proposed.Get() {
			apply(r)
		}
		proposed.Set(nil)
	}

	// Key is not configured — show a friendly hint callout, no button.
	if props.APIKey == "" {
		return ui.Callout(ui.CalloutProps{
			Tone: ui.CalloutInfo,
			Body: Text(uistate.T("settings.fxAINoKey")),
		})
	}

	rows := proposed.Get()
	fetchLabel := uistate.T("settings.fxAIFetch")
	if loading.Get() {
		fetchLabel = uistate.T("settings.fxAIFetching")
	}

	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
		// Fetch button
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
			ui.ActionButton(ui.ActionButtonProps{
				Label:     fetchLabel,
				Kind:      ui.ActionQuiet,
				Class:     "btn-sm",
				TestID:    "fx-ai-fetch",
				AriaLabel: uistate.T("settings.fxAIFetch"),
				Disabled:  loading.Get(),
				OnClick:   doFetch,
			}),
		),

		// Error display
		If(errMsg.Get() != "",
			ui.Callout(ui.CalloutProps{
				Tone: ui.CalloutDanger,
				Body: Text(errMsg.Get()),
			}),
		),

		// Review panel — only shown when we have proposed rates
		If(len(rows) > 0,
			Div(
				Attr("data-testid", "fx-ai-review"),
				css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
				P(css.Class(tw.FontXS, tw.TextDim), uistate.T("settings.fxAIReviewTitle")),
				If(asOf.Get() != "", P(css.Class(tw.FontXS, tw.TextDim), uistate.T("settings.fxAIAsOf", asOf.Get()))),
				If(costStr.Get() != "", P(css.Class(tw.FontXS, tw.TextDim), costStr.Get())),
				Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
					Map(rows, func(r proposedRate) uic.Node {
						return uic.CreateElement(fxAIProposedRow, fxAIProposedRowProps{
							Code:     r.Code,
							Base:     props.Base,
							Current:  props.CurrentRates[r.Code],
							Proposed: r.Proposed,
							OnApply: func() {
								apply(r)
								// Remove the row from proposed after applying.
								next := make([]proposedRate, 0, len(proposed.Get()))
								for _, p2 := range proposed.Get() {
									if p2.Code != r.Code {
										next = append(next, p2)
									}
								}
								proposed.Set(next)
							},
						})
					}),
				),
				Div(
					ui.ActionButton(ui.ActionButtonProps{
						Label:   uistate.T("settings.fxAIApplyAll"),
						Kind:    ui.ActionPrimary,
						Class:   "btn-sm",
						TestID:  "fx-ai-apply-all",
						OnClick: doApplyAll,
					}),
				),
			),
		),
	)
}

// fxAIProposedRowProps carries the display data for one proposed-rate review row.
type fxAIProposedRowProps struct {
	Code     string
	Base     string
	Current  money.Rate
	Proposed money.Rate
	OnApply  func()
}

// rateTexts writes a rate for a row, and the same rate the other way round. Both are empty without one.
func rateTexts(rate money.Rate) (text, inverse string) { return currency.QuoteTexts(rate) }

// fxAIProposedRow renders one proposed FX rate with the current rate for
// comparison and an individual Apply button.
func fxAIProposedRow(props fxAIProposedRowProps) uic.Node {
	curStr, _ := rateTexts(props.Current)
	if curStr == "" {
		curStr = "—"
	}
	propStr, _ := rateTexts(props.Proposed)
	return Div(css.Class("rate-row", tw.Mt1),
		Span(css.Class("fx-code"), props.Code),
		Span(css.Class(tw.TextDim, tw.FontXS), uistate.T("settings.fxAICurrent")+": "+curStr),
		Span(css.Class(tw.FontXS), " → "+propStr+" "+props.Base),
		ui.ActionButton(ui.ActionButtonProps{
			Label:   uistate.T("settings.fxAIApply"),
			Kind:    ui.ActionQuiet,
			Class:   "btn-sm",
			OnClick: props.OnApply,
		}),
	)
}

// exportJSON downloads the full dataset as a JSON file (the portable
// export/import + sync payload), via the pure appstate export.
func exportJSON(notify func(string, bool)) {
	app := appstate.Default
	if app == nil {
		return
	}
	// Artifact bytes can be in IndexedDB, whose callbacks need the click handler
	// to return before the synchronous export helper may wait for them.
	go func() {
		data, err := app.ExportJSONWithBlobs()
		if err != nil {
			notify(uistate.T("settings.exportDataErr", err.Error()), true)
			return
		}
		downloadBytes("cashflux.json", "application/json", data)
		recordBackupNow() // stamp the backup so the B28 reminder resets
		notify(uistate.T("settings.exportedData", "cashflux.json"), false)
	}()
}

// exportSQLiteFile downloads the household as a standalone SQLite database.
//
// The other exports are CashFlux's own JSON, which is the right default and the
// wrong thing to hand to a tool that has never heard of CashFlux. This one is a
// real database file: it opens in the sqlite3 CLI, in a database browser, in
// pandas — and it imports straight back here.
func exportSQLiteFile(notify func(string, bool)) {
	app := appstate.Default
	if app == nil {
		return
	}
	// Off the click handler. Building the file copies the whole household into a
	// scratch database and VACUUMs it, which is real work on the wasm thread —
	// and that thread is also the one painting. Done inline, the page is frozen
	// for the duration and the click that started it never finishes dispatching.
	go func() {
		var resolve func(domain.Artifact) ([]byte, error)
		if scope, ok := currentV2Scope(); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			resolve = syncArtifactResolver(ctx, app, scope)
		}
		data, err := app.ExportSQLiteWithResolver(resolve)
		if err != nil {
			notify(uistate.T("settings.exportSQLiteErr", err.Error()), true)
			return
		}
		downloadBytes("cashflux.sqlite", "application/vnd.sqlite3", data)
		// A complete, restorable copy of everything — the same claim the JSON
		// export makes, so it resets the backup reminder on the same terms.
		recordBackupNow()
		notify(uistate.T("settings.exportedSQLite", "cashflux.sqlite"), false)
	}()
}

func exportSQLiteRecovery(notify func(string, bool)) {
	app := appstate.Default
	if app == nil {
		return
	}
	go func() {
		data, missing, err := app.ExportSQLiteRecovery()
		if err != nil {
			notify(uistate.T("settings.exportSQLiteErr", err.Error()), true)
			return
		}
		names := make([]string, 0, len(missing))
		for _, file := range missing {
			name := file.Name
			if name == "" {
				name = file.ID
			}
			names = append(names, name)
		}
		message := uistate.T("settings.recoverSQLiteComplete")
		if len(missing) > 0 {
			message = uistate.T("settings.recoverSQLiteIncomplete", len(missing), strings.Join(names, ", "))
		}
		uistate.ConfirmModalLabeled(message, uistate.T("settings.recoverSQLiteConfirm"), false, func(ok bool) {
			if !ok {
				return
			}
			downloadBytes("cashflux-recovery.sqlite", "application/vnd.sqlite3", data)
			notify(uistate.T("settings.recoverSQLiteSaved"), len(missing) > 0)
		})
	}()
}

// importSQLiteFile picks a SQLite database file and replaces all data with it.
//
// Confirmed after the file is chosen and before anything is replaced, matching
// importJSON: the user cannot lose their household without an explicit yes. The
// file itself is validated inside ImportSQLite before the live database is
// touched at all, so declining — or picking the wrong file — costs nothing.
func importSQLiteFile(onChange func(), notify func(string, bool)) {
	const maxSQLiteBackupBytes = 100 * 1024 * 1024
	pickFileLimited(".sqlite,.db,.sqlite3", maxSQLiteBackupBytes, func(size int) {
		notify(uistate.T("impc.backupTooLarge", "SQLite backup", "100 MB"), true)
	}, func(data []byte) {
		app := appstate.Default
		if app == nil {
			return
		}
		workspace := activeWorkspaceID()
		go func() {
			dataset, err := store.ImportSQLiteFile(data)
			if err != nil {
				notify(uistate.ReplaceFailure(err, uistate.T("settings.importSQLiteErr", err.Error())), true)
				return
			}
			if appstate.Default != app || activeWorkspaceID() != workspace || tabSuperseded() {
				notify(uistate.T("settings.importSQLiteWorkspaceChanged"), true)
				return
			}
			message := uistate.T("settings.importSQLiteConfirm")
			if manifest := dataset.KV[appstate.RecoveryMissingFilesKey]; manifest != "" {
				var missing []appstate.RecoveryMissingFile
				if err := json.Unmarshal([]byte(manifest), &missing); err != nil {
					message += "\n\n" + uistate.T("settings.importRecoveryUnknown")
				} else {
					message += "\n\n" + uistate.T("settings.importRecoveryMissing", len(missing))
				}
			}
			uistate.ConfirmModalLabeled(
				message,
				uistate.T("settings.importConfirmBtn"),
				true,
				func(ok bool) {
					if !ok {
						return
					}
					// Off the click handler, for the same reason as the export:
					// reading the file opens a second database, snapshots it, and
					// reloads the live one. Inline, that freezes the page mid-click.
					go func() {
						if appstate.Default != app || activeWorkspaceID() != workspace || tabSuperseded() {
							notify(uistate.T("settings.importSQLiteWorkspaceChanged"), true)
							return
						}
						replaceHousehold(uistate.T("replace.beforeImport"), func(copied bool) {
							if err := app.ImportSQLite(data); err != nil {
								notify(uistate.ReplaceFailure(err, uistate.T("settings.importSQLiteErr", err.Error())), true)
								return
							}
							// A real import means the user is no longer on sample data (L6).
							uistate.SetSampleActive(false)
							onChange()
							notify(uistate.Restored(replaced("settings.importedSQLite", copied)))
						})
					}()
				},
			)
		}()
	})
}

// exportCSV downloads all transactions as a CSV file.
func exportCSV(notify func(string, bool)) {
	app := appstate.Default
	if app == nil {
		return
	}
	data, err := app.ExportCSV()
	if err != nil {
		notify(uistate.T("settings.exportTxnErr", err.Error()), true)
		return
	}
	downloadBytes("transactions.csv", "text/csv", data)
	notify(uistate.T("settings.exportedTxn", "transactions.csv"), false)
}

// exportEmergencyPack generates the AC16 "in case of emergency" pack — a calm,
// plain-language HTML document for a spouse or executor who needs to step in — and
// downloads it. It is built entirely from the local dataset and NEVER touches the
// network; VaultHasEntries only says whether the encrypted credential vault holds
// anything at all, so the pack can point the reader to it WITHOUT ever reading or
// revealing its contents.
func exportEmergencyPack(notify func(string, bool)) {
	app := appstate.Default
	if app == nil {
		return
	}
	ownerName := ""
	if ms := app.Members(); len(ms) > 0 {
		ownerName = ms[0].Name
	}
	build := func(vaultHasEntries bool) {
		pack := app.BuildEmergencyPack(ownerName, "", nil, vaultHasEntries, time.Now())
		downloadGeneratedHTML("cashflux-emergency-pack.html", []byte(emergencypack.RenderHTML(pack)))
		notify(uistate.T("settings.emergencyPackDone"), false)
	}
	if !credVaultAvailable() {
		build(false)
		return
	}
	loadCredVault(func(v credVault, err error) {
		build(err == nil && len(v) > 0)
	})
}

// exportLanguages downloads the whole language bundle (every supported language)
// as JSON — the file translators edit and re-import.
func exportLanguages(notify func(string, bool)) {
	data, err := uistate.ExportLanguages()
	if err != nil {
		notify(uistate.T("settings.exportLangsErr", err.Error()), true)
		return
	}
	downloadBytes("cashflux-languages.json", "application/json", data)
	notify(uistate.T("settings.exportedLangs"), false)
}

// importLanguages picks a language-bundle JSON file and merges it into the app,
// persisting it for next launch.
func importLanguages(notify func(string, bool)) {
	pickFile(".json", func(data []byte) {
		if err := uistate.ImportLanguages(data); err != nil {
			notify(uistate.T("settings.importLangsErr", err.Error()), true)
			return
		}
		notify(uistate.T("settings.importedLangs"), false)
	})
}

// importJSON picks a JSON dataset file and replaces all data with it, then
// bumps the data revision so screens refresh.  A confirmation gate (C295)
// is shown after the user has chosen a file but before the overwrite occurs,
// so they cannot lose their data without an explicit yes.
func importJSON(onChange func(), notify func(string, bool)) {
	const maxJSONBackupBytes = 50 * 1024 * 1024
	pickFileLimited(".json", maxJSONBackupBytes, func(size int) {
		notify(uistate.T("impc.backupTooLarge", "JSON backup", "50 MB"), true)
	}, func(data []byte) {
		app := appstate.Default
		if app == nil {
			return
		}
		if err := checkHouseholdFile(data); err != nil {
			notify(uistate.ReplaceFailure(err, uistate.T("settings.importErr", err.Error())), true)
			return
		}
		workspace := activeWorkspaceID()
		// C295: confirm before overwriting all current data.
		uistate.ConfirmModalLabeled(
			uistate.T("settings.importConfirm"),
			uistate.T("settings.importConfirmBtn"),
			true,
			func(ok bool) {
				if !ok {
					return
				}
				replaceHousehold(uistate.T("replace.beforeImport"), func(copied bool) {
					importJSONConfirmed(app, workspace, data, onChange, func(msg string, bad bool) {
						if !bad && msg == uistate.T("settings.importedData") {
							notify(uistate.Restored(replaced("settings.importedData", copied)))
							return
						}
						notify(msg, bad)
					})
				})
			},
		)
	})
}

func importJSONConfirmed(app *appstate.App, workspace string, data []byte, onChange func(), notify func(string, bool)) {
	// Off the click handler: ImportFile writes embedded artifact image
	// bytes into IndexedDB (C294 — blob-complete round-trip on import), which
	// blocks on a channel and would deadlock the browser click callback if run inline.
	go func() {
		if appstate.Default != app || activeWorkspaceID() != workspace || tabSuperseded() {
			notify(uistate.T("settings.importSQLiteWorkspaceChanged"), true)
			return
		}
		if err := app.ImportFile(data); err != nil {
			notify(uistate.ReplaceFailure(err, uistate.T("settings.importErr", err.Error())), true)
			return
		}
		// A real import means the user is no longer on sample data (L6).
		uistate.SetSampleActive(false)
		onChange()
		notify(uistate.T("settings.importedData"), false)
	}()
}

// loadSample replaces all data with the built-in sample dataset and refreshes. It asks first when
// there is something to lose.
func loadSample(onChange func(), notify func(string, bool)) {
	app := appstate.Default
	if app == nil {
		return
	}
	load := func(copied bool) {
		if err := app.LoadSample(); err != nil {
			notify(uistate.ReplaceFailure(err, uistate.T("settings.loadSampleErr", err.Error())), true)
			return
		}
		onChange()
		uistate.SetSampleActive(true)
		uistate.RequestPersist() // C2: flush before a fast reload can race the autosave ticker
		notify(replaced("settings.loadedSample", copied), false)
	}
	if householdEmpty() {
		load(false)
		return
	}
	uistate.ConfirmModalLabeled(uistate.T("replace.sampleConfirm"), uistate.T("replace.sampleBtn"), true, func(ok bool) {
		if ok && appstate.Default == app {
			replaceHousehold(uistate.T("replace.beforeSample"), load)
		}
	})
}

// resetSampleData is the ONE-step demo reset: wipe + load-sample without the
// intermediate stop. It replaces everything with the fresh built-in sample
// (store.Load is a wholesale replace, so no separate wipe is needed), clears
// the two stores that describe the OLD data (the in-memory activity feed and
// the cached SMART content in the preserved settings KV), purges stray
// financial browser-store keys, persists the new snapshot, and reloads once
// the write commits — exactly what wipe-then-load did in two trips.
func resetSampleData(notify func(string, bool)) {
	uistate.ConfirmModalLabeled(uistate.T("settings.resetSampleConfirm"), uistate.T("settings.resetSampleConfirmBtn"), true, func(ok bool) {
		if !ok {
			return
		}
		app := appstate.Default
		if app == nil {
			return
		}
		replaceHousehold(uistate.T("replace.beforeSample"), func(bool) {
			if err := app.LoadSample(); err != nil {
				notify(uistate.ReplaceFailure(err, uistate.T("settings.loadSampleErr", err.Error())), true)
				return
			}
			auditview.Feed.Clear()
			uistate.ClearSmartGenerated()
			uistate.SetSampleActive(true)
			// Persist the fresh sample and reload after the write commits;
			// wipeFinancialLocalState snapshots whatever the store now holds — the
			// sample — while sweeping the satellite keys derived from the old data.
			suspendAutosave = true
			wipeFinancialLocalState(reloadPage)
		})
	})
}

// wipeData clears all data after a confirmation, then refreshes.
func wipeData(onChange func(), notify func(string, bool)) {
	// C298: name the destructive action on its own button ("Erase everything")
	// rather than a generic "Confirm".
	uistate.ConfirmModalLabeled(uistate.T("settings.wipeConfirm"), uistate.T("settings.wipeConfirmBtn"), true, func(ok bool) {
		if !ok {
			return
		}
		eraseDataThen(notify)
	})
}

func eraseDataThen(notify func(string, bool)) {
	// Leave the Wasm page before deleting origin-wide storage. This pauses its
	// autosave/sync and releases its open IndexedDB handles; the dedicated page
	// coordinates other tabs and verifies the browser inventory after deletion.
	wasSuspended, wasSyncPaused := suspendAutosave, syncApplyPaused
	suspendAutosave = true
	syncApplyPaused = true
	ticket, err := markDeviceErasePending()
	if err != nil {
		suspendAutosave, syncApplyPaused = wasSuspended, wasSyncPaused
		notify(uistate.T("settings.wipeErr", err.Error()), true)
		return
	}
	var navigation sync.Once
	openEraser := func() {
		navigation.Do(func() {
			url := js.Global().Get("URL").New("./erase-device.html", js.Global().Get("document").Get("baseURI"))
			url.Set("hash", "start="+ticket)
			js.Global().Get("location").Call("replace", url.Get("href").String())
		})
	}
	// Revocation is best effort. A broken credential store or unreachable server
	// must never stop the user from erasing this browser. The timeout also keeps
	// the action usable if an old server never responds.
	time.AfterFunc(8*time.Second, openEraser)
	endPageSessionForWipeThen(uistate.LoadPrefs().Normalize(), func(revokeErr, err error) {
		if err != nil {
			slog.Warn("local sign-out before device erase was incomplete", "error", err)
		}
		reportWipeRevokeFailure(revokeErr, notify)
		openEraser()
	})
}

func markDeviceErasePending() (ticket string, err error) {
	defer func() {
		if problem := recover(); problem != nil {
			err = fmt.Errorf("could not coordinate open tabs: %v", problem)
		}
	}()
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("create erasure ticket: %w", err)
	}
	ticket = hex.EncodeToString(random)
	storage := js.Global().Get("localStorage")
	if !storage.Truthy() {
		return "", errors.New("browser local storage is unavailable")
	}
	storage.Call("setItem", "cashflux:erase-in-progress", ticket)
	return ticket, nil
}

func reportWipeRevokeFailure(err error, notify func(string, bool)) {
	if err == nil {
		return
	}
	slog.Warn("server session revoke failed before data erase; session will expire", "error", err)
	notify(uistate.T("enc39.revokeFailed"), false)
}

// endPageSessionForWipeThen ends the current session locally before an erase.
// Server revocation is best effort; the separate eraser removes local credentials
// even when the sign-out path cannot read or delete one of them.
func endPageSessionForWipeThen(pr prefs.Prefs, done func(revokeErr, localErr error)) {
	scope := outgoingRefreshScope()
	if scope == nil {
		endPageSessionThen(pr, func(err error) { done(nil, err) })
		return
	}

	beginSessionTransition()
	go func() {
		var revokeErr, credentialErr error
		withTokenRefreshLock(func() {
			if scope.Mode == authRefreshModeCookie {
				csrf := cookieSessionCSRF(prefs.Prefs{ServerURL: scope.Endpoint})
				if csrf == "" {
					return
				}
				result, completed := fetchCookieRefresh(context.Background(), scope.Endpoint, csrf)
				if !completed || result.err != nil {
					revokeErr = result.err
					if revokeErr == nil {
						revokeErr = errors.New("server session could not be checked")
					}
					return
				}
				if result.status != 200 || result.userID != scope.AccountID {
					return
				}
				revokeErr = sessionHTTP(context.Background(), scope.Endpoint, "/v1/auth/refresh/logout", result.accessToken,
					cookieSessionCSRF(prefs.Prefs{ServerURL: scope.Endpoint}), true, nil, nil)
				return
			}

			credential, _, have, err := (scopedRefreshSession{scope: *scope}).load()
			if err != nil {
				credentialErr = fmt.Errorf("read local session credential before erase: %w", err)
				return
			}
			if have {
				var out backendrpc.LogoutResponse
				revokeErr = invokeWorkerRPC(context.Background(), scope.Endpoint, "refresh", backendrpc.MethodAuthLogout,
					backendrpc.LogoutRequest{RefreshToken: credential.Token}, &out)
			}
		})
		if credentialErr != nil {
			done(nil, credentialErr)
			return
		}
		clearScopedSessionThen(*scope, func(err error) {
			if err != nil {
				done(nil, err)
				return
			}
			browserstore.RemoveSecure(syncUserIDKey, func(err error) {
				if err == nil {
					clearAuthSession()
					clearRefreshMemory()
				}
				done(revokeErr, err)
			})
		})
	}()
}

// dataBtn renders a data-action button (danger variant for destructive actions)
// via the shared ui.ActionButton so each click hook stays stable across loops.
func dataBtn(label string, danger bool, onClick func()) uic.Node {
	kind := ui.ActionQuiet
	if danger {
		kind = ui.ActionDanger
	}
	return ui.ActionButton(ui.ActionButtonProps{
		Label:   label,
		Kind:    kind,
		OnClick: onClick,
	})
}

// alertMemberRowProps drives the per-rule member picker (C407).
type alertMemberRowProps struct {
	RuleID  string
	Label   string
	Members []domain.Member
	Current string
}

// alertMemberRow lets a household route one alert type to one member.
//
// Its own component so the select's hook sits at a stable position — alertRow
// renders a variable number of controls depending on whether the rule has a
// threshold, and a hook declared alongside them would move when it does.
//
// Routing is not permission: everyone still sees every alert. The member is what
// lets the Notification Center answer "what needs me" instead of "what needs
// somebody", which is a different and much more useful question in a household.
func alertMemberRow(props alertMemberRowProps) uic.Node {
	sel := uic.UseState(props.Current)
	onChange := uic.UseEvent(func(e uic.Event) {
		v := e.GetValue()
		sel.Set(v)
		// Re-read, mutate, write back, so two rows changed in quick succession
		// compose instead of clobbering — the same rule the toggle follows.
		cfg := notify.UnmarshalRuleConfig(uistate.SettingKVGet(notify.RuleConfigKey()))
		if cfg.Members == nil {
			cfg.Members = map[string]string{}
		}
		if v == "" {
			delete(cfg.Members, props.RuleID)
		} else {
			cfg.Members[props.RuleID] = v
		}
		uistate.SettingKVSet(notify.RuleConfigKey(), notify.MarshalRuleConfig(cfg))
		// Settings KV only reaches IndexedDB on the autosave ticker; without this
		// a change followed by a quick reload silently reverts.
		uistate.RequestPersist()
	})
	opts := []uic.Node{Option(Value(""), SelectedIf(sel.Get() == ""), uistate.T("settings.alert.memberAll"))}
	for _, m := range props.Members {
		opts = append(opts, Option(Value(m.ID), SelectedIf(sel.Get() == m.ID), m.Name))
	}
	return Label(css.Class("alert-rule-field"),
		Span(uistate.T("settings.alert.memberLabel")),
		Select(css.Class("set-input alert-rule-select"), Attr("data-testid", "alert-member-"+props.RuleID),
			Attr("aria-label", uistate.T("settings.alert.memberAria", props.Label)),
			OnChange(onChange), opts),
	)
}
