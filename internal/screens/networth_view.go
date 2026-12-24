// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// nwsView is what both views of the page render: one report from the kernel, which is why no number
// can disagree between them.
type nwsView struct {
	networth.OldPage
	Base string
	// Labels captions the points of the history, one per point (blank where thinned).
	Labels []string
}

var netWorthReports = newViewCache[networth.OldPage](8)

// readNetWorth returns the report of a window, read again only after something changed.
func readNetWorth(app *appstate.App, months int) (nwsView, error) {
	host, err := uistate.Kernel()
	if err != nil {
		return nwsView{}, err
	}
	key := fmt.Sprintf("%s|%s|%d", revKey(app), host.Kernel.Today().Format(dateutil.Layout), months)
	report, ok := netWorthReports.Get(key)
	if !ok {
		report, err = host.OldNetWorth.OldPage(context.Background(), networth.View{Months: months, Adjustment: uistate.T("accounts.balanceAdjustment")})
		if err != nil {
			return nwsView{}, err
		}
		netWorthReports.Set(key, report)
	}
	return nwsView{OldPage: report, Base: report.Net.Amount.Currency, Labels: nwsLabels(report)}, nil
}

// netWorthChoice returns how the page was last left.
func netWorthChoice() networth.Choice {
	host, err := uistate.Kernel()
	if err != nil {
		return networth.Choice{Months: 6}
	}
	choice, err := host.NetWorth.Choice(context.Background())
	if err != nil {
		return networth.Choice{Months: 6}
	}
	return choice
}

// chooseNetWorth remembers how the page is left. What could not be remembered still counts for as
// long as the page is open.
func chooseNetWorth(choice networth.Choice) {
	host, err := uistate.Kernel()
	if err == nil {
		_, err = host.NetWorth.Choose(context.Background(), choice)
	}
	if err != nil {
		uistate.PostNotice(uistate.KernelProblem(err), true)
	}
}

// nwsLabels captions the points: a month per boundary and "Now" at the end, thinned so a long window
// stays legible. Blank captions keep their slot so spacing stays even.
func nwsLabels(r networth.OldPage) []string {
	out := make([]string, len(r.Points))
	step := 1
	if n := len(out); n > 8 {
		step = (n + 7) / 8
	}
	format := "Jan"
	if r.Window.Span > 12 {
		format = "Jan 06"
	}
	for i := range out {
		switch {
		case i == len(out)-1:
			out[i] = uistate.T("nw.labelNow")
		case i%step == 0:
			out[i] = r.Points[i].At.Format(format)
		}
	}
	return out
}

// nwsPointMonth names the month of a point. The last one is not the start of a month but today.
func nwsPointMonth(v nwsView, i int, format string) string {
	at := v.Points[i].At
	if i == len(v.Points)-1 {
		at = v.Today
	}
	return at.Format(format)
}
