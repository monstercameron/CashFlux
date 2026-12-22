// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/icon"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/ledger"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// debtRowProps carries one liability's render data + the plain callbacks the list tile
// wires. The row owns its own On* hooks (wrapping the plain funcs), so the parent can
// MapKeyed over a variable-length debt slice without calling hooks in a loop.
type debtRowProps struct {
	Debt        debt.OldDebt       // the kernel's figures about it, in the account's currency
	Band        string             // "good" | "warn" | "high" — from DebtConfig.UtilizationBand
	Defs        []customfields.Def // account custom-field definitions (for the value summary)
	OnEdit      func(string)       // open the account editor
	OnView      func(string)       // drill to this account's transactions
	OnTogglePay func(string, bool)
	// BillPayment is this account's actual recurring payment, read from the most
	// recent transaction the user marked as a bill payment toward it (distinct from
	// the minimum). OnViewBills drills to those linked payments.
	BillPayment ledger.BillPaymentInfo
	OnViewBills func(string)
}

// DebtRow renders one liability as a card in the payoff ladder: a payoff-rank medallion
// and an APR/utilization-banded left rail (hotter = worse), the debt's name + type +
// lender, an APR chip, a utilization meter for revolving credit (banded by the config, not
// a hardcoded cutoff), the minimum-payment / due-day meta, any custom-field values, and the
// amount owed on the right in the display serif. Actions: view transactions, edit, and an
// include-in-payoff toggle.
func DebtRow(props debtRowProps) ui.Node {
	a, d := props.Debt.Account, props.Debt
	inPlan := a.IncludedInPayoff()
	band := props.Band
	if band == "" {
		band = "good"
	}

	view := ui.UseEvent(Prevent(func() {
		if props.OnView != nil {
			props.OnView(a.ID)
		}
	}))
	edit := ui.UseEvent(Prevent(func() {
		if props.OnEdit != nil {
			props.OnEdit(a.ID)
		}
	}))
	togglePay := ui.UseEvent(Prevent(func() {
		if props.OnTogglePay != nil {
			props.OnTogglePay(a.ID, !inPlan)
		}
	}))
	viewBills := ui.UseEvent(Prevent(func() {
		if props.OnViewBills != nil {
			props.OnViewBills(a.ID)
		}
	}))

	cardCls := "debt-card debt-band-" + band
	if d.Rank == 0 {
		cardCls += " is-excluded"
	}
	// The #1 debt in the payoff order is the one to attack first — give the whole card a
	// focus treatment so the order reads at a glance.
	focus := d.Rank == 1
	if focus {
		cardCls += " is-focus"
	}

	// Payoff-rank medallion — the ladder position (avalanche/snowball order). Excluded
	// debts show a dash instead of a number so the ladder reads only the debts in the plan.
	rankText := "—"
	if d.Rank > 0 {
		rankText = strconv.Itoa(d.Rank)
	}

	// APR chip.
	var aprChip ui.Node = Fragment()
	// A RECORDED 0% still gets a chip — it is a fact about the debt, and one the
	// household deliberately entered (WF4-b). Only an unrecorded rate shows none.
	if r, ok := a.RateAPR(); ok {
		aprChip = Span(css.Class("debt-chip debt-apr"), fmt.Sprintf("%.2f%% APR", r))
	}

	// Lender / institution note.
	lender := strings.TrimSpace(a.Lender)
	if lender == "" {
		lender = strings.TrimSpace(a.Institution)
	}

	// Utilization meter (revolving credit only). Fill width + band color come from the
	// config-classified band, so the "how full is this card" read has no baked-in cutoff.
	var utilMeter ui.Node = Fragment()
	if d.Free != nil {
		barTone := "bg-up"
		switch band {
		case "warn":
			barTone = "bg-warn"
		case "danger", "high":
			barTone = "bg-down"
		}
		utilMeter = Div(css.Class("debt-util"),
			uiw.ProgressBar(uiw.ProgressBarProps{
				Percent: min(100, d.Used),
				Tone:    barTone,
				Label:   uistate.T("debt.utilizationAria", a.Name),
				Class:   "debt-util-track",
			}),
			Span(css.Class("debt-util-label", tw.TextDim),
				uistate.T("debt.utilizationLabel", strconv.Itoa(d.Used), fmtMoney(*d.Free))),
		)
	}

	// Meta line: minimum payment + due day, middot-separated.
	var metaParts []string
	if d.Minimum.IsPositive() {
		metaParts = append(metaParts, uistate.T("debt.minPaymentMeta", fmtMoney(d.Minimum)))
	}
	if a.DueDayOfMonth > 0 {
		metaParts = append(metaParts, uistate.T("debt.dueDayMeta", ordinalDay(a.DueDayOfMonth)))
	}
	// AC4: carrying cost — the monthly interest to hold this debt, a concrete figure that competes
	// with the discretionary spend it finances.
	if d.Interest.IsPositive() {
		metaParts = append(metaParts, uistate.T("accountsstmt.carryingCost", fmtMoney(d.Interest)))
	}
	var metaNode ui.Node = Fragment()
	if len(metaParts) > 0 {
		metaNode = Span(css.Class("debt-meta", tw.TextDim), strings.Join(metaParts, " · "))
	}

	// Bill-payment line: the account's actual recurring payment (from the most
	// recent linked transaction), shown distinct from the minimum, with a link to
	// the payments that prove it.
	var billNode ui.Node = Fragment()
	if props.BillPayment.HasAny {
		billNode = Span(css.Class("debt-meta"), Attr("data-testid", "debt-bill-"+a.ID),
			uistate.T("debt.billPaymentMeta", fmtMoney(props.BillPayment.Latest)),
			Button(css.Class("btn-link", tw.Ml1), Type("button"), Attr("data-testid", "debt-bill-link-"+a.ID),
				Title(uistate.T("debt.billPaymentLinkTitle")), OnClick(viewBills),
				uistate.T("debt.billPaymentCount", plural(props.BillPayment.Count, "payment"))))
	}

	// Custom-field values (reuses the shared account custom-field summary).
	var customNode ui.Node = Fragment()
	if s := customSummary(props.Defs, a.Custom); s != "" {
		customNode = Span(css.Class("debt-meta", tw.TextDim), Attr("data-testid", "debt-custom-"+a.ID), s)
	}

	// The balance lacks the interest of earlier payments: what is owed is more than it says.
	var tooLow ui.Node = Fragment()
	if d.Unbooked.IsPositive() {
		tooLow = Span(ClassStr("debt-meta "+tw.ColorClass("text-warn")), Attr("data-testid", "debt-too-low-"+a.ID),
			uistate.T("debt.tooLow", fmtMoney(d.Unbooked)))
	}

	payoffLabel := uistate.T("debt.excludeFromPlan")
	if !inPlan {
		payoffLabel = uistate.T("debt.includeInPlan")
	}

	owed := "—"
	if d.Owed != nil {
		owed = fmtMoney(*d.Owed)
	}

	return Div(ClassStr(cardCls), Attr("data-testid", "debt-card-"+a.ID), Attr("role", "listitem"),
		Div(css.Class("debt-rail"), Attr("aria-hidden", "true")),
		Div(css.Class("debt-rank"), Attr("aria-hidden", "true"), rankText),
		Div(css.Class("debt-body"),
			Div(css.Class("debt-head"),
				Span(css.Class("acct-type-icon", tw.TextDim), Attr("aria-hidden", "true"),
					uiw.Icon(accountTypeIcon(a.Type), css.Class(tw.ShrinkO, tw.W4, tw.H4))),
				Span(css.Class("debt-name"), a.Name),
				If(focus, Span(css.Class("debt-focus-tag"), uistate.T("debt.payFirst"))),
				Span(css.Class("debt-chip debt-type"), uistate.T("acctType."+string(a.Type))),
				aprChip,
				If(lender != "", Span(css.Class("debt-meta", tw.TextDim), lender)),
			),
			utilMeter,
			If(len(metaParts) > 0, metaNode),
			tooLow,
			billNode,
			customNode,
		),
		Div(css.Class("debt-side"),
			Span(css.Class("debt-owed", tw.FontDisplay), Attr("aria-label", uistate.T("debt.owedAria", a.Name)), owed),
			Div(css.Class("debt-actions"),
				Button(css.Class("btn btn-sm", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
					Attr("data-testid", "debt-view-"+a.ID), Attr("aria-label", uistate.T("debt.viewAria", a.Name)),
					Title(uistate.T("accounts.viewTitle")), OnClick(view),
					uiw.Icon(icon.List, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("nav.transactions"))),
				Button(css.Class("btn btn-sm", tw.InlineFlex, tw.ItemsCenter, tw.Gap15), Type("button"),
					Attr("data-testid", "debt-edit-"+a.ID), Attr("aria-label", uistate.T("debt.editAria", a.Name)),
					Title(uistate.T("accounts.editTitle")), OnClick(edit),
					uiw.Icon(icon.Pencil, css.Class(tw.ShrinkO, tw.W4, tw.H4)), Span(uistate.T("action.edit"))),
				// An overdrawn account and one left out of the household's totals cannot be planned.
				If(d.Reason != debt.Overdrawn && d.Reason != debt.LeftOut,
					Button(css.Class("btn btn-sm btn-ghost"), Type("button"), Attr("aria-pressed", ariaBool(inPlan)),
						Attr("data-testid", "debt-payoff-toggle-"+a.ID), Attr("aria-label", uistate.T("debt.payoffToggleAria", a.Name)),
						Title(payoffLabel), OnClick(togglePay), Text(payoffLabel))),
			),
		),
	)
}

// ordinalDay renders a day-of-month with its English ordinal suffix (1st, 2nd, 3rd, 4th…).
func ordinalDay(d int) string {
	suffix := "th"
	if d < 11 || d > 13 {
		switch d % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(d) + suffix
}
