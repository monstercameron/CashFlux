// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// ─── FP-T1d: purchase history, and what a sale actually realized ─────────────
//
// Two surfaces, in the order they have to be used: record what the shares cost
// and when, then record the sale. The kernel works both out; the second never
// invents the first.

// holdingPanelProps is a panel below one holding.
type holdingPanelProps struct{ H investments.OldHolding }

// caution is a small line about something that needs attention.
func caution(id, text string) ui.Node {
	return P(ClassStr("t-caption "+tw.ColorClass("text-down")), Attr("data-testid", id), text)
}

// quiet is a small line that explains.
func quiet(id, text string) ui.Node {
	return P(css.Class("t-caption", tw.TextDim), Attr("data-testid", id), text)
}

// holdingLotsPanel lists the purchases of a holding and adds new ones, with their shares.
//
// Its own component so its input hooks sit at stable positions, and its open
// state lives in a shared atom rather than in the row: a background re-render
// remounts the list, and a form that vanishes mid-typing for invisible reasons
// is worse than no form.
func holdingLotsPanel(props holdingPanelProps) ui.Node {
	h := props.H
	openAtom := uistate.UseHoldingLotsOpen()
	idS := ui.UseState("")
	dateS := ui.UseState("")
	sharesS := ui.UseState("")
	costS := ui.UseState("")
	errS := ui.UseState("")

	onDate := ui.UseEvent(func(v string) { dateS.Set(v) })
	onShares := ui.UseEvent(func(v string) { sharesS.Set(v) })
	onCost := ui.UseEvent(func(v string) { costS.Set(v) })
	toggle := ui.UseEvent(Prevent(func() {
		if openAtom.Get() == h.ID {
			openAtom.Set("")
			return
		}
		dateS.Set(h.Today.Format(dateInput))
		errS.Set("")
		openAtom.Set(h.ID)
	}))
	add := ui.UseEvent(Prevent(func() {
		purchase := investments.Purchase{ID: formID(idS.Get(), idS.Set), HoldingID: h.ID}
		var ok bool
		if purchase.Day, ok = typedDay(dateS.Get()); !ok {
			// Without a day nobody can tell how long the shares were held, and that is the
			// difference between two tax rates.
			errS.Set(uistate.T("lots.errDate"))
			return
		}
		if purchase.Shares, ok = typedDecimal(sharesS.Get()); !ok {
			errS.Set(uistate.T("lots.errShares"))
			return
		}
		if purchase.Paid, ok = typedAmount(costS.Get(), h.Quote.Currency); !ok {
			errS.Set(uistate.T("lots.errCost"))
			return
		}
		problem := changeInvestments(uistate.T("investments.bought"), func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
			return api.Buy(ctx, purchase)
		})
		errS.Set(problem)
		if problem == "" {
			idS.Set("")
			sharesS.Set("")
			costS.Set("")
		}
	}))
	if h.Unclear {
		return Fragment()
	}

	open := openAtom.Get() == h.ID
	label := uistate.T("lots.show", len(h.Purchases))
	if open {
		label = uistate.T("lots.hide")
	}
	var body ui.Node = Fragment()
	if open {
		body = Div(css.Class("lot-panel"), Attr("data-testid", "holding-lots-"+h.ID),
			P(css.Class("t-caption", tw.TextDim), uistate.T("lots.why")),
			lotCoverage(h),
			If(len(h.Purchases) == 0, quiet("holding-lots-empty-"+h.ID, uistate.T("lots.none"))),
			Div(css.Class("lot-list"), MapKeyed(h.Purchases,
				func(p investments.Bought) any { return p.ID },
				func(p investments.Bought) ui.Node { return ui.CreateElement(lotRow, lotRowProps{P: p}) })),
			Form(css.Class("lot-add"), OnSubmit(add),
				labeledField(uistate.T("lots.date"),
					Input(css.Class("field"), Type("date"), Attr("data-testid", "lot-date-"+h.ID),
						uiw.FieldValue(dateS.Get()), OnInput(onDate))),
				labeledField(uistate.T("lots.shares"),
					Input(css.Class("field"), Type("number"), Step("any"), Attr("min", "0"),
						Attr("data-testid", "lot-shares-"+h.ID),
						uiw.FieldValue(sharesS.Get()), OnInput(onShares))),
				labeledField(uistate.T("lots.cost", currency.Symbol(h.Quote.Currency)),
					Input(css.Class("field"), Type("number"), Step("0.01"), Attr("min", "0"),
						Attr("data-testid", "lot-cost-"+h.ID),
						uiw.FieldValue(costS.Get()), OnInput(onCost))),
				Button(css.Class("btn"), Type("submit"), Attr("data-testid", "lot-add-"+h.ID),
					uistate.T("lots.add")),
			),
			If(errS.Get() != "", caution("holding-lots-err-"+h.ID, errS.Get())),
		)
	}
	return Div(css.Class("lot-wrap"),
		Button(css.Class("btn", "btn-quiet"), Type("button"),
			Attr("data-testid", "holding-lots-toggle-"+h.ID),
			Attr("aria-expanded", boolAttr(open)),
			OnClick(toggle), label),
		body)
}

// lotCoverage says when the purchases do not explain all shares, or more than there are. The reader
// has to learn that here rather than at the moment they try to record a sale.
func lotCoverage(h investments.OldHolding) ui.Node {
	switch {
	case h.Explained != nil:
		return caution("holding-lots-gap-"+h.ID, uistate.T("lots.tooMany", h.Explained.String(), h.Shares.String()))
	case len(h.Purchases) > 0 && h.Undated > 0:
		return quiet("holding-lots-gap-"+h.ID, uistate.T("lots.undated", h.Undated.String()))
	}
	return Fragment()
}

// lotRowProps is one purchase-history row.
type lotRowProps struct{ P investments.Bought }

// lotRow renders one purchase. Its own component so the delete handler's hook sits at
// a stable position rather than inside the list loop.
func lotRow(props lotRowProps) ui.Node {
	p := props.P
	del := ui.UseEvent(Prevent(func() {
		changeInvestmentsNoticed(uistate.T("investments.unbought"), func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
			return api.RemovePurchase(ctx, p.HoldingID, p.ID)
		})
	}))
	term, cost := uistate.T("lots.short"), fmtSigned(p.Paid)
	if p.Long {
		term = uistate.T("lots.long")
	}
	if p.CostUnknown {
		cost = uistate.T("investments.costUnknown")
	}
	day := p.Day.Format("2 Jan 2006")
	return Div(css.Class("lot-row"), Attr("data-testid", "lot-"+p.ID),
		Span(css.Class("lot-date"), day),
		Span(css.Class("lot-shares"), p.Shares.String()),
		Span(css.Class("lot-cost"), cost),
		// Held-long-enough is stated per lot, because it is the fact that changes
		// the rate and it changes on a specific day the reader cannot see coming.
		Span(css.Class("lot-term", tw.TextDim), Attr("data-testid", "lot-term-"+p.ID), term),
		Button(css.Class("btn", "btn-quiet"), Type("button"),
			Attr("data-testid", "lot-del-"+p.ID),
			Attr("aria-label", uistate.T("lots.removeAria", day)),
			OnClick(del), "×"),
	)
}

// --- recording a sale ------------------------------------------------------------

// typedSale reads the form of a sale. It is false while something is missing.
func typedSale(h investments.OldHolding, id, shares, received, day, pick string) (investments.Order, bool) {
	count, countOK := typedDecimal(shares)
	amount, amountOK := typedAmount(received, h.Quote.Currency)
	on, dayOK := typedDay(day)
	return investments.Order{
		ID: id, HoldingID: h.ID, Day: on, Shares: count, Received: amount, Pick: investments.Picking(pick), Stamp: h.Stamp,
	}, countOK && amountOK && dayOK
}

// holdingSellForm records a disposal and shows what it realized BEFORE it is saved: the figure changes
// sharply with the shares that are picked, so the reader has to see the consequence while the choice is
// still a choice.
func holdingSellForm(props holdingPanelProps) ui.Node {
	h := props.H
	openAtom := uistate.UseHoldingSellOpen()
	idS := ui.UseState("")
	sharesS := ui.UseState("")
	proceedsS := ui.UseState("")
	dateS := ui.UseState("")
	pickS := ui.UseState(string(investments.OldestFirst))

	onShares := ui.UseEvent(func(v string) { sharesS.Set(v) })
	onProceeds := ui.UseEvent(func(v string) { proceedsS.Set(v) })
	onDate := ui.UseEvent(func(v string) { dateS.Set(v) })
	cancel := ui.UseEvent(Prevent(func() { openAtom.Set("") }))

	// The form seeds itself for the common case — selling the whole position on
	// the day you are recording it — so the only figure that always has to be
	// typed is the one the app cannot know.
	if openAtom.Get() == h.ID && dateS.Get() == "" {
		sharesS.Set(h.Shares.String())
		dateS.Set(h.Today.Format(dateInput))
	}
	confirm := ui.UseEvent(Prevent(func() {
		order, ok := typedSale(h, formID(idS.Get(), idS.Set), sharesS.Get(), proceedsS.Get(), dateS.Get(), pickS.Get())
		if !ok || !changeInvestmentsNoticed(uistate.T("sell.saved", holdingName(h)), func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
			return api.Sell(ctx, order)
		}) {
			return
		}
		idS.Set("")
		sharesS.Set("")
		proceedsS.Set("")
		dateS.Set("")
		openAtom.Set("")
	}))
	if openAtom.Get() != h.ID || h.Unclear {
		return Fragment()
	}

	var preview ui.Node
	order, ok := typedSale(h, "", sharesS.Get(), proceedsS.Get(), dateS.Get(), pickS.Get())
	if ok {
		preview, ok = salePreview(h, order)
	} else {
		preview = quiet("sell-incomplete-"+h.ID, uistate.T("sell.incomplete"))
	}
	symbol := currency.Symbol(h.Quote.Currency)
	return Form(css.Class("sell-form"), Attr("data-testid", "sell-form-"+h.ID), OnSubmit(confirm),
		labeledField(uistate.T("sell.shares"),
			Input(css.Class("field"), Type("number"), Step("any"), Attr("min", "0"),
				Attr("data-testid", "sell-shares-"+h.ID),
				uiw.FieldValue(sharesS.Get()), OnInput(onShares))),
		labeledField(uistate.T("sell.proceeds", symbol),
			Input(css.Class("field"), Type("number"), Step("0.01"), Attr("min", "0"),
				Attr("data-testid", "sell-proceeds-"+h.ID),
				uiw.FieldValue(proceedsS.Get()), OnInput(onProceeds))),
		labeledField(uistate.T("sell.date"),
			Input(css.Class("field"), Type("date"), Attr("data-testid", "sell-date-"+h.ID),
				uiw.FieldValue(dateS.Get()), OnInput(onDate))),
		labeledField(uistate.T("sell.basisMethod"),
			uiw.SelectInput(uiw.SelectInputProps{
				Options: []uiw.SelectOption{
					{Value: string(investments.OldestFirst), Label: uistate.T("sell.methodFifo")},
					{Value: string(investments.DearestFirst), Label: uistate.T("sell.methodHifo")},
					{Value: string(investments.NewestFirst), Label: uistate.T("sell.methodLifo")},
				},
				Selected:  pickS.Get(),
				OnChange:  func(v string) { pickS.Set(v) },
				AriaLabel: uistate.T("sell.basisMethod"),
				TestID:    "sell-method-" + h.ID,
			})),
		preview,
		Div(css.Class("sell-actions"),
			Button(css.Class("btn", "btn-primary"), Type("submit"),
				Attr("data-testid", "sell-confirm-"+h.ID),
				Attr("aria-disabled", boolAttr(!ok)), uistate.T("sell.record")),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "sell-cancel-"+h.ID),
				OnClick(cancel), uistate.T("action.cancel"))),
	)
}

// salePreview says what a sale would realize, or why it cannot be recorded.
func salePreview(h investments.OldHolding, order investments.Order) (ui.Node, bool) {
	sale, problem := askInvestments(func(ctx context.Context, api investments.API) (investments.Outcome, error) {
		return api.PreviewSell(ctx, order)
	})
	if problem != "" {
		return caution("sell-problem-"+h.ID, problem), false
	}
	if sale.Gain == nil {
		return quiet("sell-nobasis-"+h.ID, uistate.T("sell.unknown")), true
	}
	// The split is shown even when one side is zero: "all of it is long-term" is
	// information, and an absent line reads as an oversight.
	none := fmtSigned(money.Zero(sale.Gain.Currency))
	return Div(css.Class("sell-preview"), Attr("data-testid", "sell-preview-"+h.ID),
		P(ClassStr("sell-gain "+tw.ColorClass(gainToneClass(sale.Gain.Amount))), Attr("data-testid", "sell-gain-"+h.ID),
			uistate.T("sell.gains", fmtSigned(*sale.Gain))),
		quiet("sell-split-"+h.ID, uistate.T("sell.split", fmtKnown(sale.Parts.Short, none), fmtKnown(sale.Parts.Long, none))),
		If(sale.Parts.Undated != nil, quiet("sell-undated-"+h.ID, uistate.T("sell.undated", fmtKnown(sale.Parts.Undated, none)))),
		P(css.Class("t-caption", tw.TextDim), uistate.T("sell.method")),
	), true
}

// --- recording income a position paid out (FP-T1f) --------------------------------

// holdingIncomePanel shows what a position has paid out and records a new payment.
//
// A dividend and a price rise move the account balance identically, so the
// growth chart cannot tell them apart — but one is cash the household received
// and was taxed on, and the other is a number on a screen. This is where the
// difference gets recorded.
func holdingIncomePanel(props holdingPanelProps) ui.Node {
	h := props.H
	openAtom := uistate.UseHoldingIncomeOpen()
	idS := ui.UseState("")
	amountS := ui.UseState("")
	dateS := ui.UseState("")
	categoryS := ui.UseState("")
	noteS := ui.UseState("")

	onAmount := ui.UseEvent(func(v string) { amountS.Set(v) })
	onDate := ui.UseEvent(func(v string) { dateS.Set(v) })
	onCategory := ui.UseEvent(func(v string) { categoryS.Set(v) })
	onNote := ui.UseEvent(func(v string) { noteS.Set(v) })
	toggle := ui.UseEvent(Prevent(func() {
		if openAtom.Get() == h.ID {
			openAtom.Set("")
			return
		}
		dateS.Set(h.Today.Format(dateInput))
		categoryS.Set(h.Paid.LastCategoryID)
		openAtom.Set(h.ID)
	}))
	record := ui.UseEvent(Prevent(func() {
		income := investments.Income{
			ID: formID(idS.Get(), idS.Set), HoldingID: h.ID, CategoryID: categoryS.Get(), Note: noteS.Get(),
			Description: uistate.T("income.defaultDesc", holdingName(h)),
		}
		var ok bool
		if income.Amount, ok = typedAmount(amountS.Get(), h.Paid.Year.Currency); !ok {
			uistate.PostNotice(uistate.T("income.errAmount"), true)
			return
		}
		if income.Day, ok = typedDay(dateS.Get()); !ok {
			// The date is the whole point of recording it — income is taxed in the
			// year it arrived, whatever was done with it afterwards.
			uistate.PostNotice(uistate.T("income.errDate"), true)
			return
		}
		if changeInvestmentsNoticed(uistate.T("income.recorded", fmtSigned(income.Amount), holdingName(h)), func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
			return api.RecordIncome(ctx, income)
		}) {
			idS.Set("")
			amountS.Set("")
			categoryS.Set("")
			noteS.Set("")
			openAtom.Set("")
		}
	}))

	open := openAtom.Get() == h.ID
	var form ui.Node = Fragment()
	if open {
		catOpts := make([]any, 0, len(h.Paid.Categories)+5)
		catOpts = append(catOpts, css.Class("field"), Attr("data-testid", "income-category-"+h.ID),
			uiw.FieldValue(categoryS.Get()), OnChange(onCategory),
			Option(Value(""), SelectedIf(categoryS.Get() == ""), uistate.T("holdingImport.choose")))
		for _, cat := range h.Paid.Categories {
			catOpts = append(catOpts, Option(Value(cat.ID), SelectedIf(categoryS.Get() == cat.ID), cat.Name))
		}
		form = Form(css.Class("income-form"), Attr("data-testid", "income-form-"+h.ID), OnSubmit(record),
			labeledField(uistate.T("income.amount", currency.Symbol(h.Paid.Year.Currency)),
				Input(css.Class("field"), Type("number"), Step("0.01"), Attr("min", "0"),
					Attr("data-testid", "income-amount-"+h.ID),
					uiw.FieldValue(amountS.Get()), OnInput(onAmount))),
			labeledField(uistate.T("income.date"),
				Input(css.Class("field"), Type("date"), Attr("data-testid", "income-date-"+h.ID),
					uiw.FieldValue(dateS.Get()), OnInput(onDate))),
			labeledField(uistate.T("income.category"), Select(catOpts...)),
			labeledField(uistate.T("income.note"),
				Input(css.Class("field"), Type("text"), Attr("data-testid", "income-note-"+h.ID),
					Placeholder(uistate.T("income.notePlaceholder")),
					uiw.FieldValue(noteS.Get()), OnInput(onNote))),
			Button(css.Class("btn", "btn-primary"), Type("submit"),
				Attr("data-testid", "income-save-"+h.ID), uistate.T("income.record")),
		)
	}
	return Div(css.Class("income-wrap"),
		incomeReading(h),
		Button(css.Class("btn", "btn-quiet"), Type("button"),
			Attr("data-testid", "holding-income-toggle-"+h.ID),
			Attr("aria-expanded", boolAttr(open)),
			OnClick(toggle), uistate.T("income.add")),
		form)
}

// incomeReading says what the holding paid out in a year, and what part of its cost that is while the
// two belong together.
func incomeReading(h investments.OldHolding) ui.Node {
	switch {
	case !h.Paid.Year.IsPositive():
		return Fragment()
	case h.Paid.Tenths != nil:
		return quiet("holding-income-"+h.ID, uistate.T("income.lastYearShare", fmtSigned(h.Paid.Year), money.FormatMinor(*h.Paid.Tenths, 1)))
	}
	return quiet("holding-income-"+h.ID, uistate.T("income.lastYear", fmtSigned(h.Paid.Year)))
}
