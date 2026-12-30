// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// wide opens the page in a window with room for a table.
func wide(t *testing.T, area transactions.API, address string) *webuitest.Screen {
	t.Helper()
	window := observers.NewMocks()
	window.SetMediaQuery(ds.AtLG, true)
	build := page.Page(area)
	return webuitest.New(t).Open(t, "/transactions", address, func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
}

// column reads one column of the table from top to bottom. The box is the first one.
func column(s *webuitest.Screen, at int) []string {
	cells, wide := s.QueryAll("tbody td, tbody th"), len(s.QueryAll("thead th"))
	var out []string
	for ; wide > 0 && at < len(cells); at += wide {
		out = append(out, strings.TrimSpace(cells[at].Text()))
	}
	return out
}

func TestTable(t *testing.T) {
	s := wide(t, page.Example(), "/transactions")
	s.WaitFor("the table", has(s, "Paid to or from", "Category", "Account", "Amount", "Greenleaf Foods", "Everyday Checking → Rainy Day Savings"))
	names := column(s, 2)
	if len(names) < 10 || !strings.Contains(names[0], "Corner Market") || !strings.Contains(names[0], "Needs a category") {
		t.Errorf("the payment without a category is not first: %q", names)
	}
	if got := column(s, 3)[0]; !strings.Contains(got, "Use Groceries") {
		t.Errorf("the missing category is offered as %q", got)
	}
	if len(s.QueryAll("tbody input[type=checkbox]")) != len(names) {
		t.Error("not every row has a box")
	}
}

func TestTableSortsByItsHeadings(t *testing.T) {
	f := examples()
	s := wide(t, f, "/transactions")
	s.WaitFor("the table", has(s, "Greenleaf Foods"))
	asks := func(by transactions.Sort, down bool) {
		t.Helper()
		s.WaitFor("the order "+string(by), func() bool {
			all := told(f, &f.asked)
			last := all[len(all)-1]
			return last.Table && last.Sort == by && last.Down == down
		})
	}
	usual := column(s, 2)
	heading := func() { s.User.Click(headingOf(t, s, "Paid to or from")) }
	heading()
	asks(transactions.SortPayee, false)
	s.WaitFor("the names from A", func() bool { return strings.HasPrefix(column(s, 2)[0], "Bluebird") })
	heading()
	asks(transactions.SortPayee, true)
	heading()
	asks(transactions.SortUsual, false)
	s.WaitFor("the usual order", func() bool { return slices.Equal(column(s, 2), usual) })
}

func headingOf(t *testing.T, s *webuitest.Screen, name string) *testkit.TestEl {
	t.Helper()
	for _, el := range s.QueryAll("thead button") {
		if strings.HasPrefix(strings.TrimSpace(el.Text()), name) {
			return el
		}
	}
	t.Fatalf("no heading %q", name)
	return nil
}

func TestTableFollowsTheAddress(t *testing.T) {
	for address, want := range map[string]struct {
		by   transactions.Sort
		down bool
	}{
		"/transactions?sort=payee":          {transactions.SortPayee, false},
		"/transactions?sort=-day":           {transactions.SortDay, true},
		"/transactions?sort=-nothing":       {transactions.SortUsual, false},
		"/transactions?by=amount":           {transactions.SortAmount, false},
		"/transactions?by=amount&sort=-day": {transactions.SortDay, true},
	} {
		f := examples()
		s := wide(t, f, address)
		s.WaitFor(address, has(s, "Greenleaf Foods"))
		if got := told(f, &f.asked)[0]; !got.Table || got.Sort != want.by || got.Down != want.down {
			t.Errorf("%s asks for table %t, %q, down %t", address, got.Table, got.Sort, got.Down)
		}
	}
	// Groups stay groups.
	f := examples()
	s := wide(t, f, "/transactions?by=shop&sort=day")
	s.WaitFor("the shops", has(s, "Greenleaf Foods"))
	if told(f, &f.asked)[0].Table {
		t.Error("the shops are a table")
	}
}

func TestTableSaysWhatTheChosenRowsComeTo(t *testing.T) {
	s := wide(t, page.Example(), "/transactions")
	s.WaitFor("the table", has(s, "Greenleaf Foods"))
	s.User.Click(s.QueryAll("tbody input[type=checkbox]")[0])
	want := strings.TrimLeft(column(s, len(s.QueryAll("thead th"))-2)[0], "−-\u2060") + " spent"
	s.WaitFor(want, has(s, "1 selected", want))
}

func TestACategoryInTheTableOpensItsDrawer(t *testing.T) {
	s := wide(t, page.Example(), "/transactions")
	s.WaitFor("the table", has(s, "Greenleaf Foods"))
	links := s.QueryAll("tbody [data-changes]")
	if len(links) == 0 {
		t.Fatal("no category is a link")
	}
	href, _ := links[0].Attr("href")
	label, _ := links[0].Attr("aria-label")
	if !strings.Contains(href, "categorize=") || !strings.HasPrefix(label, strings.TrimSpace(links[0].Text())) {
		t.Errorf("it leads to %q and is called %q", href, label)
	}
	if back, _ := links[0].Attr("tabindex"); back != "-1" {
		t.Error("the Tab key stops at every category")
	}
}

func TestTableKeepsWhatIsChosenWhenItIsSorted(t *testing.T) {
	s := wide(t, page.Example(), "/transactions")
	s.WaitFor("the table", has(s, "Greenleaf Foods"))
	s.User.Click(s.QueryAll("tbody input[type=checkbox]")[1])
	s.WaitFor("the bar", has(s, "1 selected"))
	s.User.Click(headingOf(t, s, "Amount"))
	s.WaitFor("the smallest first", func() bool { return strings.Contains(column(s, 2)[0], "Northgate") })
	if !strings.Contains(s.Text(), "1 selected") {
		t.Error("sorting took the choice away")
	}
}

func TestBalanceAfterItShowsCentsAndDebtNarrowSentence(t *testing.T) {
	app := webuitest.New(t)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(300_00)},
		domain.Account{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD", OpeningBalance: usd(0)})
	kerneltest.Seed(t, app.Fixture, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "c1", AccountID: "chk", CategoryID: "food", Date: march(10), Payee: "Cafe", Desc: "Cafe", Amount: usd(-60_00), Reviewed: true},
		domain.Transaction{ID: "d1", AccountID: "card", CategoryID: "food", Date: march(10), Payee: "Shop", Desc: "Shop", Amount: usd(-100_00), Reviewed: true},
		domain.Transaction{ID: "d2", AccountID: "card", CategoryID: "food", Date: march(11), Payee: "Refund", Desc: "Refund", Amount: usd(300_00), MoneyBack: true, Reviewed: true})

	// Wide checking table shows .00 cents.
	s := wideReal(t, app, "/transactions?account=chk")
	s.WaitFor("checking balance column", has(s, "Balance after it", "$240.00"))

	// Wide credit card table keeps minus sign and .00 cents.
	s = wideReal(t, app, "/transactions?account=card")
	s.WaitFor("card balance column", has(s, "Balance after it", "−$100.00", "$200.00"))

	// Narrow credit card list says debt and overpayment in sentence form without trailing .00.
	s = real(t, app, "/transactions?account=card")
	s.WaitFor("card narrow balance sentences", has(s, "You owe $100 after it", "$200 in your favor after it"))
}
