// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	goalsvc "github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	kernelgoals "github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/roundups"
	"github.com/monstercameron/CashFlux/internal/savings"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// roundups_card.go is the UI shell for the virtual round-up ritual (TX11): the
// quiet cadence-boundary card on /goals, the "Round-ups" config flip modal from
// the goals toolbar, and the running-jar figure on the target goal's row. The
// kernel says what came together and sets it aside; this file only renders.

// roundUpsNow returns what came together by rounding up. ok is false when nothing did or it cannot
// be read.
func roundUpsNow() (waiting money.Money, ok bool) {
	host, err := uistate.Kernel()
	if err != nil {
		return money.Money{}, false
	}
	now, err := host.Goals.RoundUps(context.Background())
	return now.Amount.Amount, err == nil && now.Amount.Amount.IsPositive()
}

// roundUpGoalName looks up the target goal's name, falling back to a generic label.
func roundUpGoalName(app *appstate.App, id string) string {
	for _, g := range app.Goals() {
		if g.ID == id {
			return g.Name
		}
	}
	return uistate.T("roundups.fallbackGoal")
}

// cadencePhrase renders "this week" / "this month".
func cadencePhrase(cadence string) string {
	if cadence == uistate.RoundUpCadenceMonthly {
		return uistate.T("roundups.thisMonth")
	}
	return uistate.T("roundups.thisWeek")
}

// goalsRoundUpCard renders the dismissible round-up sweep card, or Fragment()
// when the ritual is off, no goal is set, nothing accrued, or this cadence period
// was already handled. One sentence, one primary action, one dismiss — never
// naggy. Its own component so the dismissal hook stays at a stable position.
func goalsRoundUpCard() ui.Node {
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	_ = uistate.UseDataRevision().Get()

	cfg := uistate.RoundUpConfigGet()
	now := time.Now()
	periodKey := savings.PeriodKey(now, cfg.EffectiveCadence())

	hidden := ui.UseState(false)
	planID := ui.UseState(kernel.NewID())
	onDismiss := ui.UseEvent(func() {
		uistate.MarkRoundUpPromptHandled(periodKey)
		uistate.RequestPersist()
		hidden.Set(true)
	})

	eligible := cfg.Enabled && cfg.TargetGoalID != "" &&
		uistate.RoundUpPromptHandledPeriod() != periodKey && !hidden.Get()

	var waiting money.Money
	var goalName, totalStr string
	if eligible {
		waiting, eligible = roundUpsNow()
		goalName, totalStr = roundUpGoalName(app, cfg.TargetGoalID), fmtMoney(waiting)
	}

	onApprove := ui.UseEvent(func() {
		if cfg.TargetGoalID == "" {
			uistate.PostNotice(uistate.T("roundups.needGoal"), true)
			return
		}
		host, err := uistate.Kernel()
		if err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
			return
		}
		receipt, err := host.Goals.SetAsideAll(context.Background(), kernelgoals.Plan{ID: planID.Get(), RoundUp: &waiting})
		if err != nil {
			uistate.PostNotice(uistate.KernelProblem(err), true)
			return
		}
		planID.Set(kernel.NewID())
		uistate.MarkRoundUpPromptHandled(periodKey)
		uistate.RequestPersist()
		uistate.PostKernelUndo(uistate.T("roundups.done", totalStr, goalName), receipt)
		hidden.Set(true)
	})

	// Gate: enabled, a goal chosen, spare change accrued, and not already handled
	// for this cadence period, and not locally hidden this render.
	if !eligible {
		return Fragment()
	}

	// EC-13: what the round-ups are actually worth to the goal they feed, at the
	// rate this household has really been accruing — not a theoretical one.
	accelerator := roundUpAcceleratorLine(app, cfg.TargetGoalID, now, waiting.Currency)

	return Div(
		css.Class("catchup-card"),
		Attr("role", "complementary"),
		Attr("data-testid", "roundups-card"),
		Attr("aria-label", uistate.T("roundups.cardTitle")),
		Div(css.Class("catchup-card-body", tw.Flex, tw.FlexCol),
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
				Span(css.Class("catchup-card-icon"), "🪙"),
				Div(css.Class("catchup-card-text"),
					Strong(uistate.T("roundups.cardTitle")),
					P(uistate.T("roundups.cardBody", totalStr, cadencePhrase(cfg.EffectiveCadence()), goalName)),
					// EC-13: what the round-ups are worth to the goal they feed, at
					// the rate this household has really been accruing.
					If(accelerator != "",
						P(css.Class("muted"), Attr("data-testid", "roundups-accelerator"), accelerator)),
				),
			),
			Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.Mt3),
				Button(css.Class("btn btn-primary btn-sm"), Type("button"),
					Attr("data-testid", "roundups-approve"), OnClick(onApprove),
					uistate.T("roundups.addAction", totalStr, goalName)),
				Button(css.Class("btn btn-ghost btn-sm"), Type("button"),
					Attr("data-testid", "roundups-dismiss"), OnClick(onDismiss),
					uistate.T("roundups.dismiss")),
			),
		),
	)
}

// goalRoundUpJar returns the running-jar caption ("$6.37 in round-ups") for the
// target goal's row and ok=true, or (Fragment(), false) when round-ups are off,
// this is not the target goal, or nothing has accrued. Callers render it only
// when ok so an empty row line is never emitted. Pure read; no hooks (safe inside
// a row).
func goalRoundUpJar(app *appstate.App, goalID string) (ui.Node, bool) {
	if app == nil {
		return Fragment(), false
	}
	cfg := uistate.RoundUpConfigGet()
	if !cfg.Enabled || cfg.TargetGoalID == "" || cfg.TargetGoalID != goalID {
		return Fragment(), false
	}
	waiting, ok := roundUpsNow()
	if !ok {
		return Fragment(), false
	}
	// EC-13: the jar says what has accrued; this says what it is WORTH — the
	// difference between a number and a reason to keep the habit.
	accelerator := roundUpAcceleratorLine(app, goalID, time.Now(), waiting.Currency)
	return Span(css.Class("budget-sub", tw.TextDim), Attr("data-testid", "goal-roundup-jar-"+goalID),
		uiw.Icon(icon.TrendingUp, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
		Span(uistate.T("roundups.jar", fmtMoney(waiting))),
		If(accelerator != "",
			Span(Attr("data-testid", "goal-roundup-accel-"+goalID), " "+accelerator))), true
}

// roundupConfigToolbarButton is the "Round-ups" btn-tool for the goals toolbar.
// It opens the config flip modal (rendered from the surface root). Its own
// component so its click hook stays at a stable position.
func roundupConfigToolbarButton() ui.Node {
	openAtom := uistate.UseRoundUpConfigOpen()
	onOpen := ui.UseEvent(Prevent(func() { openAtom.Set(true) }))
	return uiw.ToolButton(uiw.ToolButtonProps{
		Label: uistate.T("roundups.openConfig"), Icon: icon.TrendingUp,
		Title: uistate.T("roundups.openConfig"), TestID: "goals-roundup-config",
	}, OnClick(onOpen))
}

// goalsRoundUpConfigModal renders the "Round-ups" flip modal when its open atom
// is set, or Fragment() otherwise. Rendered as a sibling of the bento (not inside
// a tile) so no tile transform breaks its centering.
func goalsRoundUpConfigModal() ui.Node {
	openAtom := uistate.UseRoundUpConfigOpen()
	if !openAtom.Get() {
		return Fragment()
	}
	return uiw.FlipPanel(uiw.FlipPanelProps{
		Title:  uistate.T("roundups.configTitle"),
		Width:  "580px",
		Height: "660px",
		// NoFooter + FlushBody: the form splits into a scrolling field region (.modal-scroll)
		// and a pinned Cancel/Save bar (.modal-foot), so the account checklist scrolls inside
		// the body instead of being clipped by the panel edge (matches the sweep-config modal).
		NoFooter:  true,
		FlushBody: true,
		OnClose:   func() { openAtom.Set(false) },
		Back:      ui.CreateElement(roundupConfigForm, roundupConfigFormProps{OnDone: func() { openAtom.Set(false) }}),
	})
}

type roundupConfigFormProps struct {
	OnDone func()
}

// roundupConfigForm is the staged Save/Cancel config body: enable toggle, target
// goal, cadence, and participating accounts. Edits are held in local draft state
// and only committed on Save (staged, like the sweep config).
func roundupConfigForm(props roundupConfigFormProps) ui.Node {
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	_ = uistate.UseDataRevision().Get()
	cfg := uistate.RoundUpConfigGet()

	enabled := ui.UseState(cfg.Enabled)
	goalID := ui.UseState(cfg.TargetGoalID)
	cadence := ui.UseState(cfg.EffectiveCadence())
	seed := map[string]bool{}
	for _, id := range cfg.AccountIDs {
		seed[id] = true
	}
	selected := ui.UseState(seed)
	errMsg := ui.UseState("")

	allGoals := app.Goals()
	goals := make([]domain.Goal, 0, len(allGoals))
	eligibleGoal := make(map[string]bool, len(allGoals))
	for _, g := range allGoals {
		if goalsvc.AcceptsMoney(g) {
			goals = append(goals, g)
			eligibleGoal[g.ID] = true
		}
	}
	// QA CF-16: only accounts that PRODUCE everyday card/checking expenses can
	// meaningfully round up — a mortgage, the condo, or a 401(k) in this list
	// was noise (and previously-selected ineligible accounts stay listed so they
	// can be unchecked, never silently dropped).
	accounts := roundUpEligibleAccounts(app.Accounts(), cfg.ParticipatingSet())

	onSave := ui.UseEvent(func() {
		if enabled.Get() {
			if goalID.Get() == "" {
				errMsg.Set(uistate.T("roundups.needGoal"))
				return
			}
			if !eligibleGoal[goalID.Get()] {
				errMsg.Set(uistate.T("goalsFixes.invalidMoneyGoal"))
				return
			}
		}
		errMsg.Set("")
		ids := make([]string, 0, len(selected.Get()))
		for _, a := range accounts { // stable, store order
			if selected.Get()[a.ID] {
				ids = append(ids, a.ID)
			}
		}
		host, err := uistate.Kernel()
		if err != nil {
			errMsg.Set(uistate.KernelProblem(err))
			return
		}
		if _, err := host.Goals.SetRoundUps(context.Background(), kernelgoals.RoundUpRule{On: enabled.Get(), GoalID: goalID.Get(), AccountIDs: ids}); err != nil {
			errMsg.Set(uistate.KernelProblem(err))
			return
		}
		if next := uistate.RoundUpConfigGet(); next.EffectiveCadence() != cadence.Get() {
			next.Cadence = cadence.Get()
			uistate.SetRoundUpConfig(next)
		}
		uistate.RequestPersist()
		uistate.BumpDataRevision()
		if props.OnDone != nil {
			props.OnDone()
		}
	})
	onCancel := ui.UseEvent(func() {
		if props.OnDone != nil {
			props.OnDone()
		}
	})

	// Goal picker (shared uiw.SelectInput).
	var goalPicker ui.Node
	if len(goals) == 0 {
		goalPicker = P(css.Class("t-caption", tw.TextDim), uistate.T("roundups.configNoGoals"))
	} else {
		opts := make([]uiw.SelectOption, 0, len(goals)+1)
		opts = append(opts, uiw.SelectOption{Value: "", Label: uistate.T("roundups.configGoalNone")})
		for _, g := range goals {
			opts = append(opts, uiw.SelectOption{Value: g.ID, Label: g.Name})
		}
		goalPicker = uiw.SelectInput(uiw.SelectInputProps{
			Options:   opts,
			Selected:  goalID.Get(),
			SyncValue: true,
			TestID:    "roundups-config-goal",
			AriaLabel: uistate.T("roundups.configGoal"),
			OnChange:  func(v string) { goalID.Set(v) },
		})
	}

	cadencePicker := uiw.SelectInput(uiw.SelectInputProps{
		Options: []uiw.SelectOption{
			{Value: uistate.RoundUpCadenceWeekly, Label: uistate.T("roundups.cadenceWeekly")},
			{Value: uistate.RoundUpCadenceMonthly, Label: uistate.T("roundups.cadenceMonthly")},
		},
		Selected:  cadence.Get(),
		SyncValue: true,
		TestID:    "roundups-config-cadence",
		AriaLabel: uistate.T("roundups.configCadence"),
		OnChange:  func(v string) { cadence.Set(v) },
	})

	// Account participation rows — each its own component (no On* in a loop).
	var accountRows ui.Node
	if len(accounts) == 0 {
		accountRows = P(css.Class("t-caption", tw.TextDim), uistate.T("roundups.configNoAccounts"))
	} else {
		rows := make([]ui.Node, 0, len(accounts))
		for _, a := range accounts {
			aid := a.ID
			rows = append(rows, ui.CreateElement(sweepBudgetCheckRow, sweepBudgetRowProps{
				ID: "acct-" + aid, Name: a.Name, Checked: selected.Get()[aid],
				OnToggle: func() {
					nextSel := map[string]bool{}
					for k, v := range selected.Get() {
						nextSel[k] = v
					}
					nextSel[aid] = !nextSel[aid]
					selected.Set(nextSel)
				},
			}))
		}
		// Boxed, scrollable checklist — same container as the Sweep-leftovers modal's
		// "Budgets to sweep" list, so the two modals speak one checklist vocabulary.
		accountRows = Div(css.Class("sweep-budgets"), rows)
	}

	selectedCount := 0
	for _, a := range accounts {
		if selected.Get()[a.ID] {
			selectedCount++
		}
	}
	acctCountLabel := ""
	if len(accounts) > 0 {
		if selectedCount == 0 {
			acctCountLabel = uistate.T("goalsModal.roundupsAllCount", len(accounts))
		} else {
			acctCountLabel = uistate.T("goalsModal.roundupsSomeCount", selectedCount, len(accounts))
		}
	}
	enableCardCls := "ru-enable-card"
	statusTone := uiw.PillNeutral
	statusLabel := uistate.T("goalsModal.roundupsStatusOff")
	bodyDimCls := "ru-config-body is-paused"
	if enabled.Get() {
		enableCardCls += " is-on"
		if goalID.Get() == "" || !eligibleGoal[goalID.Get()] {
			statusTone = uiw.PillAttention
			statusLabel = uistate.T("goalsFixes.roundupsNeedsGoal")
		} else {
			statusTone = uiw.PillPositive
			statusLabel = uistate.T("goalsModal.roundupsStatusOn")
		}
		bodyDimCls = "ru-config-body"
	}

	var acctBadge ui.Node
	if acctCountLabel != "" {
		acctBadge = uiw.Pill(uiw.PillProps{Label: acctCountLabel, Tone: uiw.PillNeutral})
	}

	// FlushBody layout: a scrolling field region (.modal-scroll) + a pinned action bar
	// (.modal-foot) as SIBLINGS, so the long account checklist scrolls inside the body
	// and the Cancel/Save footer stays put instead of being clipped by the panel edge.
	return Div(css.Class("roundup-config-form", "gmodal-form", tw.Flex, tw.FlexCol),
		Div(css.Class("modal-scroll", "gmodal-scroll"),
			// Hero switch card using the shared uiw.Toggle + uiw.Pill primitives.
			Div(ClassStr(enableCardCls),
				Span(css.Class("ru-enable-icon"), Attr("aria-hidden", "true"),
					uiw.Icon(icon.TrendingUp, css.Class(tw.ShrinkO, tw.W4, tw.H4))),
				Div(css.Class("ru-enable-copy"),
					Div(css.Class("ru-enable-head"),
						Span(css.Class("ru-enable-title"), uistate.T("roundups.configEnable")),
						uiw.Pill(uiw.PillProps{Label: statusLabel, Tone: statusTone}),
					),
					P(css.Class("ru-enable-sub"), uistate.T("roundups.configIntro")),
				),
				uiw.Toggle(uiw.ToggleProps{
					On:       enabled.Get(),
					Label:    uistate.T("roundups.configEnable"),
					TestID:   "roundups-config-enable",
					OnChange: func(v bool) { enabled.Set(v) },
				}),
			),
			Div(ClassStr(bodyDimCls),
				Div(css.Class("ru-grid-2"),
					uiw.FormField(uistate.T("roundups.configGoal"), goalPicker),
					uiw.FormField(uistate.T("roundups.configCadence"), cadencePicker),
				),
				Div(css.Class("ru-accounts-card"),
					uiw.SectionHeader(uiw.SectionHeaderProps{
						HeadingLevel: 3,
						Title:        uistate.T("roundups.configAccounts"),
						Subtitle:     uistate.T("roundups.configAllAccounts"),
						Badge:        acctBadge,
						Class:        "gmodal-sec-head",
					}),
					accountRows,
				),
				If(errMsg.Get() != "", P(ClassStr("form-err"), Attr("role", "alert"), Attr("data-testid", "roundups-config-err"), errMsg.Get())),
			),
		),
		Div(css.Class("modal-foot", "gmodal-foot"),
			Button(css.Class("btn btn-ghost"), Type("button"),
				Attr("data-testid", "roundups-config-cancel"), OnClick(onCancel), uistate.T("roundups.cancel")),
			Button(css.Class("btn btn-primary"), Type("button"),
				Attr("data-testid", "roundups-config-save"), OnClick(onSave), uistate.T("roundups.save")),
		),
	)
}

// roundUpEligibleAccounts returns the accounts the Round-ups config offers:
// everyday spend-producing accounts (checking, debit, cash, credit cards) —
// property, investments, retirement, and loans can't produce the card/checking
// expenses round-ups accrue from (QA CF-16). Any account ALREADY participating
// stays listed regardless of type so it can be unchecked, never silently lost.
func roundUpEligibleAccounts(accounts []domain.Account, participating map[string]bool) []domain.Account {
	out := make([]domain.Account, 0, len(accounts))
	for _, a := range accounts {
		if participating[a.ID] {
			out = append(out, a)
			continue
		}
		if a.Archived {
			continue
		}
		switch a.Type {
		case domain.TypeChecking, domain.TypeDebit, domain.TypeCash, domain.TypeCreditCard:
			out = append(out, a)
		}
	}
	return out
}

// roundUpAcceleratorEstimateDays is the window the accrual rate is read over.
//
// Ninety days: long enough to be a rate somebody has actually sustained (see
// roundups.MinRateDays), short enough that a habit abandoned six months ago
// does not keep making promises.
const roundUpAcceleratorEstimateDays = 90

// roundUpAcceleratorLine says what the round-ups are worth to the goal they
// feed, or "" when there is nothing honest to say (EC-13).
//
// It rests on TWO figures the app actually has: the rate this household has
// really been accruing over the last quarter, and what the goal needs each month
// to hit its own target date. It does NOT invent a current contribution — no
// such field is recorded — so a goal without a target date gets no estimate
// rather than a projection built on a number nobody entered.
func roundUpAcceleratorLine(app *appstate.App, goalID string, now time.Time, base string) string {
	if goalID == "" {
		return ""
	}
	var goal domain.Goal
	for _, g := range app.Goals() {
		if g.ID == goalID {
			goal = g
			break
		}
	}
	if goal.ID == "" {
		return ""
	}
	needed, ok, err := goalsvc.MonthlyNeeded(goal, goalRates(app), now)
	if err != nil || !ok || needed.Amount <= 0 {
		return "" // no target date means no date to bring forward
	}
	remaining, err := goalsvc.CoveredRemaining(goal)
	if err != nil || remaining.Amount <= 0 {
		return ""
	}
	since := now.AddDate(0, 0, -roundUpAcceleratorEstimateDays)
	cfg := uistate.RoundUpConfigGet()
	acc := roundups.Accrue(app.Transactions(), cfg.ParticipatingSet(), app.TxnLinks(), since, now)
	rate, ok := acc.MonthlyRateCents(roundUpAcceleratorEstimateDays)
	if !ok {
		return "" // not a rate anybody has sustained yet
	}
	months, ok := roundups.MonthsSooner(remaining.Amount, needed.Amount, rate)
	if !ok {
		return ""
	}
	return uistate.T("roundups.accelerator",
		fmtMoney(money.New(rate, base)),
		uistate.TN("roundups.acceleratorMonthsOne", "roundups.acceleratorMonthsMany", months))
}
