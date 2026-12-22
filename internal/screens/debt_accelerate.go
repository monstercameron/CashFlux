// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/debtplan"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// ─── FP-T3c: paying fortnightly, and combining debts ─────────────────────────
//
// Two pieces of advice people are given constantly and almost never given the
// arithmetic for. The app held every number needed for both and computed
// neither.
//
// Each panel is built to be able to say NO. A comparison that can only report
// good news is not a comparison, it is an advertisement — and both of these
// ideas are genuinely bad for some households.

// debtAccelerateWidget hosts the biweekly and consolidation comparisons.
func debtAccelerateWidget(props debtPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	app := props.App
	if app == nil {
		return Fragment()
	}
	settings := app.Settings()
	base := settings.BaseCurrency
	if base == "" {
		base = "USD"
	}
	fmtM := func(v int64) string { return fmtMoney(money.New(v, base)) }

	debts, debtAccounts, missing := debtplan.Owed(app.Accounts(), app.Transactions(), currency.Rates{Base: base, Rates: settings.FXRates})
	var leftOut ui.Node = Fragment()
	if len(missing) > 0 {
		leftOut = P(ClassStr("t-caption "+tw.ColorClass("text-warn")), Attr("data-testid", "accel-left-out"),
			uistate.T("accel.leftOut", strings.Join(missing, ", ")))
	}

	body := debtSection("sec-accelerate", uistate.T("accel.title"), Fragment(),
		Fragment(
			P(css.Class("muted"), uistate.T("accel.sub")),
			leftOut,
			ui.CreateElement(biweeklyPanel, acceleratePanelProps{Debts: debts, DebtAccounts: debtAccounts, Base: base, FmtM: fmtM}),
			ui.CreateElement(consolidatePanel, consolidatePanelProps{View: computeDebtView(app)}),
		))
	return uiw.Widget(uiw.WidgetProps{
		ID: "debt-accelerate", Title: "", GridColumn: "1 / span 4",
		Draggable: false, Resizable: false, Preview: true, Body: body,
	})
}

// acceleratePanelProps carries the household's debts to each comparison.
type acceleratePanelProps struct {
	Debts []debtplan.Debt
	// DebtAccounts are the accounts behind Debts, for the debt picker.
	DebtAccounts []domain.Account
	Base         string
	FmtM         func(int64) string
}

// biweeklyPanel compares monthly against fortnightly payments on one debt.
func biweeklyPanel(props acceleratePanelProps) ui.Node {
	selected := ui.UseState("")
	termS := ui.UseState("")
	onSelect := func(v string) { selected.Set(v) }
	onTerm := ui.UseEvent(func(v string) { termS.Set(v) })

	if len(props.Debts) == 0 {
		return P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "accel-biweekly-empty"),
			uistate.T("accel.noDebts"))
	}
	pick := selected.Get()
	if pick == "" {
		pick = props.Debts[0].ID
	}
	var chosen debtplan.Debt
	for _, d := range props.Debts {
		if d.ID == pick {
			chosen = d
		}
	}
	term := 60
	if n, err := strconv.Atoi(strings.TrimSpace(termS.Get())); err == nil && n > 0 && n <= 600 {
		term = n
	}

	var reading ui.Node
	b, ok := debtplan.SimulateBiweekly(chosen.BalanceMinor, chosen.APRPct, term, time.Now())
	switch {
	case !ok:
		reading = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "accel-biweekly-none"),
			uistate.T("accel.cannotModel"))
	case b.MonthsSaved == 0 && b.InterestSavedMinor == 0:
		reading = P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "accel-biweekly-nogain"),
			uistate.T("accel.noGain"))
	default:
		reading = Fragment(
			P(css.Class("t-figure", tw.FontDisplay), Attr("data-testid", "accel-biweekly-saving"),
				uistate.T("accel.biweeklySaving", props.FmtM(b.InterestSavedMinor), b.MonthsSaved)),
			// The mechanism, stated as prominently as the saving. Somebody who cannot
			// afford a thirteenth payment cannot afford this plan, and should find
			// that out here rather than three months in.
			P(css.Class("t-body"), Attr("data-testid", "accel-biweekly-cost"),
				uistate.T("accel.biweeklyCost", props.FmtM(b.HalfPaymentMinor),
					props.FmtM(b.ExtraPerYearMinor))),
			P(css.Class("t-caption", tw.TextDim), uistate.T("accel.biweeklyWhy")),
		)
	}

	return Div(css.Class("accel-block"),
		Div(css.Class("accel-head"), Attr("data-testid", "accel-biweekly"),
			Span(css.Class("t-body", tw.FontMedium), uistate.T("accel.biweeklyTitle"))),
		Div(css.Class("accel-inputs"),
			labeledField(uistate.T("accel.whichDebt"),
				accountpicker.Picker(accountpicker.Props{
					ID: "accel-debt", Label: uistate.T("accel.whichDebt"),
					Accounts: props.DebtAccounts, Selected: pick, OnChange: onSelect, TestID: "accel-debt",
				})),
			labeledField(uistate.T("accel.termLabel"),
				Input(css.Class("field"), Type("number"), Attr("min", "1"), Attr("max", "600"),
					Attr("data-testid", "accel-term"),
					uiw.FieldValue(termOrDefault(termS.Get(), term)), OnInput(onTerm))),
		),
		reading,
	)
}

// termOrDefault shows what the user typed, falling back to the default in use so
// the field is never blank while the figures below it assume a term.
func termOrDefault(typed string, inUse int) string {
	if strings.TrimSpace(typed) != "" {
		return typed
	}
	return strconv.Itoa(inUse)
}

// consolidatePanelProps carries the household's debts and its plan.
type consolidatePanelProps struct{ View debtView }

// consolidatePanel compares the saved plan with the same plan after one new loan takes the place of
// the debts in it.
func consolidatePanel(props consolidatePanelProps) ui.Node {
	aprS := ui.UseState("")
	termS := ui.UseState("")
	feeS := ui.UseState("")
	onAPR := ui.UseEvent(func(v string) { aprS.Set(v) })
	onTerm := ui.UseEvent(func(v string) { termS.Set(v) })
	onFee := ui.UseEvent(func(v string) { feeS.Set(v) })

	v := props.View
	if v.Problem != "" {
		return Fragment() // the summary says why
	}
	if v.Count < 2 {
		return P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "accel-consol-empty"),
			uistate.T("accel.needTwo"))
	}
	apr := parsePctOr(aprS.Get(), 9)
	term := parseIntOr(termS.Get(), 48, 1, 600)
	combined, err := combineDebts(v, apr, term, feeS.Get())
	var reading ui.Node
	if err != nil {
		reading = P(css.Class("err"), Attr("role", "alert"), Attr("data-testid", "accel-consol-none"), uistate.KernelProblem(err))
	} else {
		reading = combinedReading(combined)
	}
	return Div(css.Class("accel-block"),
		Div(css.Class("accel-head"), Attr("data-testid", "accel-consol"),
			Span(css.Class("t-body", tw.FontMedium), uistate.T("accel.consolTitle"))),
		Div(css.Class("accel-inputs"),
			labeledField(uistate.T("accel.newApr"),
				Input(css.Class("field"), Type("number"), Step("0.1"), Attr("min", "0"),
					Attr("data-testid", "accel-apr"),
					uiw.FieldValue(pctOrDefault(aprS.Get(), apr)), OnInput(onAPR))),
			labeledField(uistate.T("accel.newTerm"),
				Input(css.Class("field"), Type("number"), Attr("min", "1"), Attr("max", "600"),
					Attr("data-testid", "accel-consol-term"),
					uiw.FieldValue(termOrDefault(termS.Get(), term)), OnInput(onTerm))),
			labeledField(uistate.T("accel.feeLabel", v.Currency()),
				Input(css.Class("field"), Type("number"), Step("0.01"), Attr("min", "0"),
					Attr("data-testid", "accel-fee"), uiw.FieldValue(feeS.Get()), OnInput(onFee))),
		),
		reading,
	)
}

// combineDebts asks the kernel what one loan for every debt in the plan would change.
func combineDebts(v debtView, apr float64, term int, fee string) (debt.Combined, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return debt.Combined{}, err
	}
	rate, err := money.Percent(apr)
	if err != nil {
		return debt.Combined{}, err
	}
	offer := debt.Offer{Rate: &rate, Count: &term}
	if minor, err := money.ParseMinor(strings.TrimSpace(fee), currency.Decimals(v.Currency())); err == nil {
		amount := v.Edit.Extra
		amount.Amount = minor
		offer.Fee = &amount
	}
	for _, d := range v.Debts {
		if d.Rank > 0 {
			offer.AccountIDs = append(offer.AccountIDs, d.Account.ID)
		}
	}
	return host.Debt.Combine(context.Background(), offer)
}

// combinedReading says what the new loan costs or saves, what it takes each month and when all is paid.
func combinedReading(c debt.Combined) ui.Node {
	if !c.Ends {
		return P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "accel-consol-none"), uistate.T("accel.consolNeverEnds"))
	}
	line := func(id, text string) ui.Node {
		return P(css.Class("t-body"), Attr("data-testid", id), text)
	}
	verdict := func(tone, text string) ui.Node {
		return P(ClassStr("t-figure "+tw.Fold(tw.FontDisplay)+" "+tw.ColorClass(tone)), Attr("data-testid", "accel-consol-verdict"), text)
	}
	var says, when ui.Node
	done := c.Done.Format("Jan 2006")
	switch {
	case !c.SavedEnds:
		says = verdict("text-up", uistate.T("accel.consolEnds"))
	case c.Cost == debt.Less:
		says = verdict("text-up", uistate.T("accel.consolSaves", fmtMoney(c.Difference)))
	case c.Cost == debt.More:
		says = verdict("text-down", uistate.T("accel.consolCosts", fmtMoney(c.Difference)))
	default:
		says = verdict("text-dim", uistate.T("accel.consolSame"))
	}
	switch {
	case !c.SavedEnds || c.Time == debt.Equal:
		when = line("accel-consol-basis", uistate.T("accel.doneSame", done))
	case c.Time == debt.Less:
		when = line("accel-consol-basis", uistate.T("accel.doneSooner", done, fmtSpan(c.By)))
	default:
		when = line("accel-consol-basis", uistate.T("accel.doneLater", done, fmtSpan(c.By)))
	}
	above := uistate.T("accel.sameMoney")
	if c.Above.IsPositive() {
		above = uistate.T("accel.moreMoney", fmtMoney(c.Above))
	}
	return Fragment(says,
		line("accel-consol-payment", uistate.T("accel.newPayment", fmtMoney(c.Borrowed), fmtMoney(c.Payment), fmtMoney(c.Now))),
		when,
		P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "accel-consol-above"), above),
	)
}

// parsePctOr reads a percent, falling back when the field is mid-typing.
func parsePctOr(v string, fallback float64) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || f < 0 || f > 100 {
		return fallback
	}
	return f
}

// parseIntOr reads a bounded whole number, falling back when unusable.
func parseIntOr(v string, fallback, lo, hi int) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < lo || n > hi {
		return fallback
	}
	return n
}

// pctOrDefault mirrors termOrDefault for percent fields.
func pctOrDefault(typed string, inUse float64) string {
	if strings.TrimSpace(typed) != "" {
		return typed
	}
	return strconv.FormatFloat(inUse, 'f', -1, 64)
}
