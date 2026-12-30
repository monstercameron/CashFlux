// SPDX-License-Identifier: MIT

package apphost_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

// A bill that pays somebody's own debt is theirs, also when it names no account it is paid from. Bob's card asks
// for $200; how it is written down makes no difference.
func TestABillOfSomebodysOwnDebtIsTheirs(t *testing.T) {
	due := c52Day(2026, 3, 20)
	bill := recurring.Draft{ID: "r-visa", Name: "Visa Payment", Amount: money.New(-200_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: due}
	for name, c := range map[string]struct {
		draft  *recurring.Draft
		change func(*recurring.Draft)
		// alice and bob say who sees it, by 200 dollars.
		alice, bob int64
	}{
		"the payment of the card itself":        {alice: 0, bob: 200_00},
		"a bill without an account":             {draft: &bill, change: func(d *recurring.Draft) { d.PaysAccountID = "a-visa" }, alice: 0, bob: 200_00},
		"a bill from the account of Alice":      {draft: &bill, change: func(d *recurring.Draft) { d.PaysAccountID, d.AccountID = "a-visa", "a-alice" }, alice: 200_00, bob: 0},
		"a bill from an account of everybody":   {draft: &bill, change: func(d *recurring.Draft) { d.PaysAccountID, d.AccountID = "a-visa", "a-joint" }, alice: 200_00, bob: 200_00},
		"a bill for no debt without an account": {draft: &bill, change: func(d *recurring.Draft) { d.Name, d.CategoryID, d.Amount = "Rent", "c-rent", money.New(-300_00, "USD") }, alice: 300_00, bob: 500_00},
	} {
		t.Run(name, func(t *testing.T) {
			e := newC52Env(t, time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC))
			e.addMember("m-alice", "Alice")
			e.addMember("m-bob", "Bob")
			e.addCategory("c-rent", "Rent", categories.Spending)
			e.addAccount("a-alice", "Alice Checking", domain.TypeChecking, "USD", 2000_00, "m-alice", false)
			e.addAccount("a-bob", "Bob Checking", domain.TypeChecking, "USD", 2000_00, "m-bob", false)
			e.addAccount("a-joint", "Joint", domain.TypeChecking, "USD", 1000_00, "", false)
			apr := 20.0
			if _, err := e.host.Accounts.Add(e.ctx, accounts.Draft{ID: "a-visa", Start: &accounts.Start{Amount: money.New(1000_00, "USD"), Owed: true},
				Details: accountedit.Details{Name: "Visa", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: "m-bob", APR: &apr, MinPayment: money.New(200_00, "USD"), DueDay: 20}}); err != nil {
				t.Fatal(err)
			}
			if c.draft != nil {
				draft := *c.draft
				c.change(&draft)
				if _, err := e.host.Recurring.Add(e.ctx, draft); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := e.host.Notifications.Check(e.ctx); err != nil {
				t.Fatal(err)
			}
			for member, want := range map[string]int64{"m-alice": c.alice, "m-bob": c.bob} {
				page, forecast := e.homeForecast(member)
				needs := int64(0)
				for _, need := range page.Needs {
					if need.Kind == dashboard.NeedBill {
						needs += need.Amount.Amount
					}
				}
				listed, alerts := int64(0), int64(0)
				bills, err := e.host.Studio.Preview(e.ctx, studio.Draft{Kind: studio.Records, Title: "Bills", List: studio.List{Of: studio.Bills, Rows: 10}}, studio.View{MemberID: member})
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range bills.Rows {
					if row.Day.Before(c52Day(2026, 4, 1)) {
						listed += row.Amount.Amount
					}
				}
				told, err := e.host.Notifications.Page(e.ctx, notifications.Lens{Tab: notifications.NeedsYou, MemberID: member})
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range told.Entries {
					for _, alert := range entry.Alerts {
						if alert.RuleID == notify.RuleBillDue {
							alerts += alert.Amount.Amount
						}
					}
				}
				figure := func(name string) int64 {
					t.Helper()
					shown, err := e.host.Studio.Preview(e.ctx, studio.Draft{Kind: studio.Figure, Title: name, Lines: []studio.Line{{Formula: name}}}, studio.View{MemberID: member})
					if err != nil {
						t.Fatal(err)
					}
					return shown.Lines[0].Value.Money.Amount
				}
				got := map[string]int64{
					"You can spend, bills": page.Spendable.Bills.Amount.Amount, "You can spend": 3000_00 - page.Spendable.Left.Amount.Amount,
					"the tile of bills": page.Tiles.Bills.Due.Amount.Amount, "the line of cash": 3000_00 - page.Cash.Low.Amount.Amount, "needs": needs,
					"the forecast": 3000_00 - forecast.In30.Amount.Amount, "the list in Studio": listed, "alerts": alerts,
					"bills_due": figure("bills_due"), "safe_to_spend": 3000_00 - figure("safe_to_spend"),
				}
				names := make([]string, 0, len(got))
				for where := range got {
					names = append(names, where)
				}
				slices.Sort(names)
				for _, where := range names {
					if got[where] != want {
						t.Errorf("%s, %s: %d, want %d", member, where, got[where], want)
					}
				}
			}
		})
	}
}
