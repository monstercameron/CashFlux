// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	goalsvc "github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel"
	kernelgoals "github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// GoalEditFormProps drives the goal editor rendered inside the shell-root flip modal
// (see internal/app GoalEditHost). Mode selects edit vs contribute.
type GoalEditFormProps struct {
	GoalID string
	Mode   string // one of uistate.GoalEditMode*
	OnDone func() // clears the atom (closes the modal)
}

// GoalEditForm renders the goal editor (full edit, or contribute) as the body of the
// shell-root flip modal. It owns all its state and its own Save/Cancel and performs the
// mutation directly against the store, mirroring BudgetEditForm. Living at the shell
// root (outside transformed bento/tile ancestors) keeps the modal centred.
func GoalEditForm(props GoalEditFormProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	pr := uistate.UsePrefs().Get()
	app := appstate.Default
	done := props.OnDone
	if done == nil {
		done = func() {}
	}

	var g domain.Goal
	found := false
	if app != nil {
		for _, gg := range app.Goals() {
			if gg.ID == props.GoalID {
				g, found = gg, true
				break
			}
		}
	}
	base := "USD"
	if app != nil {
		if b := app.Settings().BaseCurrency; b != "" {
			base = b
		}
	}
	cur := g.TargetAmount.Currency
	if cur == "" {
		cur = base
	}
	dec := currency.Decimals(cur)
	targetMajor := ""
	dateISO := ""
	monthlyMajor := ""
	returnMajor := ""
	if found {
		targetMajor = money.FormatMinor(g.TargetAmount.Amount, dec)
		if !g.TargetDate.IsZero() {
			dateISO = dateutil.FormatDate(g.TargetDate)
		}
		if g.MonthlyContribution.Amount > 0 {
			monthlyMajor = money.FormatMinor(g.MonthlyContribution.Amount, dec)
		}
		if g.ExpectedReturnBips > 0 {
			returnMajor = strconv.FormatFloat(float64(g.ExpectedReturnBips)/100, 'f', -1, 64)
		}
	}

	// Kind + habit-field initial values (empty when not a habit).
	kindInit := string(g.EffectiveKind())
	cadenceInit := string(g.HabitCadence)
	if cadenceInit == "" {
		cadenceInit = string(domain.CadenceWeekly)
	}
	habitTargetInit := ""
	if g.HabitTarget > 0 {
		habitTargetInit = strconv.Itoa(g.HabitTarget)
	}

	// All hooks unconditionally at stable positions.
	nameS := ui.UseState(g.Name)
	targetS := ui.UseState(targetMajor)
	monthlyS := ui.UseState(monthlyMajor)
	returnS := ui.UseState(returnMajor)
	dateS := ui.UseState(dateISO)
	acctSetS := ui.UseState(seedLinkSet(g.LinkedAccountIDs()))
	budgetSetS := ui.UseState(seedLinkSet(g.BudgetIDs))
	reviewCadS := ui.UseState(string(g.ReviewCadence))
	ownerS := ui.UseState(g.OwnerID)
	contribS := ui.UseState("")
	postLedgerS := ui.UseState(false)
	// The accounts moved money comes from and goes to; empty picks a default.
	moveFromS := ui.UseState("")
	moveToS := ui.UseState("")
	contribID := ui.UseState(kernel.NewID())
	notesS := ui.UseState(g.Notes)
	priorityS := ui.UseState(strconv.Itoa(g.Priority))
	onNotes := func(v string) { notesS.Set(v) }
	errS := ui.UseState("")
	kindS := ui.UseState(kindInit)
	cadenceS := ui.UseState(cadenceInit)
	habitTargetS := ui.UseState(habitTargetInit)

	onName := ui.UseEvent(func(v string) { nameS.Set(v) })
	onTarget := ui.UseEvent(func(v string) { targetS.Set(v) })
	onMonthly := ui.UseEvent(func(v string) { monthlyS.Set(v) })
	onReturn := ui.UseEvent(func(v string) { returnS.Set(v) })
	onDate := ui.UseEvent(func(v string) { dateS.Set(v) })
	onHabitTarget := ui.UseEvent(func(v string) { habitTargetS.Set(v) })
	onContrib := ui.UseEvent(func(v string) { contribS.Set(v) })
	onPostLedger := ui.UseEvent(func(e ui.Event) { postLedgerS.Set(e.IsChecked()) })
	cancel := ui.UseEvent(Prevent(func() { done() }))
	// GL6: attach / replace / remove the goal's vision image via the shared picker.
	attachPhoto := ui.UseEvent(Prevent(func() { attachGoalImage(props.GoalID, func(m string) { errS.Set(m) }) }))
	removePhoto := ui.UseEvent(Prevent(func() { removeGoalImage(props.GoalID) }))
	// Plain closures (not hooks) — passed down to each hook-owning goalLinkRow, so no On*
	// hook is registered inside the checklist loop.
	onToggleAcct := func(idv string) { acctSetS.Set(toggleInSet(acctSetS.Get(), idv)) }
	onToggleBudget := func(idv string) { budgetSetS.Set(toggleInSet(budgetSetS.Get(), idv)) }
	// Contribute quick-fill: set the amount to exactly what's left to reach the target.
	fillRemaining := ui.UseEvent(Prevent(func() {
		if app == nil {
			return
		}
		remaining, err := app.GoalContributionRemaining(props.GoalID)
		if err != nil {
			errS.Set(err.Error())
			return
		}
		contribS.Set(money.FormatMinor(remaining.Amount, currency.Decimals(remaining.Currency)))
	}))

	saveEdit := ui.UseEvent(Prevent(func() {
		if app == nil {
			done()
			return
		}
		for _, gg := range app.Goals() {
			if gg.ID != props.GoalID {
				continue
			}
			if n := strings.TrimSpace(nameS.Get()); n != "" {
				gg.Name = n
			}
			gg.OwnerID = ownerS.Get()
			gg.Notes = strings.TrimSpace(notesS.Get())
			gg.Priority, _ = strconv.Atoi(priorityS.Get())
			if ownerS.Get() == domain.GroupOwnerID {
				gg.Scope = domain.ScopeShared
			} else {
				gg.Scope = domain.ScopeIndividual
			}
			kind := domain.GoalKind(kindS.Get())
			gg.Kind = kind
			c := gg.TargetAmount.Currency
			if c == "" {
				c = base
			}
			switch kind {
			case domain.GoalKindFinancial:
				amt, err := money.ParseMinor(strings.TrimSpace(targetS.Get()), currency.Decimals(c))
				if err != nil || amt <= 0 {
					errS.Set(uistate.T("goals.targetRequired"))
					return
				}
				gg.TargetAmount = money.New(amt, c)
				// Multi-link (0..N): store the full account + budget sets. AccountID keeps a
				// "primary" the contribute ledger-post path + the "linked to" line use — chosen
				// as the first selected account in the USER'S account order (not an arbitrary
				// UUID sort), so it's the one they'd expect.
				gg.AccountIDs = sortedSetKeys(acctSetS.Get())
				gg.BudgetIDs = sortedSetKeys(budgetSetS.Get())
				gg.AccountID = ""
				for _, a := range app.Accounts() {
					if acctSetS.Get()[a.ID] {
						gg.AccountID = a.ID
						break
					}
				}
				// Optional explicit monthly assignment for zero-based budgeting.
				if mc := strings.TrimSpace(monthlyS.Get()); mc != "" {
					if m, mErr := money.ParseMinor(mc, currency.Decimals(c)); mErr == nil && m >= 0 {
						gg.MonthlyContribution = money.New(m, c)
					}
				} else {
					gg.MonthlyContribution = money.New(0, c)
				}
				// Optional expected annual return (%), stored as basis points for the
				// growth-adjusted completion projection. Blank / <=0 clears it (no growth).
				if rs := strings.TrimSpace(returnS.Get()); rs != "" {
					if pct, rErr := strconv.ParseFloat(rs, 64); rErr == nil && pct > 0 {
						gg.ExpectedReturnBips = int(pct*100 + 0.5)
					} else {
						gg.ExpectedReturnBips = 0
					}
				} else {
					gg.ExpectedReturnBips = 0
				}
			case domain.GoalKindHabit:
				n, err := strconv.Atoi(strings.TrimSpace(habitTargetS.Get()))
				if err != nil || n <= 0 {
					errS.Set(uistate.T("goals.habitTargetRequired"))
					return
				}
				gg.HabitCadence = domain.RecurringCadence(cadenceS.Get())
				gg.HabitTarget = n
				// Non-financial: keep a valid zeroed amount + drop the account link.
				gg.TargetAmount = money.New(0, c)
				gg.AccountID = ""
			default: // checklist / milestone
				gg.TargetAmount = money.New(0, c)
				gg.AccountID = ""
			}
			if ds := strings.TrimSpace(dateS.Get()); ds != "" {
				d, derr := dateutil.ParseDate(ds)
				if derr != nil {
					errS.Set(uistate.T("goals.invalidDate"))
					return
				}
				gg.TargetDate = d
			} else {
				gg.TargetDate = time.Time{}
			}
			// The review cadence (any kind). Only stamp LastReviewedAt when the cadence was
			// just set or changed — so configuring the reminder starts its clock fresh, but a
			// plain edit (fixing a name or date) does NOT silently clear a due review the user
			// never actually looked at. Explicit "Mark reviewed" and Contribute do the stamping.
			oldCad := gg.ReviewCadence
			gg.ReviewCadence = domain.RecurringCadence(reviewCadS.Get())
			if gg.ReviewCadence != oldCad {
				gg.LastReviewedAt = time.Now()
			}
			if err := app.PutGoal(gg); err != nil {
				errS.Set(err.Error())
				return
			}
			break
		}
		uistate.BumpDataRevision()
		// Same reversibility as the inline target editor — the full edit changes the
		// same fields, so both write paths offer one-click Undo.
		uistate.PostUndoable(uistate.T("goals.editSavedToast", strings.TrimSpace(nameS.Get())))
		done()
	}))

	submitContribute := ui.UseEvent(Prevent(func() {
		if app == nil {
			done()
			return
		}
		// A mounted form may outlive an external edit or deletion. Resolve the
		// eligible debit links before submitting. Parse in the rendered currency;
		// native validation rejects a conflicting external currency edit rather than
		// silently reinterpreting the number the user already typed.
		latest, found := findGoal(app, props.GoalID)
		if !found {
			errS.Set(uistate.T("common.notReady"))
			return
		}
		c := contributionCurrency(g, base)
		amt, err := money.ParseMinor(strings.TrimSpace(contribS.Get()), currency.Decimals(c))
		if err != nil || amt <= 0 {
			errS.Set(uistate.T("goals.targetRequired"))
			return
		}
		host, err := uistate.Kernel()
		if err != nil {
			errS.Set(uistate.KernelProblem(err))
			return
		}
		amount := money.New(amt, c)
		aside := kernelgoals.SetAside{ID: contribID.Get(), GoalID: latest.ID, Amount: &amount}
		if postLedgerS.Get() {
			from, to := goalMoveAccounts(app.Accounts(), latest, c, moveFromS.Get(), moveToS.Get())
			if from.ID == "" { // the accounts changed since the form was drawn
				errS.Set(uistate.T("common.notReady"))
				return
			}
			aside.FromID, aside.AccountID = from.ID, to.ID
		}
		saved, err := host.OldGoals.Save(context.Background(), aside)
		if err != nil {
			errS.Set(uistate.KernelProblem(err))
			return
		}
		notice := uistate.T("goals.contributedToast", fmtMoney(amount))
		if aside.FromID != "" {
			notice += " " + uistate.T("goals.contributedLedger")
		}
		uistate.PostKernelUndo(notice, saved.Receipt)
		if saved.Milestone > 0 {
			uistate.PostNotice(uistate.T(fmt.Sprintf("goals.milestone%d", saved.Milestone)), false)
		}
		if saved.Reached {
			uistate.PostNotice(uistate.T("goals.completionPrompt"), false)
		}
		done()
	}))

	if app == nil || !found {
		return Div(css.Class("acct-edit-form"), P(css.Class("empty"), uistate.T("common.notReady")))
	}

	var errLine ui.Node = Fragment()
	if errS.Get() != "" {
		errLine = P(css.Class("err"), Attr("role", "alert"), errS.Get())
	}

	// --- Contribute: a single amount toward the goal (optionally posted to the ledger). ---
	if props.Mode == uistate.GoalEditModeContribute {
		// Moving money books a transfer between two cash accounts of the goal's currency, so it takes
		// two of them.
		var ledgerRow ui.Node = Fragment()
		if from, to := goalMoveAccounts(app.Accounts(), g, contributionCurrency(g, base), moveFromS.Get(), moveToS.Get()); from.ID != "" {
			accounts := goalMoneyAccounts(app.Accounts(), from.Currency)
			picker := func(side, label, selected string, set func(string)) ui.Node {
				return labeledField(label, accountpicker.Picker(accountpicker.Props{
					ID: "goal-contrib-" + side + "-" + g.ID, Label: label, Accounts: accounts,
					Selected: selected, OnChange: set, TestID: "goal-contrib-" + side,
				}))
			}
			ledgerRow = Fragment(
				Label(css.Class("goal-check-row"), Attr("data-testid", "goal-contrib-ledger-row"),
					Input(Type("checkbox"), Attr("id", "goal-contrib-ledger-"+g.ID), OnChange(onPostLedger), Checked(postLedgerS.Get())),
					Span(uistate.T("goals.contributePostLedger")),
				),
				If(postLedgerS.Get(), P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "goal-contrib-ledger-hint"), uistate.T("goalsFixes.contribLedgerHint", from.Name, to.Name))),
				If(postLedgerS.Get(), Div(css.Class("goal-contrib-acct"),
					picker("from", uistate.T("goals.contribFromLabel"), from.ID, func(id string) { moveFromS.Set(id) }),
					picker("to", uistate.T("goals.contribToLabel"), to.ID, func(id string) { moveToS.Set(id) }))),
			)
		}
		// Progress context: a compact bar (saved of target) and the amount left to go.
		evaluation := goalsvc.EvaluateGoal(g, goalsvc.TaskSummary{}, goalRates(app), time.Now())
		cpct := evaluation.Coverage.SavedPercent
		rem := int64(0)
		if evaluation.Coverage.SavedKnown {
			if left, err := g.TargetAmount.Sub(evaluation.Coverage.Saved); err == nil {
				rem = max(left.Amount, 0)
			}
		}
		var finishChip ui.Node = Fragment()
		if rem > 0 {
			finishChip = Button(css.Class("contrib-chip"), Type("button"), Attr("data-testid", "goal-contrib-finish"),
				OnClick(fillRemaining), uistate.T("goals.contribFinish"))
		}
		// Earmark note here must match the card: suppressed once complete (rem == 0), and if
		// the reservation no longer fits the live balance, warn instead of claiming coverage —
		// so Contribute never contradicts the card's overbooked warning.
		var earmarkNote ui.Node = Fragment()
		if evaluation.Err != nil {
			earmarkNote = goalCoverageUnavailable(g.ID+"-contribution", evaluation)
		} else if evaluation.Coverage.SetAside.Amount > 0 && rem > 0 {
			if overbookedGoals(app)[g.ID] {
				earmarkNote = P(css.Class("t-caption", tw.TextWarn), Style(map[string]string{"margin": "0"}),
					uistate.T("goals.earmarkOverbooked", fmtMoney(evaluation.Coverage.SetAside)))
			} else {
				earmarkNote = P(css.Class("t-caption"), Style(map[string]string{"margin": "0", "color": "var(--up)"}),
					uistate.T("goals.contribEarmark", fmtMoney(evaluation.Coverage.SetAside), evaluation.Coverage.CoveragePercent))
			}
		}
		return Form(css.Class("acct-edit-form", "goal-contribute"), OnSubmit(submitContribute),
			Div(css.Class("modal-scroll"),
				Div(css.Class("contrib-loader"),
					Div(ClassStr("bar-fill"), Attr("style", barFillStyle(cpct))),
					Div(css.Class("contrib-loader-figs"),
						Span(css.Class("contrib-saved"), Span(css.Class("budget-spent"), fmtMoney(g.CurrentAmount)), " / "+fmtMoney(g.TargetAmount)),
						Span(css.Class("contrib-pct"), fmt.Sprintf("%d%%", cpct)),
					),
				),
				If(rem > 0, P(css.Class("t-caption", "muted"), Style(map[string]string{"margin": "0"}),
					uistate.T("goals.contribRemaining", fmtMoney(money.New(rem, cur)), fmtMoney(g.TargetAmount)))),
				// Keep the earmark picture visible here too (overbooked-aware, complete-gated),
				// so the Contribute view never contradicts what the card shows.
				earmarkNote,
				labeledField(uistate.T("goals.contributeAmount"),
					Div(css.Class("contrib-amount-row"),
						Input(css.Class("field"), Attr("id", "goal-contrib-"+g.ID), Attr("autofocus", ""), Type("number"),
							Placeholder(uistate.T("goals.contributeAmount")), Step("0.01"), OnInput(onContrib), uiw.FieldValue(contribS.Get())),
						finishChip,
					)),
				ledgerRow,
				errLine,
			),
			Div(css.Class("modal-foot"),
				Button(css.Class("btn"), Type("button"), OnClick(cancel), uistate.T("action.cancel")),
				Button(css.Class("btn btn-primary"), Type("submit"), uistate.T("goals.contribute")),
			),
		)
	}

	// --- Full edit. ---
	kind := domain.GoalKind(kindS.Get())
	financial := kind.IsFinancial()
	hasPhoto := g.GoalImageArtifactID != ""
	photoBtnLabel := uistate.T("goals.addPhoto")
	if hasPhoto {
		photoBtnLabel = uistate.T("goals.changePhoto")
	}
	var removePhotoBtn ui.Node = Fragment()
	if hasPhoto {
		removePhotoBtn = Button(css.Class("btn btn-ghost"), Type("button"), Attr("data-testid", "goal-remove-photo-"+g.ID), OnClick(removePhoto),
			uistate.T("goals.removePhoto"))
	}

	// Glanceable mini progress strip at the top of the Edit modal + live pace preview
	// as the user adjusts Target or Target date (pure domain logic in internal/goals).
	var progressStrip ui.Node = Fragment()
	var editPacePreview ui.Node = Fragment()
	if financial {
		now := time.Now()
		ev := goalsvc.EvaluateGoal(g, goalsvc.TaskSummary{}, goalRates(app), now)
		pct := ev.Coverage.CoveragePercent
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		pctStr := fmt.Sprintf("%d%%", pct)
		covMoney := ev.Coverage.Covered
		if ev.Err != nil {
			pctStr = uistate.T("goals.coverageUnavailableShort")
			pct = 0
			covMoney = g.CurrentAmount
		}
		progressStrip = Div(css.Class("gedit-summary"),
			Div(css.Class("gedit-summary-top"),
				Span(css.Class("gedit-summary-meta"),
					uistate.T("goalsModal.editProgressOf", fmtMoney(covMoney), fmtMoney(g.TargetAmount))),
				Span(css.Class("gedit-summary-pct", tw.FontDisplay), pctStr),
			),
			uiw.ProgressBar(uiw.ProgressBarProps{Percent: pct, Tone: "bg-up"}),
		)

		if tgt, err := money.ParseMinor(strings.TrimSpace(targetS.Get()), dec); err == nil && tgt > 0 {
			if ds := strings.TrimSpace(dateS.Get()); ds != "" {
				if td, derr := dateutil.ParseDate(ds); derr == nil && td.After(now) {
					probe := g
					probe.Kind = domain.GoalKindFinancial
					probe.TargetAmount = money.New(tgt, cur)
					probe.TargetDate = td
					if monthly, ok, merr := goalsvc.MonthlyNeeded(probe, goalRates(app), now); merr == nil && ok && monthly.Amount > 0 {
						editPacePreview = uiw.Callout(uiw.CalloutProps{
							Tone:   uiw.CalloutOK,
							TestID: "goal-edit-pace-preview",
							Body: Span(css.Class("gadd-pace-row"),
								uiw.Icon(icon.Sparkles, css.Class(tw.ShrinkO, tw.W35, tw.H35)),
								Span(uistate.T("goalsModal.addPacePreview", fmtMoney(monthly), fmtMoney(probe.TargetAmount), pr.FormatDate(td))),
							),
						})
					}
				}
			}
		}
	}

	linkedTotal := len(acctSetS.Get()) + len(budgetSetS.Get())
	linksBadgeLabel := uistate.T("goalsModal.editLinksNone")
	linksBadgeTone := uiw.PillNeutral
	if linkedTotal > 0 {
		linksBadgeLabel = uistate.T("goalsModal.editLinksCount", linkedTotal)
		linksBadgeTone = uiw.PillAccent
	}

	return Form(css.Class("acct-edit-form", "gmodal-form", "gedit-form"), OnSubmit(saveEdit),
		Div(css.Class("modal-scroll", "gmodal-scroll"),
			progressStrip,
			// Card 1: Goal details — Name, Target + Target date, live pace preview, Type + Priority.
			Div(css.Class("gadd-section"),
				uiw.SectionHeader(uiw.SectionHeaderProps{
					HeadingLevel: 3,
					Title:        uistate.T("goalsModal.addEssentials"),
					Class:        "gmodal-sec-head",
				}),
				Div(css.Class("form-grid", "gadd-grid"),
					Div(css.Class("fg-span"),
						uiw.FormField(uistate.T("common.name"),
							Input(css.Class("field"), Attr("id", "goal-edit-"+g.ID), Attr("autofocus", ""), Type("text"),
								Placeholder(uistate.T("common.name")), OnInput(onName), uiw.FieldValue(nameS.Get())))),
					If(financial, uiw.FormField(uistate.T("goals.targetLabel"),
						Input(css.Class("field"), Type("number"), Placeholder(uistate.T("goals.targetLabel")), Step("0.01"), OnInput(onTarget), uiw.FieldValue(targetS.Get())))),
					If(kind == domain.GoalKindHabit, uiw.FormField(uistate.T("goals.habitCadenceLabel"),
						uiw.SelectInput(uiw.SelectInputProps{
							Options: habitCadenceOptions(), Selected: cadenceS.Get(), TestID: "goal-edit-cadence",
							OnChange: func(v string) { cadenceS.Set(v) }, AriaLabel: uistate.T("goals.habitCadenceLabel"),
						}))),
					If(kind == domain.GoalKindHabit, uiw.FormField(uistate.T("goals.habitTargetLabel"),
						Input(css.Class("field"), Type("number"), Attr("data-testid", "goal-edit-habit-target"), Placeholder(uistate.T("goals.habitTargetPlaceholder")), Step("1"), OnInput(onHabitTarget), uiw.FieldValue(habitTargetS.Get())))),
					uiw.FormField(uistate.T("goals.dateLabel"),
						Input(css.Class("field"), Type("date"), Attr("aria-label", uistate.T("goals.dateLabel")), OnInput(onDate), uiw.FieldValue(dateS.Get()))),
					If(financial, Div(css.Class("fg-span"), editPacePreview)),
					uiw.FormField(uistate.T("goals.kindLabel"),
						Div(css.Class("gadd-kind-stack"),
							uiw.SelectInput(uiw.SelectInputProps{
								Options: goalKindOptions(), Selected: kindS.Get(), TestID: "goal-edit-kind",
								OnChange: func(v string) { kindS.Set(v) }, AriaLabel: uistate.T("goals.kindLabel"),
							}),
							Span(css.Class("gadd-kind-hint"), goalKindHint(kind)),
						)),
					uiw.FormField(uistate.T("goals.priorityLabel"),
						uiw.SelectInput(uiw.SelectInputProps{
							Options: []uiw.SelectOption{
								{Value: "0", Label: uistate.T("goals.priorityNone")},
								{Value: "1", Label: uistate.T("goals.priorityHigh")},
								{Value: "2", Label: uistate.T("goals.priorityMedium")},
								{Value: "3", Label: uistate.T("goals.priorityLow")},
							},
							Selected: priorityS.Get(), TestID: "goal-edit-priority",
							OnChange: func(v string) { priorityS.Set(v) }, AriaLabel: uistate.T("goals.priorityLabel"),
						})),
				),
			),
			// Card 2: Funding & schedule — monthly budget, expected return, owner, review cadence.
			Div(css.Class("gadd-section"),
				uiw.SectionHeader(uiw.SectionHeaderProps{
					HeadingLevel: 3,
					Title:        uistate.T("goalsModal.editFundingPlan"),
					Class:        "gmodal-sec-head",
				}),
				Div(css.Class("form-grid", "gadd-grid"),
					If(financial, uiw.FormField(uistate.T("goals.monthlyContribLabel"),
						Input(css.Class("field"), Type("number"), Attr("data-testid", "goal-edit-monthly"), Attr("min", "0"),
							Placeholder(uistate.T("goals.monthlyContribPlaceholder")), Step("0.01"), OnInput(onMonthly), uiw.FieldValue(monthlyS.Get())))),
					If(financial, uiw.FormField(uistate.T("goals.expectedReturnLabel"),
						Input(css.Class("field"), Type("number"), Attr("data-testid", "goal-edit-return"), Attr("min", "0"), Attr("max", "50"),
							Placeholder(uistate.T("goals.expectedReturnPlaceholder")), Step("0.1"), OnInput(onReturn), uiw.FieldValue(returnS.Get())))),
					uiw.FormField(uistate.T("goals.owner"),
						uiw.SelectInput(uiw.SelectInputProps{
							Options: ownerSelectOptions(app.Members(), ownerS.Get()), Selected: ownerS.Get(),
							OnChange: func(v string) { ownerS.Set(v) }, AriaLabel: uistate.T("goals.owner"),
						})),
					uiw.FormField(uistate.T("goals.reviewCadenceLabel"),
						Div(css.Class("gadd-kind-stack"),
							uiw.SelectInput(uiw.SelectInputProps{
								Options: reviewCadenceOptions(), Selected: reviewCadS.Get(), TestID: "goal-edit-review",
								OnChange: func(v string) { reviewCadS.Set(v) }, AriaLabel: uistate.T("goals.reviewCadenceLabel"),
							}),
							Span(css.Class("gadd-kind-hint"), uistate.T("goals.reviewCadenceHint")),
						)),
				),
			),
			// Card 3: Notes & vision photo.
			Div(css.Class("gadd-section"),
				uiw.SectionHeader(uiw.SectionHeaderProps{
					HeadingLevel: 3,
					Title:        uistate.T("goalsModal.editNotesPhoto"),
					Class:        "gmodal-sec-head",
				}),
				uiw.FormField(uistate.T("goals.notesLabel"),
					uiw.TextAreaInput(uiw.TextFieldProps{Value: notesS.Get(), Placeholder: uistate.T("goals.notesPlaceholder"),
						AriaLabel: uistate.T("goals.notesLabel"), OnInput: onNotes})),
				Div(css.Class("gedit-photo-row"),
					goalImageBanner(app, g),
					Div(css.Class("gedit-photo-actions"),
						Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2),
							Button(css.Class("btn btn-tool"), Type("button"), Attr("data-testid", "goal-add-photo-"+g.ID), OnClick(attachPhoto), photoBtnLabel),
							removePhotoBtn,
						),
						Span(css.Class("gadd-kind-hint"), uistate.T("goals.photoHint")),
					),
				),
			),
			// Card 4: Linked accounts & budgets inside shared uiw.Disclosure so long
			// checklists stay tidy until needed.
			If(financial, uiw.Disclosure(uiw.DisclosureProps{
				ID:     "goal-edit-links-" + g.ID,
				TestID: "goal-edit-links-toggle",
				Class:  "gedit-disclosure",
				Open:   false,
				Summary: Div(css.Class("gedit-disclosure-head"),
					Span(css.Class("gadd-adv-title"), uistate.T("goalsModal.editLinksTitle")),
					uiw.Pill(uiw.PillProps{Label: linksBadgeLabel, Tone: linksBadgeTone}),
				),
				Body: Div(css.Class("gedit-links-grid"),
					groupedField(uistate.T("goals.linkedAccounts"),
						Div(css.Class("goal-link-list"), Attr("data-testid", "goal-link-accts"),
							If(len(app.Accounts()) == 0, P(css.Class("budget-sub"), uistate.T("goals.noAccountsToLink"))),
							MapKeyed(goalLinkableAccounts(app.Accounts(), acctSetS.Get()), func(a domain.Account) any { return a.ID }, func(a domain.Account) ui.Node {
								return ui.CreateElement(goalLinkRow, goalLinkRowProps{
									ID: a.ID, Label: a.Name, Selected: acctSetS.Get()[a.ID],
									TestPrefix: "goal-link-acct", OnToggle: onToggleAcct,
								})
							}),
							Span(css.Class("gadd-kind-hint"), uistate.T("goals.linkedAccountsHint")),
						)),
					groupedField(uistate.T("goals.linkedBudgets"),
						Div(css.Class("goal-link-list"), Attr("data-testid", "goal-link-budgets"),
							If(len(app.Budgets()) == 0, P(css.Class("budget-sub"), uistate.T("goals.noBudgetsToLink"))),
							MapKeyed(app.Budgets(), func(b domain.Budget) any { return b.ID }, func(b domain.Budget) ui.Node {
								return ui.CreateElement(goalLinkRow, goalLinkRowProps{
									ID: b.ID, Label: b.Name, Selected: budgetSetS.Get()[b.ID],
									TestPrefix: "goal-link-budget", OnToggle: onToggleBudget,
								})
							}),
							Span(css.Class("gadd-kind-hint"), uistate.T("goals.linkedBudgetsHint")),
						)),
				),
			})),
			errLine,
		),
		Div(css.Class("modal-foot", "gmodal-foot"),
			Button(css.Class("btn btn-ghost"), Type("button"), OnClick(cancel), uistate.T("action.cancel")),
			Button(css.Class("btn btn-primary"), Type("submit"), uistate.T("action.save")),
		),
	)
}

// goalLinkableAccounts returns the accounts the goal-edit "Linked accounts" checklist
// offers (C7): liquid, unarchived cash accounts — the same eligibility as the earmark
// picker — PLUS any account already in the linked set (even if ineligible), so an
// existing link can be unchecked but a 401(k)/mortgage can never be newly linked.
func goalLinkableAccounts(accounts []domain.Account, linked map[string]bool) []domain.Account {
	out := make([]domain.Account, 0, len(accounts))
	for _, a := range accounts {
		if linked[a.ID] || (!a.Archived && earmarkEligibleType(a.Type)) {
			out = append(out, a)
		}
	}
	return out
}

// goalMoneyAccounts returns the cash accounts in use that hold a currency.
func goalMoneyAccounts(accounts []domain.Account, code string) []domain.Account {
	var out []domain.Account
	for _, a := range accounts {
		if !a.Archived && a.Currency == code && earmarkEligibleType(a.Type) {
			out = append(out, a)
		}
	}
	return out
}

// goalMoveAccounts returns the accounts that money for a goal comes from and goes to: the picked
// ones, else into the first account linked to the goal and out of the first other one. Both are
// empty when there are not two.
func goalMoveAccounts(accounts []domain.Account, g domain.Goal, code, fromID, toID string) (from, to domain.Account) {
	usable := goalMoneyAccounts(accounts, code)
	if len(usable) < 2 {
		return from, to
	}
	for _, id := range slices.Concat([]string{toID}, g.LinkedAccountIDs(), []string{usable[0].ID}) {
		if a, ok := domain.AccountByID(usable, id); ok {
			to = a
			break
		}
	}
	for _, a := range usable {
		if a.ID == fromID || (from.ID == "" && a.ID != to.ID) {
			from = a
		}
	}
	return from, to
}

// contributionCurrency is the currency an amount for a goal is typed in.
func contributionCurrency(g domain.Goal, base string) string {
	switch {
	case g.CurrentAmount.Currency != "":
		return g.CurrentAmount.Currency
	case g.TargetAmount.Currency != "":
		return g.TargetAmount.Currency
	}
	return base
}
