// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	rulekernel "github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/textutil"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// RuleAddFormProps configures the form for a new rule.
type RuleAddFormProps struct {
	// OnDone is called after the rule was added. On a problem the form stays open.
	OnDone func()
	// MatchInputID is the element id of the match field, so that something on the page can focus
	// it. Only one form at a time may have it (C107).
	MatchInputID string
	// InlineSubmit gives the form its own submit button and leaves out the shared form id, which
	// belongs to the one in the modal (QA M2).
	InlineSubmit bool
}

// RuleAddForm is the form for a new rule, on the Rules page and in the add modal.
func RuleAddForm(props RuleAddFormProps) ui.Node {
	return ui.CreateElement(ruleAddForm, props)
}

func ruleAddForm(props RuleAddFormProps) ui.Node {
	// "Always categorize like this" on a transaction leaves its merchant and category here. They
	// have to be in the fields on the first render (C622); after that a blank visit starts empty.
	pending := uistate.UseRuleDraft()
	ui.UseEffect(func() func() {
		if pending.Get() != nil {
			uistate.ClearRuleDraft()
		}
		return nil
	}, "rule-draft-consume")
	var seed rulekernel.Seed
	if d := pending.Get(); d != nil {
		seed.Text, seed.CategoryID = d.Match, d.CategoryID
	}
	return ruleFormFor(seed, ruleFormProps{
		TestID: "rule-add", TextID: props.MatchInputID, InlineSubmit: props.InlineSubmit, OnDone: props.OnDone,
	})
}

// RuleEditFormProps configures the form for a saved rule.
type RuleEditFormProps struct {
	RuleID string
	OnDone func()
}

// RuleEditForm is the form for a saved rule.
func RuleEditForm(props RuleEditFormProps) ui.Node {
	textID := "rule-edit-" + props.RuleID
	ui.UseEffect(func() func() {
		focusByID(textID)
		return nil
	}, true)
	return ruleFormFor(rulekernel.Seed{RuleID: props.RuleID}, ruleFormProps{TestID: "rule-edit", TextID: textID, OnDone: props.OnDone})
}

func ruleFormFor(seed rulekernel.Seed, props ruleFormProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	problem := withRules(func(ctx context.Context, api rulekernel.API) (err error) {
		props.Form, err = api.Form(ctx, seed)
		return err
	})
	if problem != "" {
		return P(css.Class("empty"), problem)
	}
	return ui.CreateElement(ruleForm, props)
}

type ruleFormProps struct {
	Form           rulekernel.Form
	TestID, TextID string
	InlineSubmit   bool
	OnDone         func()
}

// ruleFields is the form as it stands, with what is typed kept as text.
type ruleFields struct {
	Draft             rulekernel.Draft
	From, To, Tags    string
	FirstDay, LastDay string
}

func newRuleFields(d rulekernel.Draft) ruleFields {
	if d.ID == "" {
		d.ID = kernel.NewID()
	}
	amount := func(m *money.Money) string {
		if m == nil {
			return ""
		}
		return money.FormatMinor(m.Amount, currency.Decimals(m.Currency))
	}
	day := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format(time.DateOnly)
	}
	return ruleFields{Draft: d, From: amount(d.From), To: amount(d.To), Tags: strings.Join(d.Tags, ", "),
		FirstDay: day(d.FirstDay), LastDay: day(d.LastDay)}
}

// draft reads what is typed. What the kernel has to say about it, the kernel says.
func (f ruleFields) draft() (rulekernel.Draft, error) {
	d := f.Draft
	d.Tags = textutil.CommaFields(f.Tags)
	for _, amount := range []struct {
		text string
		into **money.Money
	}{{f.From, &d.From}, {f.To, &d.To}} {
		value, err := ruleAmount(amount.text, d.Currency, currency.Decimals(d.Currency))
		if err != nil {
			return d, errors.New(uistate.T("rules.amountUnreadable"))
		}
		*amount.into = value
	}
	for _, day := range []struct {
		text string
		into *time.Time
	}{{f.FirstDay, &d.FirstDay}, {f.LastDay, &d.LastDay}} {
		*day.into = time.Time{}
		if day.text == "" {
			continue
		}
		value, err := time.Parse(time.DateOnly, day.text)
		if err != nil {
			return d, errors.New(uistate.T("rules.dayUnreadable"))
		}
		*day.into = value
	}
	return d, nil
}

// ruleFormState is what the parts of the form share.
type ruleFormState struct {
	props  ruleFormProps
	fields ui.State[ruleFields]
}

func (s ruleFormState) edit(change func(*ruleFields)) {
	s.fields.Update(func(f ruleFields) ruleFields {
		change(&f)
		return f
	})
}

// text returns the handler of one text field.
func (s ruleFormState) text(field func(*ruleFields) *string) ui.Handler {
	return ui.UseEvent(func(v string) { s.edit(func(f *ruleFields) { *field(f) = v }) })
}

// tick returns the handler of one checkbox.
func (s ruleFormState) tick(set func(*ruleFields, bool)) ui.Handler {
	return ui.UseEvent(func(e ui.Event) {
		on := e.IsChecked()
		s.edit(func(f *ruleFields) { set(f, on) })
	})
}

func ruleForm(props ruleFormProps) ui.Node {
	s := ruleFormState{props: props, fields: ui.UseState(newRuleFields(props.Form.Draft))}
	problemS := ui.UseState("")
	pickerOpen := ui.UseState(false)
	onNewCategory := ui.UseEvent(func() { pickerOpen.Set(true) })
	isNew := props.Form.Draft.ID == ""

	submit := ui.UseEvent(Prevent(func() {
		problem := saveRule(s.fields.Get(), isNew)
		problemS.Set(problem)
		if problem != "" {
			return
		}
		if isNew {
			s.fields.Set(newRuleFields(rulekernel.Draft{Currency: props.Form.Draft.Currency}))
		}
		if props.OnDone != nil {
			props.OnDone()
		}
	}))
	limits := s.limitFields()
	actions := s.actionFields(TxnNewCategoryAction(props.TestID+"-new-category", pickerOpen.Get(), onNewCategory), problemS.Get())
	onPast := s.tick(func(f *ruleFields, on bool) {
		f.Draft.Past = rulekernel.Leave
		if on {
			f.Draft.Past = rulekernel.Change
		}
	})

	picker := Fragment()
	if pickerOpen.Get() {
		picker = ui.CreateElement(CategoryPicker, CategoryPickerProps{
			Kind: ruleCategoryKind(s.fields.Get().Draft, props.Form.Categories), Selected: s.fields.Get().Draft.Category,
			OnPick: func(id string) {
				s.edit(func(f *ruleFields) { f.Draft.Category = id })
				pickerOpen.Set(false)
			},
			OnClose: func() { pickerOpen.Set(false) },
		})
	}
	args := []any{css.Class("form-grid"), Attr("data-testid", props.TestID+"-form"), OnSubmit(submit)}
	if !props.InlineSubmit {
		args = append(args, Attr("id", props.TestID+"-form"))
	}
	args = append(args, actions, limits, ruleTrialNote(s.fields.Get()),
		// Saving alone is for transactions to come; this also goes over the saved ones.
		Label(css.Class("fg-span", tw.Flex, tw.ItemsCenter, tw.Gap2), Style(map[string]string{"cursor": "pointer"}),
			Input(css.Class("cf-check"), Type("checkbox"), Attr("data-testid", props.TestID+"-apply-existing"),
				OnChange(onPast), Checked(s.fields.Get().Draft.Past != rulekernel.Leave)),
			Div(css.Class("row-main"),
				Span(uistate.T("rules.applyExistingOpt")),
				Span(css.Class("row-meta", tw.TextDim), uistate.T("rules.applyExistingOptHint")))),
		Div(css.Class("fg-span"), errText(props.TestID+"-err", problemS.Get())),
		If(props.InlineSubmit, Div(css.Class("fg-span"), Button(css.Class("btn btn-primary"), Type("submit"),
			Attr("data-testid", props.TestID+"-submit"), uistate.T("rules.addRule")))),
	)
	return Fragment(Form(args...), picker)
}

// saveRule adds or changes a rule and says so, with a way back. It returns what is wrong, or "".
func saveRule(fields ruleFields, isNew bool) string {
	draft, err := fields.draft()
	if err != nil {
		return err.Error()
	}
	var receipt kernel.Receipt
	changes := 0
	problem := withRules(func(ctx context.Context, api rulekernel.API) (err error) {
		if draft.Past != rulekernel.Leave {
			trial, err := api.Try(ctx, draft)
			if err != nil {
				return err
			}
			changes = trial.Past.Changes
		}
		if isNew {
			receipt, err = api.Add(ctx, draft)
		} else {
			receipt, err = api.Edit(ctx, draft)
		}
		return err
	})
	if problem != "" {
		return problem
	}
	text := uistate.T("rules.saved")
	switch {
	case changes > 0:
		text = uistate.T("rules.retroApplied", plural(changes, "transaction"))
	case isNew:
		text = uistate.T("rules.added")
	}
	uistate.PostKernelUndo(text, receipt)
	return ""
}

// ruleTrialNote says what the rule would fit, counted by the same function that files with it.
func ruleTrialNote(fields ruleFields) ui.Node {
	draft, err := fields.draft()
	if err != nil {
		return Fragment()
	}
	var trial rulekernel.Trial
	if withRules(func(ctx context.Context, api rulekernel.API) (err error) {
		trial, err = api.Try(ctx, draft)
		return err
	}) != "" {
		return Fragment() // it says nothing yet; saving names the problem
	}
	text := uistate.T("rules.matchCountMeta", plural(trial.Fits, "transaction"))
	if len(trial.Names) > 0 {
		text += " (" + strings.Join(trial.Names, ", ") + ")"
	}
	if trial.Above != "" {
		text += " " + uistate.T("rules.goesAbove", trial.Above)
	}
	return P(css.Class("muted", "fg-span"), Attr("role", "status"), text)
}

// actionFields are the text and what the rule does with whatever has it: first the trigger, then
// the actions.
func (s ruleFormState) actionFields(newCategory ui.Node, problem string) ui.Node {
	f, form, testID := s.fields.Get(), s.props.Form, s.props.TestID
	text := []any{css.Class("field"), Type("text"), Placeholder(uistate.T("rules.matchPlaceholder")),
		Attr("aria-label", uistate.T("rules.matchFieldLabel")), OnInput(s.text(func(f *ruleFields) *string { return &f.Draft.Text }))}
	if s.props.TextID != "" {
		text = append(text, Attr("id", s.props.TextID))
	}
	text = append(append(text, errAttrs(testID+"-err", problem)...), uiw.FieldValue(f.Draft.Text))
	onTags := s.text(func(f *ruleFields) *string { return &f.Tags })
	onRename := s.text(func(f *ruleFields) *string { return &f.Draft.Rename })
	onReviewed := s.tick(func(f *ruleFields, on bool) { f.Draft.Reviewed = on })
	onLeaveOut := s.tick(func(f *ruleFields, on bool) { f.Draft.LeaveOut = on })
	return Fragment(
		uiw.FormField(uistate.T("rules.matchFieldLabel"), Input(text...)),
		uiw.FormField(uistate.T("rules.categoryFieldLabel"), Div(css.Class("txn-cat-row"),
			uiw.SelectInput(uiw.SelectInputProps{
				Options: ruleCategoryOptions(f.Draft, form.Categories), Selected: f.Draft.Category,
				OnChange:  func(v string) { s.edit(func(f *ruleFields) { f.Draft.Category = v }) },
				AriaLabel: uistate.T("rules.categoryFieldLabel"), TestID: testID + "-category-select",
			}), newCategory)),
		uiw.FormField(uistate.T("rules.tagsFieldLabel"), Input(css.Class("field"), Type("text"),
			Attr("aria-label", uistate.T("rules.tagsFieldLabel")), Placeholder(uistate.T("rules.tagsPlaceholder")), OnInput(onTags), uiw.FieldValue(f.Tags))),
		uiw.FormField(uistate.T("rules.renameDescFieldLabel"), Input(css.Class("field"), Type("text"),
			Attr("aria-label", uistate.T("rules.renameDescFieldLabel")), Placeholder(uistate.T("rules.renameDescPlaceholder")), OnInput(onRename), uiw.FieldValue(f.Draft.Rename))),
		uiw.FormField(uistate.T("rules.billAccountFieldLabel"), s.accountPicker("-billacct", "rules.billAccountFieldLabel", "rules.billNone",
			f.Draft.PaysID, func(f *ruleFields, id string) { f.Draft.PaysID = id })),
		uiw.FormField(uistate.T("rules.memberFieldLabel"), uiw.SelectInput(uiw.SelectInputProps{
			Options: ruleChoiceOptions("rules.memberNone", form.Members), Selected: f.Draft.MemberID,
			OnChange:  func(v string) { s.edit(func(f *ruleFields) { f.Draft.MemberID = v }) },
			AriaLabel: uistate.T("rules.memberFieldLabel"), TestID: testID + "-member-select",
		})),
		ruleTick(testID+"-reviewed", "rules.reviewedFieldLabel", f.Draft.Reviewed, onReviewed),
		ruleTick(testID+"-exclude", "rules.excludeFieldLabel", f.Draft.LeaveOut, onLeaveOut),
	)
}

// limitFields narrow what the rule fits.
func (s ruleFormState) limitFields() ui.Node {
	f, form, testID := s.fields.Get(), s.props.Form, s.props.TestID
	onExact := s.tick(func(f *ruleFields, on bool) { f.Draft.Exact = on })
	input := func(name, label, kind, value string, field func(*ruleFields) *string) ui.Node {
		args := []any{css.Class("field"), Type(kind), Attr("data-testid", testID+name), Attr("aria-label", uistate.T(label)),
			OnInput(s.text(field)), uiw.FieldValue(value)}
		if kind == "text" {
			args = append(args, Attr("inputmode", "decimal"))
		}
		return uiw.FormField(uistate.T(label), Input(args...))
	}
	from := input("-from", "rules.fromLabel", "text", f.From, func(f *ruleFields) *string { return &f.From })
	to := input("-to", "rules.toLabel", "text", f.To, func(f *ruleFields) *string { return &f.To })
	firstDay := input("-first-day", "rules.firstDayLabel", "date", f.FirstDay, func(f *ruleFields) *string { return &f.FirstDay })
	lastDay := input("-last-day", "rules.lastDayLabel", "date", f.LastDay, func(f *ruleFields) *string { return &f.LastDay })
	currencies := make([]uiw.SelectOption, 0, len(form.Currencies))
	for _, code := range form.Currencies {
		currencies = append(currencies, uiw.SelectOption{Value: code, Label: code})
	}
	return Fieldset(css.Class("cond-slots", "fg-span"),
		Legend(uistate.T("rules.limitsLabel")),
		P(css.Class("muted"), uistate.T("rules.limitsHint")),
		ruleTick(testID+"-exact", "rules.exactLabel", f.Draft.Exact, onExact),
		Div(css.Class("form-grid"),
			uiw.FormField(uistate.T("tc4n5.rule.flow"), uiw.SelectInput(uiw.SelectInputProps{
				Options: []uiw.SelectOption{
					{Value: string(rulekernel.EitherWay), Label: uistate.T("rules.eitherWay")},
					{Value: string(rulekernel.GoingOut), Label: uistate.T("tc4n5.rule.outflow")},
					{Value: string(rulekernel.ComingIn), Label: uistate.T("tc4n5.rule.inflow")},
				},
				Selected:  string(f.Draft.Flow),
				OnChange:  func(v string) { s.edit(func(f *ruleFields) { f.Draft.Flow = rulekernel.Flow(v) }) },
				AriaLabel: uistate.T("tc4n5.rule.flow"), TestID: testID + "-flow-select",
			})),
			from, to,
			If(len(currencies) > 1, uiw.FormField(uistate.T("rules.currencyLabel"), uiw.SelectInput(uiw.SelectInputProps{
				Options: currencies, Selected: f.Draft.Currency,
				OnChange:  func(v string) { s.edit(func(f *ruleFields) { f.Draft.Currency = v }) },
				AriaLabel: uistate.T("rules.currencyLabel"), TestID: testID + "-currency-select",
			}))),
			uiw.FormField(uistate.T("rules.accountLabel"), s.accountPicker("-account", "rules.accountLabel", "rules.anyAccount",
				f.Draft.AccountID, func(f *ruleFields, id string) { f.Draft.AccountID = id })),
			firstDay, lastDay),
		MapKeyed(form.Kept, func(k rulekernel.Kept) any { return k.ID }, func(k rulekernel.Kept) ui.Node {
			return ui.CreateElement(ruleKeptLimit, ruleKeptProps{Kept: k, On: slices.Contains(f.Draft.Kept, k.ID), State: s})
		}),
	)
}

func (s ruleFormState) accountPicker(name, label, none, selected string, set func(*ruleFields, string)) ui.Node {
	var accounts []domain.Account
	if app := appstate.Default; app != nil {
		accounts = app.Accounts()
	}
	return accountpicker.Picker(accountpicker.Props{
		ID: s.props.TestID + name + s.props.Form.Draft.ID, Label: uistate.T(label), Accounts: accounts, Selected: selected,
		OnChange:   func(id string) { s.edit(func(f *ruleFields) { set(f, id) }) },
		ClearLabel: uistate.T(none), TestID: s.props.TestID + name + "-select",
	})
}

type ruleKeptProps struct {
	Kept  rulekernel.Kept
	On    bool
	State ruleFormState
}

// ruleKeptLimit is a limit the form has no field for: it can only stay or go.
func ruleKeptLimit(props ruleKeptProps) ui.Node {
	onKeep := props.State.tick(func(f *ruleFields, on bool) {
		f.Draft.Kept = slices.DeleteFunc(slices.Clone(f.Draft.Kept), func(id string) bool { return id == props.Kept.ID })
		if on {
			f.Draft.Kept = append(f.Draft.Kept, props.Kept.ID)
		}
	})
	return Label(css.Class("cond-slot-header"),
		Input(css.Class("cf-check"), Type("checkbox"), Checked(props.On), OnChange(onKeep)),
		Span(ruleKeptText(props.Kept)))
}

func ruleTick(testID, label string, on bool, onChange ui.Handler) ui.Node {
	return Label(css.Class("cond-slot-header", "fg-span"),
		Input(css.Class("cf-check"), Type("checkbox"), Attr("data-testid", testID), Checked(on), OnChange(onChange)),
		Span(uistate.T(label)))
}

func ruleChoiceOptions(none string, choices []rulekernel.Choice) []uiw.SelectOption {
	out := []uiw.SelectOption{{Value: "", Label: uistate.T(none)}}
	for _, c := range choices {
		out = append(out, uiw.SelectOption{Value: c.ID, Label: c.Name})
	}
	return out
}

// ruleCategoryOptions offers the categories money in that direction can have, and both kinds when
// the rule wants no direction (#187).
func ruleCategoryOptions(d rulekernel.Draft, categories []rulekernel.CategoryChoice) []uiw.SelectOption {
	out := []uiw.SelectOption{{Value: "", Label: uistate.T("rules.chooseCategory")}}
	add := func(kind domain.CategoryKind, label func(path string) string) {
		for _, c := range categories {
			if c.Kind == kind {
				out = append(out, uiw.SelectOption{Value: c.ID, Label: label(c.Path)})
			}
		}
	}
	plain := func(path string) string { return path }
	switch d.Flow {
	case rulekernel.ComingIn:
		add(domain.KindIncome, plain)
	case rulekernel.GoingOut:
		add(domain.KindExpense, plain)
	default:
		add(domain.KindExpense, plain)
		add(domain.KindIncome, func(path string) string { return uistate.T("rules.incomePath", path) })
	}
	return out
}

// ruleCategoryKind is the kind of the chosen category, else the one the rule's direction needs.
func ruleCategoryKind(d rulekernel.Draft, categories []rulekernel.CategoryChoice) domain.CategoryKind {
	for _, c := range categories {
		if c.ID == d.Category {
			return c.Kind
		}
	}
	if d.Flow == rulekernel.ComingIn {
		return domain.KindIncome
	}
	return domain.KindExpense
}

// ruleAmount reads an amount as typed. No text is no amount.
func ruleAmount(text, currencyCode string, decimals int) (*money.Money, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	minor, err := money.ParseMinor(text, decimals)
	if err != nil {
		return nil, err
	}
	amount := money.New(minor, currencyCode)
	return &amount, nil
}
