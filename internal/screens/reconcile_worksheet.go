// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// reconcileProps configures the reconcile editor.
type reconcileProps struct {
	Account domain.Account
	OnDone  func()
}

// reconcileSeed is what the form starts with: the unfinished reconciliation, or an empty one.
type reconcileSeed struct {
	balance, day string
	resumed      bool
	err          error
}

// loadReconcileSeed takes up the unfinished reconciliation of an account.
func loadReconcileSeed(accountID string) *reconcileSeed {
	now, err := readReconciliation(accountID, nil)
	if err != nil {
		return &reconcileSeed{err: err}
	}
	seed := &reconcileSeed{day: now.Statement.Day.Format("2006-01-02"), resumed: now.Resumed}
	if now.Statement.Balance != nil {
		seed.balance = plainAmount(*now.Statement.Balance)
	}
	return seed
}

// readReconciliation compares an account with a statement.
func readReconciliation(accountID string, statement *accounts.Statement) (accounts.Reconciliation, error) {
	var now accounts.Reconciliation
	err := runAccounts(func(ctx context.Context, api accounts.API) (err error) {
		now, err = api.Reconciliation(ctx, accountID, statement)
		return err
	})
	return now, err
}

// plainAmount writes an amount the way an amount box holds it.
func plainAmount(m money.Money) string {
	return money.FormatMinor(m.Amount, currency.Decimals(m.Currency))
}

// signedAmount writes a difference with its sign, like "+$40.50".
func signedAmount(m money.Money) string {
	return signedDiffLabel(m.Amount, currency.Symbol(m.Currency), currency.Decimals(m.Currency))
}

// reconcileForm is the reconcile editor. Ticking a row and booking an adjustment are saved at once,
// so every figure comes from what is stored; ticked and booked remember them for Cancel.
func reconcileForm(p reconcileProps) ui.Node {
	rev := uistate.UseDataRevision().Get()
	a := p.Account
	seedRef := ui.UseRef[*reconcileSeed](nil)
	if seedRef.Get() == nil {
		seedRef.Set(loadReconcileSeed(a.ID))
	}
	seed := seedRef.Get()
	balance, day := ui.UseState(seed.balance), ui.UseState(seed.day)
	onBalance := ui.UseEvent(func(v string) { balance.Set(v) })
	onDay := ui.UseEvent(func(v string) { day.Set(v) })
	ticked, booked := ui.UseRef[[]string](nil), ui.UseRef[[]string](nil)
	entryID, nextEntry := useNewID()
	nav := router.UseNavigate()
	filter := uistate.UseTxFilter()

	text := strings.TrimSpace(balance.Get())
	typed, on, readable, _ := typedBalance(text, day.Get(), a.Currency)
	statement := accounts.Statement{Day: on}
	if text != "" && readable {
		statement.Balance = &typed
	}
	view := ui.UseMemo(func() *reconcileView { return compareStatement(a.ID, statement) }, a.ID, text, day.Get(), rev)

	undoable := func() int { return len(ticked.Get()) + len(booked.Get()) }
	run := func(command func(context.Context, accounts.API) error) bool { return changeAccounts(command) }
	keep := func() bool {
		return run(func(ctx context.Context, api accounts.API) error {
			_, err := api.KeepStatement(ctx, a.ID, statement)
			return err
		})
	}
	finish := func(accepted *money.Money, done func(accounts.Finished)) {
		var out accounts.Finished
		if run(func(ctx context.Context, api accounts.API) (err error) {
			out, err = api.FinishReconciliation(ctx, a.ID, accounts.Finish{Statement: statement, Accepted: accepted})
			return err
		}) {
			done(out)
			p.OnDone()
		}
	}
	tick := func(ids ...string) bool {
		if !run(func(ctx context.Context, api accounts.API) error {
			_, err := api.SetCleared(ctx, a.ID, true, ids...)
			return err
		}) {
			return false
		}
		ticked.Set(append(slices.Clone(ticked.Get()), ids...))
		return true
	}

	actions := reconcileActions{
		Record: ui.UseEvent(Prevent(func() {
			finish(nil, func(out accounts.Finished) {
				msg := uistate.T("accounts.reconRecorded", uistate.CurrentPrefs().FormatDate(out.Day))
				if out.Replaced > 0 {
					msg += " " + uistate.T("accounts.reconCheckpointsRetired", out.Replaced)
				}
				uistate.PostNotice(msg, false)
			})
		})),
		// Post an adjustment for the exact difference, clearly labelled and undoable.
		Adjust: ui.UseEvent(Prevent(func() {
			rest := view.Difference
			if !run(func(ctx context.Context, api accounts.API) error {
				_, err := api.AdjustToStatement(ctx, a.ID, accounts.Adjustment{EntryID: entryID, Statement: statement, Difference: rest,
					Description: uistate.T("accounts.reconAdjustDesc", strings.TrimSpace(day.Get()))})
				return err
			}) {
				return
			}
			booked.Set(append(slices.Clone(booked.Get()), entryID))
			nextEntry()
			uistate.PostUndoable(uistate.T("accounts.reconAdjustPosted", fmtMoney(rest)))
		})),
		// Finish despite a difference: it asks first, and the difference stays in the history.
		Force: ui.UseEvent(Prevent(func() {
			rest := view.Difference
			uistate.ConfirmModal(uistate.T("accounts.reconForceConfirm", fmtMoney(rest)), true, func(ok bool) {
				if ok {
					finish(&rest, func(accounts.Finished) {
						uistate.PostNotice(uistate.T("accounts.reconForceRecorded", fmtMoney(rest)), false)
					})
				}
			})
		})),
		// Investigate shows the ticked transactions in the ledger and keeps everything for later.
		Investigate: ui.UseEvent(Prevent(func() {
			if !keep() {
				return
			}
			f := uistate.TxFilter{Account: a.ID, Cleared: "yes"}.Normalize()
			filter.Set(f)
			uistate.PersistTxFilter(f)
			p.OnDone()
			nav.Navigate(uistate.RoutePath("/transactions"))
		})),
		SaveDraft: ui.UseEvent(Prevent(func() {
			if keep() {
				uistate.PostNotice(uistate.T("accounts.reconDraftSaved"), false)
				p.OnDone()
			}
		})),
		Reopen: ui.UseEvent(Prevent(func() {
			if len(view.History) == 0 {
				return
			}
			last := view.History[0]
			if !run(func(ctx context.Context, api accounts.API) error {
				_, err := api.ReopenReconciliation(ctx, a.ID, last.Day)
				return err
			}) {
				return
			}
			balance.Set(plainAmount(last.Balance))
			day.Set(last.Day.Format("2006-01-02"))
			uistate.PostNotice(uistate.T("accounts.reconReopened", uistate.CurrentPrefs().FormatDate(last.Day)), false)
		})),
		MarkAll: ui.UseEvent(Prevent(func() {
			ids := make([]string, len(view.Open))
			for i, row := range view.Open {
				ids[i] = row.ID
			}
			if len(ids) > 0 && tick(ids...) {
				postUndoStory(uistate.T("accounts.reconMarkAllDone", len(ids)))
			}
		})),
		// Cancel puts the ledger back to how it was found. It asks first, because the rows ticked so
		// far are real work and Cancel sits next to the action that keeps them.
		Cancel: ui.UseEvent(Prevent(func() {
			n := undoable()
			if n == 0 {
				p.OnDone()
				return
			}
			uistate.ConfirmModal(uistate.T("accounts.reconCancelConfirm", n), true, func(ok bool) {
				if ok && run(func(ctx context.Context, api accounts.API) error {
					_, err := api.CancelReconciliation(ctx, a.ID, ticked.Get(), booked.Get())
					return err
				}) {
					uistate.PostNotice(uistate.T("accounts.reconCancelDone", n), false)
					p.OnDone()
				}
			})
		})),
	}
	fields := reconcileFields{
		Account: a, Balance: balance.Get(), Day: day.Get(), OnBalance: onBalance, OnDay: onDay,
		Typed: text != "", Unreadable: text != "" && !readable, Problem: view.problem, Resumed: seed.resumed, Started: undoable() > 0,
	}
	if view.err != nil {
		return reconcileUnavailable(view.err, actions.Cancel)
	}
	return reconcileBody(view.Reconciliation, fields, actions, func(id string) { tick(id) })
}

// reconcileView is one comparison with the statement. problem says what is wrong with the statement
// that was typed, and err why there is nothing to show at all.
type reconcileView struct {
	accounts.Reconciliation
	problem string
	err     error
}

// compareStatement compares an account with a statement. A statement that cannot be right, like one
// from the future, still shows the account, next to what is wrong.
func compareStatement(accountID string, statement accounts.Statement) *reconcileView {
	now, err := readReconciliation(accountID, &statement)
	if !errors.Is(err, kernel.ErrInvalid) {
		return &reconcileView{Reconciliation: now, err: err}
	}
	out := &reconcileView{problem: uistate.KernelProblem(err)}
	out.Reconciliation, out.err = readReconciliation(accountID, &accounts.Statement{})
	return out
}

// reconcileActions are the buttons of the editor.
type reconcileActions struct {
	Record, Adjust, Force, Investigate, SaveDraft, Reopen, MarkAll, Cancel ui.Handler
}

// reconcileFields is the state of the two boxes and of the form around them.
type reconcileFields struct {
	Account           domain.Account
	Balance, Day      string
	OnBalance, OnDay  ui.Handler
	Typed, Unreadable bool
	Problem           string
	Resumed, Started  bool
}

// reconcileUnavailable is the editor when the balances could not be calculated: it says so and
// offers only Cancel, because a difference built on a guess is worse than none.
func reconcileUnavailable(err error, cancel ui.Handler) ui.Node {
	return Div(css.Class("acct-edit-form"), Attr("data-testid", "reconcile-statement-mode"),
		Div(css.Class("modal-scroll"),
			uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutDanger, Live: uiw.CalloutLiveAlert, TestID: "reconcile-unavailable",
				Body: Fragment(uistate.KernelProblem(err))})),
		Div(css.Class("modal-foot"),
			Button(css.Class("btn"), Type("button"), OnClick(cancel), uistate.T("action.cancel"))),
	)
}

// reconcileBody draws the editor: the figures stay on top while the list scrolls.
func reconcileBody(now accounts.Reconciliation, f reconcileFields, acts reconcileActions, onTick func(string)) ui.Node {
	return Div(css.Class("acct-edit-form"), Attr("data-testid", "reconcile-statement-mode"),
		Div(css.Class("modal-scroll"),
			reconcileHeader(now, f),
			// The arithmetic behind the difference. The header states a number; this states which
			// term it is in, which is the difference between a lead and a dead end.
			reconcileWorksheet(now),
			// What finishing a reconciliation requires, while the account does not match yet.
			If(!now.Matches, P(css.Class("t-caption", tw.TextDim, "reconcile-explain"),
				Attr("data-testid", "reconcile-explain"), uistate.T("accounts.reconExplain"))),
			reconcileOpenRows(now, acts, onTick),
			// The way out of a stuck difference, offered once a balance is typed.
			If(now.Compared && !now.Matches, Div(css.Class("acct-block-above"),
				uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutWarn, TestID: "reconcile-resolve",
					Body: Fragment(
						P(uistate.T("accounts.reconResolveHint")),
						Div(css.Class("acct-recon-actions"),
							uiw.ToolButton(uiw.ToolButtonProps{Label: uistate.T("accounts.reconAdjustAction"), TestID: "reconcile-adjust"}, OnClick(acts.Adjust)),
							uiw.ToolButton(uiw.ToolButtonProps{Label: uistate.T("accounts.reconInvestigate"), TestID: "reconcile-investigate"}, OnClick(acts.Investigate)),
							uiw.ToolButton(uiw.ToolButtonProps{Label: uistate.T("accounts.reconForceAction"), TestID: "reconcile-force"}, OnClick(acts.Force)))),
				}))),
			reconcileHistory(now.History, acts.Reopen),
		),
		Div(css.Class("modal-foot"),
			If((f.Typed || f.Started) && !now.Matches,
				Button(css.Class("btn"), Type("button"), Attr("data-testid", "reconcile-save-draft"),
					OnClick(acts.SaveDraft), uistate.T("accounts.reconSaveDraft"))),
			Button(css.Class("btn"), Type("button"), OnClick(acts.Cancel), uistate.T("action.cancel")),
			// Finish is the footer's primary action once nothing is left, as Save is elsewhere.
			If(now.Matches, Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "reconcile-done"),
				OnClick(acts.Record), uistate.T("accounts.reconFinishAction"))),
		),
	)
}

// reconcileHeader holds the two boxes and the difference.
func reconcileHeader(now accounts.Reconciliation, f reconcileFields) ui.Node {
	a := f.Account
	difference := "—" // until a balance is typed
	switch {
	case f.Unreadable:
		difference = uistate.T("calculation.unavailable")
	case now.Compared:
		difference = signedAmount(now.Difference)
	}
	remainingCls := "reconcile-remaining"
	if now.Matches {
		remainingCls += " is-zero"
	}
	errID, errText := "reconcile-statement-err-"+a.ID, ""
	if f.Unreadable {
		errText = uistate.T("accounts.invalidBalance")
	}
	through := ""
	if len(now.History) > 0 {
		through = uistate.CurrentPrefs().FormatDate(now.History[0].Day)
	}
	return Div(css.Class("reconcile-header"), Attr("data-testid", "reconcile-header"),
		If(through != "", P(css.Class("budget-sub", "acct-gap-below"), Attr("data-testid", "reconcile-through"),
			uistate.T("accounts.reconThrough", through))),
		If(f.Resumed, P(css.Class("t-caption", tw.TextDim, "acct-gap-below"), Attr("data-testid", "reconcile-draft-note"),
			uistate.T("accounts.reconDraftNote"))),
		uiw.Field(uiw.FieldProps{ID: "acct-reconcile-stmt-" + a.ID, Label: uistate.T("accounts.statementBalance"),
			Control: func(field uiw.FieldA11y) ui.Node {
				return Input(append([]any{css.Class("field", condName(f.Unreadable, "field-invalid")), Attr("id", field.ID), Attr("autofocus", ""),
					Attr("data-testid", "reconcile-statement-input"), Type("number"), Step(accountedit.MoneyStep(a.Currency, uistate.Units())),
					Placeholder(uistate.T("accounts.statementBalancePh")), OnInput(f.OnBalance)},
					append(errAttrs(errID, errText), uiw.FieldValue(f.Balance))...)...)
			}}),
		// The input's aria-describedby points at the message span inside the callout.
		If(f.Unreadable, uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutDanger, Live: uiw.CalloutLiveAlert, TestID: "reconcile-statement-invalid",
			Body: Span(Attr("id", errID), errText)})),
		uiw.Field(uiw.FieldProps{ID: "acct-reconcile-date-" + a.ID, Label: uistate.T("accounts.reconStmtDate"),
			Control: func(field uiw.FieldA11y) ui.Node {
				return Input(css.Class("field"), Attr("id", field.ID), Type("date"), Attr("data-testid", "reconcile-statement-date"),
					AriaLabel(uistate.T("accounts.reconStmtDate")), Title(uistate.T("accounts.reconStmtDateHint")), OnInput(f.OnDay), uiw.FieldValue(f.Day))
			}}),
		If(f.Problem != "", uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutDanger, Live: uiw.CalloutLiveAlert,
			TestID: "reconcile-statement-problem", Body: Fragment(f.Problem)})),
		P(css.Class("t-caption", tw.TextDim, "acct-gap-below"), Attr("data-testid", "reconcile-sign-hint"),
			uistate.T(reconSignHintKey(a))),
		Div(css.Class("reconcile-summary"),
			Span(css.Class(tw.TextDim), uistate.T("accounts.clearedBalanceLabel"), fmtMoney(now.Cleared)),
			Span(ClassStr(remainingCls), Attr("data-testid", "reconcile-difference"),
				uistate.T("accounts.reconRemainingLabel"), difference),
			If(now.Matches, Span(css.Class(tw.TextDim), Attr("data-testid", "reconcile-confirmed"),
				uistate.T("accounts.reconciledCheck"))),
		),
	)
}

// reconcileOpenRows lists the transactions to tick, with the button that ticks all of them and what
// that would leave.
func reconcileOpenRows(now accounts.Reconciliation, acts reconcileActions, onTick func(string)) ui.Node {
	preview := uistate.T("accounts.reconMarkAllPreviewGap", len(now.Open), signedAmount(now.DifferenceIfAll))
	if now.DifferenceIfAll.IsZero() {
		preview = uistate.T("accounts.reconMarkAllPreviewMatch", len(now.Open))
	}
	keyOf := func(row accounts.StatementRow) any { return row.ID }
	render := func(row accounts.StatementRow) ui.Node {
		return ui.CreateElement(ReconcileTxnRow, reconcileTxnRowProps{Row: row, OnTick: onTick})
	}
	return Fragment(
		// Hidden once the ticked transactions match the statement.
		If(len(now.Open) > 0 && !now.Matches, Div(css.Class("reconcile-markall"), Attr("data-testid", "reconcile-markall"),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "reconcile-markall-btn"),
				Title(uistate.T("accounts.reconMarkAllTitle")), OnClick(acts.MarkAll), uistate.T("accounts.reconMarkAll")),
			If(now.Compared, Span(css.Class("reconcile-markall-preview"), Attr("data-testid", "reconcile-markall-preview"), preview)))),
		If(now.Later > 0, P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "reconcile-later-excluded"),
			uistate.T("accounts.reconLaterExcluded", now.Later, uistate.CurrentPrefs().FormatDate(now.Statement.Day)))),
		If(len(now.Open) > 0, Div(css.Class("acct-block-above"),
			P(css.Class("t-caption"), uistate.T("accounts.unclearedHeading")),
			Div(css.Class("rows"), MapKeyed(now.Open, keyOf, render)))),
		If(len(now.Open) == 0 && !now.Matches, P(css.Class("muted"), uistate.T("accounts.noUncleared"))),
	)
}

// reconcileHistoryRows is how many finished reconciliations the editor lists.
const reconcileHistoryRows = 6

// reconcileHistory lists the last finished reconciliations and reopens the newest.
func reconcileHistory(history []accounts.Reconciled, reopen ui.Handler) ui.Node {
	var rows []ui.Node
	for _, past := range history[:min(len(history), reconcileHistoryRows)] {
		// The wrapper carries the row's test id: EntityRow renders the row itself.
		rows = append(rows, Div(css.Class("acct-s3-item"), Attr("data-testid", "reconcile-history-row"),
			uiw.EntityRow(uiw.EntityRowProps{
				Title: uistate.CurrentPrefs().FormatDate(past.Day),
				Value: Fragment(
					If(past.Forced, Span(css.Class("t-caption", tw.TextDim, "acct-recon-forced"), Attr("data-testid", "reconcile-history-forced"),
						uistate.T("accounts.reconForcedTag", plainAmount(past.Difference)))),
					Span(fmtMoney(past.Balance))),
			}),
		))
	}
	return If(len(rows) > 0, Div(css.Class("acct-block-above"), Attr("data-testid", "reconcile-history"),
		Div(css.Class("acct-recon-hist-head"),
			P(css.Class("t-caption"), uistate.T("accounts.reconHistoryHeading")),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "reconcile-reopen"),
				OnClick(reopen), uistate.T("accounts.reconReopenAction"))),
		Div(css.Class("rows"), rows)))
}

// reconcileWorksheet shows the period as the arithmetic it is:
//
//	opening + money in − money out + transfers + corrections = closing
//
// It runs from the last reconciliation to the day of the statement, because that is the span this
// statement is responsible for.
func reconcileWorksheet(now accounts.Reconciliation) ui.Node {
	period := now.Period
	facts := []uiw.KeyValueFact{
		{Label: uistate.T("worksheet.opening"), Value: Fragment(plainAmount(period.Opening))},
		{Label: uistate.T("worksheet.moneyIn"), Value: Fragment(plainAmount(period.In))},
		{Label: uistate.T("worksheet.moneyOut"), Value: Fragment("-" + plainAmount(period.Out))},
	}
	// Terms that are zero are left out, so the ones that matter are not buried.
	if !period.Transfers.IsZero() {
		facts = append(facts, uiw.KeyValueFact{Label: uistate.T("worksheet.transfers"), Value: Fragment(plainAmount(period.Transfers))})
	}
	if !period.Corrections.IsZero() {
		facts = append(facts, uiw.KeyValueFact{Label: uistate.T("worksheet.checkpoints"), Value: Fragment(plainAmount(period.Corrections))})
	}
	facts = append(facts, uiw.KeyValueFact{Label: uistate.T("worksheet.working"), Value: Fragment(plainAmount(period.Closing))})
	if len(now.Open) > 0 {
		facts = append(facts, uiw.KeyValueFact{
			Label: uistate.T("worksheet.outstanding", len(now.Open)), Value: Fragment(plainAmount(now.Outstanding)),
		})
	}
	facts = append(facts, uiw.KeyValueFact{Label: uistate.T("worksheet.cleared"), Value: Fragment(plainAmount(now.Cleared)), Tone: "acct-ws-total"})
	return uiw.Card(uiw.CardProps{
		TestID:     "reconcile-worksheet",
		ClassParts: []any{tw.P3, tw.FlexCol, tw.Gap1},
		Header:     P(css.Class("t-caption"), uistate.T("worksheet.heading")),
		Body: Fragment(uiw.KeyValue(uiw.KeyValueProps{Facts: facts}),
			If(now.Compared, P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "worksheet-residual"), reconcileVerdict(now)))),
	})
}

// reconcileVerdict says how the ticked transactions compare with the statement. What is not ticked
// is expected on a later statement and is never called missing.
func reconcileVerdict(now accounts.Reconciliation) string {
	switch {
	case now.Matches && len(now.Open) > 0:
		return uistate.T("worksheet.matchesWithOpen", len(now.Open))
	case now.Matches:
		return uistate.T("worksheet.matches")
	case now.Difference.IsNegative():
		return uistate.T("worksheet.residualLower", strings.TrimPrefix(plainAmount(now.Difference), "-"))
	default:
		return uistate.T("worksheet.residualHigher", plainAmount(now.Difference))
	}
}

// reconcileTxnRowProps is one transaction to look for on the statement.
type reconcileTxnRowProps struct {
	Row accounts.StatementRow
	// OnTick is a plain func, so the parent can pass it from inside a list.
	OnTick func(id string)
}

// ReconcileTxnRow shows a transaction that is not ticked yet, with the button that ticks it.
func ReconcileTxnRow(props reconcileTxnRowProps) ui.Node {
	row := props.Row
	tick := ui.UseEvent(Prevent(func() { props.OnTick(row.ID) }))
	return Div(css.Class("row"), Attr("data-testid", "reconcile-txn-row"), Attr("data-id", row.ID),
		Div(css.Class("row-main"),
			Span(css.Class("row-desc"), row.Description),
			Span(css.Class("row-meta"), uistate.CurrentPrefs().FormatDate(row.Day)),
		),
		Span(ClassStr("fig "+amountClass(row.Amount)), fmtMoney(row.Amount)),
		Button(css.Class("btn"), Type("button"),
			Attr("data-testid", "reconcile-txn-clear-btn"),
			Title(uistate.T("accounts.markClearedTitle")),
			OnClick(tick), uistate.T("transactions.markCleared")),
	)
}
