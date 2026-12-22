// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/insights"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/networthview"
	"github.com/monstercameron/CashFlux/internal/nwchange"
	"github.com/monstercameron/CashFlux/internal/scope"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// dashboardPages keeps the last pages read, one for each period, scope and set of tiles.
var dashboardPages = newViewCache[dashboard.OldPage](16)

// dashboardView describes what a dashboard looks at. Without tiles it is the saved arrangement.
func dashboardView(start, end time.Time, accounts scope.ReportScope, tiles map[string]widgetcfg.Config) dashboard.OldView {
	return dashboard.OldView{Start: start, End: end, Scope: accounts, Tiles: tiles}
}

// readDashboard returns the figures of a dashboard, read again only after something changed.
func readDashboard(app *appstate.App, view dashboard.OldView) (dashboard.OldPage, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return dashboard.OldPage{}, err
	}
	// Saving a preference does not count as a change of the data, and budgets depend on three of them.
	pr := uistate.LoadPrefs()
	key := fmt.Sprintf("%s|%s|%s|%s|%t|%#v", revKey(app), host.Kernel.Today().Format(dateutil.Layout),
		pr.WeekStart, pr.PayCycleAnchor, pr.BudgetRolloverLeftover, view)
	if page, ok := dashboardPages.Get(key); ok {
		return page, nil
	}
	page, err := host.OldDashboard.OldPage(context.Background(), view)
	if err == nil {
		dashboardPages.Set(key, page)
	}
	return page, err
}

// dashboardProblem says why the figures cannot be shown.
func dashboardProblem(err error) ui.Node {
	text := uistate.T("dashboard.unavailable")
	if errors.Is(err, kernel.ErrInvalid) {
		text = uistate.KernelProblem(err)
	}
	return P(css.Class("empty"), Attr("role", "alert"), Attr("data-testid", "dashboard-unavailable"), text)
}

// showsToday reports whether today is part of the period on the page.
func showsToday(page dashboard.OldPage) bool {
	return !page.Today.Before(page.Period.Start) && page.Today.Before(page.Period.End)
}

// withoutRate names the currencies a figure leaves out, empty when it is complete.
func withoutRate(missing []string) string {
	if len(missing) == 0 {
		return ""
	}
	return uistate.T("dashboard.withoutRate", strings.Join(missing, ", "))
}

// withoutRateNote is withoutRate as a line under a tile's figures.
func withoutRateNote(missing []string) ui.Node {
	return If(len(missing) > 0, P(css.Class("t-caption"), Attr("role", "note"), Attr("data-testid", "dashboard-without-rate"), withoutRate(missing)))
}

// worthSnapshot gives the kernel's net worth the form the shared wording takes.
func worthSnapshot(worth dashboard.OldWorth) networthview.Snapshot {
	return networthview.Snapshot{Known: true, Partial: len(worth.NoRate) > 0, NetWorthResult: ledger.NetWorthResult{
		Net: worth.Net.Amount, Assets: worth.Assets.Amount, Liabilities: worth.Debts.Amount,
		ExcludedAccounts: worth.NoRate, ExcludedByChoice: worth.ByChoice, MissingCurrencies: worth.Net.Missing,
	}}
}

// worthChange is this month's movement in the form nwChangeSub takes.
func worthChange(worth dashboard.OldWorth) nwchange.Change {
	month := worth.Month
	return nwchange.Change{
		Window: nwchange.Window{Since: month.From, Until: month.To}, Base: month.End.Currency,
		StartMinor: month.Start.Amount, EndMinor: month.End.Amount, Known: len(worth.NoRate) == 0,
	}
}

// worthLine is the sentence under the net worth figure, with its tone.
func worthLine(page dashboard.OldPage) (text, tone string) {
	worth := page.Worth
	snapshot := worthSnapshot(worth)
	if snapshot.Partial {
		return netWorthDisclosure(snapshot), "text-dim"
	}
	if text, tone = nwChangeSub(worthChange(worth)); !showsToday(page) {
		text, tone = uistate.T("dashboard.netWorthAsOfToday"), "text-dim"
	}
	if worth.Converted {
		text += " · " + uistate.T("dashboard.netWorthConverted", worth.Net.Amount.Currency)
	}
	if note := netWorthDisclosure(snapshot); note != "" {
		text += " · " + note
	}
	return text, tone
}

// dashboardFigure returns the exact amount behind a formula that is just the name of one.
func dashboardFigure(page dashboard.OldPage, formula string) (kernel.Total, bool) {
	if page.Today.IsZero() {
		return kernel.Total{}, false
	}
	switch strings.TrimSpace(formula) {
	case "net_worth":
		return page.Worth.Net, true
	case "assets":
		return page.Worth.Assets, true
	case "liabilities":
		return page.Worth.Debts, true
	case "income":
		return page.Period.Income, true
	case "expense":
		return page.Period.Spending, true
	case "cashflow_net":
		return page.Period.Net, true
	}
	return kernel.Total{}, false
}

// withPageFigures puts the page's figures into the variables of people's own formulas, so that a
// formula and the headline never disagree about the same name.
func withPageFigures(vars map[string]float64, page dashboard.OldPage) map[string]float64 {
	vars = maps.Clone(vars)
	if vars == nil {
		return nil
	}
	for _, name := range []string{"net_worth", "assets", "liabilities", "income", "expense", "cashflow_net"} {
		figure, _ := dashboardFigure(page, name)
		vars[name] = majorUnits(figure.Amount)
	}
	vars["income_count"], vars["expense_count"] = float64(page.Period.IncomeCount), float64(page.Period.SpendingCount)
	vars["savings_rate"] = float64(page.Period.SavedPercent)
	return vars
}

// namedAnomaly fills in the name of spending without a category.
func namedAnomaly(a insights.Anomaly) insights.Anomaly {
	if a.Category == "" {
		a.Category = uistate.T("insights.uncategorized")
	}
	return a
}
