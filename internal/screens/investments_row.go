// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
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

// dateInput is how a date field writes a day.
const dateInput = "2006-01-02"

// typedDecimal reads a number of shares or a price as it was typed, without rounding it.
func typedDecimal(text string) (investments.Decimal, bool) {
	units, err := money.ParseMinor(text, investments.DecimalPlaces)
	return investments.Decimal(units), err == nil
}

// typedAmount reads an amount as it was typed, without rounding it.
func typedAmount(text, code string) (money.Money, bool) {
	minor, err := money.ParseMinor(text, currency.Decimals(code))
	return money.New(minor, code), err == nil
}

// typedDay reads a date field.
func typedDay(text string) (time.Time, bool) {
	day, err := time.Parse(dateInput, strings.TrimSpace(text))
	return day, err == nil
}

// formID returns the id of what a form makes. It stays the same until that is saved, so that sending it
// twice does it once.
func formID(id string, keep func(string)) string {
	if id == "" {
		id = kernel.NewID()
		keep(id)
	}
	return id
}

func holdingName(h investments.OldHolding) string {
	if h.Name == "" {
		return h.Ticker
	}
	return h.Name
}

// --- holding (security) card -----------------------------------------------------

type holdingRowProps struct{ H investments.OldHolding }

// holdingRow renders one security position as a card: a security-type badge + name/ticker,
// the market value in the display serif, the gain/loss (toned) with return %, a shares ·
// cost meta line, and a portfolio-weight bar. Its own component (stable per-row hooks).
func holdingRow(props holdingRowProps) ui.Node {
	h := props.H
	name := holdingName(h)
	editID := uistate.UseHoldingPriceEdit()
	priceS := uistate.UseHoldingPriceDraft()
	asOfS := uistate.UseHoldingPriceAsOf()
	sellOpen := uistate.UseHoldingSellOpen()
	openPrice := func() {
		priceS.Set("")
		if h.Price != nil {
			priceS.Set(h.Price.Units.String())
		}
		asOfS.Set(h.Today.Format(dateInput))
		editID.Set(h.ID)
	}
	onPriceIn := ui.UseEvent(func(v string) { priceS.Set(v) })
	onAsOfIn := ui.UseEvent(func(v string) { asOfS.Set(v) })
	cancelPrice := ui.UseEvent(Prevent(func() { editID.Set("") }))
	savePrice := ui.UseEvent(Prevent(func() {
		units, ok := typedDecimal(priceS.Get())
		if !ok {
			uistate.PostNotice(uistate.T("investments.priceRequired"), true)
			return
		}
		// The day is EDITABLE, because the price is often last night's close or one of a
		// statement from last week, and stamping it "now" would make stale data look fresh.
		day, ok := typedDay(asOfS.Get())
		if !ok {
			day = h.Today
		}
		price := investments.NewPrice{SecurityID: h.Quote.SecurityID, Price: investments.Price{Units: units, Currency: h.Quote.Currency}, Shown: h.Quote.Price}
		if changeInvestmentsNoticed(uistate.T("investments.priceSaved", name), func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
			return api.SetPrices(ctx, day, price)
		}) {
			editID.Set("")
		}
	}))

	return Div(css.Class("inv-card"), Attr("data-testid", "holding-"+h.ID), Attr("role", "listitem"),
		Div(css.Class("inv-card-body"),
			Div(css.Class("inv-head"),
				Span(css.Class("inv-sec-badge inv-sec-"+string(h.Type.Normalized())), holdingKindLabel(h)),
				Span(css.Class("inv-name"), name),
				If(h.Ticker != "", Span(css.Class("inv-ticker"), h.Ticker)),
				If(h.Details.Class != investments.Unsorted && h.Type != "", Span(css.Class("inv-chip inv-class"), investClassLabel(h.Details.Class))),
			),
			Div(css.Class("inv-meta", tw.TextDim), holdingMeta(h),
				Span(css.Class("inv-sep"), " · "),
				holdingPriceAge(h),
			),
			If(editID.Get() == h.ID, Form(css.Class("inv-price-form"), Attr("data-testid", "holding-price-form-"+h.ID),
				OnSubmit(savePrice),
				labeledField(uistate.T("investments.priceLabelPer", currency.Symbol(h.Quote.Currency)),
					Input(css.Class("field"), Type("number"), Step("any"), Attr("min", "0"),
						Attr("data-testid", "holding-price-input-"+h.ID),
						uiw.FieldValue(priceS.Get()), OnInput(onPriceIn))),
				labeledField(uistate.T("investments.priceAsOfLabel"),
					Input(css.Class("field"), Type("date"),
						Attr("data-testid", "holding-price-date-"+h.ID),
						uiw.FieldValue(asOfS.Get()), OnInput(onAsOfIn))),
				Div(css.Class("inv-price-actions"),
					Button(css.Class("btn", "btn-primary"), Type("submit"),
						Attr("data-testid", "holding-price-save-"+h.ID), uistate.T("action.save")),
					Button(css.Class("btn"), Type("button"),
						Attr("data-testid", "holding-price-cancel-"+h.ID),
						OnClick(cancelPrice), uistate.T("action.cancel"))),
			)),
			// FP-T1d: purchase history, then the sale form it makes possible.
			ui.CreateElement(holdingLotsPanel, holdingPanelProps{H: h}),
			// FP-T1f: what the position has paid out, and a way to record more.
			ui.CreateElement(holdingIncomePanel, holdingPanelProps{H: h}),
			ui.CreateElement(holdingSellForm, holdingPanelProps{H: h}),
			holdingWeight(h),
		),
		Div(css.Class("inv-side"),
			Span(css.Class("inv-value", tw.FontDisplay), fmtKnown(h.Value, uistate.T("investments.valueUnknown"))),
			holdingGain(h),
			If(!h.Unclear, holdingMenu(h, openPrice, func() { sellOpen.Set(h.ID) })),
		),
	)
}

// holdingMeta says how many shares there are, at which price, and what they cost.
func holdingMeta(h investments.OldHolding) ui.Node {
	if h.Unclear {
		return Text(uistate.T("investments.unclearRow"))
	}
	price := uistate.T("investments.priceUnknown")
	if h.Price != nil {
		price = fmtSharePrice(*h.Price)
	}
	if h.Expired {
		price = uistate.T("investments.expiredOn", h.Expires.Format("2 Jan 2006"))
	}
	cost := uistate.T("investments.costUnknown")
	if h.Cost != nil {
		cost = uistate.T("investments.costMeta", fmtSigned(*h.Cost))
	}
	return Fragment(Text(uistate.T("investments.sharesAt", h.Shares.String(), price)), Span(css.Class("inv-sep"), " · "), Text(cost))
}

// holdingGain is what the holding gained or lost since it was bought, when that is known.
func holdingGain(h investments.OldHolding) ui.Node {
	if h.Gain == nil {
		return Fragment()
	}
	percent := ""
	if h.Percent != nil {
		percent = fmt.Sprintf(" (%d%%)", *h.Percent)
		if h.Gain.IsNegative() {
			percent = fmt.Sprintf(" (−%d%%)", *h.Percent)
		}
	}
	return Div(ClassStr("inv-gain "+tw.ColorClass(gainToneClass(h.Gain.Amount))),
		Span(fmtSigned(*h.Gain)), Span(css.Class("inv-gain-pct"), percent))
}

// holdingWeight is the part of the holding in everything that is held.
func holdingWeight(h investments.OldHolding) ui.Node {
	if h.Tenths == nil {
		return Fragment()
	}
	weight := fmtTenths(*h.Tenths)
	return Div(css.Class("inv-weight"),
		Div(css.Class("inv-weight-track"), Div(css.Class("inv-weight-fill"), Attr("style", "width:"+weight))),
		Span(css.Class("inv-weight-label", tw.TextDim), weight))
}

// removeHolding asks before a holding is deleted.
func removeHolding(h investments.OldHolding, question, button string, destructive bool) {
	name := holdingName(h)
	uistate.ConfirmModalLabeled(question, button, destructive, func(ok bool) {
		if ok {
			changeInvestmentsNoticed(uistate.T("investments.removed", name), func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
				return api.Remove(ctx, h.ID)
			})
		}
	})
}

// holdingMenu is the app-standard ⋯ menu. Recording a sale comes before closing, because closing
// throws the gain away and recording keeps it.
func holdingMenu(h investments.OldHolding, openPrice, openSell func()) ui.Node {
	name := holdingName(h)
	item := func(id, title string, run func()) ui.Node {
		return Button(css.Class("add-item"), Type("button"), Attr("role", "menuitem"),
			Attr("data-testid", id+h.ID), Title(title), OnClick(run), title)
	}
	return uiw.KebabMenu(uiw.KebabMenuProps{
		ID:           "holding-menu-" + h.ID,
		AriaLabel:    uistate.T("investments.holdingMenuAria"),
		ToggleTestID: "holding-menu-btn-" + h.ID,
		Items: []ui.Node{
			If(!h.Expired, item("holding-price-", uistate.T("investments.updatePrice"), openPrice)),
			item("holding-sell-", uistate.T("sell.recordSale"), openSell),
			item("holding-close-", uistate.T("investments.closePosition"), func() {
				removeHolding(h, uistate.T("investments.closeConfirm", name), uistate.T("investments.closeConfirmBtn"), false)
			}),
			item("holding-del-", uistate.T("investments.deleteHoldingItem"), func() {
				removeHolding(h, uistate.T("investments.deleteConfirm", name), uistate.T("investments.deleteHolding"), true)
			}),
		},
	})
}

// holdingPriceAge states when the holding's price was last true (FP-T2c).
//
// An unrecorded date reads as "price date not recorded", not as a blank and
// certainly not as today. A price that is too old to be trusted silently raises
// its voice, because a stale portfolio looks exactly like a fresh one.
func holdingPriceAge(h investments.OldHolding) ui.Node {
	if h.Price == nil {
		return Fragment()
	}
	text := uistate.T("investments.priceNoDate")
	if !h.Priced.IsZero() {
		text = uistate.T("investments.pricedOn", h.Priced.Format("2 Jan 2006"))
	}
	class := "inv-price-age"
	if h.Old {
		class += " is-stale"
	}
	return Span(ClassStr(class), Attr("data-testid", "holding-price-age-"+h.ID), text)
}

// --- add-holding form ------------------------------------------------------------

// InvestAddFormProps configures the add-security modal form.
type InvestAddFormProps struct {
	OnDone func() // called to close the modal (Cancel / backdrop / after nothing)
}

// InvestAddForm is the "Add a security" form shown inside the shell-root flip modal
// (InvestAddHost). Saving adds the holding and clears the fields so several can be
// entered in a row (with a brief confirmation); Cancel calls OnDone to close.
func InvestAddForm(props InvestAddFormProps) ui.Node {
	var accounts []domain.Account
	if app := appstate.Default; app != nil {
		accounts = investAccountsOf(app)
	}
	idS := ui.UseState("")
	acctS := ui.UseState("")
	classS := ui.UseState("")
	tickerS := ui.UseState("")
	nameS := ui.UseState("")
	sharesS := ui.UseState("")
	costS := ui.UseState("")
	priceS := ui.UseState("")
	errS := ui.UseState("")
	savedS := ui.UseState("")

	onTicker := ui.UseEvent(func(v string) { tickerS.Set(v) })
	onName := ui.UseEvent(func(v string) { nameS.Set(v) })
	onShares := ui.UseEvent(func(v string) { sharesS.Set(v) })
	onCost := ui.UseEvent(func(v string) { costS.Set(v) })
	onPrice := ui.UseEvent(func(v string) { priceS.Set(v) })

	// Default the account to the first one when unset.
	var account domain.Account
	for i, a := range accounts {
		if i == 0 || a.ID == acctS.Get() {
			account = a
		}
	}

	onSave := ui.UseEvent(Prevent(func() {
		draft := investments.Draft{ID: formID(idS.Get(), idS.Set), AccountID: account.ID, Details: investments.Details{
			Ticker: tickerS.Get(), Name: nameS.Get(), Class: investments.Class(classS.Get()),
		}}
		if problem := fillDraft(&draft, account.Currency, sharesS.Get(), costS.Get(), priceS.Get()); problem != "" {
			errS.Set(problem)
			return
		}
		name := strings.TrimSpace(draft.Name)
		if name == "" {
			name = strings.TrimSpace(draft.Ticker)
		}
		added := uistate.T("investments.added", name)
		if problem := changeInvestments(added, func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
			return api.Add(ctx, draft)
		}); problem != "" {
			errS.Set(problem)
			return
		}
		for _, field := range []ui.State[string]{idS, tickerS, nameS, sharesS, costS, priceS, classS, errS} {
			field.Set("")
		}
		savedS.Set(uistate.T("investments.addedFlash", name))
	}))
	cancel := ui.UseEvent(Prevent(func() {
		if props.OnDone != nil {
			props.OnDone()
		}
	}))

	symbol := currency.Symbol(account.Currency)
	number := func(id, placeholder string, value ui.State[string], onInput ui.Handler) ui.Node {
		return Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("any"), Attr("data-testid", id),
			Placeholder(placeholder), OnInput(onInput), uiw.FieldValue(value.Get()))
	}
	form := Form(css.Class("inv-add-form"), OnSubmit(onSave),
		Div(css.Class("form-grid"),
			labeledField(uistate.T("investments.accountLabel"),
				accountpicker.Picker(accountpicker.Props{
					ID:       "hld-account",
					Label:    uistate.T("investments.accountLabel"),
					Accounts: accounts,
					Selected: account.ID,
					OnChange: func(id string) { acctS.Set(id) },
					TestID:   "hld-account",
				})),
			labeledField(uistate.T("investments.class"),
				uiw.SelectInput(uiw.SelectInputProps{Options: investClassOptions(), Selected: classS.Get(),
					OnChange: func(v string) { classS.Set(v) }, AriaLabel: uistate.T("investments.class"),
					TestID: "hld-type"})),
			labeledField(uistate.T("investments.tickerLabel"),
				Input(css.Class("field"), Type("text"), Attr("data-testid", "hld-ticker"),
					Placeholder(uistate.T("investments.tickerPlaceholder")), OnInput(onTicker), uiw.FieldValue(tickerS.Get()))),
			labeledField(uistate.T("investments.nameLabel"),
				Input(css.Class("field"), Type("text"), Attr("data-testid", "hld-name"),
					Placeholder(uistate.T("investments.namePlaceholder")), OnInput(onName), uiw.FieldValue(nameS.Get()))),
			labeledField(uistate.T("investments.sharesLabel"),
				number("hld-shares", uistate.T("investments.sharesPlaceholder"), sharesS, onShares)),
			labeledField(uistate.T("investments.costBasisLabel", symbol),
				number("hld-cost", uistate.T("investments.costBasisPlaceholder", symbol), costS, onCost)),
			labeledField(uistate.T("investments.priceLabel", symbol),
				number("hld-price", uistate.T("investments.pricePlaceholder", symbol), priceS, onPrice)),
		),
		P(css.Class("t-caption", tw.TextDim), uistate.T("investments.costOptional")),
		If(errS.Get() != "", P(css.Class("err"), Attr("role", "alert"), errS.Get())),
		If(errS.Get() == "" && savedS.Get() != "", P(ClassStr("t-caption "+tw.ColorClass("text-up")), Attr("role", "status"), savedS.Get())),
		Div(css.Class("modal-sticky-foot"),
			Button(css.Class("btn"), Type("button"), Attr("data-testid", "hld-cancel"), OnClick(cancel), uistate.T("investments.doneAdding")),
			Button(css.Class("btn btn-primary"), Type("submit"), Attr("data-testid", "hld-save"), uistate.T("investments.addHolding")),
		),
	)
	return Div(css.Class("inv-add-modal"), Attr("data-testid", "invest-add-form"), form)
}

// fillDraft reads the numbers of the form. A cost or a price that was left empty is not known, which is
// not the same as zero.
func fillDraft(draft *investments.Draft, code, shares, cost, price string) string {
	var ok bool
	if draft.Shares, ok = typedDecimal(shares); !ok {
		return uistate.T("investments.sharesRequired")
	}
	if strings.TrimSpace(cost) != "" {
		paid, ok := typedAmount(cost, code)
		if !ok {
			return uistate.T("investments.costRequired")
		}
		draft.Paid = &paid
	}
	if strings.TrimSpace(price) != "" {
		units, ok := typedDecimal(price)
		if !ok {
			return uistate.T("investments.priceRequired")
		}
		draft.Price = &investments.Price{Units: units, Currency: code}
	}
	return ""
}
