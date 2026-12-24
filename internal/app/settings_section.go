// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/aiprovider"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// settingsLeftProps carries all data and callbacks needed to render the left
// column of globalSettingsForm. No hooks are declared inside settingsLeftColumn.
type settingsLeftProps struct {
	MemberChips         []uic.Node
	MemberCount         int
	DefaultAccountName  string
	OnManageMembers     func()
	OnBase              uic.Handler // UseEvent(func(e uic.Event){…})
	PickedBase          string      // a main currency that is picked and not confirmed yet
	Base                string
	Symbol              string
	Units               currency.Units // decimals override for currencies kept with two decimals before v3
	OnMethod            uic.Handler    // UseEvent(func(e uic.Event){…})
	OnMethodSelect      func(string)
	CurMethod           budgeting.Methodology
	FXRows              []uic.Node
	FXConfiguredCount   int
	FXStaleCount        int
	FXAIFetch           uic.Node // AI live-rate fetch panel (nil when no key configured)
	ScreenToggles       []uic.Node
	VisibleScreensCount int
	TotalScreensCount   int
	FreshnessRows       []uic.Node
}

// settingsHouseholdPane renders the Household tab of the global settings panel
// using shared StatusHero, Pipeline, Card, .card-grid-2, SettingList,
// SettingRow, Segmented, Pill, and ActionButton primitives. Pure rendering
// helper — no hooks.
func settingsHouseholdPane(p settingsLeftProps) uic.Node {
	totalScreens := p.TotalScreensCount
	if totalScreens == 0 {
		totalScreens = len(p.ScreenToggles)
	}
	visibleScreens := p.VisibleScreensCount
	if visibleScreens == 0 && p.TotalScreensCount == 0 && len(p.ScreenToggles) > 0 {
		visibleScreens = len(p.ScreenToggles)
	}
	summary := buildHouseholdTabSummary(
		p.MemberCount,
		visibleScreens,
		totalScreens,
		p.FXConfiguredCount,
		len(p.FXRows),
		p.FXStaleCount,
		p.Base,
		p.CurMethod,
	)

	memberWord := uistate.T("household1.memberPlural")
	if summary.MemberCount == 1 {
		memberWord = uistate.T("household1.memberSingular")
	}
	methodLabel := uistate.T(summary.MethodKey)

	heroTone := ui.StatusHeroNeutral
	switch summary.HeroTone {
	case "warn":
		heroTone = ui.StatusHeroWarn
	case "accent":
		heroTone = ui.StatusHeroAccent
	}
	heroSub := uistate.T("household1.heroSubtitle")
	if summary.HasStaleFX {
		rateWord := uistate.T("household1.ratePlural")
		if summary.FXStale == 1 {
			rateWord = uistate.T("household1.rateSingular")
		}
		heroSub = uistate.T("household1.heroSubtitleStale", summary.FXStale, rateWord)
	}

	defaultSub := uistate.T("household1.pipelineDefaultNone")
	if name := strings.TrimSpace(p.DefaultAccountName); name != "" {
		defaultSub = uistate.T("household1.pipelineDefaultAcct", name)
	}
	peopleTone := ui.PipelineNeutral
	if summary.MemberCount > 0 {
		peopleTone = ui.PipelineAccent
	}

	fxSub := uistate.T("household1.pipelineFXNone")
	screensTone := ui.PipelineAccent
	switch {
	case summary.HasStaleFX:
		fxSub = uistate.T("household1.pipelineFXStale", summary.FXStale)
		screensTone = ui.PipelineWarn
	case summary.FXConfigured > 0:
		fxSub = uistate.T("household1.pipelineFXSub", summary.FXConfigured)
	}

	pipeline := ui.Pipeline(ui.PipelineProps{
		AriaLabel: uistate.T("household1.title"),
		TestID:    "household-summary-pipeline",
		Nodes: []ui.PipelineNode{
			{
				Label:  uistate.T("household1.pipelineMembers"),
				Value:  uistate.T("household1.pipelineMembersVal", summary.MemberCount, memberWord),
				Detail: defaultSub,
				Tone:   peopleTone,
			},
			{
				Label:  uistate.T("household1.pipelineBudget"),
				Value:  uistate.T("household1.pipelineBudgetVal", summary.BaseCode, methodLabel),
				Detail: summary.BaseName,
				Tone:   ui.PipelineAccent,
			},
			{
				Label:  uistate.T("household1.pipelineScreens"),
				Value:  uistate.T("household1.pipelineScreensVal", summary.VisibleScreens, summary.TotalScreens),
				Detail: fxSub,
				Tone:   screensTone,
			},
		},
	})

	var heroAction uic.Node
	if p.OnManageMembers != nil {
		heroAction = ui.ActionButton(ui.ActionButtonProps{
			Label:   uistate.T("household1.manageMembers"),
			Kind:    ui.ActionQuiet,
			Class:   "btn-sm",
			TestID:  "household-manage-members",
			OnClick: p.OnManageMembers,
		})
	}

	peopleCard := ui.Card(ui.CardProps{
		TestID: "household-people-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("household1.peopleCardTitle")),
			ui.Pill(ui.PillProps{
				Label: uistate.T("household1.pipelineMembersVal", summary.MemberCount, memberWord),
				Tone:  ui.PillNeutral,
			}),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontSM, tw.TextDim), uistate.T("household1.peopleCardDesc")),
			Div(css.Class("household-members-row"), p.MemberChips),
			ui.SettingList(
				uic.CreateElement(settingsDefaultAccountControl, struct{}{}),
			),
		),
	})

	currencyCard := ui.Card(ui.CardProps{
		TestID: "household-currency-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("household1.currencyCardTitle")),
			ui.Pill(ui.PillProps{
				Label: summary.BaseCode,
				Tone:  ui.PillAccent,
			}),
		),
		Body: ui.SettingList(
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.baseCurrency"),
				Description: uistate.T("household1.baseCurrencyDesc"),
				Action: Select(
					css.Class("set-input"),
					Attr("aria-label", uistate.T("settings.baseCurrency")),
					Title(uistate.T("settings.baseCurrency")),
					OnChange(p.OnBase),
					baseCurrencyOptions(cmp.Or(p.PickedBase, summary.BaseCode)),
				),
			}),
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.budgetMethod"),
				Description: uistate.T(summary.MethodDescKey),
				Action: ui.Segmented(ui.SegmentedProps{
					Label:    uistate.T("settings.budgetMethod"),
					Selected: string(p.CurMethod),
					Options: []ui.SegOption{
						{Value: string(budgeting.MethodSimple), Label: uistate.T("household1.methodSimpleShort"), Title: uistate.T("settings.budgetMethodSimple")},
						{Value: string(budgeting.MethodZeroBased), Label: uistate.T("household1.methodZeroShort"), Title: uistate.T("settings.budgetMethodZero")},
						{Value: string(budgeting.MethodEnvelope), Label: uistate.T("household1.methodEnvelopeShort"), Title: uistate.T("settings.budgetMethodEnvelope")},
					},
					OnSelect: p.OnMethodSelect,
				}),
			}),
		),
	})

	screensCard := ui.Card(ui.CardProps{
		TestID: "household-screens-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("household1.screensCardTitle")),
			ui.Pill(ui.PillProps{
				Label: uistate.T("household1.screensShownPill", summary.VisibleScreens, summary.TotalScreens),
				Tone:  ui.PillAccent,
			}),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontSM, tw.TextDim), uistate.T("settings.screensHint")),
			Div(css.Class("screens-grid", "set-toggle-list"), p.ScreenToggles),
		),
	})

	fxPill := ui.Pill(ui.PillProps{
		Label: uistate.T("household1.fxConfiguredPill", summary.FXConfigured),
		Tone:  ui.PillNeutral,
	})
	if summary.HasStaleFX {
		fxPill = ui.Pill(ui.PillProps{
			Label: uistate.T("household1.fxStalePill", summary.FXStale),
			Tone:  ui.PillAttention,
		})
	} else if summary.FXConfigured > 0 {
		fxPill = ui.Pill(ui.PillProps{
			Label: uistate.T("household1.fxConfiguredPill", summary.FXConfigured),
			Tone:  ui.PillAccent,
		})
	}

	fxCard := ui.Card(ui.CardProps{
		TestID: "household-fx-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("household1.fxCardTitle")),
			fxPill,
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			// C81: spell out the rate convention so users enter the right number — a rate is
			// "base currency per 1 unit of the listed currency" (e.g. 1.08 ⇒ 1 unit = 1.08 base).
			P(css.Class(tw.FontSM, tw.TextDim), uistate.T("settings.fxConventionHint")),
			If(len(p.FXRows) == 0, P(css.Class(tw.FontSM, tw.TextDim), uistate.T("settings.noRates"))),
			If(len(p.FXRows) > 0, Div(css.Class("fx-grid"), p.FXRows)),
			p.FXAIFetch,
		),
	})

	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap4),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			H2(css.Class(tw.FontXL, tw.FontSemibold), uistate.T("household1.title")),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("household1.subtitle")),
		),
		ui.StatusHero(ui.StatusHeroProps{
			Tone:     heroTone,
			Title:    uistate.T("household1.heroTitle", summary.MemberCount, memberWord, summary.BaseCode),
			Subtitle: heroSub,
			Action:   heroAction,
			Footer:   pipeline,
			TestID:   "household-status-card",
		}),
		Div(css.Class("card-grid-2"),
			peopleCard,
			currencyCard,
		),
		screensCard,
		fxCard,
	)
}

func settingsDefaultAccountControl(_ struct{}) uic.Node {
	app := appstate.Default
	if app == nil {
		return uic.Fragment()
	}
	selected := app.DefaultAccountID()
	onChange := func(id string) {
		id = strings.TrimSpace(id)
		host, err := uistate.Kernel()
		if err == nil {
			_, err = host.Accounts.SetHouseholdDefault(context.Background(), id)
		}
		if err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
			return
		}
		if id == "" {
			uistate.PostNotice(uistate.T("defaultAccount.householdCleared"), false)
		} else {
			uistate.PostNotice(uistate.T("defaultAccount.householdSet"), false)
		}
	}
	return ui.SettingRow(ui.SettingRowProps{
		Title:       uistate.T("defaultAccount.householdLabel"),
		Description: uistate.T("defaultAccount.householdHint"),
		Action: accountpicker.Picker(accountpicker.Props{
			ID:         "settings-default-account",
			Label:      uistate.T("defaultAccount.householdLabel"),
			Accounts:   app.Accounts(),
			Selected:   selected,
			OnChange:   onChange,
			ClearLabel: uistate.T("defaultAccount.none"),
			LabelFor:   archivedLabel,
			TestID:     "settings-default-account",
			Class:      "set-input",
		}),
	})
}

// archivedLabel marks an archived account, which the picker lists only while it
// is still the chosen default.
func archivedLabel(a domain.Account, base string) string {
	if a.Archived {
		return base + " — " + uistate.T("accounts.archived")
	}
	return base
}

// settingsAlertsPane renders the Alerts tab using shared StatusHero, Pipeline,
// Card, SettingList, Segmented, ToggleRow, and ActionButton primitives.
func settingsAlertsPane(p settingsLeftProps) uic.Node {
	return uic.CreateElement(notifySettings, notifySettingsProps{
		Base:          p.Base,
		Symbol:        p.Symbol,
		Units:         p.Units,
		FreshnessRows: p.FreshnessRows,
	})
}

// settingsRightProps carries all data and callbacks needed to render the right
// column of globalSettingsForm. No hooks are declared inside settingsRightColumn.
//
// Fields typed uic.Handler are the direct result of uic.UseEvent(…) in the
// parent; the html/shorthand On*() prop helpers accept Handler transparently.
// Fields typed func(…) are plain closures that do not go through UseEvent.
type settingsRightProps struct {
	// Appearance
	Pr               prefs.Prefs
	Base             string
	Symbol           string
	Decimals         int
	Units            currency.Units
	OnAppearanceLink func()      // switches to the Appearance tab
	OnDateStyle      uic.Handler // UseEvent
	OnWeekStart      func(string)
	OnPayCycleAnchor func(string)        // sets PayCycleAnchor ("YYYY-MM-DD" or "")
	OnMonthlyIncome  func(string) string // validates and saves MonthlyIncomeMinor; returns error text or ""
	// OnIdleCashBenchmarkAPR: AC15's idle-cash benchmark rate (percent, e.g. "4.5").
	OnIdleCashBenchmarkAPR uic.Handler // UseEvent
	// AI
	AiKey            string
	OnKey            func(string) // the field owns the hook (see uiw.fieldCore)
	OnRememberKey    func(bool)
	OnAIMode         func(string)
	OnModel          uic.Handler // UseEvent
	OnModelSelect    func(string)
	OnRefreshModels  func()
	CurModel         string
	Models           []string // model ids from the selected AI route (empty = built-in defaults)
	ModelsLoaded     bool
	ModelQuery       string
	OnModelQuery     func(string)
	OnUseCustomModel uic.Handler
	OnReloadModels   uic.Handler // UseEvent — refetch the model list
	ModelsLoading    bool
	ModelsErr        string
	WsAllowed        bool
	OnWsAllowed      func(bool)
	WsKey            string
	OnWsKey          func(string)
	// AG18 — OpenAI-compatible base-URL override (Ollama/LM Studio/proxy).
	BaseURL   string
	OnBaseURL func(string)
	// KeyWaits means that the key was entered for another address and is held back.
	KeyWaits     bool
	OnConfirmKey func()
	// Cloud & server: owned entirely by CloudConnectionPane (cloudtab.go) now —
	// see settingsCloudPane's doc comment.
	// Data
	OnExportJSON func()
	OnExportCSV  func()
	// OnExportSQLite/OnImportSQLite move the whole household as a real SQLite
	// database file — the export for when the destination is not this app.
	OnExportSQLite  func()
	OnRecoverSQLite func()
	OnImportSQLite  func()
	OnBackupAll     func() // C297: full multi-workspace backup, also in the palette
	OnRestoreAll    func() // the way back from such a backup
	OnImportJSON    func()
	OnLoadSample    func()
	OnResetSample   func() // one-step wipe + reseed (the demo reset)
	OnWipe          func()
	OnBackupCadence uic.Handler // UseEvent
	OnExportPack    func()      // AC16: generate + download the estate emergency pack
	// Advanced
	LangOptions   []uic.Node
	LangCount     int         // number of installed languages; the picker hides at <2
	OnLang        uic.Handler // UseEvent
	OnExportLangs func()
	OnImportLangs func()
	Bump          func()
}

// aiModelDisplayName returns a short human-readable label for the given OpenAI
// model ID. Falls back to the raw ID for any future models not yet listed.
func aiModelDisplayName(model string) string {
	switch model {
	case "", "gpt-6.2-sol":
		// Covers "" (unset) and the default selection.
		return "GPT-6.2 Sol"
	case "gpt-6.2-astra":
		return "GPT-6.2 Astra"
	case "gpt-6.1-terra":
		return "GPT-6.1 Terra"
	case "gpt-6-luna":
		return "GPT-6 Luna"
	case "gpt-5.4-mini":
		return "GPT-5.4 mini"
	case "gpt-5.5":
		return "GPT-5.5"
	case "o4-mini":
		return "o4-mini (reasoning)"
	default:
		// A dynamically-fetched model with no friendly label — show its raw id
		// rather than mislabelling it as the default.
		return model
	}
}

// modelIDList returns the model ids to show in the picker: the live list fetched
// from OpenAI when available, else the built-in defaults. The current selection is
// always included so a custom or older model stays visible even when it isn't in
// the fetched list.
func modelIDList(models []string, cur string) []string {
	ids := models
	if len(ids) == 0 {
		ids = append([]string(nil), ai.DefaultModelIDs...)
	}
	cur = strings.TrimSpace(cur)
	if cur != "" {
		for _, m := range ids {
			if m == cur {
				return ai.SortModelIDs(ids, cur)
			}
		}
		ids = append([]string{cur}, ids...)
	}
	return ai.SortModelIDs(ids, cur)
}

func filterModelIDs(models []string, query string) []string {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return models
	}
	filtered := make([]string, 0, len(models))
	for _, model := range models {
		if strings.Contains(strings.ToLower(model), query) {
			filtered = append(filtered, model)
		}
	}
	return filtered
}

func modelGroupLabel(model string) string {
	switch ai.GroupModelID(model) {
	case ai.ModelGroupReasoning:
		return uistate.T("settings.modelGroupReasoning")
	case ai.ModelGroupChat:
		return uistate.T("settings.modelGroupChat")
	default:
		return uistate.T("settings.modelGroupOther")
	}
}

// settingsPreferencesPane renders the Preferences tab using shared StatusHero,
// Pipeline, Card, .card-grid-2, SettingList, SettingRow, Segmented, and
// ActionButton primitives. Pure rendering helper — no hooks.
func settingsPreferencesPane(p settingsRightProps) uic.Node {
	weekLabel := uistate.T(prefsWeekStartKey(p.Pr.WeekStart))
	dateExample := prefsDateStyleExample(p.Pr.DateStyle)

	base := cmp.Or(p.Base, "USD")
	dec := p.Decimals
	if p.Base == "" && dec == 0 {
		dec = 2
	}
	if p.Units != nil {
		dec = p.Units.Decimals(base)
	}
	incomeVal := uistate.T("prefs1.pipelineIncomeAuto")
	incomeTone := ui.PipelineNeutral
	if amt := prefsIncomeMajorSummary(p.Pr.MonthlyIncomeMinor, dec); amt != "" {
		incomeVal = uistate.T("prefs1.pipelineIncomeFixed", amt)
		incomeTone = ui.PipelineAccent
	}
	anchorSub := uistate.T("prefs1.pipelineAnchorDefault")
	if a := strings.TrimSpace(p.Pr.PayCycleAnchor); a != "" {
		anchorSub = uistate.T("prefs1.pipelineAnchorSet", a)
		incomeTone = ui.PipelineAccent
	}

	benchVal := uistate.T("prefs1.pipelineBenchOff")
	benchTone := ui.PipelineNeutral
	if b := prefsBenchmarkSummary(p.Pr.IdleCashBenchmarkAPR); b != "" {
		benchVal = b
		benchTone = ui.PipelineAccent
	}
	learnThresh := uistate.LoadLearnThreshold()

	pipeline := ui.Pipeline(ui.PipelineProps{
		AriaLabel: uistate.T("prefs1.title"),
		TestID:    "prefs-summary-pipeline",
		Nodes: []ui.PipelineNode{
			{
				Label:  uistate.T("prefs1.pipelineCalendar"),
				Value:  uistate.T("prefs1.pipelineWeekVal", weekLabel),
				Detail: uistate.T("prefs1.pipelineDateSub", dateExample),
				Tone:   ui.PipelineAccent,
			},
			{
				Label:  uistate.T("prefs1.pipelinePay"),
				Value:  incomeVal,
				Detail: anchorSub,
				Tone:   incomeTone,
			},
			{
				Label:  uistate.T("prefs1.pipelineAssumptions"),
				Value:  benchVal,
				Detail: uistate.T("prefs1.pipelineLearnSub", learnThresh),
				Tone:   benchTone,
			},
		},
	})

	var heroAction uic.Node
	if p.OnAppearanceLink != nil {
		heroAction = ui.ActionButton(ui.ActionButtonProps{
			Label:   uistate.T("settings.appearanceLink"),
			Kind:    ui.ActionQuiet,
			Class:   "btn-sm",
			TestID:  "prefs-appearance-link",
			OnClick: p.OnAppearanceLink,
		})
	}

	calendarCard := ui.Card(ui.CardProps{
		TestID: "prefs-calendar-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("prefs1.calendarCardTitle")),
		),
		Body: ui.SettingList(
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.weekStart"),
				Description: uistate.T("prefs1.weekStartDesc"),
				Action: ui.Segmented(ui.SegmentedProps{
					Label: uistate.T("settings.weekStart"),
					Options: []ui.SegOption{
						{Value: string(prefs.WeekSunday), Label: uistate.T("settings.sunday")},
						{Value: string(prefs.WeekMonday), Label: uistate.T("settings.monday")},
						{Value: string(prefs.WeekSaturday), Label: uistate.T("settings.saturday")},
					},
					Selected: string(p.Pr.WeekStart),
					OnSelect: p.OnWeekStart,
				}),
			}),
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.dateFormat"),
				Description: uistate.T("prefs1.dateFormatDesc"),
				Action: Select(css.Class("set-input"), Attr("aria-label", uistate.T("settings.dateFormat")), Title(uistate.T("settings.dateFormat")), OnChange(p.OnDateStyle),
					Option(Value(string(prefs.DateISO)), SelectedIf(p.Pr.DateStyle == prefs.DateISO), uistate.T("settings.dateOptISO")),
					Option(Value(string(prefs.DateUS)), SelectedIf(p.Pr.DateStyle == prefs.DateUS), uistate.T("settings.dateOptUS")),
					Option(Value(string(prefs.DateEU)), SelectedIf(p.Pr.DateStyle == prefs.DateEU), uistate.T("settings.dateOptEU")),
					Option(Value(string(prefs.DateLong)), SelectedIf(p.Pr.DateStyle == prefs.DateLong), uistate.T("settings.dateOptLong")),
				),
			}),
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.payCycleAnchor"),
				Description: uistate.T("settings.payCycleAnchorHint"),
				Action: Input(css.Class("set-input prefs-date-input"), Type("date"), Attr("aria-label", uistate.T("settings.payCycleAnchor")),
					Value(p.Pr.PayCycleAnchor),
					OnChange(func(e uic.Event) {
						if p.OnPayCycleAnchor != nil {
							p.OnPayCycleAnchor(e.GetValue())
						}
					}),
				),
			}),
		),
	})

	planningCard := ui.Card(ui.CardProps{
		TestID: "prefs-planning-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("prefs1.planningCardTitle")),
		),
		Body: ui.SettingList(
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.monthlyIncome"),
				Description: uistate.T("settings.monthlyIncomeHint"),
				Action: Div(css.Class("prefs-compact-input"),
					uic.CreateElement(monthlyIncomeInput, monthlyIncomeInputProps{
						ValueMinor: p.Pr.MonthlyIncomeMinor,
						Base:       base,
						Symbol:     p.Symbol,
						Decimals:   dec,
						OnChange:   p.OnMonthlyIncome,
					}),
				),
			}),
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.idleCashBenchmarkLabel"),
				Description: uistate.T("settings.idleCashBenchmarkHint"),
				Action: Div(css.Class("prefs-compact-input"),
					Input(css.Class("set-input"), Type("number"), Attr("min", "0"), Attr("step", "0.1"),
						Attr("data-testid", "idle-cash-benchmark"), Attr("aria-label", uistate.T("settings.idleCashBenchmarkLabel")),
						OnInput(p.OnIdleCashBenchmarkAPR), ui.FieldValue(idleCashBenchmarkDisplay(p.Pr.IdleCashBenchmarkAPR))),
					Span(css.Class(tw.FontXS, tw.TextDim), uistate.T("prefs1.percentUnit")),
				),
			}),
		),
	})

	transactionsCard := ui.Card(ui.CardProps{
		TestID: "prefs-transactions-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("prefs1.transactionsCardTitle")),
		),
		Body: ui.SettingList(
			uic.CreateElement(learnThresholdRow),
		),
	})

	return Div(css.Class("prefs-tab", tw.Flex, tw.FlexCol, tw.Gap4),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			H2(css.Class(tw.FontXL, tw.FontSemibold), uistate.T("prefs1.title")),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("prefs1.subtitle")),
		),
		ui.StatusHero(ui.StatusHeroProps{
			Tone:     ui.StatusHeroAccent,
			Title:    uistate.T("prefs1.heroTitle", weekLabel, dateExample),
			Subtitle: uistate.T("prefs1.heroSubtitle"),
			Action:   heroAction,
			Footer:   pipeline,
			TestID:   "prefs-status-card",
		}),
		Div(css.Class("card-grid-2"),
			calendarCard,
			planningCard,
		),
		transactionsCard,
	)
}

// idleCashBenchmarkDisplay renders the idle-cash benchmark APR for the number input,
// blank when unset (0) so the field shows its placeholder rather than a bare "0".
func idleCashBenchmarkDisplay(apr float64) string {
	if apr <= 0 {
		return ""
	}
	return strconv.FormatFloat(apr, 'f', -1, 64)
}

// settingsAIPane renders the AI tab using the shared StatusHero, Pipeline, Card,
// .card-grid-2, Callout, ToggleRow, Pill, and TextInput primitives — matching
// the Cloud, Data, and Advanced tabs. Pure rendering helper — no hooks.
func settingsAIPane(p settingsRightProps) uic.Node {
	serverAvailable := uistate.BackendConnectionActive(p.Pr)
	mode := deriveAIMode(p.Pr.AIDisabled, p.Pr.AIProxyDisabled, serverAvailable)
	aiOff := mode == aiModeOff
	serverAI := mode == aiModeServer
	hasKey := strings.TrimSpace(p.AiKey) != ""
	localEP := mode == aiModeOn && aiprovider.IsLocalEndpoint(p.BaseURL)
	routeText := func(serverKey, directKey string, args ...any) string {
		if serverAI {
			return uistate.T(serverKey, args...)
		}
		return uistate.T(directKey, args...)
	}

	heroTone, heroTitleKey, heroSubKey, routePillKey := aiHeroState(mode, hasKey, localEP)
	routePillTone := ui.PillNeutral
	if heroTone == ui.StatusHeroPositive {
		routePillTone = ui.PillPositive
	}

	// Build the 3-node live request pipeline (Route ⇄ Credentials ⇄ Destination).
	routeNodeVal := uistate.T("ai1.pipelineBrowser")
	routeNodeSub := uistate.T("ai1.pipelineDirectSub")
	routeNodeTone := ui.PipelineNeutral
	switch {
	case aiOff:
		routeNodeVal = uistate.T("ai1.pipelinePaused")
		routeNodeSub = uistate.T("ai1.pipelineDisabledSub")
	case serverAI:
		routeNodeVal = uistate.T("ai1.pipelineServerRoute")
		routeNodeSub = uistate.T("ai1.pipelineServerSub")
		routeNodeTone = ui.PipelinePositive
	case hasKey || localEP:
		routeNodeTone = ui.PipelinePositive
	}

	authVal := uistate.T("ai1.pipelineKeyMissing")
	authSub := uistate.T("ai1.pipelineKeyMissingSub")
	authTone := ui.PipelineNeutral
	switch {
	case aiOff:
		authVal = uistate.T("ai1.pipelinePaused")
		authSub = uistate.T("ai1.pipelineDisabledSub")
	case serverAI:
		authVal = uistate.T("ai1.pipelineKeyServer")
		authSub = uistate.T("ai1.pipelineServerKeySub")
		authTone = ui.PipelinePositive
	case localEP:
		authVal = uistate.T("ai1.pipelineKeyLocal")
		authSub = uistate.T("ai1.pipelineLocalSub")
		authTone = ui.PipelinePositive
	case hasKey:
		authVal = uistate.T("ai1.pipelineKeySet")
		if p.Pr.RememberAIKey {
			authSub = uistate.T("ai1.pipelineKeySavedSub")
		} else {
			authSub = uistate.T("ai1.pipelineKeySessionSub")
		}
		authTone = ui.PipelinePositive
	}

	destVal := uistate.T("ai1.pipelineOpenAI")
	destSub := uistate.T("ai1.pipelineOpenAISub")
	destTone := ui.PipelineNeutral
	switch {
	case aiOff:
		destVal = uistate.T("ai1.pipelineNoRequests")
		destSub = uistate.T("ai1.pipelineDisabledSub")
	case serverAI:
		destVal = backendHost(p.Pr.ServerURL)
		destSub = uistate.T("ai1.pipelineServerSub")
		destTone = ui.PipelinePositive
	case strings.TrimSpace(p.BaseURL) != "":
		destVal = backendHost(p.BaseURL)
		if localEP {
			destSub = uistate.T("ai1.pipelineLocalSub")
		} else {
			destSub = uistate.T("ai1.pipelineCustomSub")
		}
		destTone = ui.PipelinePositive
	case hasKey:
		destTone = ui.PipelinePositive
	}

	pipeline := ui.Pipeline(ui.PipelineProps{
		AriaLabel: uistate.T("ai1.title"),
		TestID:    "ai-request-pipeline",
		Nodes: []ui.PipelineNode{
			{Label: uistate.T("ai1.pipelineRoute"), Value: routeNodeVal, Detail: routeNodeSub, Tone: routeNodeTone},
			{Label: uistate.T("ai1.pipelineAuth"), Value: authVal, Detail: authSub, Tone: authTone},
			{Label: uistate.T("ai1.pipelineDestination"), Value: destVal, Detail: destSub, Tone: destTone},
		},
	})

	connectionCard := ui.Card(ui.CardProps{
		TestID: "ai-connection-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), routeText("settings.aiServerTitle", "settings.aiTitle")),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			IfElse(serverAI,
				Fragment(
					P(css.Class(tw.FontMD, tw.TextDim), uistate.T("settings.aiServerExplainer")),
					ui.Callout(ui.CalloutProps{
						Tone: ui.CalloutInfo,
						Body: Span(uistate.T("settings.aiServerDestination", backendHost(p.Pr.ServerURL))),
					}),
					uic.CreateElement(serverAIKeySettings, serverAIKeyProps{OnKeyChanged: p.OnRefreshModels}),
				),
				Fragment(
					ui.TextInput(ui.TextFieldProps{Class: "set-input", Value: p.AiKey, OnInput: p.OnKey,
						AriaLabel: uistate.T("settings.aiKeyPlaceholder"), Placeholder: uistate.T("settings.aiKeyPlaceholder"),
						Extra: []any{Type("password"), Attr("data-testid", "settings-ai-device-key")}}),
					If(!hasKey, ui.Callout(ui.CalloutProps{Tone: ui.CalloutInfo, Body: Span(uistate.T("settings.aiNoKey"))})),
					Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
						ui.ToggleRow(ui.ToggleRowProps{Label: uistate.T("settings.rememberKey"), On: p.Pr.RememberAIKey, OnChange: p.OnRememberKey}),
						P(css.Class(tw.FontXS, tw.TextDim), uistate.T("settings.rememberKeyNote")),
					),
					// AG18: point the app at any OpenAI-compatible endpoint (a local model or a
					// proxy) — the honest "no key leaves the house" path. Blank = OpenAI direct.
					Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap2),
						Div(css.Class(tw.FontMD, tw.FontSemibold), uistate.T("settings.aiBaseUrlTitle")),
						ui.TextInput(ui.TextFieldProps{Class: "set-input", Value: p.BaseURL, OnInput: p.OnBaseURL,
							AriaLabel: uistate.T("settings.aiBaseUrlTitle"), Placeholder: uistate.T("settings.aiBaseUrlPlaceholder"),
							Extra: []any{Attr("spellcheck", "false"), Attr("data-testid", "settings-ai-base-url")}}),
						P(css.Class(tw.FontXS, tw.TextDim), uistate.T("settings.aiBaseUrlHint")),
						If(hasKey && p.KeyWaits, ui.Callout(ui.CalloutProps{Tone: ui.CalloutInfo, Body: Fragment(
							Span(uistate.T("settings.aiKeyWaits")),
							ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.aiKeyConfirm"), OnClick: p.OnConfirmKey, TestID: "settings-ai-confirm-key"}),
						)})),
						If(localEP, ui.Callout(ui.CalloutProps{Tone: ui.CalloutOK, Body: Span(uistate.T("settings.aiBaseUrlLocal"))})),
					),
					ui.Callout(ui.CalloutProps{
						Tone: ui.CalloutInfo,
						Body: Fragment(
							P(css.Class(tw.FontXS, tw.TextDim), uistate.T("settings.aiKeyTrust")),
							P(css.Class(tw.FontXS, tw.TextDim), uistate.T("settings.aiKeyExplainer")),
						),
					}),
				),
			),
		),
	})

	allModels := modelIDList(p.Models, p.CurModel)
	activeModelID := strings.TrimSpace(p.CurModel)
	if activeModelID == "" {
		activeModelID = ai.DefaultModelID
	}
	pickerOpts := make([]ui.PickerOption, 0, len(allModels))
	for _, m := range allModels {
		display := aiModelDisplayName(m)
		secondary := modelGroupLabel(m)
		if display != m {
			secondary = m + " · " + secondary
		}
		if p.ModelsLoaded && !containsModelID(p.Models, m) {
			secondary += " (" + uistate.T("settings.aiModelNotLatest") + ")"
		}
		pickerOpts = append(pickerOpts, ui.PickerOption{
			Value:     m,
			Label:     display,
			Secondary: secondary,
		})
	}
	selectedModelLabel := modelGroupLabel(activeModelID) + " · " + aiModelDisplayName(activeModelID)
	if p.ModelsLoaded && !containsModelID(p.Models, activeModelID) {
		selectedModelLabel += " (" + uistate.T("settings.aiModelNotLatest") + ")"
	}
	commitModel := p.OnModelSelect
	var modelCountPill uic.Node
	if len(p.Models) > 0 {
		modelCountPill = ui.Pill(ui.PillProps{Label: uistate.T("ai1.modelsCountPill", len(p.Models)), Tone: ui.PillNeutral})
	}
	modelCalloutTone := ui.CalloutInfo
	if strings.TrimSpace(p.ModelsErr) != "" {
		modelCalloutTone = ui.CalloutWarn
	}
	reloadLabel := uistate.T("settings.aiModelReload")
	if p.ModelsLoading {
		reloadLabel = uistate.T("settings.aiModelLoading")
	}
	modelCard := ui.Card(ui.CardProps{
		TestID: "ai-model-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("ai1.modelCardTitle")),
			modelCountPill,
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			// Themed searchable Picker backed by live OpenAI /v1/models (or server proxy).
			// Typing an unlisted model ID offers a one-click custom selection via OnCreate.
			Div(css.Class("set-model-row", tw.Flex, tw.ItemsCenter, tw.Gap2),
				ui.Picker(ui.PickerProps{
					ID:            "settings-ai-model-picker",
					TestID:        "settings-ai-model",
					Label:         uistate.T("settings.aiModel"),
					Placeholder:   uistate.T("settings.aiModelSearch"),
					SelectedLabel: selectedModelLabel,
					Options:       pickerOpts,
					Searchable:    true,
					OnCommit:      commitModel,
					OnCreate:      commitModel,
				}),
				ui.ActionButton(ui.ActionButtonProps{
					Label:     reloadLabel,
					Kind:      ui.ActionQuiet,
					Class:     "btn-sm",
					TestID:    "settings-ai-model-reload",
					AriaLabel: uistate.T("settings.aiModelReload"),
					Title:     uistate.T("settings.aiModelReload"),
					Disabled:  p.ModelsLoading,
					OnClick:   p.OnRefreshModels,
				}),
			),
			P(css.Class(tw.FontXS, tw.TextDim), uistate.T("settings.aiModelKindsHint")),
			ui.Callout(ui.CalloutProps{
				Tone: modelCalloutTone,
				Body: Fragment(
					P(css.Class(tw.FontXS, tw.TextDim), routeText("settings.aiServerModelNote", "settings.aiModelNote", aiModelDisplayName(p.CurModel))),
					If(len(p.Models) > 0, P(css.Class(tw.FontXS, tw.TextDim), routeText("settings.aiServerModelLive", "settings.aiModelLive", len(p.Models)))),
					If(strings.TrimSpace(p.ModelsErr) != "", P(css.Class(tw.FontXS, tw.TextDim), routeText("settings.aiServerModelLoadFailed", "settings.aiModelLoadFailed"))),
				),
			}),
		),
	})

	wsPill := ui.Pill(ui.PillProps{Label: uistate.T("ai1.webSearchOff"), Tone: ui.PillNeutral})
	if p.WsAllowed {
		wsPill = ui.Pill(ui.PillProps{Label: uistate.T("ai1.webSearchActive"), Tone: ui.PillPositive})
	}
	webSearchCard := ui.Card(ui.CardProps{
		TestID: "ai-websearch-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("settings.webSearchTitle")),
			wsPill,
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("ai1.webSearchSub")),
			Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
				ui.ToggleRow(ui.ToggleRowProps{Label: uistate.T("ai1.webSearchEnable"), On: p.WsAllowed, OnChange: p.OnWsAllowed}),
				P(css.Class(tw.FontXS, tw.TextDim), uistate.T("ai1.webSearchEnableNote")),
			),
			ui.TextInput(ui.TextFieldProps{Class: "set-input", Value: p.WsKey, OnInput: p.OnWsKey,
				AriaLabel: uistate.T("settings.webSearchKeyPlaceholder"), Placeholder: uistate.T("settings.webSearchKeyPlaceholder"),
				Extra: []any{Type("password")}}),
			P(css.Class(tw.FontXS, tw.TextDim), uistate.T("settings.webSearchHint")),
		),
	})

	modeHint := uistate.T("ai1.modeOnHint")
	switch mode {
	case aiModeOff:
		modeHint = uistate.T("ai1.modeOffHint")
	case aiModeServer:
		modeHint = uistate.T("ai1.modeServerHint")
	}
	serverTitle := ""
	if !serverAvailable {
		serverTitle = uistate.T("ai1.modeServerNeedsCloud")
	}
	modeCard := ui.Card(ui.CardProps{
		TestID: "ai-mode-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("ai1.modeCardTitle")),
		),
		Body: ui.SettingList(
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("ai1.modeRowTitle"),
				Description: modeHint,
				Meta:        If(!serverAvailable, Span(uistate.T("ai1.modeServerNeedsCloud"))),
				Action: ui.Segmented(ui.SegmentedProps{
					Label:    uistate.T("ai1.modeAria"),
					Selected: mode,
					OnSelect: p.OnAIMode,
					Options: []ui.SegOption{
						{Value: aiModeOff, Label: uistate.T("ai1.modeOff"), TestID: "settings-ai-mode-off"},
						{Value: aiModeOn, Label: uistate.T("ai1.modeOn"), TestID: "settings-ai-mode-on"},
						{Value: aiModeServer, Label: uistate.T("ai1.modeServer"), TestID: "settings-ai-mode-server", Disabled: !serverAvailable, Title: serverTitle},
					},
				}),
			}),
		),
	})

	return Div(css.Class("ai-tab", tw.Flex, tw.FlexCol, tw.Gap4),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			H2(css.Class(tw.FontXL, tw.FontSemibold), uistate.T("ai1.title")),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("ai1.subtitle")),
		),
		ui.StatusHero(ui.StatusHeroProps{
			Tone:     heroTone,
			Title:    uistate.T(heroTitleKey),
			Subtitle: uistate.T(heroSubKey),
			Pills:    []uic.Node{ui.Pill(ui.PillProps{Label: uistate.T(routePillKey), Tone: routePillTone})},
			Footer:   pipeline,
			TestID:   "ai-status-card",
		}),
		modeCard,
		IfElse(aiOff,
			ui.Callout(ui.CalloutProps{
				Tone:   ui.CalloutInfo,
				TestID: "ai-disabled-callout",
				Body:   Span(uistate.T("ai1.disabledCallout")),
			}),
			Fragment(
				Div(css.Class("card-grid-2"),
					connectionCard,
					modelCard,
				),
				Div(css.Class("card-grid-2"),
					// AG19: the assistant's transparent, editable memory.
					uic.CreateElement(agentMemoryForm),
					webSearchCard,
				),
			),
		),
	)
}

func containsModelID(models []string, id string) bool {
	for _, model := range models {
		if model == id {
			return true
		}
	}
	return false
}

// settingsCloudPane renders the Cloud tab. It is a thin wrapper around
// CloudConnectionPane (cloudtab.go) — a self-contained component like
// PasswordAuthCard/DeviceLinkCard, not a props-driven pane — since the old
// /sync page and this tab used to be two independently-drifted
// implementations of the same "connect a backend" feature (2026-07-24
// unification). Takes no props: every field here is the pane's own concern.
func settingsCloudPane() uic.Node {
	return uic.CreateElement(CloudConnectionPane)
}

type missingFilesCheckState struct {
	key     string
	reqID   uint64
	ready   bool
	missing []appstate.RecoveryMissingFile
}

// settingsDataPane mounts the Data tab as a self-contained component so its
// async file-availability hooks mount and unmount cleanly with the tab.
func settingsDataPane(p settingsRightProps) uic.Node {
	return uic.CreateElement(settingsDataPaneView, p)
}

// settingsDataPaneView renders the Data tab using the shared StatusHero,
// StatGrid, Card, SettingRow/SettingList, Callout, Pill, and ActionButton
// primitives — matching the structure and clarity of Settings → Cloud.
// Attachment availability checks run in a goroutine because IndexedDB reads
// must never block render or DOM event callbacks in WASM.
func settingsDataPaneView(p settingsRightProps) uic.Node {
	hasBackup := !loadLastBackup().IsZero()
	findingsCount := len(localIntegrityFindings())
	heroTone, heroTitleKey := dataHeroState(hasBackup, findingsCount)

	backupPillTone := ui.PillAttention
	if hasBackup {
		backupPillTone = ui.PillPositive
	}
	healthPill := ui.Pill(ui.PillProps{Label: uistate.T("data1.healthAllClearPill"), Tone: ui.PillPositive})
	if findingsCount > 0 {
		healthPill = ui.Pill(ui.PillProps{Label: uistate.T("data1.healthFindingsPill", findingsCount), Tone: ui.PillAttention})
	}

	a := appstate.Default
	checkKey := ""
	if a != nil {
		checkKey = fmt.Sprintf("%p:%s:%d", a, activeWorkspaceID(), a.Rev())
	}
	missingState := uic.UseState(missingFilesCheckState{})
	reqSeqRef := uic.UseRef((*atomic.Uint64)(nil))
	if reqSeqRef.Get() == nil {
		reqSeqRef.Set(&atomic.Uint64{})
	}
	uic.UseEffect(func() func() {
		if a == nil || checkKey == "" {
			return nil
		}
		seq := reqSeqRef.Get()
		reqID := seq.Add(1)
		cancelled := false
		targetApp, targetKey := a, checkKey
		var queue uistate.RenderQueue
		go func() {
			files := targetApp.UnavailableArtifacts()
			if cancelled || seq.Load() != reqID {
				return
			}
			queue.Post(func() {
				if cancelled || seq.Load() != reqID {
					return
				}
				missingState.Set(missingFilesCheckState{
					key:     targetKey,
					reqID:   reqID,
					ready:   true,
					missing: files,
				})
			})
		}()
		return func() {
			cancelled = true
			seq.Add(1)
			queue.Close()
		}
	}, checkKey)

	var stats uic.Node
	var missingNotice uic.Node
	var missingPill uic.Node
	if a != nil {
		stats = ui.StatGrid([]ui.Stat{
			{Label: uistate.T("cloud1.statAccounts"), Value: strconv.Itoa(len(a.Accounts()))},
			{Label: uistate.T("cloud1.statTransactions"), Value: strconv.Itoa(len(a.Transactions()))},
			{Label: uistate.T("cloud1.statBudgets"), Value: strconv.Itoa(len(a.Budgets()))},
			{Label: uistate.T("cloud1.statFiles"), Value: strconv.Itoa(len(a.Artifacts()))},
		})
		st := missingState.Get()
		if !st.ready || st.key != checkKey {
			missingPill = ui.Pill(ui.PillProps{
				Label:  uistate.T("data1.missingFilesChecking"),
				Tone:   ui.PillNeutral,
				TestID: "data-missing-files-checking",
			})
		} else if len(st.missing) > 0 {
			missingFiles := st.missing
			pillKey := "data1.missingFilesMany"
			pillArgs := []any{len(missingFiles)}
			if len(missingFiles) == 1 {
				pillKey = "data1.missingFilesOne"
				pillArgs = nil
			}
			missingPill = ui.Pill(ui.PillProps{Label: uistate.T(pillKey, pillArgs...), Tone: ui.PillAttention, TestID: "data-missing-files-pill"})
			names := make([]string, 0, len(missingFiles))
			for _, m := range missingFiles {
				name := m.Name
				if name == "" {
					name = m.ID
				}
				names = append(names, name)
			}
			missingNotice = ui.Callout(ui.CalloutProps{
				Tone:   ui.CalloutWarn,
				Title:  uistate.T("data1.missingFilesTitle"),
				Body:   P(uistate.T("data1.missingFilesDesc", strings.Join(names, ", "))),
				TestID: "data-missing-attachments",
			})
		}
	}

	exportImportCard := ui.Card(ui.CardProps{
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("data1.exportImportTitle")),
		),
		Body: ui.SettingList(
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("data1.jsonTitle"),
				Description: uistate.T("data1.jsonDesc"),
				Action: Fragment(
					ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.exportJSON"), TestID: "settings-export", OnClick: p.OnExportJSON}),
					ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.importDataset"), OnClick: p.OnImportJSON}),
				),
			}),
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("data1.sqliteTitle"),
				Description: uistate.T("data1.sqliteDesc"),
				Action: Fragment(
					ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.exportSQLite"), OnClick: p.OnExportSQLite}),
					ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.recoverSQLite"), OnClick: p.OnRecoverSQLite}),
					ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.importSQLite"), OnClick: p.OnImportSQLite}),
				),
			}),
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("data1.csvTitle"),
				Description: uistate.T("data1.csvDesc"),
				Action:      ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.exportCSV"), OnClick: p.OnExportCSV}),
			}),
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("replace.restoreTitle"),
				Description: uistate.T("replace.restoreDesc"),
				Action:      ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("replace.restoreBtn"), OnClick: p.OnRestoreAll}),
			}),
		),
	})

	remindersAndEmergencyCard := ui.Card(ui.CardProps{
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("data1.backupsAndEstateTitle")),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			ui.SettingList(
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("settings.backupCadence"),
					Description: uistate.T("settings.backupCadenceHint"),
					Action: Select(css.Class("set-input"), Attr("aria-label", uistate.T("settings.backupCadence")), Title(uistate.T("settings.backupCadence")), OnChange(p.OnBackupCadence),
						Option(Value("monthly"), SelectedIf(loadBackupCadence() == backup.Monthly), uistate.T("settings.cadenceMonthly")),
						Option(Value("weekly"), SelectedIf(loadBackupCadence() == backup.Weekly), uistate.T("settings.cadenceWeekly")),
						Option(Value("off"), SelectedIf(loadBackupCadence() == backup.Off), uistate.T("settings.cadenceOff")),
					),
				}),
				uic.CreateElement(settingsDeviceOfflineRow, struct{}{}),
			),
			// AC16: the estate emergency pack — a plain-language document, generated on
			// this device, for a spouse or executor who needs to step in. Framed with care
			// and an explicit no-passwords guarantee before the action, and confirmed
			// (p.OnExportPack) before anything is generated.
			ui.Callout(ui.CalloutProps{
				Tone:  ui.CalloutInfo,
				Title: uistate.T("settings.emergencyPackTitle"),
				Body:  Span(uistate.T("settings.emergencyPackHint")),
				Action: ui.ActionButton(ui.ActionButtonProps{
					Label:   uistate.T("settings.emergencyPackBtn"),
					Kind:    ui.ActionQuiet,
					Class:   "btn-sm",
					TestID:  "export-emergency-pack",
					OnClick: p.OnExportPack,
				}),
			}),
		),
	})

	dangerCard := ui.Card(ui.CardProps{
		ClassParts: []any{"card-danger"},
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold, tw.TextDanger), uistate.T("data1.dangerTitle")),
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("data1.dangerHint")),
			ui.SettingList(
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("settings.loadSample"),
					Description: uistate.T("data1.loadSampleDesc"),
					Action:      ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.loadSample"), OnClick: p.OnLoadSample}),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("settings.resetSample"),
					Description: uistate.T("data1.resetSampleDesc"),
					Action:      ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.resetSample"), OnClick: p.OnResetSample}),
				}),
				ui.SettingRow(ui.SettingRowProps{
					Title:       uistate.T("settings.wipe"),
					Description: uistate.T("data1.wipeDesc"),
					Danger:      true,
					Action:      ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.wipe"), Kind: ui.ActionDanger, OnClick: p.OnWipe}),
				}),
			),
		),
	})

	return Div(css.Class("data-tab", tw.Flex, tw.FlexCol, tw.Gap4),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			H2(css.Class(tw.FontXL, tw.FontSemibold), uistate.T("data1.title")),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("data1.subtitle")),
		),
		ui.StatusHero(ui.StatusHeroProps{
			Tone:     heroTone,
			Title:    uistate.T(heroTitleKey),
			Subtitle: uistate.T("settings.dataExportHint"),
			Pills: []uic.Node{
				ui.Pill(ui.PillProps{Label: lastBackupSummary(), Tone: backupPillTone, TestID: "last-backup"}),
				healthPill,
				missingPill,
			},
			Action: ui.ActionButton(ui.ActionButtonProps{
				Label:   uistate.T("settings.backupAll"),
				Kind:    ui.ActionPrimary,
				OnClick: p.OnBackupAll,
			}),
			Footer: stats,
			TestID: "data-status-card",
		}),
		missingNotice,
		Div(css.Class("card-grid-2"),
			exportImportCard,
			remindersAndEmergencyCard,
		),
		Div(css.Class("card-grid-2"),
			dataHealthSection(),
			checkpointsSection(),
		),
		syncConflictArchivesSection(),
		workspacesSection(p.Bump),
		dangerCard,
	)
}

// settingsAdvancedPane renders the Advanced tab using the shared StatusHero,
// Card, .card-grid-2, SettingList/SettingRow, Pill, and ActionButton primitives,
// matching the Cloud and Data tabs. Pure rendering helper — no hooks.
func settingsAdvancedPane(p settingsRightProps, debugLog, about uic.Node) uic.Node {
	langCountLabel := uistate.T("adv1.languageOne")
	if p.LangCount > 1 {
		langCountLabel = uistate.T("adv1.languagesCount", p.LangCount)
	}
	var langControl uic.Node
	langDesc := ""
	if p.LangCount > 1 {
		langControl = Select(css.Class("set-input"), Attr("aria-label", uistate.T("settings.language")), Title(uistate.T("settings.language")), OnChange(p.OnLang), p.LangOptions)
	} else {
		langDesc = uistate.T("settings.languageSingleHint")
		langControl = ui.Pill(ui.PillProps{Label: uistate.T("adv1.languageEnglish"), Tone: ui.PillNeutral})
	}
	languagesCard := ui.Card(ui.CardProps{
		TestID: "advanced-languages-card",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("settings.languages")),
			ui.Pill(ui.PillProps{Label: langCountLabel, Tone: ui.PillNeutral}),
		),
		Body: ui.SettingList(
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("settings.language"),
				Description: langDesc,
				Action:      langControl,
			}),
			ui.SettingRow(ui.SettingRowProps{
				Title:       uistate.T("adv1.langBundleTitle"),
				Description: uistate.T("adv1.langBundleDesc"),
				Action: Fragment(
					ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.exportLangs"), OnClick: p.OnExportLangs}),
					ui.ActionButton(ui.ActionButtonProps{Label: uistate.T("settings.importLangs"), OnClick: p.OnImportLangs}),
				),
			}),
		),
	})

	return Div(css.Class("advanced-tab", tw.Flex, tw.FlexCol, tw.Gap4),
		Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			H2(css.Class(tw.FontXL, tw.FontSemibold), uistate.T("adv1.title")),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("adv1.subtitle")),
		),
		appLockHero(p.Bump, p.LangCount),
		Div(css.Class("card-grid-2"),
			appLockSection(p.Bump),
			languagesCard,
		),
		debugLog,
		about,
		appLockDangerCard(p.Bump),
	)
}

// monthlyIncomeInputProps configures the monthly-income text field. ValueMinor
// is the persisted value in minor units of Base (0 = unset); OnChange validates
// and persists the raw string when the user leaves the field, returning an error
// message if refused.
type monthlyIncomeInputProps struct {
	ValueMinor int64
	Base       string
	Symbol     string
	Decimals   int
	OnChange   func(string) string
}

type incomeFieldErr struct {
	msg   string
	base  string
	minor int64
}

// monthlyIncomeInput is the "Monthly income" entry field (C22). It is its own
// component so its hooks sit at a stable position — not inside a loop.
// The field formats exact minor units using the household's base currency
// decimals (e.g. "300000" for JPY, "5000.00" for USD, "1250.500" for KWD) and
// commits only when the user leaves the field.
func monthlyIncomeInput(props monthlyIncomeInputProps) uic.Node {
	base := cmp.Or(props.Base, "USD")
	dec := props.Decimals
	if props.Base == "" && dec == 0 {
		dec = 2
	}
	displayVal := ""
	if props.ValueMinor > 0 {
		displayVal = prefsMinorPlain(props.ValueMinor, dec)
	}
	errState := uic.UseState(incomeFieldErr{})
	curErr := errState.Get()
	shownErr := ""
	if curErr.msg != "" && curErr.base == base && curErr.minor == props.ValueMinor {
		shownErr = curErr.msg
	}
	on := uic.UseEvent(func(v string) {
		if props.OnChange == nil {
			return
		}
		if errMsg := props.OnChange(v); errMsg != "" {
			errState.Set(incomeFieldErr{msg: errMsg, base: base, minor: props.ValueMinor})
			return
		}
		errState.Set(incomeFieldErr{})
	})
	var symNode uic.Node = Fragment()
	if props.Symbol != "" {
		symNode = Span(css.Class(tw.FontXS, tw.TextDim), props.Symbol)
	}
	return Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
		Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap1),
			symNode,
			Input(
				css.Class("set-input"),
				Type("text"),
				Attr("inputmode", "decimal"),
				Attr("data-testid", "monthly-income-input"),
				Attr("aria-label", uistate.T("settings.monthlyIncome")),
				Attr("placeholder", prefsZeroPlaceholder(dec)),
				OnChange(on), ui.FieldValue(displayVal)),
		),
		If(shownErr != "", P(css.Class("form-err", tw.FontXS),
			Attr("data-testid", "monthly-income-error"),
			Attr("role", "alert"), shownErr)),
	)
}

// lastBackupKey holds the timestamp (RFC3339) of the user's most recent JSON
// export, so the backup reminder knows how long it's been (B28).
const lastBackupKey = "cashflux:lastBackupAt"

// backupCadenceKey holds the user's chosen backup-reminder cadence (B28); unset
// defaults to the gentle monthly cadence.
const backupCadenceKey = "cashflux:backupCadence"

// loadBackupCadence reads the chosen reminder cadence, defaulting to the gentle
// monthly cadence when unset (an explicit "off" disables reminders).
func loadBackupCadence() backup.Cadence {
	raw := uistate.SettingKVGet(backupCadenceKey)
	if raw == "" {
		return backup.DefaultCadence
	}
	return backup.ParseCadence(raw)
}

// saveBackupCadence persists the chosen reminder cadence (Settings → Data).
func saveBackupCadence(c backup.Cadence) {
	uistate.SettingKVSet(backupCadenceKey, string(c))
}

// recordBackupNow stamps the current time as the last backup — called after a
// successful data export.
func recordBackupNow() {
	uistate.SettingKVSet(lastBackupKey, time.Now().Format(time.RFC3339))
}

// loadLastBackup reads the last-backup timestamp, or the zero time when never set
// or unparseable (which reads as "never backed up").
func loadLastBackup() time.Time {
	raw := uistate.SettingKVGet(lastBackupKey)
	if raw == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return t
}

// lastBackupSummary is the plain-English "Last backed up <date>" line for the
// Settings → Data section (C299), or a never-backed-up nudge. Formats with the
// user's preferred date format (the non-hook formatter, safe anywhere).
func lastBackupSummary() string {
	t := loadLastBackup()
	if t.IsZero() {
		return uistate.T("settings.lastBackupNever")
	}
	return uistate.T("settings.lastBackup", uistate.LoadPrefs().FormatDate(t))
}
