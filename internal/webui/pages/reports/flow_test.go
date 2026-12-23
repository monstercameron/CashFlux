// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package reports_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/reports"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// november is a finished month of the household, worked out by hand from its habits: 4,250 and 1,450
// came in, and 1,310 for housing, 660 for groceries, 415 for dining out and 564.76 for the rest went out.
const november = "/reports?month=2026-11"

// presses an end of the flow, whose name begins with the text.
func pressEnd(t *testing.T, s *webuitest.Screen, begins string) {
	t.Helper()
	s.WaitFor(begins, func() bool { return end(s, begins) != "" })
	s.Press("button", end(s, begins))
}

func end(s *webuitest.Screen, begins string) string {
	for _, button := range s.QueryAll("[data-showpiece] li button") {
		if name := strings.Join(strings.Fields(button.Text()), " "); strings.HasPrefix(name, begins) {
			return name
		}
	}
	return ""
}

func TestFlowLeadsToThePayments(t *testing.T) {
	s := real(t, november)
	sees(t, s, "You kept $2,750 of the $5,700 that came in", "All the money")
	for _, begins := range []string{"Salary $4,250.00", "Freelance work $1,450.00", "Housing $1,310.00", "Groceries $660.00", "Kept $2,750.24"} {
		s.WaitFor(begins, func() bool { return end(s, begins) != "" })
	}
	pressEnd(t, s, "Dining out $415.00")
	sees(t, s, "What the $415 for Dining out went to")
	if faded := s.QueryAll(`[data-showpiece] [data-on="dim"]`); len(faded) > 0 {
		t.Errorf("%d parts of the new picture are faded, as if somebody pointed at one", len(faded))
	}
	pressEnd(t, s, "Luigi's $208.00")
	sees(t, s, "Luigi's, Dining out", "Nov 20", "Nov 6", "All of Dining out")
	if n := strings.Count(s.Text(), "$104.00"); n != 2 {
		t.Errorf("%d payments of $104.00, want the 2 that come to $208", n)
	}
	s.Press("button", "All of Dining out")
	sees(t, s, "Corner Café")
}

func TestFlowComesBack(t *testing.T) {
	s := real(t, november+"&into=dining")
	sees(t, s, "What the $415 for Dining out went to")
	s.Press("button", "Back to all the money")
	sees(t, s, "You kept $2,750 of the $5,700 that came in")
	s = real(t, november+"&into=dining")
	sees(t, s, "Show the payments")
	s.Press("button", "Show the payments")
	sees(t, s, "Luigi's", "Payments")
	sees(t, real(t, november+"&into=nothing-like-it"), "You kept $2,750 of the $5,700 that came in")
}

func TestFlowEndsWithoutACategory(t *testing.T) {
	s := real(t, "/reports")
	pressEnd(t, s, "Everything else")
	sees(t, s, "Bank fees and interest", "Under 1%")
	s = real(t, november)
	pressEnd(t, s, "Kept $2,750.24")
	sees(t, s, "transactions count in November")
	s = real(t, november)
	pressEnd(t, s, "Salary $4,250.00")
	sees(t, s, "Lumen Studio")
}

func TestFlowOfHardTimes(t *testing.T) {
	line := func(id, name string, kind reports.LineKind, cents int64) reports.Line {
		return reports.Line{ID: id, Name: name, Kind: kind, Amount: usd(cents)}
	}
	p := december()
	p.In, p.Kept = total(150000), usd(-64000)
	p.Flow = &reports.Flow{Through: usd(214000), From: []reports.Line{line("in:salary", "Salary", reports.Named, 150000), line("", "", reports.FromSavings, 64000)},
		To: []reports.Line{line("food", strings.Repeat("Groceries ", 12), reports.Named, 214000)}}
	s := open(t, fixed{page: p}, "/reports")
	sees(t, s, "You took $640 from savings", "From your savings")
	p.In, p.Flow.From = total(0), []reports.Line{line("", "", reports.FromSavings, 214000)}
	sees(t, open(t, fixed{page: p}, "/reports"), "Nothing came in, so all of it came from savings")
	p.Flow, p.Out.Amount = nil, money.New(0, "USD")
	s = open(t, fixed{page: p}, "/reports")
	sees(t, s, "Where it went")
	if len(s.QueryAll("[data-showpiece]")) != 0 {
		t.Error("there is a flow without money")
	}
}

// What was kept has an end for each place it went to. All of them lead to where the parts are listed.
func TestFlowSaysWhereWhatWasKeptWent(t *testing.T) {
	kept := func(kind reports.LineKind, cents int64) reports.Line {
		return reports.Line{Kind: kind, Amount: usd(cents)}
	}
	p := december()
	food := reports.Line{ID: "food", Name: "Groceries", Kind: reports.Named, Amount: usd(214000)}
	p.Parts = &reports.Parts{Debts: usd(50000), Saved: usd(60000), Things: usd(1000), Left: usd(95000)}
	p.Flow = &reports.Flow{Through: usd(420000), From: []reports.Line{{ID: "in:salary", Name: "Salary", Kind: reports.Named, Amount: usd(420000)}},
		To: []reports.Line{food, kept(reports.ToDebts, 50000), kept(reports.ToSavings, 60000), kept(reports.ToThings, 1000), kept(reports.ToAccounts, 95000)}}
	names := []string{"Paid off debts $500.00", "Saved and invested $600.00", "Into property and other things $10.00", "Left in your accounts $950.00"}
	for _, name := range names {
		s := open(t, fixed{page: p}, "/reports")
		pressEnd(t, s, name)
		sees(t, s, "How this is worked out", "Where what you kept is", "Paid off debts", "Saved and invested", "Into property and other things", "Left in your accounts")
		lacks(t, s, "are in none of these", "is in none of these")
	}

	p.Parts = &reports.Parts{Debts: usd(-2000), Saved: usd(-3000), Things: usd(-1000), Left: usd(212000), Missing: []string{"CHF"}}
	s := open(t, fixed{page: p}, "/reports?open=sum")
	sees(t, s, "More owed on debts", "Taken from savings and investments", "Taken out of property and other things", "Left in your accounts", "Transfers in CHF are in none of these, because it has no exchange rate.")
	p.Parts = &reports.Parts{Debts: usd(0), Saved: usd(0), Things: usd(0), Left: usd(206000)}
	s = open(t, fixed{page: p}, "/reports?open=sum")
	sees(t, s, "How it is counted")
	lacks(t, s, "Where what you kept is")
	p.Parts.Debts, p.Parts.Left = usd(256000), usd(-50000)
	sees(t, open(t, fixed{page: p}, "/reports?open=sum"), "Less in your accounts")
}

// A phone has the five largest categories, and the lists below the picture closed to their headings.
func TestFlowOnAPhone(t *testing.T) {
	app, window := household(t), observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	s := app.Open(t, "/reports", "/reports", func(ctx context.Context, rc *router.Context) h.Node {
		return page.Page(reports.New(app.Kernel))(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	pressable := []string{"Housing $15,720.00", "Groceries $7,755.00", "Dining out $4,980.00", "Car $2,232.00", "Travel $1,924.00", "Everything else $7,755.12", "Kept $30,193.88"}
	for _, begins := range pressable {
		s.WaitFor(begins, func() bool { return end(s, begins) != "" })
	}
	if end(s, "Courses") != "" {
		t.Error("the picture has more than five categories")
	}
	for _, list := range []string{"Where it went", "Where it came from"} {
		if open, _ := s.QueryAll("#" + map[string]string{"Where it went": "went", "Where it came from": "came"}[list] + " button[aria-expanded]")[0].Attr("aria-expanded"); open != "false" {
			t.Errorf("%s is open", list)
		}
	}
	lacks(t, s, "Largest", "Show 9 more")
}
