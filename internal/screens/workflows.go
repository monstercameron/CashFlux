// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/mermaid"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/workflow"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// doWorkflow asks the workflows area of the kernel for something and returns the reason why that
// was refused, or "".
func doWorkflow(ask func(context.Context, workflows.OldAPI) error) string {
	host, err := uistate.Kernel()
	if err == nil {
		err = ask(context.Background(), host.OldWorkflows)
	}
	if err != nil {
		return uistate.KernelProblem(err)
	}
	return ""
}

// Workflows is the automation manager, rebuilt as a from-scratch "automations
// desk" (2026-07-04): a masthead, the three savings quick-starts as a panel
// band (C183/C184/C185/C188 — still the most likely first action), then the
// automation registry (ledger rows: status dot, name, trigger · condition ·
// actions, dry-run-first controls, ⋯ menu with a two-step delete) beside the
// workflow composer whose footprint reads the draft back in plain English.
// What a workflow does, and when, is decided by internal/kernel/workflows.
func Workflows() ui.Node {
	rev := ui.UseState(0)
	editing := ui.UseState((*workflows.OldDraft)(nil))
	var page workflows.OldPage
	if appstate.Default == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) (err error) {
		page, err = api.Page(ctx)
		return err
	})
	refresh := func() { rev.Set(rev.Get() + 1) }

	wfs := page.Workflows
	rows := MapKeyed(wfs,
		func(row workflows.OldRow) any { return row.Draft.ID },
		func(row workflows.OldRow) ui.Node {
			return ui.CreateElement(workflowRow, workflowRowProps{Row: row, Refresh: refresh, OnEdit: func(d workflows.OldDraft) {
				cp := d
				cp.Actions = slices.Clone(d.Actions)
				editing.Set(&cp)
			}})
		},
	)
	var registryBody ui.Node = P(css.Class("wf-empty"), uistate.T("wfs.emptyRegistry"))
	if len(wfs) > 0 {
		registryBody = Div(css.Class("wf-rows"), rows)
	}

	masthead := Div(css.Class("wman-head"),
		Span(css.Class("studio-eyebrow"), uistate.T("wfs.eyebrow")),
		H2(css.Class("studio-design-title"), uistate.T("wfs.title")),
		P(css.Class("studio-design-sub"), uistate.T("wfs.lede")),
	)

	// Savings quick-starts: the three auto-save templates as one panel band.
	quick := Div(css.Class("wf-quick"),
		H3(css.Class("wf-sec-title"), uistate.T("workflows.savingsTitle")),
		P(css.Class("wf-sec-lede"), uistate.T("workflows.savingsDesc")),
		Div(css.Class("wf-quick-grid"),
			ui.CreateElement(pyfForm, savingsFormProps{Page: page, Refresh: refresh}),
			ui.CreateElement(sweepForm, savingsFormProps{Page: page, Refresh: refresh}),
			ui.CreateElement(roundUpForm, savingsFormProps{Page: page, Refresh: refresh}),
		),
	)

	// The ready-made catalog sits between the savings quick-starts and the user's
	// own registry: after the three headline savings automations, before the list
	// of what they have already built (C405).
	presets := ui.CreateElement(wfPresetGallery, wfPresetGalleryProps{Presets: page.Presets, Refresh: refresh})

	registryHead := Div(css.Class("wf-sec-head"),
		H3(css.Class("wf-sec-title"), uistate.T("workflows.yours")),
		If(len(wfs) > 0, Span(css.Class("wf-count"), strconv.Itoa(len(wfs)))),
	)

	return Div(css.Class("wf-deck"),
		masthead,
		If(problem != "", P(css.Class("err"), Attr("role", "alert"), problem)),
		quick,
		presets,
		Div(css.Class("wf-grid"),
			Div(css.Class("wf-main"),
				registryHead,
				registryBody,
				ui.CreateElement(workflowHistory, workflowHistoryProps{Runs: page.Runs}),
			),
			Div(css.Class("wf-aside"),
				ui.CreateElement(addWorkflowForm, addWorkflowFormProps{
					Page:    page,
					Refresh: refresh,
					Editing: editing.Get(),
					OnDone:  func() { editing.Set(nil) },
				}),
			),
		),
	)
}

// savingsFormProps gives a savings form what it can choose from and a way to redraw the page.
type savingsFormProps struct {
	Page    workflows.OldPage
	Refresh func()
}

// pickable gives the account picker the accounts of the page.
func pickable(accounts []workflows.Account) []domain.Account {
	out := make([]domain.Account, len(accounts))
	for i, a := range accounts {
		out[i] = domain.Account{ID: a.ID, Name: a.Name, Type: a.Type, Currency: a.Currency}
	}
	return out
}

// currencyOf returns the currency of an account, or the household's when none is chosen yet. Money
// that leaves an account is entered in its currency.
func currencyOf(page workflows.OldPage, accountID string) string {
	for _, a := range page.Accounts {
		if a.ID == accountID {
			return a.Currency
		}
	}
	return page.Currency
}

// amountWithCode writes an amount with the code of its currency.
func amountWithCode(m money.Money) string {
	return money.FormatMinor(m.Amount, currency.Decimals(m.Currency)) + " " + m.Currency
}

// pyfForm is the savings automations section (C188) with the pay-yourself-first
// template (C185). It creates a scheduled ActionTransfer workflow so money moves
// from a source account to a savings account on the chosen cadence — a real
// two-leg transfer, not a single-leg autopost.
//
// Its own component so all UseState/UseEvent hooks sit at stable render positions,
// satisfying the framework's no-hooks-in-loops rule even when the account list
// changes length.
func pyfForm(props savingsFormProps) ui.Node {
	draftID := ui.UseState(kernel.NewID())
	fromID := ui.UseState("")
	toID := ui.UseState("")
	amtStr := ui.UseState("")
	cadence := ui.UseState(string(domain.CadenceMonthly))
	msg := ui.UseState("")
	success := ui.UseState(false)
	// When a PYF transfer is already running, the panel opens as an "Already
	// running" summary; the form stays a click away behind "Add another".
	showForm := ui.UseState(false)

	// Plain callbacks for the account pickers, which own their own event hooks.
	onFrom := func(id string) { fromID.Set(id); msg.Set(""); success.Set(false) }
	onTo := func(id string) { toID.Set(id); msg.Set(""); success.Set(false) }
	onAmt := ui.UseEvent(func(v string) { amtStr.Set(v); msg.Set(""); success.Set(false) })
	onCadence := ui.UseEvent(func(e ui.Event) { cadence.Set(e.GetValue()) })
	onShowForm := ui.UseEvent(Prevent(func() { showForm.Set(true); msg.Set(""); success.Set(false) }))

	active := props.Page.Savings.Transfers
	cur := currencyOf(props.Page, fromID.Get())

	save := func() {
		from := fromID.Get()
		to := toID.Get()
		if from == "" {
			msg.Set(uistate.T("workflows.pyfNeedFrom"))
			return
		}
		if to == "" {
			msg.Set(uistate.T("workflows.pyfNeedTo"))
			return
		}
		if from == to {
			msg.Set(uistate.T("workflows.pyfSameAccount"))
			return
		}
		amt, err := money.ParseMinor(strings.TrimSpace(amtStr.Get()), currency.Decimals(cur))
		if err != nil || amt <= 0 {
			msg.Set(uistate.T("workflows.pyfNeedAmount"))
			return
		}
		if problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) error {
			_, err := api.AddSaving(ctx, workflows.SavingDraft{ID: draftID.Get(), Name: uistate.T("workflows.pyfTitle"),
				FromAccountID: from, ToAccountID: to, Amount: money.New(amt, cur), Cadence: domain.RecurringCadence(cadence.Get())})
			return err
		}); problem != "" {
			msg.Set(problem)
			return
		}
		draftID.Set(kernel.NewID())
		// Reset form on success and fold back to the summary.
		fromID.Set("")
		toID.Set("")
		amtStr.Set("")
		cadence.Set(string(domain.CadenceMonthly))
		msg.Set("")
		success.Set(true)
		showForm.Set(false)
		if props.Refresh != nil {
			props.Refresh()
		}
	}

	// All non-archived accounts are offered on both sides; the user chooses the
	// appropriate source and destination.
	accounts := pickable(props.Page.Accounts)

	amtPlaceholder := uistate.T("workflows.pyfAmount", cur)

	// "Already set up" summary — one line per PYF transfer, OFF ones dimmed.
	activeLines := make([]ui.Node, 0, len(active))
	for _, e := range active {
		lineCls := "wf-active-line"
		dotCls := "wf-dot"
		if !e.Enabled {
			lineCls += " is-off"
			dotCls += " is-off"
		}
		cadLabel := uistate.T("workflows.pyfCadenceMonthly")
		if e.Cadence == domain.CadenceWeekly {
			cadLabel = uistate.T("workflows.pyfCadenceWeekly")
		}
		activeLines = append(activeLines, Div(ClassStr(lineCls),
			Span(ClassStr(dotCls), Attr("aria-hidden", "true")),
			Span(e.From+" → "+e.To+" · "+amountWithCode(e.Amount)+" · "+cadLabel),
			If(!e.Enabled, Span(css.Class("wman-hidden-tag"), uistate.T("wfs.disabledTag"))),
		))
	}
	activeBlock := Div(append([]any{css.Class("wf-active"), Attr("data-testid", "pyf-active"),
		Span(css.Class("fld-foot-title"), uistate.T("wfs.pyfActiveTitle"))},
		append(anyNodes(activeLines), P(css.Class("wf-hint"), uistate.T("wfs.pyfActiveHint")))...)...)

	formVisible := len(active) == 0 || showForm.Get()
	form := Fragment(
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), uistate.T("workflows.pyfFrom")),
			wfAccountPicker("wf-pyf-from", uistate.T("workflows.pyfFrom"), accounts, fromID.Get(), onFrom, ""),
		),
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), uistate.T("workflows.pyfTo")),
			wfAccountPicker("wf-pyf-to", uistate.T("workflows.pyfTo"), accounts, toID.Get(), onTo, ""),
		),
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), amtPlaceholder),
			Input(css.Class("field"), Attr("placeholder", amtPlaceholder), Attr("aria-label", amtPlaceholder),
				Attr("inputmode", "decimal"), OnInput(onAmt), uiw.FieldValue(amtStr.Get())),
		),
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), uistate.T("workflows.pyfCadence")),
			Select(css.Class("field"), Attr("aria-label", uistate.T("workflows.pyfCadence")), OnChange(onCadence),
				Option(Value(string(domain.CadenceWeekly)), SelectedIf(cadence.Get() == string(domain.CadenceWeekly)), uistate.T("workflows.pyfCadenceWeekly")),
				Option(Value(string(domain.CadenceMonthly)), SelectedIf(cadence.Get() == string(domain.CadenceMonthly)), uistate.T("workflows.pyfCadenceMonthly")),
			),
		),
	)

	return Div(css.Class("wf-quick-panel"),
		H4(css.Class("wf-panel-title"), uistate.T("workflows.pyfTitle")),
		P(css.Class("wf-panel-desc"), uistate.T("workflows.pyfDesc")),
		If(len(active) > 0, activeBlock),
		If(formVisible, form),
		If(msg.Get() != "", P(css.Class("err"), Attr("role", "alert"), msg.Get())),
		If(success.Get(), P(css.Class("ok"), Attr("role", "status"), uistate.T("workflows.pyfCreated"))),
		IfElse(formVisible,
			Button(css.Class("btn wf-panel-save"), Type("button"), OnClick(save), uistate.T("workflows.pyfSave")),
			Button(css.Class("data-btn wf-panel-save"), Type("button"), Attr("data-testid", "pyf-add-another"), OnClick(onShowForm), uistate.T("wfs.pyfAddAnother")),
		),
	)
}

// wfAccountPicker is the account picker every workflow form uses: the accounts
// grouped by kind, led by a "Choose account" entry that clears the choice.
func wfAccountPicker(id, label string, accounts []domain.Account, selected string, onChange func(string), testID string) ui.Node {
	return accountpicker.Picker(accountpicker.Props{
		ID: id, Label: label, Accounts: accounts, Selected: selected, OnChange: onChange,
		ClearLabel: uistate.T("workflows.pyfChooseAccount"), TestID: testID,
	})
}

// anyNodes widens a []ui.Node into []any for variadic element construction.
func anyNodes(ns []ui.Node) []any {
	out := make([]any, len(ns))
	for i, n := range ns {
		out[i] = n
	}
	return out
}

// sweepForm is the C184 surplus-sweep configuration card. It reads the current
// sweep prefs, lets the user enable/disable the sweep and choose the source
// account, destination account, and buffer floor.
//
// Its own component so all UseState/UseEvent hooks sit at stable render
// positions, satisfying the framework's no-hooks-in-loops rule.
func sweepForm(props savingsFormProps) ui.Node {
	base := props.Page.Currency
	dec := currency.Decimals(base)
	p := props.Page.Savings.Sweep

	enabled := ui.UseState(p.Enabled)
	fromID := ui.UseState(p.FromAccountID)
	toID := ui.UseState(p.ToAccountID)
	bufStr := ui.UseState(func() string {
		if p.Keep.Amount > 0 {
			return money.FormatMinor(p.Keep.Amount, dec)
		}
		return ""
	}())
	msg := ui.UseState("")
	saved := ui.UseState(false)

	onEnabled := ui.UseEvent(func(e ui.Event) {
		enabled.Set(e.IsChecked())
		msg.Set("")
		saved.Set(false)
	})
	// Plain callbacks for the account pickers, which own their own event hooks.
	onFrom := func(id string) {
		fromID.Set(id)
		msg.Set("")
		saved.Set(false)
	}
	onTo := func(id string) {
		toID.Set(id)
		msg.Set("")
		saved.Set(false)
	}
	onBuf := ui.UseEvent(func(v string) {
		bufStr.Set(v)
		msg.Set("")
		saved.Set(false)
	})

	save := func() {
		var buf int64
		raw := strings.TrimSpace(bufStr.Get())
		if raw != "" {
			v, err := money.ParseMinor(raw, dec)
			if err != nil || v < 0 {
				msg.Set(uistate.T("workflows.sweepBadBuffer"))
				return
			}
			buf = v
		}

		if problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) error {
			_, err := api.SetSweep(ctx, workflows.Sweep{Enabled: enabled.Get(), FromAccountID: fromID.Get(),
				ToAccountID: toID.Get(), Keep: money.New(buf, base)})
			return err
		}); problem != "" {
			msg.Set(problem)
			return
		}
		msg.Set("")
		saved.Set(true)
	}

	// All non-archived accounts are offered on both sides.
	accounts := pickable(props.Page.Accounts)

	bufPlaceholder := uistate.T("workflows.sweepBuffer", base)

	return Div(css.Class("wf-quick-panel"),
		H4(css.Class("wf-panel-title"), uistate.T("workflows.sweepTitle")),
		P(css.Class("wf-panel-desc"), uistate.T("workflows.sweepDesc")),
		P(css.Class("wf-hint"), uistate.T("wfs.bootNote")),
		Div(css.Class("wf-panel-enable"),
			Label(css.Class("checkbox-label"),
				Input(
					Type("checkbox"),
					Attr("aria-label", uistate.T("workflows.sweepEnable")),
					CheckedIf(enabled.Get()),
					OnChange(onEnabled),
				),
				Text(" "+uistate.T("workflows.sweepEnable")),
			),
		),
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), uistate.T("workflows.sweepFrom")),
			wfAccountPicker("wf-sweep-from", uistate.T("workflows.sweepFrom"), accounts, fromID.Get(), onFrom, ""),
		),
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), uistate.T("workflows.sweepTo")),
			wfAccountPicker("wf-sweep-to", uistate.T("workflows.sweepTo"), accounts, toID.Get(), onTo, ""),
		),
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), bufPlaceholder),
			Input(css.Class("field"), Attr("placeholder", bufPlaceholder), Attr("aria-label", bufPlaceholder),
				Attr("inputmode", "decimal"), OnInput(onBuf), uiw.FieldValue(bufStr.Get())),
		),
		If(msg.Get() != "", P(css.Class("err"), Attr("role", "alert"), msg.Get())),
		If(saved.Get(), P(css.Class("ok"), Attr("role", "status"), uistate.T("workflows.sweepSaved"))),
		Button(css.Class("btn wf-panel-save"), Type("button"), OnClick(save), uistate.T("workflows.sweepSave")),
	)
}

// roundUpForm is the C183 monthly round-up savings configuration card. It lets
// the user enable the round-up feature, choose the spending account to round up
// and the savings destination, and set the rounding granularity (nearest $1,
// $5, or $10).
//
// Its own component so all UseState/UseEvent hooks sit at stable render
// positions, satisfying the framework's no-hooks-in-loops rule.
func roundUpForm(props savingsFormProps) ui.Node {
	p := props.Page.Savings.RoundUp

	enabled := ui.UseState(p.Enabled)
	fromID := ui.UseState(p.FromAccountID)
	toID := ui.UseState(p.ToAccountID)
	granStr := ui.UseState(strconv.Itoa(p.Step))
	msg := ui.UseState("")
	saved := ui.UseState(false)

	onEnabled := ui.UseEvent(func(e ui.Event) {
		enabled.Set(e.IsChecked())
		msg.Set("")
		saved.Set(false)
	})
	// Plain callbacks for the account pickers, which own their own event hooks.
	onFrom := func(id string) {
		fromID.Set(id)
		msg.Set("")
		saved.Set(false)
	}
	onTo := func(id string) {
		toID.Set(id)
		msg.Set("")
		saved.Set(false)
	}
	onGran := ui.UseEvent(func(e ui.Event) {
		granStr.Set(e.GetValue())
		msg.Set("")
		saved.Set(false)
	})

	save := func() {
		step, _ := strconv.Atoi(granStr.Get())
		if problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) error {
			_, err := api.SetRoundUp(ctx, workflows.RoundUp{Enabled: enabled.Get(), FromAccountID: fromID.Get(),
				ToAccountID: toID.Get(), Step: step})
			return err
		}); problem != "" {
			msg.Set(problem)
			return
		}
		msg.Set("")
		saved.Set(true)
	}

	// All non-archived accounts are offered on both sides.
	accounts := pickable(props.Page.Accounts)

	return Div(css.Class("wf-quick-panel"),
		H4(css.Class("wf-panel-title"), uistate.T("workflows.roundUpTitle")),
		P(css.Class("wf-panel-desc"), uistate.T("workflows.roundUpDesc")),
		P(css.Class("wf-hint"), uistate.T("wfs.bootNote")),
		Div(css.Class("wf-panel-enable"),
			Label(css.Class("checkbox-label"),
				Input(
					Type("checkbox"),
					Attr("aria-label", uistate.T("workflows.roundUpEnable")),
					CheckedIf(enabled.Get()),
					OnChange(onEnabled),
				),
				Text(" "+uistate.T("workflows.roundUpEnable")),
			),
		),
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), uistate.T("workflows.roundUpFrom")),
			wfAccountPicker("wf-roundup-from", uistate.T("workflows.roundUpFrom"), accounts, fromID.Get(), onFrom, ""),
		),
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), uistate.T("workflows.roundUpTo")),
			wfAccountPicker("wf-roundup-to", uistate.T("workflows.roundUpTo"), accounts, toID.Get(), onTo, ""),
		),
		Label(css.Class("fld-field"),
			Span(css.Class("fld-lbl"), uistate.T("workflows.roundUpGran")),
			Select(css.Class("field"), Attr("aria-label", uistate.T("workflows.roundUpGran")), OnChange(onGran),
				Option(Value("1"), SelectedIf(granStr.Get() == "1"), uistate.T("workflows.roundUpGranDollar")),
				Option(Value("5"), SelectedIf(granStr.Get() == "5"), uistate.T("workflows.roundUpGranFive")),
				Option(Value("10"), SelectedIf(granStr.Get() == "10"), uistate.T("workflows.roundUpGranTen")),
			),
		),
		If(msg.Get() != "", P(css.Class("err"), Attr("role", "alert"), msg.Get())),
		If(saved.Get(), P(css.Class("ok"), Attr("role", "status"), uistate.T("workflows.roundUpSaved"))),
		Button(css.Class("btn wf-panel-save"), Type("button"), OnClick(save), uistate.T("workflows.roundUpSave")),
	)
}

type addWorkflowFormProps struct {
	Page    workflows.OldPage
	Refresh func()
	Editing *workflows.OldDraft
	OnDone  func()
}

// addWorkflowForm builds or edits a workflow: name, trigger, schedule cadence
// and next run day, optional condition, and actions assembled one at a time. A
// single stable component so its many form hooks never run inside a loop.
func addWorkflowForm(props addWorkflowFormProps) ui.Node {
	loadedID := ui.UseState("")
	editStamp := ui.UseState(kernel.Stamp(""))
	editEnabled := ui.UseState(true)
	draftID := ui.UseState(kernel.NewID())
	name := ui.UseState("")
	trigger := ui.UseState(string(workflow.TriggerManual))
	cadence := ui.UseState(string(domain.CadenceMonthly))
	firstDay := ui.UseState("")
	condition := ui.UseState("")
	actions := ui.UseState([]workflows.OldAction(nil))
	draftKind := ui.UseState(string(workflow.ActionCreateTask))
	draftText := ui.UseState("")
	draftCat := ui.UseState("")
	draftFrom := ui.UseState("")
	draftTo := ui.UseState("")
	draftAmt := ui.UseState("")
	msg := ui.UseState("")

	resetForm := func() {
		loadedID.Set("")
		editStamp.Set(kernel.Stamp(""))
		editEnabled.Set(true)
		draftID.Set(kernel.NewID())
		name.Set("")
		trigger.Set(string(workflow.TriggerManual))
		cadence.Set(string(domain.CadenceMonthly))
		firstDay.Set("")
		condition.Set("")
		actions.Set(nil)
		draftText.Set("")
		draftCat.Set("")
		draftFrom.Set("")
		draftTo.Set("")
		draftAmt.Set("")
		msg.Set("")
	}
	if props.Editing != nil && props.Editing.ID != loadedID.Get() {
		e := props.Editing
		loadedID.Set(e.ID)
		editStamp.Set(e.Stamp)
		editEnabled.Set(e.Enabled)
		draftID.Set(e.ID)
		name.Set(e.Name)
		trigger.Set(string(e.Trigger))
		cad := string(e.Cadence)
		if cad == "" {
			cad = string(domain.CadenceMonthly)
		}
		cadence.Set(cad)
		if !e.FirstDay.IsZero() {
			firstDay.Set(e.FirstDay.Format(time.DateOnly))
		} else {
			firstDay.Set("")
		}
		condition.Set(e.Condition)
		actions.Set(slices.Clone(e.Actions))
		draftText.Set("")
		draftCat.Set("")
		draftFrom.Set("")
		draftTo.Set("")
		draftAmt.Set("")
		msg.Set("")
	}

	onName := ui.UseEvent(func(v string) { name.Set(v) })
	onTrigger := ui.UseEvent(func(v string) {
		trigger.Set(v)
		// Keep the drafted action legal for the new trigger: the three
		// transaction-mutating actions only exist on txn-added; transfers are
		// forbidden ON txn-added (loop guard).
		k := workflow.ActionKind(draftKind.Get())
		txnOnly := k == workflow.ActionSetCategory || k == workflow.ActionAddTag || k == workflow.ActionFlagReview
		if (txnOnly && v != string(workflow.TriggerTxnAdded)) ||
			(k == workflow.ActionTransfer && v == string(workflow.TriggerTxnAdded)) ||
			(k == workflow.ActionAgentRun && v == string(workflow.TriggerTxnAdded)) {
			draftKind.Set(string(workflow.ActionCreateTask))
		}
	})
	onCadence := ui.UseEvent(func(v string) { cadence.Set(v) })
	onFirstDay := ui.UseEvent(func(v string) { firstDay.Set(v) })
	onCondition := ui.UseEvent(func(v string) { condition.Set(v) })
	cancelEdit := ui.UseEvent(Prevent(func() {
		resetForm()
		if props.OnDone != nil {
			props.OnDone()
		}
	}))
	onDraftKind := ui.UseEvent(func(v string) { draftKind.Set(v) })
	onDraftText := ui.UseEvent(func(v string) { draftText.Set(v) })
	onDraftCat := ui.UseEvent(func(e ui.Event) { draftCat.Set(e.GetValue()) })
	onDraftFrom := func(id string) { draftFrom.Set(id) }
	onDraftTo := func(id string) { draftTo.Set(id) }
	onDraftAmt := ui.UseEvent(func(v string) { draftAmt.Set(v) })

	nameOf := func(accountID string) string {
		for _, a := range props.Page.Accounts {
			if a.ID == accountID {
				return a.Name
			}
		}
		return ""
	}

	// buildDraft turns the current action-builder fields into an Action, reporting
	// whether it's complete enough to add (so an empty draft isn't staged, and a
	// half-filled one gives a reason rather than failing silently).
	buildDraft := func() (workflows.OldAction, bool) {
		a := workflows.OldAction{Kind: workflow.ActionKind(draftKind.Get())}
		text := strings.TrimSpace(draftText.Get())
		switch a.Kind {
		case workflow.ActionCreateTask:
			a.Title = text
			return a, text != ""
		case workflow.ActionNotify:
			a.Message = text
			return a, text != ""
		case workflow.ActionAgentRun:
			a.Question = text
			return a, text != ""
		case workflow.ActionAddTag:
			a.Tag = text
			return a, text != ""
		case workflow.ActionSetCategory:
			a.CategoryID = draftCat.Get()
			return a, a.CategoryID != ""
		case workflow.ActionTransfer:
			a.FromAccountID, a.From = draftFrom.Get(), nameOf(draftFrom.Get())
			a.ToAccountID, a.To = draftTo.Get(), nameOf(draftTo.Get())
			cur := currencyOf(props.Page, a.FromAccountID)
			amt, err := money.ParseMinor(strings.TrimSpace(draftAmt.Get()), currency.Decimals(cur))
			a.Amount = money.New(amt, cur)
			return a, err == nil && amt > 0 && a.FromAccountID != "" && a.ToAccountID != "" && a.FromAccountID != a.ToAccountID
		default: // The others need no value.
			return a, true
		}
	}
	addAction := func() {
		a, ok := buildDraft()
		if !ok {
			msg.Set(uistate.T("workflows.actionNeedsValue"))
			return
		}
		actions.Set(append(slices.Clone(actions.Get()), a))
		draftText.Set("")
		draftCat.Set("")
		draftFrom.Set("")
		draftTo.Set("")
		draftAmt.Set("")
		msg.Set("")
	}
	// Drop a staged action before saving, so a mistaken one doesn't force starting
	// the whole workflow over (C65).
	removeAction := func(i int) {
		cur := actions.Get()
		if i < 0 || i >= len(cur) {
			return
		}
		actions.Set(slices.Delete(slices.Clone(cur), i, i+1))
	}
	// draft is the form as it stands. It folds in a still-pending action the user typed but didn't
	// click "Add action" for, so a filled-but-unstaged action isn't silently lost (C37).
	var nextDay time.Time
	if raw := strings.TrimSpace(firstDay.Get()); raw != "" {
		nextDay, _ = time.Parse(time.DateOnly, raw)
	}
	isEditing := loadedID.Get() != ""
	draft := workflows.OldDraft{ID: draftID.Get(), Stamp: editStamp.Get(), Name: name.Get(), Enabled: editEnabled.Get(),
		Trigger: workflow.TriggerKind(trigger.Get()), Cadence: domain.RecurringCadence(cadence.Get()), FirstDay: nextDay,
		Condition: condition.Get(), Actions: slices.Clone(actions.Get())}
	if a, ok := buildDraft(); ok {
		draft.Actions = append(draft.Actions, a)
	}
	save := func() {
		if problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) error {
			if isEditing {
				_, err := api.Edit(ctx, draft)
				return err
			}
			_, err := api.Add(ctx, draft)
			return err
		}); problem != "" {
			msg.Set(problem)
			return
		}
		agreeToQuestions(draft.Actions)
		resetForm()
		if props.OnDone != nil {
			props.OnDone()
		}
		if props.Refresh != nil {
			props.Refresh()
		}
	}

	// The action parameter control depends on the chosen action kind.
	var paramControl ui.Node
	switch workflow.ActionKind(draftKind.Get()) {
	case workflow.ActionSetCategory:
		opts := []ui.Node{Option(Value(""), uistate.T("workflows.chooseCategory"))}
		for _, c := range props.Page.Categories {
			opts = append(opts, Option(Value(c.ID), SelectedIf(draftCat.Get() == c.ID), c.Name))
		}
		paramControl = Select(css.Class("field"), OnChange(onDraftCat), opts)
	case workflow.ActionTransfer:
		accounts := pickable(props.Page.Accounts)
		amtLabel := uistate.T("wfs.transferAmount", currencyOf(props.Page, draftFrom.Get()))
		paramControl = Fragment(
			Label(css.Class("fld-field"),
				Span(css.Class("fld-lbl"), uistate.T("wfs.transferFrom")),
				wfAccountPicker("wf-draft-transfer-from", uistate.T("wfs.transferFrom"), accounts, draftFrom.Get(), onDraftFrom, "wf-draft-transfer-from")),
			Label(css.Class("fld-field"),
				Span(css.Class("fld-lbl"), uistate.T("wfs.transferTo")),
				wfAccountPicker("wf-draft-transfer-to", uistate.T("wfs.transferTo"), accounts, draftTo.Get(), onDraftTo, "wf-draft-transfer-to")),
			Label(css.Class("fld-field"),
				Span(css.Class("fld-lbl"), amtLabel),
				Input(css.Class("field"), Attr("data-testid", "wf-draft-transfer-amount"), Attr("placeholder", amtLabel), Attr("aria-label", amtLabel),
					Attr("inputmode", "decimal"), OnInput(onDraftAmt), uiw.FieldValue(draftAmt.Get()))),
		)
	case workflow.ActionApplyRules, workflow.ActionFlagReview, workflow.ActionPostRecurring, workflow.ActionFlagBudgetOver:
		paramControl = P(css.Class("muted"), uistate.T("workflows.noParam"))
	case workflow.ActionAgentRun:
		// A question needs room to be written; the one-line box the other text
		// actions use turns a two-sentence prompt into a scrolling slit. The note
		// under it states the two things that surprise people: it costs a call, and
		// the answer waits in the assistant rather than arriving as a change.
		paramControl = Fragment(
			Label(css.Class("fld-field"),
				Span(css.Class("fld-lbl"), uistate.T("workflows.agentPromptLabel")),
				uiw.TextAreaInput(uiw.TextFieldProps{
					Rows:        "3",
					Placeholder: uistate.T("workflows.agentPromptPlaceholder"),
					AriaLabel:   uistate.T("workflows.agentPromptLabel"),
					OnInput:     onDraftText,
					Value:       draftText.Get(),
				})),
			P(css.Class("wf-hint"), uistate.T("workflows.agentRunHint")),
		)
	default: // createTask / notify / addTag
		paramControl = Input(css.Class("field"), Attr("placeholder", uistate.T("workflows.actionText")),
			Attr("aria-label", uistate.T("workflows.actionText")), OnInput(onDraftText), uiw.FieldValue(draftText.Get()))
	}

	// Rendered list of staged actions.
	var staged []ui.Node
	for i, a := range actions.Get() {
		staged = append(staged, ui.CreateElement(stagedActionRow, stagedActionRowProps{
			Label: actionLabel(a), Index: i, OnRemove: removeAction,
		}))
	}

	// insertVar appends a workflow condition variable token to the condition
	// input. Each variable gets its own component (condVarButton) so the handler
	// hook lives at a stable position — never called inside a loop (framework
	// gotcha). The insert callback is a plain func passed as a prop.
	insertVar := func(v string) {
		cur := condition.Get()
		if cur != "" {
			condition.Set(cur + " " + v)
		} else {
			condition.Set(v)
		}
	}

	// The footprint: read the draft back as one plain-English sentence so the
	// user can check their automation before saving it.
	when := uistate.T("wfs.whenManual")
	switch workflow.TriggerKind(trigger.Get()) {
	case workflow.TriggerTxnAdded:
		when = uistate.T("wfs.whenTxn")
	case workflow.TriggerScheduled:
		switch domain.RecurringCadence(cadence.Get()) {
		case domain.CadenceWeekly:
			when = uistate.T("wfs.whenWeekly")
		case domain.CadenceQuarterly:
			when = uistate.T("wfs.whenQuarterly")
		case domain.CadenceYearly:
			when = uistate.T("wfs.whenYearly")
		default:
			when = uistate.T("wfs.whenMonthly")
		}
	case workflow.TriggerBudgetExceeded:
		when = uistate.T("wfs.whenBudget")
	case workflow.TriggerGoalReached:
		when = uistate.T("wfs.whenGoal")
	case workflow.TriggerBillDue:
		when = uistate.T("wfs.whenBill")
	}
	// Live sanity-check of the condition draft: a typo, an unknown variable, or a txn_* variable on a
	// non-transaction trigger warns HERE instead of surfacing later as a failed run.
	var check workflows.Check
	condWarn := ""
	if strings.TrimSpace(draft.Condition) != "" {
		doWorkflow(func(ctx context.Context, api workflows.OldAPI) (err error) {
			check, err = api.Check(ctx, draft)
			return err
		})
		if i := slices.IndexFunc(check.Problems, func(p kernel.Problem) bool { return p.Field == "condition" }); i >= 0 {
			condWarn = problemText(check.Problems[i])
		}
	}
	footActs := draft.Actions
	sentence := when
	rawCond := ""
	if c := strings.TrimSpace(condition.Get()); c != "" {
		// Plain English wherever the condition can be confidently translated;
		// the raw formula stays visible beneath as the auditable form.
		if eng, ok := wfCondEnglish(check.Clause); ok {
			sentence += ", " + uistate.T("wfs.ifPart", eng)
			rawCond = c
		} else {
			sentence += ", " + uistate.T("wfs.ifPart", c)
		}
	}
	footKids := []any{css.Class("fld-foot"),
		Span(css.Class("fld-foot-title"), uistate.T("wfs.footTitle")),
	}
	if len(footActs) == 0 {
		footKids = append(footKids, P(css.Class("fld-foot-line"), sentence+" "+uistate.T("wfs.thenNothing")))
	} else {
		footKids = append(footKids, P(css.Class("fld-foot-line"), sentence+", "+uistate.T("wfs.thenPart")))
		for _, a := range footActs {
			footKids = append(footKids, P(css.Class("fld-foot-line"), "• "+actionLabel(a)))
		}
	}
	if rawCond != "" {
		footKids = append(footKids, Span(css.Class("wf-foot-raw"), rawCond))
	}

	fld := func(lbl string, control ui.Node) ui.Node {
		return Label(css.Class("fld-field"), Span(css.Class("fld-lbl"), lbl), control)
	}

	saveLabel := uistate.T("workflows.save")
	if isEditing {
		saveLabel = uistate.T("action.save")
	}
	return Div(css.Class("wf-composer"), Attr("data-testid", "wf-composer"),
		H3(css.Class("wf-comp-title"), uistate.T("workflows.create")),
		P(css.Class("wf-comp-lede"), uistate.T("wfs.compLede")),
		fld(uistate.T("workflows.name"),
			Input(css.Class("field"), Attr("data-testid", "wf-draft-name"), Attr("placeholder", uistate.T("workflows.name")), Attr("aria-label", uistate.T("workflows.name")), OnInput(onName), uiw.FieldValue(name.Get()))),
		fld(uistate.T("workflows.triggerLabel"),
			Select(css.Class("field"), Attr("data-testid", "wf-draft-trigger"), Attr("aria-label", uistate.T("workflows.triggerLabel")), OnChange(onTrigger),
				Option(Value(string(workflow.TriggerManual)), SelectedIf(trigger.Get() == string(workflow.TriggerManual)), uistate.T("workflows.triggerManual")),
				Option(Value(string(workflow.TriggerTxnAdded)), SelectedIf(trigger.Get() == string(workflow.TriggerTxnAdded)), uistate.T("workflows.triggerTxn")),
				Option(Value(string(workflow.TriggerScheduled)), SelectedIf(trigger.Get() == string(workflow.TriggerScheduled)), uistate.T("workflows.triggerScheduled")),
				Option(Value(string(workflow.TriggerBudgetExceeded)), SelectedIf(trigger.Get() == string(workflow.TriggerBudgetExceeded)), uistate.T("workflows.triggerBudgetExceeded")),
				Option(Value(string(workflow.TriggerGoalReached)), SelectedIf(trigger.Get() == string(workflow.TriggerGoalReached)), uistate.T("workflows.triggerGoalReached")),
				Option(Value(string(workflow.TriggerBillDue)), SelectedIf(trigger.Get() == string(workflow.TriggerBillDue)), uistate.T("workflows.triggerBillDue")),
			)),
		If(trigger.Get() == string(workflow.TriggerScheduled), Fragment(
			fld(uistate.T("wfs.cadence"),
				Select(css.Class("field"), Attr("data-testid", "wf-draft-cadence"), Attr("aria-label", uistate.T("wfs.cadence")), OnChange(onCadence),
					Option(Value(string(domain.CadenceWeekly)), SelectedIf(cadence.Get() == string(domain.CadenceWeekly)), uistate.T("workflows.cadenceWeekly")),
					Option(Value(string(domain.CadenceMonthly)), SelectedIf(cadence.Get() == string(domain.CadenceMonthly)), uistate.T("workflows.cadenceMonthly")),
					Option(Value(string(domain.CadenceQuarterly)), SelectedIf(cadence.Get() == string(domain.CadenceQuarterly)), uistate.T("workflows.cadenceQuarterly")),
					Option(Value(string(domain.CadenceYearly)), SelectedIf(cadence.Get() == string(domain.CadenceYearly)), uistate.T("workflows.cadenceYearly")),
				)),
			fld(uistate.T("wfs.firstDay"),
				Input(css.Class("field"), Type("date"), Attr("data-testid", "wf-draft-firstday"), Attr("aria-label", uistate.T("wfs.firstDay")), OnInput(onFirstDay), uiw.FieldValue(firstDay.Get()))),
		)),
		fld(uistate.T("workflows.conditionLabel"),
			Input(css.Class("field"), Attr("placeholder", uistate.T("wfs.condPlaceholder")), Attr("aria-label", uistate.T("workflows.conditionLabel")), OnInput(onCondition), uiw.FieldValue(condition.Get()))),
		If(condWarn != "", P(css.Class("wf-cond-warn"), Attr("role", "status"), Attr("data-testid", "wf-cond-warn"), uistate.T("wfs.condWarn", condWarn))),
		// Inline variable reference for the condition formula (C65): the four
		// txn_* chips (each its own component so its OnClick hook never runs
		// inside a variable-length loop), plus an insert-any-variable dropdown
		// over the FULL engine surface the runners evaluate — custom fields,
		// molecules, budget/goal figures included.
		Div(css.Class("wf-cond-help"),
			P(css.Class("wf-hint"), uistate.T("workflows.conditionHint")),
			Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap15),
				ui.CreateElement(condVarButton, condVarButtonProps{Token: "txn_abs", Desc: uistate.T("workflows.varTxnAbs"), OnInsert: insertVar}),
				ui.CreateElement(condVarButton, condVarButtonProps{Token: "txn_amount", Desc: uistate.T("workflows.varTxnAmount"), OnInsert: insertVar}),
				ui.CreateElement(condVarButton, condVarButtonProps{Token: "txn_payee", Desc: uistate.T("workflows.varTxnPayee"), OnInsert: insertVar}),
				ui.CreateElement(condVarButton, condVarButtonProps{Token: "txn_category", Desc: uistate.T("workflows.varTxnCategory"), OnInsert: insertVar}),
			),
			ui.CreateElement(wfVarInsert, wfVarInsertProps{Variables: props.Page.Variables,
				Transaction: draft.Trigger == workflow.TriggerTxnAdded, OnInsert: insertVar}),
			P(css.Class("wf-hint"), uistate.T("workflows.conditionExamples")),
		),
		Div(css.Class("wf-actions-head"), Span(css.Class("fld-lbl"), uistate.T("wfs.actionsHead"))),
		fld(uistate.T("workflows.actionTypeLabel"),
			// The option set follows the trigger: setCategory/addTag/flagReview
			// mutate the TRIGGERING transaction and only exist on txn-added;
			// transfer is forbidden on txn-added (loop guard) — offering an
			// illegal combination just to reject it at save is worse.
			Select(css.Class("field"), Attr("data-testid", "wf-draft-action"), Attr("aria-label", uistate.T("workflows.actionTypeLabel")), OnChange(onDraftKind),
				Option(Value(string(workflow.ActionCreateTask)), SelectedIf(draftKind.Get() == string(workflow.ActionCreateTask)), uistate.T("workflows.actCreateTask")),
				If(trigger.Get() == string(workflow.TriggerTxnAdded), Fragment(
					Option(Value(string(workflow.ActionSetCategory)), SelectedIf(draftKind.Get() == string(workflow.ActionSetCategory)), uistate.T("workflows.actSetCategory")),
					Option(Value(string(workflow.ActionAddTag)), SelectedIf(draftKind.Get() == string(workflow.ActionAddTag)), uistate.T("workflows.actAddTag")),
					Option(Value(string(workflow.ActionFlagReview)), SelectedIf(draftKind.Get() == string(workflow.ActionFlagReview)), uistate.T("workflows.actFlagReview")),
				)),
				Option(Value(string(workflow.ActionApplyRules)), SelectedIf(draftKind.Get() == string(workflow.ActionApplyRules)), uistate.T("workflows.actApplyRules")),
				Option(Value(string(workflow.ActionNotify)), SelectedIf(draftKind.Get() == string(workflow.ActionNotify)), uistate.T("workflows.actNotify")),
				Option(Value(string(workflow.ActionPostRecurring)), SelectedIf(draftKind.Get() == string(workflow.ActionPostRecurring)), uistate.T("workflows.actPostRecurring")),
				Option(Value(string(workflow.ActionFlagBudgetOver)), SelectedIf(draftKind.Get() == string(workflow.ActionFlagBudgetOver)), uistate.T("workflows.actFlagBudgetOver")),
				If(trigger.Get() != string(workflow.TriggerTxnAdded),
					Option(Value(string(workflow.ActionTransfer)), SelectedIf(draftKind.Get() == string(workflow.ActionTransfer)), uistate.T("wfs.actTransfer"))),
				// AG5: a saved question for the assistant. Offered on scheduled and
				// manual triggers only — asking on every transaction would place a
				// paid call per row, which is a bill, not a feature.
				If(trigger.Get() != string(workflow.TriggerTxnAdded),
					Option(Value(string(workflow.ActionAgentRun)), SelectedIf(draftKind.Get() == string(workflow.ActionAgentRun)), uistate.T("workflows.actAgentRun"))),
			)),
		Div(css.Class("wf-param"), paramControl),
		P(css.Class("wf-hint"), uistate.T("wfs.tmplHint")),
		Button(css.Class("btn btn-sm wf-addaction"), Type("button"), OnClick(addAction), uistate.T("workflows.addAction")),
		If(len(staged) > 0, Div(css.Class("wf-staged"), staged)),
		Div(footKids...),
		If(msg.Get() != "", P(css.Class("err"), Attr("role", "alert"), msg.Get())),
		Button(css.Class("btn btn-primary wf-save"), Type("button"), OnClick(save), saveLabel),
		If(isEditing, Button(css.Class("btn"), Type("button"), Attr("data-testid", "wf-cancel-edit"), OnClick(cancelEdit), uistate.T("action.cancel"))),
	)
}

type workflowRowProps struct {
	Row     workflows.OldRow
	Refresh func()
	OnEdit  func(workflows.OldDraft)
}

// workflowRow is one automation's ledger row: a status dot, the name, its
// trigger · condition · action summary, dry-run-first controls, and a ⋯ menu
// (enable/disable, edit, diagram, delete behind a two-step inline confirm).
// The last run's planned/applied effects show beneath. Its own component so
// the action hooks and the result state stay stable across the list.
func workflowRow(props workflowRowProps) ui.Node {
	w := props.Row.Draft
	runID := ui.UseState(kernel.NewID())
	last := ui.UseState((*workflows.OldRun)(nil))
	preview := ui.UseState(false)
	lastErr := ui.UseState("")
	editErr := ui.UseState("")
	showDiagram := ui.UseState(false)
	editing := ui.UseState(false)
	confirming := ui.UseState(false)
	editName := ui.UseState(w.Name)
	editCond := ui.UseState(w.Condition)
	onEditName := ui.UseEvent(func(v string) { editName.Set(v) })
	onEditCond := ui.UseEvent(func(v string) { editCond.Set(v) })
	ask := ui.UseEvent(Prevent(func() {
		confirming.Set(true)
		fldFocusSoon("#wf-keep-" + w.ID)
	}))
	keep := ui.UseEvent(Prevent(func() {
		confirming.Set(false)
		fldFocusSoon("#wf-menu-" + w.ID + " button")
	}))
	startEdit := ui.UseEvent(Prevent(func() {
		if props.OnEdit != nil {
			props.OnEdit(w)
			return
		}
		editName.Set(w.Name)
		editCond.Set(w.Condition)
		editErr.Set("")
		editing.Set(true)
	}))
	cancelEdit := ui.UseEvent(Prevent(func() { editing.Set(false) }))
	saveEdit := ui.UseEvent(Prevent(func() {
		changed := w
		changed.Name, changed.Condition = editName.Get(), editCond.Get()
		problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) error {
			_, err := api.Edit(ctx, changed)
			return err
		})
		editErr.Set(problem)
		if problem != "" {
			return
		}
		editing.Set(false)
		if props.Refresh != nil {
			props.Refresh()
		}
	}))

	// show keeps the outcome of a command on the row: the reason why it was refused, or what it did.
	show := func(problem string, run *workflows.OldRun) {
		lastErr.Set(problem)
		last.Set(run)
		if problem == "" && props.Refresh != nil {
			props.Refresh()
		}
	}
	// A workflow that waits for a transaction is previewed on the latest one. It cannot be run by
	// hand, because there is nothing it would be about.
	dryRun := func() {
		var run workflows.OldRun
		problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) (err error) {
			run, err = api.Preview(ctx, w.ID)
			return err
		})
		preview.Set(true)
		show(problem, &run)
	}
	runNow := func() {
		agreeToQuestions(w.Actions)
		var ran workflows.OldRan
		problem := doWorkflow(func(ctx context.Context, api workflows.OldAPI) (err error) {
			ran, err = api.Run(ctx, runID.Get(), w.ID)
			return err
		})
		preview.Set(false)
		if problem != "" || len(ran.Runs) == 0 {
			show(problem, nil)
			return
		}
		runID.Set(kernel.NewID())
		show("", &ran.Runs[0])
	}
	toggle := func() {
		if !w.Enabled {
			agreeToQuestions(w.Actions)
		}
		show(doWorkflow(func(ctx context.Context, api workflows.OldAPI) error {
			_, err := api.SetEnabled(ctx, w.ID, !w.Enabled)
			return err
		}), nil)
	}
	del := func() {
		show(doWorkflow(func(ctx context.Context, api workflows.OldAPI) error {
			_, err := api.Remove(ctx, w.ID)
			return err
		}), nil)
	}

	if editing.Get() {
		return Div(css.Class("row-edit"),
			Form(css.Class("form-grid"), OnSubmit(saveEdit),
				labeledField(uistate.T("workflows.name"),
					Input(css.Class("field"), Attr("aria-label", uistate.T("workflows.name")), OnInput(onEditName), uiw.FieldValue(editName.Get()))),
				labeledField(uistate.T("workflows.conditionLabel"),
					Input(css.Class("field"), Attr("aria-label", uistate.T("workflows.conditionLabel")), Placeholder(uistate.T("workflows.condition")), OnInput(onEditCond), uiw.FieldValue(editCond.Get()))),
				Button(css.Class("btn btn-primary"), Type("submit"), uistate.T("action.save")),
				Button(css.Class("btn"), Type("button"), OnClick(cancelEdit), uistate.T("action.cancel")),
			),
			If(editErr.Get() != "", P(css.Class("err"), Attr("role", "alert"), editErr.Get())),
		)
	}

	enableLabel := uistate.T("workflows.enable")
	if w.Enabled {
		enableLabel = uistate.T("workflows.disable")
	}
	diagramLabel := uistate.T("wfs.diagramShow")
	if showDiagram.Get() {
		diagramLabel = uistate.T("wfs.diagramHide")
	}

	var result ui.Node = Fragment()
	if e := lastErr.Get(); e != "" {
		result = P(css.Class("wf-result-err"), Attr("role", "alert"), uistate.T("wfs.runErr", e))
	} else if r := last.Get(); r != nil {
		if !r.Matched && !preview.Get() {
			result = P(css.Class("wf-result-quiet"), uistate.T("workflows.noMatch"))
		} else if !r.Matched {
			result = P(css.Class("wf-result-quiet"), uistate.T("workflows.dryNoMatch"))
		} else {
			var lines []ui.Node
			for _, e := range r.Effects {
				lines = append(lines, Div(css.Class("wf-result-line"), "• "+effectLabel(e)))
			}
			head := uistate.T("workflows.applied")
			if preview.Get() {
				head = uistate.T("workflows.wouldDo")
			}
			if len(r.Effects) > 0 && r.Idle() {
				// "DONE" would oversell a run that changed nothing.
				head = uistate.T("wfs.nothingHead")
			}
			var note ui.Node = Fragment()
			if preview.Get() && w.Trigger == workflow.TriggerTxnAdded {
				note = Div(css.Class("wf-result-line", tw.TextDim), uistate.T("wfs.dryPreviewTxn"))
			}
			result = Div(css.Class("wf-result"), Span(css.Class("wf-result-head"), head), note, Div(lines))
		}
	}

	rowCls := "wf-row"
	if !w.Enabled {
		rowCls += " is-off"
	}

	dot := Span(css.Class("wf-dot"), Attr("aria-hidden", "true"))
	condPart := Fragment()
	if w.Condition != "" {
		// Plain English where translatable (raw formula kept as the hover title);
		// otherwise the raw expression in mono.
		if eng, ok := wfCondEnglish(props.Row.Clause); ok {
			condPart = Fragment(Span(css.Class("wf-meta-sep"), " · "),
				Span(Attr("title", w.Condition), uistate.T("wfs.ifPart", eng)))
		} else {
			condPart = Fragment(Span(css.Class("wf-meta-sep"), " · "), Span(css.Class("wf-cond"), "if "+w.Condition))
		}
	}

	return Div(ClassStr(rowCls),
		Div(css.Class("wf-row-head"),
			dot,
			Div(css.Class("wf-row-main"),
				Div(css.Class("wf-row-top"),
					Span(css.Class("wf-name"), w.Name),
					If(!w.Enabled, Span(css.Class("wman-hidden-tag"), uistate.T("wfs.disabledTag"))),
				),
				Div(css.Class("wf-meta"),
					Span(triggerLabel(w.Trigger)),
					condPart,
					Span(css.Class("wf-meta-sep"), " · "),
					Span(actionsLabel(len(w.Actions))),
				),
			),
			Div(css.Class("wf-row-actions"),
				// Dry run first — simulation is the safe default instinct (G19).
				Button(css.Class("data-btn wf-dry"), Type("button"), OnClick(dryRun), uistate.T("workflows.dryRun")),
				// Run now only while the workflow is ON (off means quiet) and
				// only when a manual run can DO something — a txn-added workflow
				// has no transaction in a manual run, so it gets Dry run (which
				// previews against the latest transaction) but no live button.
				If(props.Row.CanRun,
					Button(css.Class("data-btn"), Type("button"), OnClick(runNow), uistate.T("workflows.runNow"))),
				If(!confirming.Get(),
					uiw.KebabMenu(uiw.KebabMenuProps{
						ID:           "wf-menu-" + w.ID,
						ToggleTestID: "wf-menu-btn-" + w.ID,
						Items: []ui.Node{
							Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"), OnClick(toggle), enableLabel),
							Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"), OnClick(startEdit), uistate.T("action.edit")),
							Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"), OnClick(func() { showDiagram.Set(!showDiagram.Get()) }), diagramLabel),
							Button(css.Class("add-item danger"), Type("button"), Attr("role", "menuitem"), Attr("data-testid", "wf-delete-btn-"+w.ID), OnClick(ask), uistate.T("action.delete")),
						},
					})),
			),
		),
		If(confirming.Get(), Div(css.Class("fld-confirm"), Attr("role", "alert"),
			Span(css.Class("fld-confirm-msg"), uistate.T("wfs.deleteWarn")),
			Button(css.Class("fld-confirm-del"), Type("button"), OnClick(del), uistate.T("wfs.deleteYes")),
			Button(css.Class("fld-confirm-keep"), Type("button"), Attr("id", "wf-keep-"+w.ID), OnClick(keep), uistate.T("fld.deleteNo")),
		)),
		If(len(props.Row.Problems) > 0, P(css.Class("wf-cond-warn"), Attr("role", "status"), problemTexts(props.Row.Problems))),
		result,
		// A Mermaid flowchart of this workflow: trigger → condition → actions (C70),
		// collapsed behind the ⋯ menu (GI3: four open diagrams once buried the page).
		If(showDiagram.Get(),
			uiw.Mermaid(uiw.MermaidProps{
				Source: mermaid.FromWorkflow(diagramOf(w)),
				Class:  tw.Fold(tw.Mt2),
				Label:  uistate.T("workflows.flowchartOf", w.Name),
			}),
		),
	)
}

type workflowHistoryProps struct{ Runs []workflows.OldRun }

// workflowHistory shows the most recent runs (newest first).
func workflowHistory(props workflowHistoryProps) ui.Node {
	runs := props.Runs
	if len(runs) == 0 {
		return Fragment()
	}
	var rows []ui.Node
	for i, r := range runs {
		if i >= 12 {
			break
		}
		name := r.Workflow
		if name == "" {
			name = uistate.T("workflows.deleted")
		}
		when := uistate.LoadPrefs().FormatDate(r.At)
		if !r.DayOnly {
			when += " " + r.At.Format("3:04 PM")
		}
		effWord := uistate.T("workflows.effectsWord")
		if len(r.Effects) == 1 {
			effWord = uistate.T("wfs.effectWord")
		}
		rows = append(rows, Div(css.Class("wf-hist-row"),
			Span(css.Class("wf-hist-name"), name),
			Span(css.Class("wf-hist-meta"), when+" · "+strconv.Itoa(len(r.Effects))+" "+effWord),
		))
	}
	return Div(css.Class("wf-history"),
		Div(css.Class("wf-sec-head"), H3(css.Class("wf-sec-title"), uistate.T("workflows.history"))),
		Div(css.Class("wf-hist-rows"), rows),
	)
}

// --- label helpers ---

// wfCondEnglish renders a condition that compares one variable with one value as plain
// English ("the amount is over 200", `the payee contains "uber"`) so the
// composer footprint and registry rows don't ask users to decode code. Without a
// clause it returns ok=false and the caller falls back to the raw expression.
func wfCondEnglish(clause *workflows.OldClause) (string, bool) {
	if clause == nil {
		return "", false
	}
	subject := map[string]string{
		"txn_abs":      uistate.T("wfs.subjAbs"),
		"txn_amount":   uistate.T("wfs.subjAmount"),
		"txn_payee":    uistate.T("wfs.subjPayee"),
		"txn_category": uistate.T("wfs.subjCategory"),
	}
	// Any other figure is called by its spaced name: "safe_to_spend" → "safe to spend".
	s, known := subject[clause.Variable]
	if !known {
		s = strings.ReplaceAll(clause.Variable, "_", " ")
	}
	if clause.Variable == "txn_amount" && clause.Value == "0" {
		switch clause.Compare {
		case workflow.Under:
			return uistate.T("wfs.condMoneyOut"), true
		case workflow.Over:
			return uistate.T("wfs.condMoneyIn"), true
		}
	}
	words := map[workflow.Comparison]string{
		workflow.Over: "wfs.condOver", workflow.AtLeast: "wfs.condAtLeast", workflow.Under: "wfs.condUnder",
		workflow.AtMost: "wfs.condAtMost", workflow.Equals: "wfs.condIs", workflow.Differs: "wfs.condIsNot",
		workflow.Contains: "wfs.condContains",
	}
	key, ok := words[clause.Compare]
	if !ok {
		return "", false
	}
	return uistate.T(key, s, clause.Value), true
}

// problemText returns the wording for something that is wrong with a workflow.
func problemText(p kernel.Problem) string { return uistate.T(p.Code, p.Args...) }

func problemTexts(problems []kernel.Problem) string {
	texts := make([]string, len(problems))
	for i, p := range problems {
		texts[i] = problemText(p)
	}
	return strings.Join(slices.Compact(texts), " ")
}

// effectLabel says what became of one thing a run did.
func effectLabel(e workflows.OldEffect) string {
	label := actionLabel(e.OldAction)
	if e.Problem != "" {
		return label + " — " + uistate.T(e.Problem)
	}
	return label
}

// diagramOf gives the diagram the parts of a workflow it draws.
func diagramOf(d workflows.OldDraft) workflow.Workflow {
	w := workflow.Workflow{Name: d.Name, Trigger: workflow.Trigger{Kind: d.Trigger}, Condition: d.Condition}
	for _, a := range d.Actions {
		w.Actions = append(w.Actions, workflow.Action{Kind: a.Kind, Title: a.Title, Message: a.Message, Tag: a.Tag, Prompt: a.Question})
	}
	return w
}

// agreeToQuestions notes that a person has just let a workflow run, when it asks the AI service something.
func agreeToQuestions(actions []workflows.OldAction) {
	if slices.ContainsFunc(actions, func(a workflows.OldAction) bool { return a.Kind == workflow.ActionAgentRun }) {
		uistate.AgreeToAI(uistate.AIQuestions, false)
	}
}

func actionLabel(a workflows.OldAction) string {
	switch a.Kind {
	case workflow.ActionCreateTask:
		return uistate.T("workflows.actCreateTask") + ": " + a.Title
	case workflow.ActionApplyRules:
		return uistate.T("workflows.actApplyRules")
	case workflow.ActionNotify:
		return uistate.T("workflows.actNotify") + ": " + a.Message
	case workflow.ActionAgentRun:
		return uistate.T("workflows.actAgentRun") + ": " + a.Question
	case workflow.ActionSetCategory:
		return uistate.T("workflows.actSetCategory")
	case workflow.ActionAddTag:
		return uistate.T("workflows.actAddTag") + ": " + a.Tag
	case workflow.ActionFlagReview:
		return uistate.T("workflows.actFlagReview")
	case workflow.ActionPostRecurring:
		return uistate.T("workflows.actPostRecurring")
	case workflow.ActionFlagBudgetOver:
		return uistate.T("workflows.actFlagBudgetOver")
	case workflow.ActionTransfer:
		return uistate.T("wfs.actTransfer") + ": " + amountWithCode(a.Amount) + " · " + a.From + " → " + a.To
	default:
		return string(a.Kind)
	}
}

// actionsLabel renders the action count with correct singular/plural wording
// ("1 action" vs "2 actions") instead of always-plural "N actions" (C54).
func actionsLabel(n int) string {
	word := uistate.T("workflows.actionsWord")
	if n == 1 {
		word = uistate.T("workflows.actionWord")
	}
	return strconv.Itoa(n) + " " + word
}

func triggerLabel(k workflow.TriggerKind) string {
	switch k {
	case workflow.TriggerTxnAdded:
		return uistate.T("workflows.triggerTxn")
	case workflow.TriggerScheduled:
		return uistate.T("workflows.triggerScheduled")
	case workflow.TriggerBudgetExceeded:
		return uistate.T("workflows.triggerBudgetExceeded")
	case workflow.TriggerGoalReached:
		return uistate.T("workflows.triggerGoalReached")
	case workflow.TriggerBillDue:
		return uistate.T("workflows.triggerBillDue")
	default:
		return uistate.T("workflows.triggerManual")
	}
}

type stagedActionRowProps struct {
	Label    string
	Index    int
	OnRemove func(int)
}

// stagedActionRow renders one staged (not-yet-saved) workflow action with a remove
// button, so a mistaken action can be dropped before saving (C65). It is its own
// component so the remove button's OnClick hook sits at a stable render position —
// the staged list is variable-length (the framework loop-hook gotcha).
func stagedActionRow(props stagedActionRowProps) ui.Node {
	return Div(css.Class("row"),
		Span(css.Class("row-desc"), props.Label),
		Button(css.Class("btn-del"), Type("button"), Attr("aria-label", uistate.T("workflows.removeAction")), Title(uistate.T("workflows.removeAction")),
			OnClick(func() { props.OnRemove(props.Index) }), "✕"),
	)
}

type wfVarInsertProps struct {
	Variables []workflows.Variable
	// Transaction offers what describes the transaction that starts the workflow as well.
	Transaction bool
	OnInsert    func(string)
}

// wfVarInsert offers every workflow-condition variable — the exact surface the
// trigger runners evaluate against, custom fields and molecules included — as
// an insert-on-choose dropdown beside the txn_* chips, so conditions over any
// engine figure are discoverable rather than memorized. Its own component for
// an isolated change hook; the placeholder re-selects after every insert.
func wfVarInsert(p wfVarInsertProps) ui.Node {
	on := ui.UseEvent(func(e ui.Event) {
		if v := e.GetValue(); v != "" && p.OnInsert != nil {
			p.OnInsert(v)
		}
	})
	// General figures (atoms, molecules, custom values) lead; the long tail of
	// per-entity variables sits after a separator so income / safe_to_spend /
	// cf_* aren't buried under 40 budget_* rows.
	var general, perEntity []string
	for _, v := range p.Variables {
		switch {
		case v.About == workflows.AboutRecord:
			perEntity = append(perEntity, v.Name)
		case v.About == workflows.AboutHousehold || p.Transaction:
			general = append(general, v.Name)
		}
	}
	opts := []ui.Node{Option(Value(""), SelectedIf(true), uistate.T("wfs.insertVar"))}
	for _, n := range general {
		opts = append(opts, Option(Value(n), strings.ReplaceAll(n, "_", " ")))
	}
	if len(perEntity) > 0 {
		opts = append(opts, Option(Value(""), Attr("disabled", "disabled"), uistate.T("wfs.perEntitySep")))
		for _, n := range perEntity {
			opts = append(opts, Option(Value(n), strings.ReplaceAll(n, "_", " ")))
		}
	}
	return Select(css.Class("field wf-varselect"), Attr("aria-label", uistate.T("wfs.insertVar")),
		Attr("data-testid", "wf-var-insert"), OnChange(on), opts)
}

type condVarButtonProps struct {
	Token    string       // variable name, e.g. "txn_abs"
	Desc     string       // short description shown as a tooltip
	OnInsert func(string) // called with Token when the user clicks
}

// condVarButton renders one workflow-condition variable as a clickable pill that
// appends the variable name to the condition input (C65). It is its own component
// (not rendered inside a loop) so its OnClick hook always runs at a stable render
// position — satisfying the framework's no-hooks-in-loops rule.
func condVarButton(props condVarButtonProps) ui.Node {
	ins := ui.UseEvent(Prevent(func() { props.OnInsert(props.Token) }))
	return Button(css.Class("data-btn"), Type("button"),
		Attr("data-testid", "cond-var-"+props.Token),
		Title(props.Desc),
		Attr("aria-label", uistate.T("workflows.insertCondVar", props.Token)),
		OnClick(ins), props.Token)
}
