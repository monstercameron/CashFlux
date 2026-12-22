// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/router"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// dataHealthSection renders the Data tab's local integrity check (#53): the
// pure internal/integrity cross-checks run live against the dataset and any
// inconsistencies list here with plain-English explanations and drill-throughs.
func dataHealthSection() uic.Node {
	return uic.CreateElement(dataHealthCard)
}

// unreadable stands for all checks when the records could not be read. "All clear" would be untrue.
const unreadable integrity.Check = "unreadable"

// localIntegrityFindings checks that the books of the open dataset tie out. Shared by the Data tab
// hero and the Data health card.
func localIntegrityFindings() []integrity.Finding {
	if appstate.Default == nil {
		return nil
	}
	host, err := uistate.Kernel()
	if err == nil {
		var books integrity.Input
		books, err = kernel.Query(context.Background(), host.Kernel, func(r kernel.Reader) (integrity.Input, error) {
			return kernelread.Books(r, dateutil.CalendarDayUTC(time.Now()))
		})
		if err == nil {
			return integrity.Run(books)
		}
	}
	slog.Error("data health: read the books", "err", err)
	return []integrity.Finding{{ID: string(unreadable), Check: unreadable, Severity: integrity.SevWarning, EntityType: "household"}}
}

func dataHealthCard() uic.Node {
	_ = uistate.UseDataRevision().Get()
	nav := router.UseNavigate()
	app := appstate.Default
	if app == nil {
		return Fragment()
	}
	findings := localIntegrityFindings()

	// Drill-throughs: a transaction lands on the ledger searched to its
	// description; entities land on their page.
	drill := func(f integrity.Finding) {
		switch f.EntityType {
		case "transaction":
			flt := uistate.TxFilter{Text: f.Name}.Normalize()
			uistate.PersistTxFilter(flt)
			nav.Navigate(uistate.RoutePath("/transactions"))
		case "account":
			nav.Navigate(uistate.RoutePath("/accounts"))
		case "budget":
			nav.Navigate(uistate.RoutePath("/budgets"))
		case "goal":
			nav.Navigate(uistate.RoutePath("/goals"))
		case "recurring":
			nav.Navigate(uistate.RoutePath("/bills"))
		case "household":
			nav.Navigate(uistate.RoutePath("/accounts"))
		}
	}

	// LF-8: the unfinished-work counts, as distinct from the integrity findings
	// above. An uncategorized transaction is not an ERROR — it is a chore — and
	// mixing the two would either bury real errors under a pile of housekeeping or
	// dress housekeeping up as corruption. Separate line, separate framing.
	hygiene := integrity.Hygiene(integrity.HygieneInput{
		Accounts:     app.Accounts(),
		Transactions: app.Transactions(),
		Windows:      app.FreshnessWindows(),
		Now:          time.Now(),
	})
	goHygiene := uic.UseEvent(func(e uic.Event) {
		route := e.JSValue().Get("currentTarget").Call("getAttribute", "data-route").String()
		if route != "" && route != "<null>" {
			nav.Navigate(uistate.RoutePath(route))
		}
	})
	hygieneChips := make([]any, 0, len(hygiene))
	for _, h := range hygiene {
		if h.N == 0 {
			continue
		}
		hygieneChips = append(hygieneChips, Button(css.Class("btn-link", tw.FontXS),
			Type("button"), Attr("data-testid", "data-hygiene-"+h.Kind),
			Attr("data-route", h.Route), OnClick(goHygiene),
			uistate.T("health.hygiene."+h.Kind, h.N)))
	}
	var hygieneLine uic.Node = Fragment()
	if len(hygieneChips) > 0 {
		hygieneLine = uiw.Callout(uiw.CalloutProps{
			Tone: uiw.CalloutInfo,
			Body: Div(css.Class("data-hygiene"), Attr("data-testid", "data-hygiene"),
				Span(css.Class(tw.TextDim, tw.FontXS), uistate.T("health.hygieneLead")),
				Fragment(hygieneChips...)),
		})
	}

	statusPill := uiw.Pill(uiw.PillProps{Label: uistate.T("data1.healthAllClearPill"), Tone: uiw.PillPositive})
	if len(findings) > 0 {
		statusPill = uiw.Pill(uiw.PillProps{Label: uistate.T("data1.healthFindingsPill", len(findings)), Tone: uiw.PillAttention})
	}

	keyOf := func(f integrity.Finding) any { return f.ID }
	render := func(f integrity.Finding) uic.Node {
		return uic.CreateElement(dataHealthRow, dataHealthRowProps{F: f, OnDrill: drill})
	}
	return uiw.Card(uiw.CardProps{
		TestID: "data-health-section",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("health.sectionTitle")),
			statusPill,
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("health.sectionHint")),
			hygieneLine,
			If(len(findings) == 0, uiw.Callout(uiw.CalloutProps{
				Tone:   uiw.CalloutOK,
				Body:   Span(uistate.T("health.allClear", len(integrity.Checks))),
				TestID: "data-health-clean",
			})),
			If(len(findings) > 0, Fragment(
				P(css.Class(tw.FontSM, tw.TextDim), Attr("data-testid", "data-health-count"),
					uistate.T("health.findingCount", len(findings))),
				Div(css.Class("setting-rows"), MapKeyed(findings, keyOf, render)),
			)),
		),
	})
}

// dataHealthRowProps feeds one finding row.
type dataHealthRowProps struct {
	F       integrity.Finding
	OnDrill func(integrity.Finding)
}

// dataHealthRow is its own component so the drill click hook sits at a stable
// position per row.
func dataHealthRow(p dataHealthRowProps) uic.Node {
	f := p.F
	dec := currency.Decimals(f.Currency)
	amt := func(m int64) string { return money.FormatMinor(m, dec) }
	var line string
	switch f.Check {
	case integrity.CheckTransferOrphan:
		line = uistate.T("health.transferOrphan", f.Name, amt(f.AmountMinor))
	case integrity.CheckTransferLegsDisagree:
		line = uistate.T("health.transferLegsDisagree", f.Name, amt(f.AmountMinor))
	case integrity.CheckSplitSum:
		line = uistate.T("health.splitSum", f.Name, amt(f.AmountMinor), amt(f.OtherMinor))
	case integrity.CheckCurrencyMismatch:
		line = uistate.T("health.currencyMismatch", f.Name, f.Currency)
	case integrity.CheckOrphanAccount:
		line = uistate.T("health.orphanAccount", f.Name)
	case integrity.CheckLiabilitySign:
		line = uistate.T("health.liabilitySign", f.Name, amt(f.AmountMinor))
	case integrity.CheckReconcileDrift:
		line = uistate.T("health.reconcileDrift", f.Name, amt(f.OtherMinor), amt(f.AmountMinor))
	case integrity.CheckBudgetLimit:
		line = uistate.T("health.budgetLimit", f.Name)
	case integrity.CheckGoalArithmetic:
		line = uistate.T("health.goalArithmetic", f.Name)
	case integrity.CheckGoalOverfunded:
		line = uistate.T("health.goalOverfunded", f.Name, amt(f.AmountMinor), amt(f.OtherMinor))
	case integrity.CheckTransferMismatch:
		line = uistate.T("health.transferMismatch", f.Name)
	case integrity.CheckTransferUnlinked:
		line = uistate.T("health.transferUnlinked", f.Name, amt(f.AmountMinor))
	case integrity.CheckSplitCurrency:
		line = uistate.T("health.splitCurrency", f.Name)
	case integrity.CheckOwnership:
		line = uistate.T("health.ownership", f.Name)
	case integrity.CheckBalance:
		line = uistate.T("health.balance", f.Name, amt(f.AmountMinor), amt(f.OtherMinor))
	case integrity.CheckNetWorth:
		line = uistate.T("health.netWorth", amt(f.AmountMinor), amt(f.OtherMinor))
	case integrity.CheckPaidTwice:
		line = uistate.T("health.paidTwice", f.Name, f.AmountMinor)
	case integrity.CheckPaysTwoDates:
		line = uistate.T("health.paysTwoDates", f.Name, f.AmountMinor)
	case integrity.CheckReserved:
		line = uistate.T("health.reserved", f.Name, amt(f.AmountMinor), amt(f.OtherMinor))
		if f.Severity == integrity.SevWarning {
			line = uistate.T("health.reservedAccount")
		}
	case unreadable:
		line = uistate.T("health.unreadable")
	default:
		line = f.Name
	}
	sev := uistate.T("health.sevInfo")
	sevTone := uiw.PillNeutral
	if f.Severity == integrity.SevWarning {
		sev = uistate.T("health.sevWarning")
		sevTone = uiw.PillAttention
	}
	return uiw.SettingRow(uiw.SettingRowProps{
		Title:  line,
		Meta:   uiw.Pill(uiw.PillProps{Label: sev, Tone: sevTone}),
		TestID: "data-health-row",
		Action: uiw.ActionButton(uiw.ActionButtonProps{
			Label:   uistate.T("health.drillBtn"),
			Kind:    uiw.ActionQuiet,
			Class:   "btn-sm shrink-0",
			TestID:  "data-health-drill",
			Title:   uistate.T("health.drillTitle"),
			OnClick: func() { p.OnDrill(p.F) },
		}),
	})
}
