// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// dynamicFiling has one more payment to file once another window has added it.
type dynamicFiling struct {
	transactions.API
	more atomic.Bool
}

func (d *dynamicFiling) Filing(ctx context.Context, id string, view transactions.View) (transactions.Filing, error) {
	f, err := d.API.Filing(ctx, id, view)
	if err != nil {
		return f, err
	}
	if d.more.Load() {
		f.Place = 2
		f.Of = 3
	}
	return f, nil
}

func TestFilingSaysUpdatesReactively(t *testing.T) {
	api, app := &dynamicFiling{API: page.Example()}, webuitest.New(t)
	s := app.Open(t, "/transactions", "/transactions?review=waiting&categorize=corner", page.Page(api), page.Copy)
	s.WaitFor("initial place", has(s, "This is 1 of 2."))
	api.more.Store(true)
	app.Tell(t.Context(), "sync.changed")
	s.WaitFor("the place after the change", has(s, "This is 2 of 3."))
}

func TestRuleFactUsesRuleLabel(t *testing.T) {
	api := withRule{API: page.Example()}
	s := open(t, api, "/transactions?open=corner")
	s.WaitFor("rule fact shown", has(s, "A rule chose it"))
	if count := strings.Count(s.Text(), "RuleA rule chose it"); count != 1 {
		t.Errorf("expected Rule label for rule row, got text: %s", s.Text())
	}
	_ = kernel.Receipt{}
}

type withRule struct{ transactions.API }

func (w withRule) Transaction(ctx context.Context, id string) (transactions.Details, error) {
	d, err := w.API.Transaction(ctx, id)
	if err == nil {
		d.RuleID = "rule-1"
	}
	return d, err
}

func TestAddFormNoHiddenAsLastTimeAndEditCategoryRequired(t *testing.T) {
	s := open(t, page.Example(), "/transactions?open=new")
	s.WaitFor("form open", has(s, "Category"))
	s.Press("radio", "Came in")
	s.Fill("From whom", "Corner Market")
	s.WaitFor("no wrong as-last-time hint", func() bool {
		return !strings.Contains(s.Text(), "As last time at Corner Market")
	})

	edit := open(t, page.Example(), "/transactions?edit=foods")
	edit.WaitFor("edit form open", has(edit, "Category"))
	if req, _ := edit.Field("Category").Attr("aria-required"); req != "true" {
		t.Errorf("edit Category aria-required = %q, want true", req)
	}
}

// What the app sorts while the list is open adds no line above it, which would push the list down. The line is there
// when the list opens the next time.
func TestWhatIsSortedMeanwhilePushesNothingDown(t *testing.T) {
	app := household(t)
	old := func(id, category string, day int) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", CategoryID: category, Payee: "Old Bakery", Desc: "Old Bakery", Date: march(day), Amount: usd(-500), Reviewed: category != ""}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, old("o1", "food", 1), old("o2", "food", 2), old("o3", "food", 3), old("o4", "", 4), old("o5", "", 5))
	s := real(t, app, "/transactions?months=all")
	s.WaitFor("the list", has(s, "Old Bakery"))
	waiting := strings.Count(s.Text(), "Needs a category")
	if filed, err := transactions.New(app.Kernel).FileOld(t.Context()); err != nil || filed.Filed != 2 {
		t.Fatalf("filed %+v, %v", filed, err)
	}
	s.WaitFor("the sorted payments", func() bool { return strings.Count(s.Text(), "Needs a category") < waiting })
	const line = "See the categories that CashFlux chose for 2 older transactions"
	if has(s, line)() {
		t.Error("the line came above a list that somebody was looking at")
	}
	next := real(t, app, "/transactions?months=all")
	next.WaitFor("the line", has(next, line))
}

// One quiet line says that the app chose categories by itself, and leads to those transactions.
func TestWhatCashFluxSortedIsSaid(t *testing.T) {
	app := household(t)
	old := func(id, category string, day int) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", CategoryID: category, Payee: "Old Bakery", Desc: "Old Bakery", Date: march(day).AddDate(0, -3, 0), Amount: usd(-500), Reviewed: category != ""}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions, old("o1", "food", 1), old("o2", "food", 2), old("o3", "food", 3), old("o4", "", 4), old("o5", "", 5))
	if filed, err := transactions.New(app.Kernel).FileOld(t.Context()); err != nil || filed.Filed != 2 {
		t.Fatalf("filed %+v, %v", filed, err)
	}
	s := real(t, app, "/transactions")
	const line = "See the categories that CashFlux chose for 2 older transactions"
	s.Press("button", line)
	s.WaitFor("the filter", has(s, "Category chosen by CashFlux"))
	s.WaitFor("only these", func() bool {
		return strings.Count(s.Text(), "Old Bakery") == 2 && !strings.Contains(s.Text(), line)
	})
}
