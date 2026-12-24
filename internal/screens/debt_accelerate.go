// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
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

// debtAccelerateWidget hosts the comparisons of paying every two weeks and of combining debts.
func debtAccelerateWidget(props debtPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	if props.App == nil {
		return Fragment()
	}
	body := debtSection("sec-accelerate", uistate.T("accel.title"), Fragment(),
		Fragment(
			P(css.Class("muted"), uistate.T("accel.sub")),
			ui.CreateElement(biweeklyPanel, biweeklyPanelProps{}),
			ui.CreateElement(consolidatePanel, consolidatePanelProps{View: computeDebtView(props.App)}),
		))
	return uiw.Widget(uiw.WidgetProps{
		ID: "debt-accelerate", Title: "", GridColumn: "1 / span 4",
		Draggable: false, Resizable: false, Preview: true, Body: body,
	})
}

// biweeklyPanelProps is empty: the panel asks the kernel for the loans.
type biweeklyPanelProps struct{}

// biweeklyPanel says what paying half every two weeks does for a loan that has an end. The kernel works
// it out from the payment and the rate of the loan.
func biweeklyPanel(biweeklyPanelProps) ui.Node {
	selected := ui.UseState("")
	page, err := readLoans(loans.View{})
	if err != nil {
		return P(css.Class("err"), Attr("role", "alert"), Attr("data-testid", "accel-biweekly-none"), uistate.KernelProblem(err))
	}
	var accounts []domain.Account
	pick := ""
	for _, r := range page.Loans {
		if r.State != loans.Ends {
			continue
		}
		accounts = append(accounts, domain.Account{ID: r.AccountID, Name: r.Name, Type: domain.TypeLoan, Class: domain.ClassLiability, Currency: r.Payment.Currency})
		if pick == "" || r.AccountID == selected.Get() {
			pick = r.AccountID
		}
	}
	if pick == "" {
		return P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "accel-biweekly-empty"), uistate.T("accel.noLoans"))
	}
	one, err := readLoans(loans.View{AccountID: pick})
	if err != nil || one.Loan == nil {
		return Fragment() // it went away since the list was read
	}
	reading := P(css.Class("t-caption", tw.TextDim), Attr("data-testid", "accel-biweekly-nogain"), uistate.T("accel.noGain"))
	if w := one.Loan.TwoWeeks; w != nil {
		saving := uistate.T("accel.biweeklyInterest", fmtMoney(w.Saves))
		if months := w.Sooner.Years*12 + w.Sooner.Months; months > 0 {
			saving = uistate.T("accel.biweeklySaving", fmtMoney(w.Saves), fmtMonthsHuman(months))
		}
		reading = Fragment(
			P(css.Class("t-figure", tw.FontDisplay), Attr("data-testid", "accel-biweekly-saving"), saving),
			// What it costs stands as large as the saving: who cannot afford a thirteenth payment cannot
			// afford this plan.
			P(css.Class("t-body"), Attr("data-testid", "accel-biweekly-cost"), uistate.T("accel.biweeklyCost", fmtMoney(w.Half), fmtMoney(w.MoreAYear))),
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
					Accounts: accounts, Selected: pick, OnChange: func(v string) { selected.Set(v) }, TestID: "accel-debt",
				}))),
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
