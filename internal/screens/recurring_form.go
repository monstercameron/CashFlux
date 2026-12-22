// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	recurringkernel "github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringview"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// RecurringFormProps configures the add/edit-recurring flip-modal body.
type RecurringFormProps struct {
	ID     string // "new" (or "") to create, else the recurring ID to edit
	OnDone func() // called to close the modal
}

// RecurringForm is the add/edit-recurring flip-modal body: label, direction
// (money in/out) + amount, cadence, optional account/category links, the first
// due date, and the autopost/autopay toggles. Editing seeds every field from the
// existing flow; saving persists and closes via OnDone. Its own component so its
// many input hooks sit at stable positions.
func RecurringForm(props RecurringFormProps) ui.Node {
	app := appstate.Default
	base := "USD"
	if app != nil {
		if b := app.Settings().BaseCurrency; b != "" {
			base = b
		}
	}

	isNew := props.ID == "" || props.ID == "new"
	// What the form was opened with. Saving checks that nobody changed the item since.
	openedS := ui.UseState(recurFormSeed(props.ID, isNew))
	existing, openProblem := openedS.Get().Form, openedS.Get().Problem

	seedAmount, seedDir, seedDue := "", "out", ""
	if !isNew && openProblem == "" {
		seedAmount = money.FormatMinor(existing.Amount.Abs().Amount, currency.Decimals(existing.Amount.Currency))
		if !existing.Amount.IsNegative() {
			seedDir = "in"
		}
		seedDue = existing.NextDue.Format("2006-01-02")
	}

	labelS := ui.UseState(existing.Name)
	amountS := ui.UseState(seedAmount)
	dirS := ui.UseState(seedDir)
	cadenceS := ui.UseState(string(cmp.Or(existing.Cadence, domain.CadenceMonthly)))
	accountS := ui.UseState(existing.AccountID)
	categoryS := ui.UseState(existing.CategoryID)
	autopostS := ui.UseState(existing.PostsItself)
	autopayS := ui.UseState(existing.PaidByBiller)
	smoothS := ui.UseState(existing.SetAside)
	dueS := ui.UseState(seedDue)
	errS := ui.UseState(openProblem)

	var accounts []domain.Account
	if app != nil {
		accounts = app.Accounts()
	}
	cur := recurringview.AmountCurrency(existing.Amount.Currency, existing.AccountID, accountS.Get(), accounts, base)

	onLabel := ui.UseEvent(func(v string) { labelS.Set(v) })
	onAmount := ui.UseEvent(func(v string) { amountS.Set(v) })
	onCadence := ui.UseEvent(func(e ui.Event) { cadenceS.Set(e.GetValue()) })
	onCategory := ui.UseEvent(func(e ui.Event) { categoryS.Set(e.GetValue()) })
	onDue := ui.UseEvent(func(v string) { dueS.Set(v) })

	save := ui.UseEvent(Prevent(func() {
		if app == nil || openProblem != "" {
			return
		}
		// C561: this form's field became text (so a typed minus is not blocked by
		// HTML range validation), which also means junk now reaches the validator.
		// Route through the shared resolver so the sign rule and the two distinct
		// error cases are the same here as everywhere else.
		amt, _, err := amountmath.ParseSigned(amountS.Get(), currency.Decimals(cur), amountmath.DirectionFrom(dirS.Get()))
		if err != nil {
			if errors.Is(err, amountmath.ErrZeroAmount) {
				errS.Set(uistate.T("recurring.amountRequired"))
			} else {
				errS.Set(uistate.T("transactions.amountNotANumber"))
			}
			return
		}
		form := existing
		form.Name, form.Amount = labelS.Get(), money.New(amt, cur)
		form.Cadence = domain.RecurringCadence(cadenceS.Get())
		if s := strings.TrimSpace(dueS.Get()); s != "" {
			if form.NextDue, err = dateutil.ParseDate(s); err != nil {
				errS.Set(uistate.T("recurring.problem.date"))
				return
			}
		}
		form.AccountID, form.CategoryID = accountS.Get(), categoryS.Get()
		// Without an account the toggle is shown as off, so it is saved as off.
		form.PostsItself, form.PaidByBiller = autopostS.Get() && accountS.Get() != "", autopayS.Get()
		form.SetAside = smoothS.Get()
		if problem := withRecurring(func(ctx context.Context, api recurringkernel.API) (err error) {
			if isNew {
				_, err = api.Add(ctx, form.Draft)
			} else {
				_, err = api.Edit(ctx, form)
			}
			return err
		}); problem != "" {
			errS.Set(problem)
			return
		}
		errS.Set("")
		if props.OnDone != nil {
			props.OnDone()
		}
	}))

	cadenceOpts := []ui.Node{}
	for _, c := range []domain.RecurringCadence{
		domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceFourWeeks, domain.CadenceSemimonthly,
		domain.CadenceMonthly, domain.CadenceQuarterly, domain.CadenceTwiceAYear, domain.CadenceYearly,
	} {
		cadenceOpts = append(cadenceOpts, Option(Value(string(c)), SelectedIf(cadenceS.Get() == string(c)), recurCadence(c)))
	}
	catOpts := []ui.Node{Option(Value(""), SelectedIf(categoryS.Get() == ""), uistate.T("recurring.noCategory"))}
	if app != nil {
		for _, c := range app.Categories() {
			catOpts = append(catOpts, Option(Value(c.ID), SelectedIf(categoryS.Get() == c.ID), c.Name))
		}
	}

	return Div(css.Class("rec-modal"), Attr("data-testid", "recurring-form"),
		Form(css.Class("form-grid rec-modal-form"), Attr("id", "recurring-form"), OnSubmit(save),
			labeledField(uistate.T("recurring.labelPlaceholder"),
				Input(css.Class("field"), Type("text"), Attr("data-testid", "rec-label"), Attr("autofocus", "true"),
					Placeholder(uistate.T("recurring.labelPlaceholder")), OnInput(onLabel), uiw.FieldValue(labelS.Get()))),
			labeledField(uistate.T("recurring.directionLabel"),
				uiw.Segmented(uiw.SegmentedProps{
					Label:    uistate.T("recurring.directionLabel"),
					Selected: dirS.Get(),
					OnSelect: func(v string) { dirS.Set(v) },
					Options: []uiw.SegOption{
						{Value: "out", Label: uistate.T("recurring.dirOut"), TestID: "rec-dir-out"},
						{Value: "in", Label: uistate.T("recurring.dirIn"), TestID: "rec-dir-in"},
					},
				})),
			labeledField(uistate.T("recurring.amountLabel", cur),
				// C561: text + inputmode=decimal, not number + min=0. This form's save
				// normalizes a typed sign to a magnitude and lets the direction toggle
				// own it (`if amt < 0 { amt = -amt }` below), but min="0" made a typed
				// minus fail HTML constraint validation first, so the submit was
				// blocked and the handler never ran — the same silent no-op that hid
				// behind the transaction edit form.
				Input(css.Class("field"), Type("text"), Attr("inputmode", "decimal"), Attr("data-testid", "rec-amount"), OnInput(onAmount), uiw.FieldValue(amountS.Get()))),
			labeledField(uistate.T("recurring.cadence"),
				Select(css.Class("field"), Attr("aria-label", uistate.T("recurring.cadence")), Attr("data-testid", "rec-cadence"),
					OnChange(onCadence), cadenceOpts)),
			labeledField(uistate.T("recurring.accountOptional"),
				accountpicker.Picker(accountpicker.Props{
					ID:         "rec-account",
					Label:      uistate.T("recurring.account"),
					Accounts:   accounts,
					Selected:   accountS.Get(),
					OnChange:   func(id string) { accountS.Set(id) },
					ClearLabel: uistate.T("recurring.noAccount"),
					TestID:     "rec-account",
				})),
			labeledField(uistate.T("recurring.categoryOptional"),
				Select(css.Class("field"), Attr("aria-label", uistate.T("recurring.category")), Attr("data-testid", "rec-category"),
					OnChange(onCategory), catOpts)),
			Div(css.Class("rec-modal-wide"),
				labeledField(uistate.T("recurring.nextDueLabel"),
					Input(css.Class("field"), Type("date"), Attr("data-testid", "recurring-nextdue"),
						Attr("aria-label", uistate.T("recurring.nextDueLabel")), OnInput(onDue), uiw.FieldValue(dueS.Get())))),
			Div(css.Class("rec-modal-toggles"),
				// Auto-post is inert without an account — dim it and say why, instead of
				// letting the dependency fail silently at post time.
				Div(ClassStr(recurAutopostWrapClass(accountS.Get())),
					uiw.ToggleRow(uiw.ToggleRowProps{Label: uistate.T("recurring.autopost"), On: autopostS.Get() && accountS.Get() != "", OnChange: func(v bool) { autopostS.Set(v) }}),
				),
				If(accountS.Get() == "", P(css.Class("muted rec-autopost-hint"), uistate.T("recurring.autopostNeedsAccount"))),
				uiw.ToggleRow(uiw.ToggleRowProps{Label: uistate.T("recurring.autopay"), On: autopayS.Get(), OnChange: func(v bool) { autopayS.Set(v) }}),
				// XC3: annual/quarterly bill smoothing — offered only for cadences with off
				// periods to accrue across; a quiet explainer says what it does.
				If(slices.Contains([]string{string(domain.CadenceQuarterly), string(domain.CadenceTwiceAYear), string(domain.CadenceYearly)}, cadenceS.Get()),
					Div(css.Class("rec-smooth-field"), Attr("data-testid", "rec-smooth-field"),
						uiw.ToggleRow(uiw.ToggleRowProps{Label: uistate.T("recurring.smoothLabel"), On: smoothS.Get(), OnChange: func(v bool) { smoothS.Set(v) }}),
						P(css.Class("muted rec-autopost-hint"), uistate.T("recurring.smoothExplainer")))),
			),
			If(errS.Get() != "", P(css.Class("err"), Attr("role", "alert"), errS.Get())),
		),
	)
}

// recurOpened is what a form was opened with.
type recurOpened struct {
	Form    recurringkernel.Form
	Problem string
}

// recurFormSeed returns the item to edit, or an empty form with the id of a new one.
func recurFormSeed(itemID string, isNew bool) recurOpened {
	if isNew {
		return recurOpened{Form: recurringkernel.Form{Draft: recurringkernel.Draft{ID: kernel.NewID()}}}
	}
	form, problem := openRecurring(itemID)
	return recurOpened{Form: form, Problem: problem}
}

// recurAutopostWrapClass dims the auto-post toggle while no account is linked (the
// toggle would be inert — auto-post needs an account to post into).
func recurAutopostWrapClass(accountID string) string {
	if accountID == "" {
		return "rec-toggle-disabled"
	}
	return ""
}
