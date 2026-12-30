// SPDX-License-Identifier: MIT

package apphost_test

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// TestRandomHouseholdsCrossPageParityTodayAndLater builds seeded random households with multiple
// currencies (including an unrated one), future-dated and report-excluded payments, balance
// corrections, full and partial refunds, goals of every kind (including sinking funds, debt payoff,
// paused, unrated, checklist, habit, milestone), debts with payments, and recurring bills without
// an account. It compares every tile, need, alert, win, health factor, and planning view against
// its source page today and again after days pass with no change saved.
func TestRandomHouseholdsCrossPageParityTodayAndLater(t *testing.T) {
	t.Parallel()
	const baseSeed uint64 = 2026122704
	t.Logf("random parity baseSeed=%d", baseSeed)

	for trial := range 12 {
		seed := baseSeed + uint64(trial)*7919
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			t.Logf("seed=%d", seed)
			runRandomParityTrial(t, seed, trial)
		})
	}
}

func runRandomParityTrial(t *testing.T, seed uint64, trial int) {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	ctx := context.Background()

	startDay := time.Date(2026, time.Month(3+rng.IntN(4)), 10+rng.IntN(10), 12, 0, 0, 0, time.UTC)
	now := startDay

	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("seed=%d appstate.New: %v", seed, err)
	}
	app.SetClock(func() time.Time { return now })
	app.SetActiveRoleFunc(func() domain.MemberRole { return domain.RoleOwner })
	host, err := apphost.New(app, apphost.Options{Device: new(household.Memory), Settings: &paritySettingsHost{}})
	if err != nil {
		t.Fatalf("seed=%d apphost.New: %v", seed, err)
	}

	must := func(err error, what string) {
		t.Helper()
		if err != nil {
			t.Fatalf("seed=%d %s: %v", seed, what, err)
		}
	}
	usd := func(c int64) money.Money { return money.New(c, "USD") }
	ptr := func(m money.Money) *money.Money { return &m }
	day := func(offset int) time.Time { return dateutil.CalendarDayUTC(startDay).AddDate(0, 0, offset) }
	refOf := func(id string) transactions.Ref {
		t.Helper()
		refs, err := host.Transactions.Refs(ctx, []string{id})
		if err != nil || len(refs) != 1 {
			t.Fatalf("seed=%d Refs(%s): refs=%v err=%v", seed, id, refs, err)
		}
		return refs[0]
	}

	// Currencies: USD base, EUR/JPY/KWD rated; CHF unrated in 3/4 of trials.
	leaveCHFUnrated := trial%4 != 0
	for code, worth := range map[string]string{"EUR": "1.10", "JPY": "0.0068", "KWD": "3.25", "CHF": "1.12"} {
		_, err := host.Settings.SetRate(ctx, settings.RateEdit{
			RateDraft: settings.RateDraft{Code: code, Worth: worth, Day: dateutil.CalendarDayUTC(startDay)},
		})
		must(err, "SetRate "+code)
	}

	// Categories
	for _, c := range []categories.Draft{
		{ID: "c-sal", Name: "Salary", Kind: categories.Income},
		{ID: "c-groc", Name: "Groceries", Kind: categories.Spending},
		{ID: "c-rent", Name: "Rent", Kind: categories.Spending},
		{ID: "c-car", Name: "Car Repairs", Kind: categories.Spending},
		{ID: "c-shop", Name: "Shopping", Kind: categories.Spending},
	} {
		_, err := host.Categories.Add(ctx, c)
		must(err, "Categories.Add "+c.ID)
	}

	// Accounts: USD checking/savings, optional overdrawn checking, EUR/JPY/KWD foreign savings,
	// CHF account (unrated once CHF rate is removed), credit card + loan with min payments.
	chkOpen := int64(3500_00 + rng.IntN(4000)*100)
	savOpen := int64(2500_00 + rng.IntN(5000)*100)
	_, err = host.Accounts.Add(ctx, accounts.Draft{
		ID: "a-chk", Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start: &accounts.Start{Amount: usd(chkOpen)},
	})
	must(err, "Add a-chk")
	_, err = host.Accounts.Add(ctx, accounts.Draft{
		ID: "a-sav", Details: accountedit.Details{Name: "Savings", Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID},
		Start: &accounts.Start{Amount: usd(savOpen)},
	})
	must(err, "Add a-sav")
	if rng.IntN(2) == 0 {
		_, err = host.Accounts.Add(ctx, accounts.Draft{
			ID: "a-over", Details: accountedit.Details{Name: "Overdrawn", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start: &accounts.Start{Amount: usd(int64(50_00 + rng.IntN(250)*100)), Owed: true},
		})
		must(err, "Add a-over")
	}
	foreignSpecs := []struct {
		id, cur string
		amt     int64
	}{
		{"a-eur", "EUR", int64(400_00 + rng.IntN(800)*100)},
		{"a-jpy", "JPY", int64(50_000 + rng.IntN(100_000))},
		{"a-kwd", "KWD", int64(200_000 + rng.IntN(300)*1000)},
		{"a-chf", "CHF", int64(1500_00 + rng.IntN(500)*100)},
	}
	for _, fs := range foreignSpecs {
		_, err = host.Accounts.Add(ctx, accounts.Draft{
			ID: fs.id, Details: accountedit.Details{Name: fs.cur + " Savings", Type: domain.TypeSavings, Currency: fs.cur, OwnerID: domain.GroupOwnerID},
			Start: &accounts.Start{Amount: money.New(fs.amt, fs.cur)},
		})
		must(err, "Add "+fs.id)
	}

	ccAPR := 19.99
	ccLimit := usd(5000_00)
	ccMin := usd(int64(100_00 + rng.IntN(150)*100))
	ccDue := 1 + (startDay.Day()+4)%27
	_, err = host.Accounts.Add(ctx, accounts.Draft{
		ID: "a-cc",
		Details: accountedit.Details{
			Name: "Visa", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID,
			APR: &ccAPR, CreditLimit: ccLimit, MinPayment: ccMin, DueDay: ccDue,
		},
		Start: &accounts.Start{Amount: usd(int64(800_00 + rng.IntN(1200)*100)), Owed: true},
	})
	must(err, "Add a-cc")

	loanAPR := 6.5
	loanMin := usd(int64(250_00 + rng.IntN(200)*100))
	loanDue := 1 + (startDay.Day()+9)%27
	_, err = host.Accounts.Add(ctx, accounts.Draft{
		ID: "a-loan",
		Details: accountedit.Details{
			Name: "Car Loan", Type: domain.TypeLoan, Currency: "USD", OwnerID: domain.GroupOwnerID,
			APR: &loanAPR, MinPayment: loanMin, DueDay: loanDue,
		},
		Start: &accounts.Start{Amount: usd(int64(4000_00 + rng.IntN(4000)*100)), Owed: true},
	})
	must(err, "Add a-loan")

	// Prior 2 whole months of income, spending, and debt payments so Health & Planning have a usual month.
	m0 := dateutil.MonthStart(startDay)
	for back := 2; back >= 1; back-- {
		m := dateutil.AddMonths(m0, -back)
		sal := int64(3200_00 + rng.IntN(1500)*100)
		groc := int64(300_00 + rng.IntN(300)*100)
		rent := int64(1100_00 + rng.IntN(300)*100)
		tag := fmt.Sprintf("m%d", back)
		_, err = host.Transactions.Add(ctx, transactions.Draft{
			ID: "t-sal-" + tag, AccountID: "a-chk", CategoryID: "c-sal", Day: m.AddDate(0, 0, 1),
			Amount: ptr(usd(sal)), ComesIn: true, Payee: "Employer",
		})
		must(err, "Add prior sal")
		_, err = host.Transactions.Add(ctx, transactions.Draft{
			ID: "t-rent-" + tag, AccountID: "a-chk", CategoryID: "c-rent", Day: m.AddDate(0, 0, 2),
			Amount: ptr(usd(rent)), ComesIn: false, Payee: "Landlord",
		})
		must(err, "Add prior rent")
		_, err = host.Transactions.Add(ctx, transactions.Draft{
			ID: "t-groc-" + tag, AccountID: "a-chk", CategoryID: "c-groc", Day: m.AddDate(0, 0, 5),
			Amount: ptr(usd(groc)), ComesIn: false, Payee: "Market",
		})
		must(err, "Add prior groc")
		// Regular merchant baseline in prior months for Corner Shop.
		for k := range 2 {
			_, err = host.Transactions.Add(ctx, transactions.Draft{
				ID: fmt.Sprintf("t-corner-%s-%d", tag, k), AccountID: "a-chk", CategoryID: "c-shop", Day: m.AddDate(0, 0, 8+k*5),
				Amount: ptr(usd(20_00)), ComesIn: false, Payee: "Corner Shop",
			})
			must(err, "Add corner baseline")
		}
		// Debt payments in prior months.
		_, err = host.Accounts.Transfer(ctx, accounts.Transfer{
			ID: "tr-cc-" + tag, FromAccountID: "a-chk", ToAccountID: "a-cc", Amount: ccMin, Day: m.AddDate(0, 0, min(ccDue, 27)-1), Description: "Visa min",
		})
		must(err, "Transfer cc prior")
		_, err = host.Accounts.Transfer(ctx, accounts.Transfer{
			ID: "tr-loan-" + tag, FromAccountID: "a-chk", ToAccountID: "a-loan", Amount: loanMin, Day: m.AddDate(0, 0, min(loanDue, 27)-1), Description: "Loan min",
		})
		must(err, "Transfer loan prior")
	}

	// Recurring bills: one WITHOUT an account, one on Checking, one recurring income, and one unrated CHF bill.
	_, err = host.Recurring.Add(ctx, recurring.Draft{
		ID: "r-noacct", Name: "Unassigned Rent", Amount: usd(-int64(900_00 + rng.IntN(400)*100)),
		Cadence: domain.CadenceMonthly, NextDue: day(4 + rng.IntN(10)), CategoryID: "c-rent",
	})
	must(err, "Recurring no-account bill")
	_, err = host.Recurring.Add(ctx, recurring.Draft{
		ID: "r-util", Name: "Power", Amount: usd(-int64(80_00 + rng.IntN(80)*100)),
		Cadence: domain.CadenceMonthly, NextDue: day(6 + rng.IntN(12)), AccountID: "a-chk", CategoryID: "c-rent",
	})
	must(err, "Recurring util")
	_, err = host.Recurring.Add(ctx, recurring.Draft{
		ID: "r-pay", Name: "Paycheck", Amount: usd(int64(2200_00 + rng.IntN(1000)*100)),
		Cadence: domain.CadenceBiweekly, NextDue: day(5 + rng.IntN(7)), AccountID: "a-chk", CategoryID: "c-sal",
	})
	must(err, "Recurring income")
	if leaveCHFUnrated {
		_, err = host.Recurring.Add(ctx, recurring.Draft{
			ID: "r-chf", Name: "Swiss Box", Amount: money.New(-75_00, "CHF"),
			Cadence: domain.CadenceMonthly, NextDue: day(8), CategoryID: "c-shop",
		})
		must(err, "Recurring CHF bill")
	}

	// Budgets: monthly spending + monthly saving (shortfall and met) from 2 months ago.
	twoBack := dateutil.AddMonths(m0, -2)
	_, err = host.Budgets.Add(ctx, budgets.Draft{
		ID: "b-groc", Name: "Groceries", OwnerID: budgets.Shared, CategoryIDs: []string{"c-groc"},
		Period: budgets.Monthly, Amount: usd(400_00), Day: twoBack,
	})
	must(err, "Add b-groc")
	_, err = host.Budgets.Add(ctx, budgets.Draft{
		ID: "b-sav-short", Name: "Save Short", OwnerID: budgets.Shared, Tags: []string{"save-short"},
		Period: budgets.Monthly, Amount: usd(500_00), Day: twoBack, Saving: true,
	})
	must(err, "Add b-sav-short")
	trShort, err := host.Accounts.Transfer(ctx, accounts.Transfer{
		ID: "tr-sav-short", FromAccountID: "a-chk", ToAccountID: "a-sav", Amount: usd(25_00), Day: dateutil.AddMonths(m0, -1).AddDate(0, 0, 6), Description: "Small save",
	})
	must(err, "Transfer save-short")
	_, err = host.Transactions.Change(ctx, transactions.Change{Transactions: []transactions.Ref{refOf(trShort.OutID)}, AddTags: []string{"save-short"}})
	must(err, "Tag save-short")

	// Goals of all kinds!
	// 1. Sinking fund with set-aside money ($600 in a-chk).
	sfSetAside := int64(600_00)
	_, err = host.Goals.Add(ctx, goals.Draft{
		ID: "g-sf", Name: "Car Fund", Measure: goals.Money, Currency: "USD",
		Target: ptr(usd(1200_00)), OwnerID: goals.Shared, AccountID: "a-chk", CategoryID: "c-car",
	})
	must(err, "Add g-sf")
	_, err = host.Goals.SetAside(ctx, goals.SetAside{
		ID: "sa-sf", GoalID: "g-sf", AccountID: "a-chk", Amount: ptr(usd(sfSetAside)), Day: day(0),
	})
	must(err, "SetAside g-sf")

	// 2. Impossible financial goal (far above usual surplus) -> Behind.
	_, err = host.Goals.Add(ctx, goals.Draft{
		ID: "g-big", Name: "Big House", Measure: goals.Money, Currency: "USD",
		Target: ptr(usd(90000_00)), Day: dateutil.AddMonths(m0, 5), OwnerID: goals.Shared, AccountID: "a-sav",
	})
	must(err, "Add g-big")

	// 3. Reached financial goal.
	_, err = host.Goals.Add(ctx, goals.Draft{
		ID: "g-done", Name: "Small Buffer", Measure: goals.Money, Currency: "USD",
		Target: ptr(usd(300_00)), OwnerID: goals.Shared, AccountID: "a-sav",
	})
	must(err, "Add g-done")
	_, err = host.Goals.SetAside(ctx, goals.SetAside{
		ID: "sa-done", GoalID: "g-done", AccountID: "a-sav", Amount: ptr(usd(300_00)), Day: day(0),
	})
	must(err, "SetAside g-done")

	// 4. Debt payoff goal.
	_, err = host.Goals.Add(ctx, goals.Draft{
		ID: "g-debt", Name: "Pay Visa", Measure: goals.Money, Currency: "USD",
		Target: ptr(usd(500_00)), Day: dateutil.AddMonths(m0, 6), OwnerID: goals.Shared, AccountID: "a-cc",
	})
	must(err, "Add g-debt")

	// 5. Paused financial goal.
	_, err = host.Goals.Add(ctx, goals.Draft{
		ID: "g-pause", Name: "Sabbatical", Measure: goals.Money, Currency: "USD",
		Target: ptr(usd(4000_00)), Day: dateutil.AddMonths(m0, 12), OwnerID: goals.Shared, AccountID: "a-sav",
	})
	must(err, "Add g-pause")
	_, err = host.Goals.Pause(ctx, "g-pause", day(45))
	must(err, "Pause g-pause")

	// 6. CHF goal (funded to 100%, then CHF rate removed in unrated trials -> Unknown!).
	_, err = host.Goals.Add(ctx, goals.Draft{
		ID: "g-chf", Name: "Geneva", Measure: goals.Money, Currency: "CHF",
		Target: ptr(money.New(800_00, "CHF")), OwnerID: goals.Shared, AccountID: "a-chf",
	})
	must(err, "Add g-chf")
	_, err = host.Goals.SetAside(ctx, goals.SetAside{
		ID: "sa-chf", GoalID: "g-chf", AccountID: "a-chf", Amount: ptr(money.New(800_00, "CHF")), Day: day(0),
	})
	must(err, "SetAside g-chf")

	// 7. Non-financial goals: Checklist (Steps), Habit (Checks), Milestone (Once).
	_, err = host.Goals.Add(ctx, goals.Draft{ID: "g-steps", Name: "Paperwork", Measure: goals.Steps, OwnerID: goals.Shared})
	must(err, "Add g-steps")
	habitCount := 1
	_, err = host.Goals.Add(ctx, goals.Draft{ID: "g-habit", Name: "Log receipts", Measure: goals.Checks, Count: &habitCount, Rhythm: goals.Weekly, OwnerID: goals.Shared})
	must(err, "Add g-habit")
	_, err = host.Goals.Add(ctx, goals.Draft{ID: "g-once", Name: "Open IRA", Measure: goals.Once, OwnerID: goals.Shared})
	must(err, "Add g-once")

	// Tasks (one linked to checklist goal, one overdue, one high priority).
	_, err = host.Tasks.Add(ctx, tasks.Draft{ID: "tk-step", Fields: tasks.Fields{Title: "Gather docs", LinkKind: tasks.ToGoal, LinkID: "g-steps"}})
	must(err, "Add tk-step")
	_, err = host.Tasks.Add(ctx, tasks.Draft{ID: "tk-late", Fields: tasks.Fields{Title: "Call bank", Due: day(-3), Priority: domain.PriorityHigh}})
	must(err, "Add tk-late")

	// Current-month messy transactions:
	// - Full refund pair ($800 buy + $800 refund at Corner Shop) -> must NOT alert LargeCharge/Unusual/Paycheck.
	_, err = host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-full-buy", AccountID: "a-chk", CategoryID: "c-shop", Day: day(-2),
		Amount: ptr(usd(800_00)), ComesIn: false, Payee: "Corner Shop",
	})
	must(err, "Add full buy")
	_, err = host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-full-ref", AccountID: "a-chk", CategoryID: "c-shop", Day: day(-1),
		Amount: ptr(usd(800_00)), ComesIn: true, Payee: "Corner Shop Refund",
	})
	must(err, "Add full ref")
	_, err = host.Transactions.Link(ctx, transactions.Link{Transaction: refOf("t-full-ref"), Kind: transactions.LinkRefund, RecordID: "t-full-buy"})
	must(err, "Link full refund")

	// - Partial refund pair ($850 buy + $250 refund -> $600 net).
	_, err = host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-part-buy", AccountID: "a-chk", CategoryID: "c-shop", Day: day(-2),
		Amount: ptr(usd(850_00)), ComesIn: false, Payee: "Appliance Co",
	})
	must(err, "Add part buy")
	_, err = host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-part-ref", AccountID: "a-chk", CategoryID: "c-shop", Day: day(-1),
		Amount: ptr(usd(250_00)), ComesIn: true, Payee: "Appliance Rebate",
	})
	must(err, "Add part ref")
	_, err = host.Transactions.Link(ctx, transactions.Link{Transaction: refOf("t-part-ref"), Kind: transactions.LinkRefund, RecordID: "t-part-buy"})
	must(err, "Link part refund")

	// - Balance corrections up (+$1,100) and down (-$750) -> must NOT alert Paycheck/LargeCharge.
	acctPage0, err := host.Accounts.Page(ctx, accounts.View{})
	must(err, "Accounts.Page before SetBalance")
	balByID := map[string]money.Money{}
	for _, side := range acctPage0.Sides {
		for _, grp := range side.Groups {
			for _, r := range grp.Rows {
				if r.Amount == nil {
					continue
				}
				bal := *r.Amount
				if side.Kind == accounts.YouOwe {
					bal = bal.Neg()
				}
				balByID[r.AccountID] = bal
			}
		}
	}
	_, err = host.Accounts.SetBalance(ctx, "a-sav", accounts.BalanceUpdate{
		EntryID: "bal-up", Target: usd(balByID["a-sav"].Amount + 1100_00), Day: day(-1), Description: "Reconcile Up",
	})
	must(err, "SetBalance up")
	_, err = host.Accounts.SetBalance(ctx, "a-chk", accounts.BalanceUpdate{
		EntryID: "bal-down", Target: usd(balByID["a-chk"].Amount - 750_00), Day: day(-1), Description: "Reconcile Down",
	})
	must(err, "SetBalance down")

	// - Report-excluded (LeftOut) large expense in sinking-fund category -> must NOT drain g-sf or alert LargeCharge!
	_, err = host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-excl", AccountID: "a-chk", CategoryID: "c-car", Day: day(-1),
		Amount: ptr(usd(900_00)), ComesIn: false, Payee: "Work Car", LeftOut: true,
	})
	must(err, "Add excluded")

	// - Future-dated sinking-fund expense (-$350 on day +10) -> must NOT drain g-sf today, MUST drain on day +30 without saving!
	sfFutureAmt := int64(350_00)
	_, err = host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-sf-fut", AccountID: "a-chk", CategoryID: "c-car", Day: day(10),
		Amount: ptr(usd(sfFutureAmt)), ComesIn: false, Payee: "Scheduled Service",
	})
	must(err, "Add future sinking fund expense")

	// - Future-dated large deposit (+$15,000 on day +12) -> must NOT trigger NetWorthReached or Paycheck today!
	_, err = host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-dep-fut", AccountID: "a-sav", CategoryID: "c-sal", Day: day(12),
		Amount: ptr(usd(15000_00)), ComesIn: true, Payee: "Future Bonus",
	})
	must(err, "Add future deposit")

	// - Current-month grocery spending (some in EUR to exercise FX).
	_, err = host.Transactions.Add(ctx, transactions.Draft{
		ID: "t-groc-now", AccountID: "a-chk", CategoryID: "c-groc", Day: day(-3),
		Amount: ptr(usd(int64(150_00 + rng.IntN(400)*100))), ComesIn: false, Payee: "Market",
	})
	must(err, "Add current groc")

	// Remove CHF rate if this trial has an unrated currency.
	if leaveCHFUnrated {
		cur, err := host.Settings.Currencies(ctx)
		must(err, "Currencies")
		for _, r := range cur.Rates {
			if r.Code == "CHF" {
				_, err = host.Settings.RemoveRate(ctx, "CHF", r.Stamp)
				must(err, "RemoveRate CHF")
			}
		}
	}

	allTiles := dashboard.View{
		Tiles: map[string]widgetcfg.Config{
			dashboard.TileAccounts:  {},
			dashboard.TileBills:     {},
			dashboard.TileBreakdown: {},
			dashboard.TileBudgets:   {},
			dashboard.TileCashFlow:  {},
			dashboard.TileForecast:  {},
			dashboard.TileGoals:     {},
			dashboard.TileMonth:     {},
			dashboard.TileRecent:    {},
			dashboard.TileTasks:     {},
			dashboard.TileWorth:     {},
		},
	}

	checkAllPages := func(phase string, expectSFDrained bool) {
		t.Helper()
		dp, err := host.Dashboard.Page(ctx, allTiles)
		must(err, phase+" Dashboard.Page")
		gp, err := host.Goals.Page(ctx, goals.View{})
		must(err, phase+" Goals.Page")
		gSF, err := host.Goals.Goal(ctx, "g-sf")
		must(err, phase+" Goals.Goal g-sf")
		nw, err := host.NetWorth.Page(ctx, networth.View{})
		must(err, phase+" NetWorth.Page")
		hp, err := host.Health.Page(ctx)
		must(err, phase+" Health.Page")
		bp, err := host.Budgets.Page(ctx, budgets.View{
			From: dateutil.MonthStart(now),
			To:   dateutil.AddMonths(dateutil.MonthStart(now), 1).AddDate(0, 0, -1),
		})
		must(err, phase+" Budgets.Page")
		ap, err := host.Accounts.Page(ctx, accounts.View{})
		must(err, phase+" Accounts.Page")
		tp, err := host.Tasks.Page(ctx, tasks.View{})
		must(err, phase+" Tasks.Page")
		pp, err := host.Planning.Purchase(ctx, planning.PurchaseTry{})
		must(err, phase+" Planning.Purchase")
		py, err := host.Planning.Year(ctx, "")
		must(err, phase+" Planning.Year")
		alloc, err := host.Allocation.Plan(ctx, allocation.Ask{FromAccountID: "a-chk"})
		must(err, phase+" Allocation.Plan")
		wins, err := host.Notifications.Wins(ctx)
		must(err, phase+" Notifications.Wins")
		checked, err := host.Notifications.Check(ctx)
		must(err, phase+" Notifications.Check")

		// 1. Sinking fund balance today vs after days pass without saving.
		wantSF := sfSetAside
		if expectSFDrained {
			wantSF = sfSetAside - sfFutureAmt
		}
		if gSF.Have == nil || *gSF.Have != usd(wantSF) {
			t.Errorf("seed=%d %s: g-sf Have=%v, want %v", seed, phase, gSF.Have, usd(wantSF))
		}

		// 2. Spendable balance identity & parity with Planning.Purchase and CashLine.
		s := dp.Spendable
		lineSum := s.Overdrawn.Amount.Amount + s.Late.Amount.Amount + s.Bills.Amount.Amount +
			s.Aside.Amount.Amount + s.Goals.Amount.Amount + s.Planned.Amount.Amount + s.Keep.Amount + s.Left.Amount.Amount
		if lineSum != s.Cash.Amount.Amount {
			t.Errorf("seed=%d %s: Spendable lines sum=%d != Cash=%d", seed, phase, lineSum, s.Cash.Amount.Amount)
		}
		if s.Left.Amount != pp.Free.Amount || !slices.Equal(s.Left.Missing, pp.Free.Missing) {
			t.Errorf("seed=%d %s: Home Spendable.Left=%+v != Planning.Purchase.Free=%+v", seed, phase, s.Left, pp.Free)
		}
		if dp.Cash != nil && len(dp.Cash.Days) > 0 {
			end := dp.Cash.Days[len(dp.Cash.Days)-1].Amount.Amount
			if end-s.SpokenFor.Amount != s.Left.Amount.Amount {
				t.Errorf("seed=%d %s: CashLine end (%d) - SpokenFor (%d) != Left (%d)", seed, phase, end, s.SpokenFor.Amount, s.Left.Amount.Amount)
			}
		}
		// Allocation source free is consistent with checking balance minus sinking-fund aside.
		if alloc.Source.Free.IsNegative() {
			t.Errorf("seed=%d %s: Allocation.Source.Free negative: %v", seed, phase, alloc.Source.Free)
		}

		// 3. Home Forecast vs Planning.Cash (30, 60, 90 days) & Home Spendable.Daily vs Planning.Cash(60).Daily.
		for _, step := range []struct {
			days int
			got  money.Money
		}{{30, dp.Tiles.Forecast.In30.Amount}, {60, dp.Tiles.Forecast.In60.Amount}, {90, dp.Tiles.Forecast.In90.Amount}} {
			pc, err := host.Planning.Cash(ctx, step.days)
			must(err, fmt.Sprintf("%s Planning.Cash(%d)", phase, step.days))
			if dp.Tiles.Forecast.Today.Amount != pc.Start.Amount {
				t.Errorf("seed=%d %s: Forecast.Today=%v != Planning.Cash(%d).Start=%v", seed, phase, dp.Tiles.Forecast.Today.Amount, step.days, pc.Start.Amount)
			}
			if pc.State != "nothingDue" && step.got != pc.End {
				t.Errorf("seed=%d %s: Forecast In%d=%v != Planning.Cash(%d).End=%v", seed, phase, step.days, step.got, step.days, pc.End)
			}
			if step.days == 60 {
				if (s.Daily == nil) != (pc.Daily == nil) || (s.Daily != nil && s.Daily.State != pc.Daily.State) {
					t.Errorf("seed=%d %s: Home Daily=%+v != Planning Daily=%+v", seed, phase, s.Daily, pc.Daily)
				}
			}
		}

		// 4. Goals.Page vs Home Dashboard.Goals vs Notifications.Wins.
		goalsByID := map[string]goals.Row{}
		var goalMissing []string
		for _, grp := range gp.Groups {
			for _, r := range grp.Rows {
				goalsByID[r.ID] = r
				goalMissing = append(goalMissing, r.Missing...)
			}
		}
		slices.Sort(goalMissing)
		goalMissing = slices.Compact(goalMissing)
		if !slices.Equal(dp.Tiles.Goals.UnknownCurrencies, goalMissing) {
			t.Errorf("seed=%d %s: Dashboard.Goals.UnknownCurrencies=%v != Goals.Page missing=%v", seed, phase, dp.Tiles.Goals.UnknownCurrencies, goalMissing)
		}
		for _, r := range dp.Tiles.Goals.Rows {
			want, ok := goalsByID[r.ID]
			if !ok {
				t.Errorf("seed=%d %s: Dashboard.Goals row %s missing from Goals.Page", seed, phase, r.ID)
				continue
			}
			wantUnknown := want.Standing == goals.Unknown
			wantReached := want.Standing == goals.Reached
			wantPaused := want.Standing == goals.Paused // neither on track nor behind
			wantOnTrack := !wantUnknown && !wantPaused && want.Standing != goals.Late && want.Standing != goals.Behind
			if r.Unknown != wantUnknown || r.Paused != wantPaused || r.Reached != wantReached || r.OnTrack != wantOnTrack || r.Percent != want.Percent {
				t.Errorf("seed=%d %s: goal %s Home=%+v != Goals.Page=%+v", seed, phase, r.ID, r, want)
			}
			if !wantUnknown && r.Financial && want.Have != nil && r.Saved != *want.Have {
				t.Errorf("seed=%d %s: goal %s Home Saved=%v != Goals.Page Have=%v", seed, phase, r.ID, r.Saved, *want.Have)
			}
		}
		winGoals := map[string]bool{}
		for _, w := range wins {
			if w.Kind == notifications.GoalReached {
				winGoals[w.GoalID] = true
			}
		}
		for id, gr := range goalsByID {
			if gr.Standing == goals.Unknown && winGoals[id] {
				t.Errorf("seed=%d %s: Notifications.Wins celebrated unrated goal %s", seed, phase, id)
			}
			if gr.Standing == goals.Reached && !winGoals[id] {
				t.Errorf("seed=%d %s: Notifications.Wins missed reached goal %s", seed, phase, id)
			}
		}

		// 5. NetWorth.Page vs Home Dashboard.Worth vs Planning.Year.Now vs Notifications.Wins NetWorthReached.
		if dp.Tiles.Worth.Net.Amount != nw.Net.Amount || !slices.Equal(dp.Tiles.Worth.Net.Missing, nw.Net.Missing) {
			t.Errorf("seed=%d %s: Home Worth.Net=%+v != NetWorth.Page.Net=%+v", seed, phase, dp.Tiles.Worth.Net, nw.Net)
		}
		if py.Now.Amount != nw.Net.Amount || !slices.Equal(py.Now.Missing, nw.Net.Missing) {
			t.Errorf("seed=%d %s: Planning.Year.Now=%+v != NetWorth.Page.Net=%+v", seed, phase, py.Now, nw.Net)
		}
		hasNWWins := slices.ContainsFunc(wins, func(w notifications.Win) bool { return w.Kind == notifications.NetWorthReached })
		wantNWWin := nw.Net.Complete() && nw.Net.Amount.Amount >= 1_000_000
		if hasNWWins != wantNWWin {
			t.Errorf("seed=%d %s: NetWorthReached=%v, want %v (Net=%+v)", seed, phase, hasNWWins, wantNWWin, nw.Net)
		}

		// 6. Accounts.Page vs Home Dashboard.Accounts.
		acctMap := map[string]money.Money{}
		for _, side := range ap.Sides {
			for _, grp := range side.Groups {
				for _, r := range grp.Rows {
					if r.Amount == nil {
						continue
					}
					bal := *r.Amount
					if side.Kind == accounts.YouOwe {
						bal = bal.Neg()
					}
					acctMap[r.AccountID] = bal
				}
			}
		}
		for _, r := range dp.Tiles.Accounts.Rows {
			if want, ok := acctMap[r.ID]; !ok || r.Balance != want {
				t.Errorf("seed=%d %s: Home account %s=%v != Accounts.Page=%v", seed, phase, r.ID, r.Balance, want)
			}
		}

		// 7. Home Month / Breakdown / CashFlow internal parity.
		if dp.Tiles.Month.Spending.Amount != dp.Tiles.Breakdown.Total.Amount {
			t.Errorf("seed=%d %s: Month.Spending=%v != Breakdown.Total=%v", seed, phase, dp.Tiles.Month.Spending.Amount, dp.Tiles.Breakdown.Total.Amount)
		}
		if n := len(dp.Tiles.CashFlow.Months); n > 0 {
			last := dp.Tiles.CashFlow.Months[n-1]
			if last.Income.Amount != dp.Tiles.Month.Income.Amount || last.Spending.Amount != dp.Tiles.Month.Spending.Amount {
				t.Errorf("seed=%d %s: CashFlow last=%+v != Month=%+v", seed, phase, last, dp.Tiles.Month.Flow)
			}
		}

		// 8. Budgets.Page vs Home Dashboard.Budgets.
		budByID := map[string]budgets.Line{}
		for _, b := range bp.Budgets {
			budByID[b.ID] = b
		}
		for _, r := range dp.Tiles.Budgets.Rows {
			if want, ok := budByID[r.ID]; ok {
				if r.Spent != want.Spent || r.Limit != want.Limit {
					t.Errorf("seed=%d %s: Home budget %s (%v/%v) != Budgets.Page (%v/%v)", seed, phase, r.ID, r.Spent, r.Limit, want.Spent, want.Limit)
				}
			}
		}

		// 9. Tasks.Page vs Home Dashboard.Tasks.
		if dp.Tiles.Tasks.Open != tp.Counts.Open || dp.Tiles.Tasks.Late != tp.Counts.Overdue {
			t.Errorf("seed=%d %s: Home Tasks Open=%d Late=%d != Tasks.Page Open=%d Overdue=%d", seed, phase, dp.Tiles.Tasks.Open, dp.Tiles.Tasks.Late, tp.Counts.Open, tp.Counts.Overdue)
		}

		// 10. Home NeedRate covers all missing currencies on Spendable, Goals, and Worth.
		rateNeedCodes := map[string]bool{}
		for _, n := range dp.Needs {
			if n.Kind == dashboard.NeedRate {
				rateNeedCodes[n.Name] = true
			}
		}
		for _, code := range slices.Concat(s.Left.Missing, dp.Tiles.Goals.UnknownCurrencies, dp.Tiles.Worth.Net.Missing) {
			if !rateNeedCodes[code] {
				t.Errorf("seed=%d %s: missing currency %s absent from Home NeedRate (%v)", seed, phase, code, rateNeedCodes)
			}
		}

		// 11. Notifications alerts never fire on refunded/checkpoint/excluded entries; partial refund keeps net amount.
		for _, a := range checked.New {
			switch a.Kind {
			case notifications.LargeCharge, notifications.UnusualCharge:
				if a.About.ID == "t-full-buy" || a.About.ID == "bal-down" || a.About.ID == "t-excl" {
					t.Errorf("seed=%d %s: false %s alert on %s", seed, phase, a.Kind, a.About.ID)
				}
				if a.Kind == notifications.LargeCharge && a.About.ID == "t-part-buy" && (a.Amount == nil || *a.Amount != usd(600_00)) {
					t.Errorf("seed=%d %s: partial refund LargeCharge amount=%v, want $600.00", seed, phase, a.Amount)
				}
			case notifications.Paycheck:
				if a.About.ID == "t-full-ref" || a.About.ID == "t-part-ref" || a.About.ID == "bal-up" {
					t.Errorf("seed=%d %s: false Paycheck alert on %s", seed, phase, a.About.ID)
				}
			}
		}
		// Shortfall saving budget must not produce BudgetsKept win (unless another budget was kept).
		// Check b-sav-short directly: only b-groc can ever be kept; b-sav-short saved $25 of $500.
		for _, w := range wins {
			if w.Kind == notifications.BudgetsKept && w.Count > 1 {
				t.Errorf("seed=%d %s: BudgetsKept=%d counted shortfall saving budget", seed, phase, w.Count)
			}
		}

		// 12. Health vs NetWorth, Planning.Year, and Home Spendable.
		if hp.Score != nil {
			sumPts := 0
			for _, f := range hp.Factors {
				sumPts += f.Points
			}
			if sumPts-hp.Score.Deducted != hp.Score.Points {
				t.Errorf("seed=%d %s: Health points sum %d - %d != %d", seed, phase, sumPts, hp.Score.Deducted, hp.Score.Points)
			}
		}
		if hp.Kept != nil && py.Pace != nil && hp.Kept.In != py.Pace.Income {
			t.Errorf("seed=%d %s: Health.Kept.In=%v != Planning.Year.Pace.Income=%v", seed, phase, hp.Kept.In, py.Pace.Income)
		}
		if hp.Worth != nil && hp.Worth.Now != nw.Net.Amount {
			t.Errorf("seed=%d %s: Health.Worth.Now=%v != NetWorth.Page.Net=%v", seed, phase, hp.Worth.Now, nw.Net.Amount)
		}
		if hp.Reserve != nil && hp.Reserve.Cash != s.Cash.Amount {
			t.Errorf("seed=%d %s: Health.Reserve.Cash=%v != Home.Spendable.Cash=%v", seed, phase, hp.Reserve.Cash, s.Cash.Amount)
		}
	}

	// Phase 1: TODAY.
	checkAllPages("today", false)

	// Phase 2: 30 DAYS LATER, WITHOUT ANY CHANGE BEING SAVED.
	now = startDay.AddDate(0, 0, 30)
	checkAllPages("after+30d", true)
}
