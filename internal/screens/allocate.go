// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/ai"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/textutil"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// allocAlgoSummary says why the first place comes first.
func allocAlgoSummary(v allocView, profileKey string) string {
	if len(v.Places) == 0 {
		return ""
	}
	top := v.Places[0]
	points := allocPoints(top)
	returns, stability, liquidity := points[allocation.ByInterest], points[allocation.BySafe], points[allocation.ByAccess]
	reason := "allocate.reasonWeights"
	switch {
	case top.Kind == allocation.Debt:
		reason = "allocate.reasonDebt"
	case returns >= stability && returns >= liquidity:
		reason = "allocate.reasonReturns"
	case stability >= returns && stability >= liquidity:
		reason = "allocate.reasonStability"
	}
	return uistate.T("allocate.algoSummary", allocPlaceName(top.Kind, top.Name), uistate.T(reason), allocProfileLabel(profileKey))
}

// allocProfileLabel maps a profile key to its display label (falls back to the key).
func allocProfileLabel(key string) string {
	switch key {
	case "balanced":
		return uistate.T("allocate.balanced")
	case "returns":
		return uistate.T("allocate.maxReturns")
	case "safety":
		return uistate.T("allocate.safety")
	case "debt":
		return uistate.T("allocate.debt")
	case "goals":
		return uistate.T("allocate.goals")
	}
	return key
}

// parseWeight reads a weight input, treating blank/invalid/negative as 0.
func parseWeight(s string) float64 {
	if f := textutil.ParseFloat(s); f > 0 {
		return f
	}
	return 0
}

// weightTenths is a typed weight as a mix has it.
func weightTenths(s string) int { return int(math.Round(min(parseWeight(s), 10) * 10)) }

// trimWeight writes a weight in tenths for an input field.
func trimWeight(tenths int) string { return strconv.FormatFloat(float64(tenths)/10, 'g', -1, 64) }

// allocMixes are the built-in mixes and the household's own.
func allocMixes() []allocation.Mix {
	host, err := uistate.Kernel()
	if err != nil {
		return nil
	}
	form, err := host.Allocation.Rules(context.Background())
	if err != nil {
		return nil
	}
	return form.Mixes
}

// allocMix returns the mix that a choice of this screen stands for, and the balanced one for a mix that
// is gone.
func allocMix(mixes []allocation.Mix, choice string) allocation.Mix {
	var balanced allocation.Mix
	for _, mix := range mixes {
		if mix.Name == "" && mix.ID == choice || mix.Name != "" && "saved:"+mix.ID == choice {
			return mix
		}
		if mix.ID == allocation.MixBalanced {
			balanced = mix
		}
	}
	return balanced
}

// Allocate is the widgetized /allocate surface — a bento host of native tiles that plan where
// new money should go. A single controller owns the interconnected state (amount → ranking →
// split → apply) and lays the tiles out; each tile is its own component fed a computed view
// model plus callbacks. The plan is persisted (uistate.AllocConfig) so it survives a reload and
// feeds the alloc_* engine variables. Tiles:
//
//   - hero      : the amount to put to work + the split figures (allocatable / reserve / left over)
//   - controls  : profile + split mode, advanced (buffer / cap / weight tuning), metrics toggle
//   - plan      : the ranked, explainable destination cards with suggested amounts
//   - explain   : "why this order?" + an optional AI narrative
//   - apply     : the confirm / apply / undo flow (only once an amount is entered)
//   - formula   : an opt-in FormulaBuilder over the alloc_* variables
func Allocate() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get()

	settings := app.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	dec := currency.Decimals(base)

	// Seed the editable plan from the persisted config so it survives a reload.
	cfg := uistate.AllocConfigGet()
	seedAmount := ""
	if cfg.AmountMinor > 0 {
		seedAmount = money.FormatMinor(cfg.AmountMinor, dec)
	}
	seedReserve := ""
	if cfg.ReserveMinor > 0 {
		seedReserve = money.FormatMinor(cfg.ReserveMinor, dec)
	}
	seedMaxPer := ""
	if cfg.MaxPerMinor > 0 {
		seedMaxPer = money.FormatMinor(cfg.MaxPerMinor, dec)
	}

	nav := router.UseNavigate()
	goToSettings := ui.UseEvent(Prevent(func() { uistate.OpenGlobalSettingsAt("ai") }))

	// --- amount (local to the hero; persisted via AllocConfig) ---
	amountStr := ui.UseState(seedAmount)
	onAmount := ui.UseEvent(func(v string) { amountStr.Set(v) })

	freeDismissed := ui.UseState(false)
	dismissFree := ui.UseEvent(Prevent(func() { freeDismissed.Set(true) }))

	activeMemberID := uistate.UseActiveMember().Get()

	// --- strategy (shared atoms: edited in the AllocProfileHost flip modal) ---
	profile := uistate.UseAllocProfileSel()
	mode := uistate.UseAllocModeSel()
	reserveAtom := uistate.UseAllocReserveStr()
	maxPerAtom := uistate.UseAllocMaxPerStr()
	wReturns := uistate.UseAllocWReturns()
	wStability := uistate.UseAllocWStability()
	wLiquidity := uistate.UseAllocWLiquidity()
	wDebt := uistate.UseAllocWDebt()
	wGoal := uistate.UseAllocWGoal()
	// Seed the buffer/cap/weights once from the persisted plan + active profile (the screen has
	// the base-currency precision the atoms can't compute themselves).
	seeded := uistate.UseAllocSeeded()
	if !seeded.Get() {
		reserveAtom.Set(seedReserve)
		maxPerAtom.Set(seedMaxPer)
		w := allocMix(allocMixes(), profile.Get()).Weights
		wReturns.Set(trimWeight(w.Interest))
		wStability.Set(trimWeight(w.Safe))
		wLiquidity.Set(trimWeight(w.Access))
		wDebt.Set(trimWeight(w.Debt))
		wGoal.Set(trimWeight(w.Goal))
		seeded.Set(true)
	}

	showFormulas := ui.UseState(false)
	// Bumped when a standing instruction changes, so that it counts at once.
	standingRev := ui.UseState(0)
	toggleFormulas := ui.UseEvent(Prevent(func() { showFormulas.Set(!showFormulas.Get()) }))
	profileOpen := uistate.UseAllocProfileOpen()
	openStrategy := ui.UseEvent(Prevent(func() { profileOpen.Set(true) }))

	// --- what the kernel says about it ---
	_ = standingRev.Get() // look again after a standing instruction changes
	ask := allocation.OldAsk{
		MemberID: activeMemberID, Amount: amountStr.Get(), Reserve: reserveAtom.Get(), Most: maxPerAtom.Get(), Fill: mode.Get() == "fill",
		Weights: domain.AllocationProfile{
			Returns: parseWeight(wReturns.Get()), Stability: parseWeight(wStability.Get()), Liquidity: parseWeight(wLiquidity.Get()),
			DebtReduction: parseWeight(wDebt.Get()), GoalProgress: parseWeight(wGoal.Get()),
		},
	}
	v := lookAtAllocation(ask, base)
	useFree := ui.UseEvent(Prevent(func() { amountStr.Set(money.FormatMinor(v.Available.Amount, dec)) }))

	// Persist the plan whenever a plan input changes, so alloc_* variables stay live. Silent
	// (no data-revision bump) — the FormulaBuilder tile reads the config on its own render.
	planKey := fmt.Sprintf("%d|%d|%d|%s|%s", v.Amount, v.Reserve, v.Most, profile.Get(), mode.Get())
	ui.UseEffect(func() func() {
		if v.Unreadable || v.Unavailable {
			return nil
		}
		uistate.SetAllocConfig(uistate.AllocConfig{
			AmountMinor: v.Amount, ReserveMinor: v.Reserve, MaxPerMinor: v.Most,
			Profile: profile.Get(), Mode: mode.Get(),
		})
		return nil
	}, planKey)

	// --- AI narrative ---
	aiKey := settings.OpenAIKey
	pr := uistate.UsePrefs().Get().Normalize()
	useBackendAI := uistate.BackendAIActive(pr)
	aiModel := settings.OpenAIModel
	if aiModel == "" {
		aiModel = "gpt-5.4-mini"
	}
	aiResult := ui.UseState("")
	aiLoading := ui.UseState(false)
	aiErr := ui.UseState("")
	explain := ui.UseEvent(func() {
		if aiKey == "" && !useBackendAI {
			aiErr.Set(uistate.T("allocate.needKey"))
			return
		}
		if len(v.Places) == 0 {
			return
		}
		aiLoading.Set(true)
		aiErr.Set("")
		aiResult.Set("")
		var b strings.Builder
		for i, p := range v.Places {
			if i >= 5 {
				break
			}
			fmt.Fprintf(&b, "- %s (score %d%%)\n", allocPlaceName(p.Kind, p.Name), p.Score)
		}
		messages := []ai.Message{
			{Role: ai.RoleSystem, Content: "You are a concise, friendly personal-finance assistant. In 2-3 sentences, explain why this ranking suits the chosen profile. Plain English, no jargon."},
			{Role: ai.RoleUser, Content: "Profile: " + profile.Get() + ". Ranked places to put new money:\n" + b.String()},
		}
		done := func(c string, used ai.Usage) {
			uistate.BookAI("smart", aiModel, used)
			aiLoading.Set(false)
			aiResult.Set(c)
		}
		if useBackendAI {
			ai.SendProxyChat(uistate.PressedAI(true), pr.ServerURL, uistate.EffectiveServerToken(pr.ServerURL, pr.ServerToken), aiModel, messages, 0.5,
				done,
				func(e string) { aiLoading.Set(false); aiErr.Set(e) },
			)
		} else {
			ai.SendChat(uistate.PressedAI(false), aiKey, aiModel, messages, 0.5,
				done,
				func(e string) { aiLoading.Set(false); aiErr.Set(e) },
			)
		}
	})

	// --- apply flow ---
	applyConfirming := ui.UseState(false)
	applyMsg := ui.UseState("")
	applyErr := ui.UseState("")
	applied := ui.UseState((*kernel.Receipt)(nil))
	shareID := ui.UseState("")
	// run carries a command out and shows why it was refused.
	run := func(command func(host *apphost.Host) (kernel.Receipt, error)) (kernel.Receipt, bool) {
		var receipt kernel.Receipt
		host, err := uistate.Kernel()
		if err == nil {
			receipt, err = command(host)
		}
		applyErr.Set("")
		if err != nil {
			applyErr.Set(uistate.T("allocate.applyErr", uistate.KernelProblem(err)))
			uistate.PostNotice(uistate.KernelProblem(err), true)
		}
		return receipt, err == nil
	}
	leaveOut := func(placeID string, out bool) {
		run(func(host *apphost.Host) (kernel.Receipt, error) {
			return host.Allocation.LeaveOut(context.Background(), placeID, out)
		})
	}
	takeOff := func(w allocation.Waiting, made bool) {
		run(func(host *apphost.Host) (kernel.Receipt, error) {
			if made {
				return host.Allocation.Transferred(context.Background(), w.ID, w.Stamp)
			}
			return host.Allocation.Forget(context.Background(), w.ID, w.Stamp)
		})
	}
	openConfirm := ui.UseEvent(Prevent(func() {
		applyMsg.Set("")
		if v.Refused != nil {
			applyErr.Set(uistate.KernelProblem(v.Refused))
			return
		}
		applyErr.Set("")
		shareID.Set(kernel.NewID())
		applyConfirming.Set(true)
	}))
	cancelConfirm := ui.UseEvent(Prevent(func() { applyConfirming.Set(false) }))
	doApply := ui.UseEvent(Prevent(func() {
		receipt, done := run(func(host *apphost.Host) (kernel.Receipt, error) {
			return host.OldAllocation.Carry(context.Background(), shareID.Get(), ask, v.Stamp)
		})
		applyConfirming.Set(false)
		if !done {
			return
		}
		applied.Set(&receipt)
		switch {
		case v.Goals > 0 && v.Transfers > 0:
			applyMsg.Set(uistate.T("allocate.applySuccess", v.Goals, fmtMoney(v.ToGoals), fmtMoney(v.ToMove)))
		case v.Goals > 0:
			applyMsg.Set(uistate.T("allocate.applySuccessNoEarmark", v.Goals, fmtMoney(v.ToGoals)))
		case v.Transfers > 0:
			applyMsg.Set(uistate.T("allocate.applySuccessNoGoal", fmtMoney(v.ToMove), v.Transfers))
		default:
			applyMsg.Set(uistate.T("allocate.applyStays"))
		}
	}))
	doUndo := ui.UseEvent(Prevent(func() {
		last := applied.Get()
		if last == nil {
			return
		}
		if _, done := run(func(host *apphost.Host) (kernel.Receipt, error) {
			return host.Kernel.Undo(context.Background(), *last)
		}); done {
			applyMsg.Set(uistate.T("allocate.undoDone"))
			applied.Set(nil)
		}
	}))
	var confirmLabels []string
	for _, p := range v.Places {
		if p.Gets == nil || !p.Gets.IsPositive() {
			continue
		}
		name, amount := allocPlaceName(p.Kind, p.Name), fmtMoney(*p.Gets)
		switch {
		case p.Does == allocation.Stay:
			confirmLabels = append(confirmLabels, uistate.T("allocate.confirmStay", name, amount))
		case p.Does == allocation.SetAside:
			confirmLabels = append(confirmLabels, uistate.T("allocate.applyConfirmGoal", name, amount))
		case p.Kind == allocation.Debt:
			confirmLabels = append(confirmLabels, uistate.T("allocate.applyConfirmDebt", name, amount))
		default:
			confirmLabels = append(confirmLabels, uistate.T("allocate.applyConfirmEarmark", name, amount))
		}
	}

	tiles := []ui.Node{
		ui.CreateElement(allocHeroTile, allocHeroProps{
			View: v, AmountStr: amountStr.Get(), OnAmount: onAmount,
			OfferFree: v.Available.IsPositive() && v.Amount == 0 && !freeDismissed.Get(),
			OnUseFree: useFree, OnDismissFree: dismissFree,
		}),
		ui.CreateElement(allocStrategyTile, allocStrategyProps{
			View: v, Profile: profile.Get(), Mode: mode.Get(),
			ShowFormulas:   showFormulas.Get(),
			OnEditStrategy: openStrategy, OnToggleFormulas: toggleFormulas,
		}),
		ui.CreateElement(allocPlanTile, allocPlanProps{
			View: v, OnLeaveOut: leaveOut,
			OnViewSource: func(route string) { nav.Navigate(uistate.RoutePath(route)) },
		}),
		// WF10: the same destinations priced in money per year, so the ranking above
		// can be checked rather than only trusted.
		ui.CreateElement(allocMarginalTile, allocMarginalProps{View: v}),
		ui.CreateElement(allocExplainTile, allocExplainProps{
			HasRanked: len(v.Places) > 0, AiResult: aiResult.Get(), AiLoading: aiLoading.Get(),
			AiErr: aiErr.Get(), AlgoSummary: allocAlgoSummary(v, profile.Get()),
			OnExplain: explain, OnGoToSettings: goToSettings,
		}),
		// WF-SM4: what the app has been told to remember, next to the plan it
		// shapes. It lives here rather than in Settings because this is where a
		// standing instruction actually bites — what may be shared out — and a
		// rule kept somewhere else is a rule somebody re-states instead of finding.
		ui.CreateElement(StandingPanel, standingPanelProps{
			App: app, Base: base, OnChanged: func() { standingRev.Set(standingRev.Get() + 1) },
		}),
		ui.CreateElement(allocApplyTile, allocApplyProps{
			HasAmount: v.split(), Confirming: applyConfirming.Get(),
			Msg: applyMsg.Get(), Err: applyErr.Get(), DidApply: applied.Get() != nil,
			ConfirmLabels: confirmLabels,
			OnOpenConfirm: openConfirm, OnConfirm: doApply, OnCancel: cancelConfirm, OnUndo: doUndo,
		}),
		ui.CreateElement(allocWaitingTile, allocWaitingProps{View: v, OnTake: takeOff}),
	}
	if showFormulas.Get() {
		tiles = append(tiles, ui.CreateElement(allocFormulaTile))
	}

	return Div(css.Class("bento bento-allocate"), tiles)
}
