// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// householdScreen opens the household page for Alice, an owner, and Bob, with an account each and one
// that is shared.
func householdScreen(t *testing.T) (*appstate.App, *render.Fixture) {
	t.Helper()
	stubBudgetRowBrowser(t)
	previousCSS := css.SetSink(reportTestCSSSink{})
	t.Cleanup(func() { css.SetSink(previousCSS) })
	app := primaryTodoNotificationsApp(t)
	settings := app.Settings()
	settings.BaseCurrency, settings.FXRates = "USD", nil
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	for _, m := range []domain.Member{{ID: "alice", Name: "Alice", IsDefault: true, Role: domain.RoleOwner}, {ID: "bob", Name: "Bob", Role: domain.RoleOwner}} {
		if err := app.PutMember(m); err != nil {
			t.Fatal(err)
		}
	}
	for owner, minor := range map[string]int64{"alice": 100000, "bob": 200000, domain.GroupOwnerID: 50000} {
		scope := domain.ScopeIndividual
		if owner == domain.GroupOwnerID {
			scope = domain.ScopeShared
		}
		if err := app.PutAccount(domain.Account{ID: "bank-" + owner, Name: "Bank of " + owner, OwnerID: owner, Scope: scope, Currency: "USD",
			Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(minor, "USD")}); err != nil {
			t.Fatal(err)
		}
	}
	householdPages.Clear()
	host, err := uistate.Kernel()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.PutTransaction(domain.Transaction{ID: "dinner", Desc: "Dinner", AccountID: "bank-alice", Date: host.Kernel.Today(), Amount: money.New(-3000, "USD"), MemberID: "alice"}); err != nil {
		t.Fatal(err)
	}
	f := render.New(t)
	t.Cleanup(f.Cleanup)
	f.Render(ui.CreateElement(HouseholdHub, householdHubProps{}))
	f.Stabilize()
	return app, f
}

func householdSays(t *testing.T, f *render.Fixture, tag, id, want string) {
	t.Helper()
	if node := byTestID(f, tag, id); node == nil || !strings.Contains(node.Text(), want) {
		t.Fatalf("%s does not say %q: %s", id, want, f.Text())
	}
}

func TestTheHouseholdPageShowsWhatTheKernelWorkedOut(t *testing.T) {
	app, f := householdScreen(t)
	householdSays(t, f, "div", "hh-worth-total", "3,470.00")
	householdSays(t, f, "span", "member-worth-alice", "970.00")
	householdSays(t, f, "span", "member-spent-alice", "30.00")
	householdSays(t, f, "span", "member-spent-bob", "0.00")
	primaryClick(t, f, "hh-tab-byperson")
	householdSays(t, f, "span", "hh-amount-worth/bob", "2,000.00")
	householdSays(t, f, "span", "hh-amount-worth/shared", "500.00")
	householdSays(t, f, "span", "hh-amount-spend/alice", "30.00")
	if byTestID(f, "span", "hh-amount-spend/bob") != nil {
		t.Error("Bob spent nothing and has a line all the same")
	}
	primaryClick(t, f, "hh-tab-members")
	primaryClick(t, f, "member-make-default-bob")
	if got := app.DefaultMemberID(); got != "bob" || byTestID(f, "span", "member-default-chip-bob") == nil {
		t.Errorf("the default is %q: %s", got, f.Text())
	}
}

func TestRemovingAMemberAsksWhoGetsTheirThings(t *testing.T) {
	app, f := householdScreen(t)
	primaryClick(t, f, "member-delete-bob")
	if len(app.Members()) != 2 || !strings.Contains(f.Text(), "Bank of bob") {
		t.Fatalf("nobody was asked: %s", f.Text())
	}
	f.ByID("member-reassign").Change("alice")
	f.Stabilize()
	byTestID(f, "form", "member-leave-form").Submit()
	f.Stabilize()
	if members := app.Members(); len(members) != 1 || members[0].ID != "alice" {
		t.Fatalf("the household is %v", members)
	}
	for _, account := range app.Accounts() {
		if account.OwnerID == "bob" {
			t.Errorf("%s still belongs to Bob", account.Name)
		}
	}
	primaryClick(t, f, "member-delete-alice")
	if len(app.Members()) != 1 || !strings.Contains(f.Text(), "only owner") {
		t.Errorf("the only owner: %s", f.Text())
	}
}

func TestASharedCostIsSavedAndPaid(t *testing.T) {
	app, f := householdScreen(t)
	primaryClick(t, f, "hh-tab-split")
	primaryClick(t, f, "split-select-all")
	byTestID(f, "select", "split-payer").Change("alice")
	byTestID(f, "input", "split-amount").Input("not-money")
	f.Stabilize()
	if !strings.Contains(f.Text(), uistate.T("household.problem.amount")) || byTestID(f, "button", "split-save-cost") != nil {
		t.Fatalf("an amount that is none: %s", f.Text())
	}
	byTestID(f, "input", "split-amount").Input("10.01")
	f.Stabilize()
	if !strings.Contains(f.Text(), "5.00") {
		t.Fatalf("no parts are shown: %s", f.Text())
	}
	primaryClick(t, f, "split-save-cost")
	costs, err := app.Store().ListSharedExpenses()
	if err != nil || len(costs) != 1 || costs[0].Total() != money.New(1001, "USD") {
		t.Fatalf("saved %v, %v", costs, err)
	}
	householdSays(t, f, "div", "split-net-bob", "5.00")
	pay := slices.IndexFunc(f.AllByTag("button"), func(n *render.QueryNode) bool {
		return n.Text() == uistate.T("split.record", "Bob", "Alice", fmtMoney(money.New(500, "USD")))
	})
	if pay < 0 {
		t.Fatalf("no payment to record: %s", f.Text())
	}
	f.AllByTag("button")[pay].Click()
	f.Stabilize()
	paid, err := app.Store().ListSettlements()
	if err != nil || len(paid) != 1 || paid[0].FromID != "bob" || paid[0].Amount != money.New(500, "USD") {
		t.Fatalf("paid %v, %v", paid, err)
	}
	if !strings.Contains(f.Text(), uistate.T("split.allSettled")) {
		t.Errorf("something is still owed: %s", f.Text())
	}
}
