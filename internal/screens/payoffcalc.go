// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// PayoffCalculatorPanel is the manual single-debt payoff what-if: enter a balance, APR, monthly
// payment, and an optional extra payment to see how many payments it takes, the date of the last one,
// and what it costs. The kernel works it out by the same schedule as every other debt.
func PayoffCalculatorPanel(props debtPanelProps) ui.Node {
	_ = uistate.UseDataRevision().Get()
	balStr := ui.UseState("")
	aprStr := ui.UseState("")
	payStr := ui.UseState("")
	extraStr := ui.UseState("")

	onBal := ui.UseEvent(func(v string) { balStr.Set(v) })
	onApr := ui.UseEvent(func(v string) { aprStr.Set(v) })
	onPay := ui.UseEvent(func(v string) { payStr.Set(v) })
	onExtra := ui.UseEvent(func(v string) { extraStr.Set(v) })

	view := computeDebtView(props.App)
	if view.Problem != "" {
		return Fragment() // the summary says why
	}
	base := view.Currency()
	resultBody := payoffReading(base, balStr.Get(), aprStr.Get(), payStr.Get(), extraStr.Get())

	return Div(
		uiw.EntityListSection(uiw.EntityListSectionProps{
			Title:        uistate.T("planning.payoffTitle"),
			HeaderAction: debtOwnerLink("/planning", uistate.T("debt.linkPlanning")),
			Body: Fragment(
				P(css.Class("muted"), uistate.T("planning.payoffDesc")),
				Form(css.Class("form-grid"),
					labeledField(uistate.T("planning.balancePlaceholder", base), Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("0.01"), Attr("data-testid", "payoffcalc-balance"), OnInput(ui.Handler(onBal)), uiw.FieldValue(balStr.Get()))),
					labeledField(uistate.T("planning.aprPlaceholder"), Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("0.01"), Attr("data-testid", "payoffcalc-apr"), OnInput(ui.Handler(onApr)), uiw.FieldValue(aprStr.Get()))),
					labeledField(uistate.T("planning.paymentPlaceholder", base), Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("0.01"), Attr("data-testid", "payoffcalc-payment"), OnInput(ui.Handler(onPay)), uiw.FieldValue(payStr.Get()))),
					labeledField(uistate.T("planning.extraPlaceholder", base), Input(css.Class("field"), Type("number"), Attr("min", "0"), Step("0.01"), Attr("data-testid", "payoffcalc-extra"), OnInput(ui.Handler(onExtra)), uiw.FieldValue(extraStr.Get()))),
				),
			),
		}),
		uiw.EntityListSection(uiw.EntityListSectionProps{
			Title: uistate.T("planning.projectionTitle"),
			Body:  resultBody,
		}),
	)
}

// payoffReading is what the typed figures lead to.
func payoffReading(base, balance, apr, payment, extra string) ui.Node {
	if strings.TrimSpace(balance) == "" || strings.TrimSpace(apr) == "" || strings.TrimSpace(payment) == "" {
		return P(css.Class("muted"), uistate.T("planning.payoffHint"))
	}
	problem := func(text string) ui.Node { return P(css.Class("err"), Attr("role", "alert"), text) }
	amount := func(text string) (*money.Money, error) {
		minor, err := money.ParseMinor(strings.TrimSpace(text), currency.Decimals(base))
		out := money.New(minor, base)
		return &out, err
	}
	owed, errOwed := amount(balance)
	pay, errPay := amount(payment)
	percent, errRate := strconv.ParseFloat(strings.TrimSpace(apr), 64)
	if errOwed != nil || errPay != nil || errRate != nil {
		return problem(uistate.T("planning.invalidNumbers"))
	}
	rate, err := money.Percent(percent)
	if err != nil {
		return problem(uistate.T("planning.invalidNumbers"))
	}
	host, err := uistate.Kernel()
	if err != nil {
		return problem(uistate.KernelProblem(err))
	}
	single := debt.Single{Owed: owed, Payment: pay, Rate: &rate}
	plain, err := host.Debt.Estimate(context.Background(), single)
	if err != nil {
		return problem(uistate.KernelProblem(err))
	}
	if !plain.Ends {
		return problem(uistate.T("planning.paymentNotAbove", fmtMoney(plain.Needed)))
	}
	total, err := owed.Add(plain.Interest)
	if err != nil {
		return problem(uistate.T("planning.invalidNumbers"))
	}
	var note ui.Node = Fragment()
	if more, err := amount(extra); err == nil && more.IsPositive() {
		if with, err := pay.Add(*more); err == nil {
			single.Payment = &with
			if faster, err := host.Debt.Estimate(context.Background(), single); err == nil && faster.Ends {
				if saved, err := plain.Interest.Sub(faster.Interest); err == nil {
					note = P(css.Class("muted"), Attr("data-testid", "payoffcalc-extra-note"),
						uistate.T("planning.extraNote", fmtMoney(*more), plain.Count-faster.Count, fmtMoney(saved)))
				}
			}
		}
	}
	return Div(Attr("data-testid", "payoffcalc-result"),
		Div(css.Class("stat-grid"),
			stat(uistate.T("planning.months"), strconv.Itoa(plain.Count), ""),
			stat(uistate.T("planning.debtFreeBy"), plain.Done.Format("Jan 2006"), ""),
			stat(uistate.T("planning.totalInterest"), fmtMoney(plain.Interest), "neg"),
			stat(uistate.T("planning.totalPaid"), fmtMoney(total), ""),
		),
		note,
	)
}
