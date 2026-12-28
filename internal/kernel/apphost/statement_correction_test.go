// SPDX-License-Identifier: MIT

package apphost_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// spentAndCame collects what each page says was spent in September and came in, by the name of the page.
func (e *c52Env) spentAndCame() (spent, came map[string]int64) {
	e.t.Helper()
	fail := func(err error) {
		if err != nil {
			e.t.Helper()
			e.t.Fatal(err)
		}
	}
	spent, came = map[string]int64{}, map[string]int64{}
	month := transactions.Time{Kind: transactions.Month, From: sept(1)}
	page, err := e.host.Transactions.Page(e.ctx, transactions.View{Time: month})
	fail(err)
	spent["Transactions"], came["Transactions"] = page.Answer.Spent.Amount.Amount, page.Answer.In.Amount.Amount
	page, err = e.host.Transactions.Page(e.ctx, transactions.View{Time: month, AccountIDs: []string{"a"}})
	fail(err)
	spent["Transactions of the account"], came["Transactions of the account"] = page.Answer.Out.Amount.Amount, page.Answer.In.Amount.Amount
	calendar, err := e.host.Transactions.Calendar(e.ctx, transactions.View{Time: month})
	fail(err)
	for _, d := range calendar.Days {
		spent["Calendar"] += d.Spent.Amount.Amount
		came["Calendar"] += d.In.Amount.Amount
	}
	report, err := e.host.Reports.Page(e.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: sept(1)}})
	fail(err)
	spent["Reports"], came["Reports"] = report.Out.Amount.Amount, report.In.Amount.Amount
	home, err := e.host.Dashboard.Page(e.ctx, dashboard.View{})
	fail(err)
	spent["Home"], came["Home"] = home.Tiles.Month.Spending.Amount.Amount, home.Tiles.Month.Income.Amount.Amount
	drawer, err := e.host.Accounts.Details(e.ctx, "a", 30)
	fail(err)
	spent["Accounts"], came["Accounts"] = drawer.Out.Amount, drawer.In.Amount
	filed, err := e.host.Categories.Page(e.ctx, categories.View{})
	fail(err)
	spent["Categories"], came["Categories"] = filed.Spending.Total.Amount.Amount, filed.Income.Total.Amount.Amount
	return spent, came
}

func (e *c52Env) everyPageSays(when string, wantSpent, wantCame int64, but ...string) {
	e.t.Helper()
	spent, came := e.spentAndCame()
	for page := range spent {
		if slices.Contains(but, page) {
			continue
		}
		if spent[page] != wantSpent || came[page] != wantCame {
			e.t.Errorf("%s: %s says %d was spent and %d came in, want %d and %d", when, page, spent[page], came[page], wantSpent, wantCame)
		}
	}
}

// "Add correction" makes an account match its statement. Nobody knows what the difference was, so no page takes it for
// spending or income, as with "Update balance". Once a person gives it a category, every page counts it.
func TestTheCorrectionOfAStatementIsNoSpending(t *testing.T) {
	for name, c := range map[string]struct {
		difference  int64
		category    string
		spent, came int64
	}{
		"money is missing":  {-25_00, "food", 25_00, 0},
		"there is too much": {25_00, "pay", 0, 25_00},
	} {
		t.Run(name, func(t *testing.T) {
			e := joinHome(t)
			e.pay("lunch", 5, -10_00, "food")
			balance := money.New(990_00+c.difference, "USD")
			stated := accounts.Statement{Balance: &balance, Day: sept(10)}
			e.done(e.host.Accounts.SetCleared(e.ctx, "a", true, "lunch"))
			match, err := e.host.Accounts.Reconciliation(e.ctx, "a", &stated)
			if err != nil {
				t.Fatal(err)
			}
			e.done(e.host.Accounts.AdjustToStatement(e.ctx, "a", accounts.Adjustment{EntryID: "z", Statement: stated, Difference: match.Difference, Description: "Correction"}))
			if got := e.balance("a"); got != balance.Amount {
				t.Fatalf("the account holds %d, want %d", got, balance.Amount)
			}
			e.everyPageSays("with the correction", 10_00, 0)

			const id = domain.AdjustmentPrefix + "z"
			details, err := e.host.Transactions.Transaction(e.ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if details.Flow != transactions.Correction || !details.CanCategorize || details.NoCategory || details.LeftOut {
				t.Errorf("the entry is %+v", details.Row)
			}
			e.done(e.host.Transactions.Categorize(e.ctx, transactions.Categorized{Transactions: []transactions.Ref{e.refOf(id)}, CategoryID: c.category}))
			e.everyPageSays("with a category", 10_00+c.spent, c.came)
			if got := e.balance("a"); got != balance.Amount {
				t.Errorf("with a category the account holds %d", got)
			}
		})
	}
}

// Money can come back before its purchase is due, as for a journey that was booked for later. Nothing counts a purchase
// before its day, so until then the money counts by itself, and from that day on it lowers the purchase. It was on no
// page in between. What went in and out of one account is not set off against each other.
func TestARefundBeforeItsPurchaseIsNeverMissing(t *testing.T) {
	e := joinHome(t)
	e.pay("trip", 20, -100_00, "food")
	e.pay("back", 5, 30_00, "pay")
	e.done(e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: e.refOf("back"), Kind: transactions.LinkRefund, RecordID: "trip"}))
	for _, c := range []struct {
		today       int
		spent, came int64
	}{{4, 0, 0}, {5, 0, 30_00}, {19, 0, 30_00}, {20, 70_00, 0}, {30, 70_00, 0}} {
		e.now = sept(c.today).Add(12 * time.Hour)
		e.everyPageSays(e.now.Format("on Jan 2"), c.spent, c.came, "Accounts", "Transactions of the account")
	}
}
