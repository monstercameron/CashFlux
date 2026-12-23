// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// busy is a household with sixty more payments in March: "Shop Aa" to "Shop Ch", each a cent dearer.
func busy(t *testing.T) *webuitest.App {
	t.Helper()
	app := household(t)
	for i := 1; i <= 60; i++ {
		name := fmt.Sprintf("Shop %c%c", 'A'+(i-1)/26, 'a'+(i-1)%26)
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: name, AccountID: "checking", Date: march(1 + i%9), Payee: name, Desc: name, Amount: usd(int64(-100 - i)), CategoryID: "food"})
	}
	return app
}

func TestPagesOfTheList(t *testing.T) {
	for name, open := range map[string]func(address string) *webuitest.Screen{
		"list":  func(address string) *webuitest.Screen { return real(t, busy(t), address) },
		"table": func(address string) *webuitest.Screen { return wide(t, transactions.New(busy(t).Kernel), address) },
	} {
		s := open("/transactions?month=2026-03&sort=payee&q=shop")
		s.WaitFor(name+", the first page", has(s, "Shop Aa", "Shop Ay", "1 to 25 of 60", "25 per page"))
		if strings.Contains(s.Text(), "Shop Az") {
			t.Errorf("%s: the first page has more than 25", name)
		}
		s.Press("button", "Page 3")
		s.WaitFor(name+", the last page", has(s, "Shop By", "Shop Ch", "51 to 60 of 60"))
		s.User.Click(s.QueryAll("#page-size button")[0])
		s.Press("menuitemradio", "100 per page")
		s.WaitFor(name+", all of them", has(s, "Shop Aa", "Shop Ch", "1 to 60 of 60"))
	}
}

func TestAnotherFilterStartsAtTheFirstPage(t *testing.T) {
	s := real(t, busy(t), "/transactions?month=2026-03&page=2")
	s.WaitFor("the second page", has(s, "26 to 50 of 63"))
	s.User.Type(s.Find("searchbox", "Search transactions"), "shop")
	s.WaitFor("the first page of what was found", has(s, "1 to 25 of 60"))
}

func TestAShortListHasNoPages(t *testing.T) {
	s := wide(t, page.Example(), "/transactions")
	s.WaitFor("the table", has(s, "Greenleaf Foods"))
	if len(s.QueryAll("#page-size")) > 0 {
		t.Error("a list that fits on one page has a pager")
	}
}

// Without headings to press, the menu sorts.
func TestSortWithoutATable(t *testing.T) {
	f := examples()
	s := open(t, f, "/transactions")
	s.WaitFor("the list", has(s, "Greenleaf Foods"))
	s.User.Click(s.QueryAll("#order button")[0])
	s.Press("menuitemradio", "By name, A to Z")
	s.WaitFor("the names", func() bool {
		all := told(f, &f.asked)
		last := all[len(all)-1]
		return last.Table && last.Sort == transactions.SortPayee && len(s.QueryAll("thead")) == 0
	})
	s.WaitFor("the days beside the names", has(s, "By name, A to Z", "Dec 17"))
}
