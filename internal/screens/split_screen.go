// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"maps"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/mermaid"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/split"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// splitInput is what is typed into the form for a shared cost.
type splitInput struct {
	ID, Amount, What, PayerID string
	Weighted                  bool
	Chosen                    map[string]bool
	Weights                   map[string]string
}

// draft reads the input. An amount or a weight that is no number is refused by the kernel, in the words
// for an amount or a weight that is out of range.
func (in splitInput) draft(form household.CostForm) household.CostDraft {
	out := form.Edit.CostDraft
	out.ID, out.PayerID, out.What, out.Amount = in.ID, in.PayerID, in.What, nil
	if minor, err := money.ParseMinor(strings.TrimSpace(in.Amount), currency.Decimals(out.Currency)); err == nil {
		amount := money.New(minor, out.Currency)
		out.Amount = &amount
	}
	out.How, out.SharedBy, out.Parts = household.Equally, nil, map[string]*int{}
	if in.Weighted {
		out.How = household.ByParts
	}
	for _, person := range form.People {
		if !in.Chosen[person.ID] {
			continue
		}
		out.SharedBy = append(out.SharedBy, person.ID)
		if text := strings.TrimSpace(in.Weights[person.ID]); text != "" {
			part, err := strconv.Atoi(text)
			if err != nil {
				part = -1
			}
			out.Parts[person.ID] = &part
		}
	}
	return out
}

// Split shows the form for a shared cost and who owes whom over all of them. The household area of the
// kernel divides the cost, keeps it and works out the payments.
func Split() ui.Node {
	app := appstate.Default
	if app == nil {
		return uiw.Card(uiw.CardProps{Body: P(css.Class("empty"), uistate.T("common.notReady"))})
	}
	_ = uistate.UseDataRevision().Get()
	form, formProblem := askHousehold(func(ctx context.Context, api household.API) (household.CostForm, error) {
		return api.CostForm(ctx, "")
	})
	page, pageProblem := readHousehold(app)

	// The payer starts as the member the app is looking at, if there is one.
	fresh := func(payer string) splitInput {
		return splitInput{ID: kernel.NewID(), PayerID: payer, Chosen: map[string]bool{}, Weights: map[string]string{}}
	}
	input := ui.UseState(fresh(uistate.UseActiveMember().Get()))
	errS := ui.UseState("")
	change := func(edit func(*splitInput)) {
		next := input.Get()
		next.Chosen, next.Weights = maps.Clone(next.Chosen), maps.Clone(next.Weights)
		edit(&next)
		errS.Set("")
		input.Set(next)
	}
	onAmount := ui.UseEvent(func(v string) { change(func(in *splitInput) { in.Amount = v }) })
	onDesc := ui.UseEvent(func(v string) { change(func(in *splitInput) { in.What = v }) })
	onPayer := ui.UseEvent(func(e ui.Event) { change(func(in *splitInput) { in.PayerID = e.GetValue() }) })
	toggle := func(id string) { change(func(in *splitInput) { in.Chosen[id] = !in.Chosen[id] }) }
	setWeight := func(id, v string) { change(func(in *splitInput) { in.Weights[id] = v }) }
	selectAll := ui.UseEvent(Prevent(func() {
		change(func(in *splitInput) {
			for _, person := range form.People {
				in.Chosen[person.ID] = true
			}
		})
	}))
	clearAll := ui.UseEvent(Prevent(func() { change(func(in *splitInput) { clear(in.Chosen) }) }))
	download := ui.UseEvent(Prevent(downloadSharedCosts))

	in := input.Get()
	draft := in.draft(form)
	// The kernel has no parts before the form is complete, so a problem only shows from then on.
	complete := strings.TrimSpace(in.Amount) != "" && in.PayerID != "" && len(draft.SharedBy) > 0
	var parts []household.Part
	problem := formProblem
	if complete && problem == "" {
		parts, problem = askHousehold(func(ctx context.Context, api household.API) ([]household.Part, error) {
			return api.Parts(ctx, draft)
		})
	}
	names, shares := map[string]string{}, map[string]money.Money{}
	for _, person := range form.People {
		names[person.ID] = person.Name
	}
	var owes []split.Transfer
	for _, part := range parts {
		shares[part.Who.ID] = part.Amount
		if part.Who.ID != in.PayerID && !part.Amount.IsZero() {
			owes = append(owes, split.Transfer{From: part.Who.ID, To: in.PayerID, Amount: part.Amount.Amount})
		}
	}
	save := ui.UseEvent(Prevent(func() {
		if saved := changeHousehold(uistate.T("split.saved"), func(ctx context.Context, api household.API) (kernel.Receipt, error) {
			return api.Split(ctx, draft)
		}); saved != "" {
			errS.Set(saved)
			return
		}
		errS.Set("")
		input.Set(fresh(""))
	}))

	payerOpts := []ui.Node{Option(Value(""), SelectedIf(in.PayerID == ""), uistate.T("split.noPayer"))}
	for _, person := range form.People {
		payerOpts = append(payerOpts, Option(Value(person.ID), SelectedIf(in.PayerID == person.ID), person.Name))
	}
	var memberBody ui.Node
	if len(form.People) == 0 {
		memberBody = ui.CreateElement(EmptyStateCTA, emptyCTAProps{
			Message:  uistate.T("split.noMembers"),
			CTALabel: uistate.T("split.goToMembers"),
			Href:     uistate.RoutePath("/members"),
		})
	} else {
		memberBody = hhRowsList(MapKeyed(form.People,
			func(person household.Who) any { return person.ID },
			func(person household.Who) ui.Node {
				share := ""
				if part, ok := shares[person.ID]; ok {
					share = fmtMoney(part)
				}
				return ui.CreateElement(SplitMemberRow, splitMemberRowProps{
					Person: person, On: in.Chosen[person.ID], Weighted: in.Weighted, Weight: in.Weights[person.ID],
					Share: share, OnToggle: toggle, OnWeight: setWeight,
				})
			}))
	}
	var memberControls ui.Node = Fragment()
	if len(form.People) > 1 {
		memberControls = Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2, tw.ItemsCenter), Style(map[string]string{"margin-bottom": "var(--space-3)"}),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "split-select-all"), OnClick(selectAll), uistate.T("split.selectAll")),
			// "Clear" is the destructive (deselect-all) counterpart to the additive
			// "Select all" — a ghost-danger style distinguishes the two (G12 §2).
			Button(css.Class("btn btn-ghost-danger"), Type("button"), OnClick(clearAll), uistate.T("split.clear")),
		)
	}
	var owesRows []ui.Node
	for _, transfer := range owes {
		owesRows = append(owesRows, Div(css.Class("row"),
			Span(css.Class("row-desc"), uistate.T("split.owes", names[transfer.From], names[transfer.To])),
			Span(css.Class("budget-amount"), fmtMoney(money.New(transfer.Amount, draft.Currency))),
		))
	}
	if errS.Get() != "" {
		problem = errS.Get()
	}

	return Div(
		rptSection("sec-split-calc", uistate.T("nav.split"), nil,
			Fragment(
				P(css.Class("muted"), uistate.T("split.hint")),
				Div(css.Class("form-grid"),
					Input(css.Class("field"), Type("text"), Attr("inputmode", "decimal"), Attr("aria-label", uistate.T("split.amount")), Attr("data-testid", "split-amount"), Placeholder(uistate.T("split.amount")), OnInput(onAmount), uiw.FieldValue(in.Amount)),
					Input(css.Class("field"), Type("text"), Attr("aria-label", uistate.T("split.whatForLabel")), Placeholder(uistate.T("split.whatForLabel")), OnInput(onDesc), uiw.FieldValue(in.What)),
					Select(css.Class("field"), Attr("aria-label", uistate.T("split.payer")), Attr("data-testid", "split-payer"), Title(uistate.T("split.payer")), OnChange(onPayer), payerOpts),
				),
				uiw.ToggleRow(uiw.ToggleRowProps{Label: uistate.T("split.byWeight"), On: in.Weighted, OnChange: func(v bool) { change(func(in *splitInput) { in.Weighted = v }) }}),
				errText("split-err", problem),
			),
		),
		rptSection("sec-split-members", uistate.T("split.members"), nil, Fragment(memberControls, memberBody)),
		If(!complete && len(draft.SharedBy) > 0 && draft.Amount != nil,
			P(css.Class("muted"), uistate.T("split.pickPayerHint")),
		),
		// "This split" is what is about to be saved, "Running balance" what was.
		If(len(owes) > 0, rptSection("sec-split-this", uistate.T("split.thisSplit"), nil,
			Fragment(
				Div(css.Class("rows"), owesRows),
				// Who-owes-whom as a Mermaid digraph (C70): debtor → payer, labelled.
				uiw.Mermaid(uiw.MermaidProps{
					Source: mermaid.FromSettleUp(owes,
						func(id string) string { return names[id] },
						func(v int64) string { return money.FormatMinor(v, currency.Decimals(draft.Currency)) }),
					Label: uistate.T("split.whoOwesWhom"),
					Class: tw.Fold(tw.Mt2),
				}),
				Div(css.Class(tw.Flex, tw.FlexWrap, tw.Gap2, tw.Py1),
					Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "split-save-cost"), Title(uistate.T("split.saveSplitTitle")), OnClick(save), uistate.T("split.saveSplit"))),
			),
		)),
		rptSection("sec-split-balance", uistate.T("split.runningBalance"), nil, splitBalance(page, pageProblem, download)),
	)
}

// splitBalance shows where everyone stands over all saved costs and payments, and the payments that
// bring everyone to even.
func splitBalance(page *household.Page, problem string, download ui.Handler) ui.Node {
	if page == nil {
		return householdProblem("split-balance-unavailable", problem)
	}
	var rows []ui.Node
	for _, balance := range page.Balances {
		label, class := uistate.T("split.netIsOwed", whoName(balance.Who)), "budget-amount"
		switch balance.Standing {
		case household.IsEven:
			continue
		case household.Owes:
			label, class = uistate.T("split.netOwes", whoName(balance.Who)), "budget-amount text-down"
		}
		rows = append(rows, Div(css.Class("row"), Attr("data-testid", "split-net-"+balance.Who.ID),
			Span(css.Class("row-desc"), label),
			Span(ClassStr(class), fmtMoney(balance.Open)),
		))
	}
	empty := len(page.Balances) == 0 && len(page.Unclear) == 0
	return Fragment(
		P(css.Class("muted"), uistate.T("split.runningBalanceHint")),
		If(empty, P(css.Class("muted"), uistate.T("split.runningBalanceEmpty"))),
		If(len(page.Unclear) > 0, P(css.Class("notice-danger"), Attr("role", "alert"), uistate.T(household.ProblemUnclear))),
		If(len(rows) > 0, Div(css.Class("rows"), rows)),
		If(len(page.Payments) > 0, Div(
			P(css.Class("budget-sub"), uistate.T("split.squareUpHint")),
			hhRowsList(MapKeyed(page.Payments, func(debt household.Debt) any { return debt.ID }, func(debt household.Debt) ui.Node {
				return ui.CreateElement(settleTransferRow, settleTransferRowProps{Debt: debt, CanEdit: page.CanEdit})
			})),
		)),
		If(!empty && len(rows) == 0 && len(page.Unclear) == 0, P(css.Class("muted"), uistate.T("split.allSettled"))),
		If(!empty, Div(css.Class(tw.Mt2),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "split-export"), Title(uistate.T("split.downloadCsvTitle")), OnClick(download), uistate.T("split.downloadCsv")))),
	)
}

// whoName names somebody who shared a cost, also one who has left.
func whoName(who household.Who) string {
	if who.Name == "" {
		return uistate.T("split.someone")
	}
	return who.Name
}

func downloadSharedCosts() {
	file, problem := askHousehold(func(ctx context.Context, api household.API) (household.File, error) { return api.Export(ctx) })
	if problem != "" {
		uistate.PostNotice(problem, true)
		return
	}
	downloadBytes(file.Name, file.MIME, file.Data)
}

type settleTransferRowProps struct {
	Debt    household.Debt
	CanEdit bool
}

// settleTransferRow renders one payment that is to be made, with a button that records it.
func settleTransferRow(props settleTransferRowProps) ui.Node {
	debt := props.Debt
	from, to, amount := whoName(debt.From), whoName(debt.To), fmtMoney(debt.Amount)
	record := ui.UseEvent(Prevent(func() {
		problem := changeHousehold(uistate.T("split.recorded", from, to, amount), func(ctx context.Context, api household.API) (kernel.Receipt, error) {
			return api.Pay(ctx, household.PaymentDraft{DebtID: debt.ID})
		})
		if problem != "" {
			uistate.PostNotice(problem, true)
		}
	}))
	return Div(css.Class("row"), Attr("data-testid", "split-debt-"+debt.ID),
		Span(css.Class("row-desc"), uistate.T("split.pays", from, to)),
		Span(css.Class("budget-amount"), amount),
		// The button names the payment, so that nobody records the wrong one of several (G12 §7).
		If(props.CanEdit, Button(css.Class("btn"), Type("button"), Title(uistate.T("split.recordSettledTitle")), OnClick(record), uistate.T("split.record", from, to, amount))),
	)
}

type splitMemberRowProps struct {
	Person   household.Who
	On       bool
	Weighted bool
	Weight   string // current weight input value (proportional mode)
	Share    string // pre-formatted share; "" hides the amount
	OnToggle func(id string)
	OnWeight func(id, value string)
}

// SplitMemberRow renders one member in the split picker: an include toggle, a
// weight input (only in proportional mode while included), and the computed
// share. It owns its weight-input hook (per the no-hooks-in-loops rule), so the
// member list can render many rows safely.
func SplitMemberRow(props splitMemberRowProps) ui.Node {
	m := props.Person
	onWeight := ui.UseEvent(func(v string) { props.OnWeight(m.ID, v) })

	weightField := Fragment()
	if props.Weighted && props.On {
		weightField = Input(css.Class("field"), Type("number"), Attr("aria-label", uistate.T("split.weight")),
			Style(map[string]string{"max-width": "8rem"}),
			Placeholder(uistate.T("split.weight")), Attr("min", "0"), Attr("max", "1000"), Step("1"), OnInput(onWeight), uiw.FieldValue(props.Weight))
	}
	share := Fragment()
	if props.Share != "" {
		share = Span(css.Class("budget-amount"), props.Share)
	}
	return Div(css.Class("row", tw.Flex, tw.ItemsCenter, tw.Gap2),
		Div(css.Class(tw.Flex1),
			uiw.ToggleRow(uiw.ToggleRowProps{Label: m.Name, On: props.On, OnChange: func(bool) { props.OnToggle(m.ID) }}),
		),
		weightField,
		share,
	)
}
