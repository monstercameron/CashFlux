// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// agree asks every page about the next payment day of each debt, and returns on how many it is done and
// on how many it is still to be paid. All of them have to say the same.
func agree(t *testing.T, app *appstate.App, host *Host, why string) (done, open int) {
	t.Helper()
	ctx, now := t.Context(), dateutil.CalendarDayUTC(app.ClockNow())
	page := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %s: %v", why, what, err)
		}
	}
	coming, err := host.Recurring.Page(ctx, recurring.View{From: now, To: now.AddDate(0, 0, 40)})
	page("bills", err)
	cash, err := host.Planning.Cash(ctx, 60)
	page("planning", err)
	home, err := host.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBills: {}}})
	page("home", err)
	cards, err := host.Credit.Page(ctx, credit.View{})
	page("cards", err)
	plan, err := host.Debt.Page(ctx, debt.View{})
	page("debt", err)
	sameFreeMoney(t, host, home.Spendable, why)
	for _, account := range app.Accounts() {
		if account.Archived || account.Class != domain.ClassLiability || account.DueDayOfMonth <= 0 || !account.MinPayment.IsPositive() {
			continue
		}
		due := bills.NextDue(account.DueDayOfMonth, now)
		at, bill := slices.IndexFunc(coming.Agenda.Dues, func(d recurring.Due) bool {
			return d.DebtID == account.ID && d.Day.Equal(due)
		}), recurring.Due{}
		if at < 0 {
			t.Errorf("%s: %s is not among the bills of %s", why, account.Name, due.Format(time.DateOnly))
			continue
		}
		bill = coming.Agenda.Dues[at]
		says := map[string]bool{"Bills": bill.State != recurring.Settled && bill.State != recurring.Nothing}
		if !bill.OutsideCash {
			at = -1
			for i, move := range cash.Moves {
				if (move.ItemID == account.ID || bill.ItemID != "" && move.ItemID == bill.ItemID) && move.Day.Equal(due) {
					at = i
				}
			}
			says["Planning"] = at >= 0
			if at >= 0 && cash.Moves[at].Amount != bill.Amount {
				t.Errorf("%s: %s: Planning takes off %v and Bills %v", why, account.Name, cash.Moves[at].Amount, bill.Amount)
			}
			if list := home.Tiles.Bills; list != nil && !due.After(list.Until) && list.Total == len(list.Rows) {
				at := slices.IndexFunc(list.Rows, func(row dashboard.Bill) bool { return row.AccountID == account.ID && row.Due.Equal(due) })
				if says["Home"] = at >= 0; at >= 0 && list.Rows[at].Amount.Amount != -bill.Amount.Amount {
					t.Errorf("%s: %s: Home takes off %v and Bills %v", why, account.Name, list.Rows[at].Amount, bill.Amount)
				}
			}
		}
		if at := slices.IndexFunc(cards.Cards, func(c credit.Card) bool { return c.AccountID == account.ID }); at >= 0 {
			card := cards.Cards[at]
			if !card.Due.IsZero() && !card.DuePaid && card.Due.Before(due) {
				// Credit keeps an older open due date (matching Debt Plan and Bills; see docs/adr/kernel-api/credit.txt).
				if want, ok := olderOpen(t, host, why, account, card.Due); !ok {
					t.Errorf("%s: %s starts with %s, which is not open on Bills", why, account.Name, card.Due.Format(time.DateOnly))
				} else if card.DueLeast.Amount != want {
					t.Errorf("%s: %s: Cards asks for %v on %s and Bills for %d", why, account.Name, card.DueLeast, card.Due.Format(time.DateOnly), want)
				}
				says["Cards"] = says["Bills"]
			} else if says["Cards"] = !card.Due.IsZero() && !card.DuePaid; says["Cards"] && card.DueLeast.Amount != -bill.Amount.Amount {
				t.Errorf("%s: %s: Cards asks for %v and Bills for %v", why, account.Name, card.DueLeast, bill.Amount)
			}
		}
		if at := slices.IndexFunc(plan.Planned.Rows, func(r debt.Row) bool { return r.AccountID == account.ID }); at >= 0 && plan.Planned.Rows[at].Next.Amount.IsPositive() {
			next := plan.Planned.Rows[at].Next
			// What the plan pays beyond the minimums is no bill, so it may come on a day that is done.
			beyond := !says["Bills"] && next.Amount.Amount <= leftOver(app.Accounts(), plan, account.ID)
			says["Debt"] = next.Day.Equal(due) && !beyond || startsWith(t, host, why, account, next.Day, due, says["Bills"])
		}
		if account.IsInstallment() {
			one, err := host.Loans.Page(ctx, loans.View{AccountID: account.ID})
			page("loans", err)
			says["Loans"] = one.Loan != nil && one.Loan.Next != nil && (one.Loan.Next.Day.Equal(due) || startsWith(t, host, why, account, one.Loan.Next.Day, due, says["Bills"]))
			if one.Loan != nil && one.Loan.State != loans.Ends && one.Loan.State != loans.PaidOff {
				delete(says, "Loans")
			}
		}
		for name, still := range says {
			if still != says["Bills"] {
				t.Errorf("%s: %s, due on %s, is still to be paid: %v (%s differs)", why, account.Name, due.Format(time.DateOnly), says, name)
				break
			}
		}
		if says["Bills"] {
			open++
		} else {
			done++
		}
	}
	return done, open
}

// olderOpen returns the total amount left on open Bills for account on first, and whether any exist.
func olderOpen(t *testing.T, host *Host, why string, account domain.Account, first time.Time) (int64, bool) {
	t.Helper()
	page, err := host.Recurring.Page(t.Context(), recurring.View{From: first, To: first})
	if err != nil {
		t.Fatalf("%s: bills: %v", why, err)
	}
	var total int64
	found := false
	for _, d := range page.Agenda.Dues {
		if d.DebtID == account.ID && d.Day.Equal(first) && d.State != recurring.Settled && d.State != recurring.Nothing && d.State != recurring.Skipped {
			total += -d.Amount.Amount
			found = true
		}
	}
	return total, found
}

// startsWith reports whether a page about debts names an older due date than the one that is looked at, as it has to while
// one is open. Then Bills has to list that one as open too, and what it says of the later one is what holds.
func startsWith(t *testing.T, host *Host, why string, account domain.Account, first, due time.Time, open bool) bool {
	t.Helper()
	if !first.Before(due) {
		return false
	}
	page, err := host.Recurring.Page(t.Context(), recurring.View{From: first, To: first})
	if err != nil {
		t.Fatalf("%s: bills: %v", why, err)
	}
	if !slices.ContainsFunc(page.Agenda.Dues, func(d recurring.Due) bool {
		return d.Day.Equal(first) && d.State != recurring.Settled && d.State != recurring.Nothing && d.State != recurring.Skipped
	}) {
		t.Errorf("%s: %s starts with %s, which is not open on Bills", why, account.Name, first.Format(time.DateOnly))
	}
	return open
}

// agreeOnMissed asks every page that lists bills about the last payment day of each debt, when nobody has
// dealt with it (#765), and returns how many are late and how many are waited for. All of them have to say
// the same.
func agreeOnMissed(t *testing.T, app *appstate.App, host *Host, why string) (late, waiting int) {
	t.Helper()
	ctx, now := t.Context(), dateutil.CalendarDayUTC(app.ClockNow())
	coming, err := host.Recurring.Page(ctx, recurring.View{From: now.AddDate(0, 0, -40), To: now})
	if err != nil {
		t.Fatalf("%s: bills: %v", why, err)
	}
	cash, err := host.Planning.Cash(ctx, 30)
	if err != nil {
		t.Fatalf("%s: planning: %v", why, err)
	}
	home, err := host.Dashboard.Page(ctx, dashboard.View{})
	if err != nil {
		t.Fatalf("%s: home: %v", why, err)
	}
	for _, account := range app.Accounts() {
		if account.Class != domain.ClassLiability || account.DueDayOfMonth <= 0 {
			continue
		}
		behind := func(d recurring.Due) bool {
			return d.DebtID == account.ID && d.ItemID == "" && d.Day.Before(now) && (d.State == recurring.Overdue || d.State == recurring.Waiting)
		}
		says, state := map[string][]int64{"the calendar": nil, "Planning": nil, "Bills": nil, "Home": nil}, recurring.DueState("")
		for _, d := range coming.Agenda.Dues {
			if behind(d) {
				says["the calendar"], state = append(says["the calendar"], d.Amount.Amount), d.State
			}
		}
		for _, stretch := range coming.Ahead {
			for _, d := range stretch.Dues {
				if behind(d) {
					says["Bills"] = append(says["Bills"], d.Amount.Amount)
				}
			}
		}
		for _, move := range cash.Moves {
			if move.ItemID == account.ID && move.Day.Before(now) {
				says["Planning"] = append(says["Planning"], move.Amount.Amount)
				if move.Overdue != (state == recurring.Overdue) {
					t.Errorf("%s: %s is %s for Bills, and late for Planning: %v", why, account.Name, state, move.Overdue)
				}
			}
		}
		dueToday := bills.NextDue(account.DueDayOfMonth, now).Equal(now)
		for _, move := range home.Cash.Moves {
			if move.RecordID == account.ID && move.Day.Equal(now) && !dueToday {
				says["Home"] = append(says["Home"], move.Amount.Amount)
				if move.Late != (state == recurring.Overdue) {
					t.Errorf("%s: %s is %s for Bills, and late for Home: %v", why, account.Name, state, move.Late)
				}
			}
		}
		for name, amounts := range says {
			if len(amounts) > 1 || !slices.Equal(amounts, says["Bills"]) {
				t.Errorf("%s: %s, of the last payment day are open: %v (%s differs)", why, account.Name, says, name)
			}
		}
		switch state {
		case recurring.Overdue:
			late++
		case recurring.Waiting:
			waiting++
		}
	}
	return late, waiting
}

// leftOver is the most that the other debts leave of their minimums in a month, because less than that is
// owed on them. The plan gives it to one of the others.
func leftOver(accounts []domain.Account, plan debt.Page, id string) int64 {
	sum := int64(0)
	for _, row := range plan.Planned.Rows {
		at := slices.IndexFunc(accounts, func(a domain.Account) bool { return a.ID == row.AccountID })
		if row.AccountID != id && row.Owed != nil {
			sum += max(0, accounts[at].MinPayment.Amount-row.Owed.Amount)
		}
	}
	return sum
}

// sameFreeMoney compares what Home says is left with what Allocate shares out and what Goals offers. Goals
// counts what the goals still ask for this month as free, because that is what it is for.
func sameFreeMoney(t *testing.T, host *Host, home dashboard.Spendable, why string) {
	t.Helper()
	plan, err := host.Allocation.Plan(t.Context(), allocation.Ask{})
	if err != nil {
		t.Fatalf("%s: allocate: %v", why, err)
	}
	proposal, err := host.Goals.Proposal(t.Context(), goals.ProposalAsk{})
	if err != nil {
		t.Fatalf("%s: goals: %v", why, err)
	}
	left := home.Left.Amount.Amount
	if plan.Spendable.Amount != max(left, 0) {
		t.Errorf("%s: Home says %v are left, and Allocate %v", why, home.Left.Amount, plan.Spendable)
	}
	if proposal.Free.Amount.Amount != max(left+home.Goals.Amount.Amount, 0) {
		t.Errorf("%s: Home says %v are left and takes off %v for goals, and Goals says %v are free", why, home.Left.Amount, home.Goals.Amount, proposal.Free.Amount)
	}
}

// The sum of Home for the example on 18 March 2026, by hand: 43,748.07 of cash, less 50.00 that are late,
// 7,500.00 set aside and 3,646.44 that goals ask for: 760.00 for the baby, 700.00 for the emergency fund,
// 1,901.84 for the house, 181.72 for the student loan (at 5.5% APR) and 102.88 for the car loan (at 7.4% APR).
// 320.00 and 620.00 were paid on those two loans in March, and their goals do not ask for that again (#734).
// The minimum of 220.00 for the card is not in it: 1,050.00 were paid on 2 March, and what is paid after
// 27 February counts for the day on 22 March.
func TestTheFreeMoneyOfTheExample(t *testing.T) {
	e := theExample(t)
	home, err := dashboard.New(e.Kernel).Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	if home.Spendable.Left.Amount != money.New(32_551_63, "USD") || !home.Spendable.Bills.Amount.IsZero() {
		t.Errorf("Home: %+v", home.Spendable)
	}
	host := &Host{Kernel: e.Kernel, Allocation: allocation.New(e.Kernel), Goals: goals.New(e.Kernel)}
	sameFreeMoney(t, host, home.Spendable, "the example")
	page, err := host.Goals.Page(t.Context(), goals.View{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := host.Allocation.Plan(t.Context(), allocation.Ask{})
	if err != nil {
		t.Fatal(err)
	}
	if left := home.Spendable.Left.Amount; page.Opening.Spendable != left || plan.Spendable != left {
		t.Errorf("Home says %v can be spent, Goals %v and Allocate %v", left, page.Opening.Spendable, plan.Spendable)
	}
	t.Logf("Home %v, Goals %v, Allocate %v; for goals %v", home.Spendable.Left.Amount, page.Opening.Spendable, plan.Spendable, home.Spendable.Goals.Amount)
}

// Every page says the same about the payment days of the sample's debts, on whichever day of the month
// they are due.
func TestThePaymentDaysOfTheSample(t *testing.T) {
	t.Parallel()
	app, host := emptyHost(t)
	if _, err := host.Setup.LoadSample(t.Context()); err != nil {
		t.Fatal(err)
	}
	done, open := agree(t, app, host, "the sample")
	for day := 1; day <= 31; day += 3 {
		for _, account := range app.Accounts() {
			if account.Class == domain.ClassLiability && account.DueDayOfMonth > 0 {
				account.DueDayOfMonth = day
				if err := app.PutAccount(account); err != nil {
					t.Fatal(err)
				}
			}
		}
		d, o := agree(t, app, host, fmt.Sprint("due on the ", day))
		agreeOnMissed(t, app, host, fmt.Sprint("due on the ", day))
		done, open = done+d, open+o
	}
	if done == 0 || open == 0 {
		t.Errorf("%d are done and %d open: one side was never looked at", done, open)
	}
}

// A payment takes the bill off every page. The bill is back when the payment is undone or deleted, and a
// part of it leaves the rest.
func TestTheBillComesBackWithoutItsPayment(t *testing.T) {
	app, host := emptyHost(t)
	now := dateutil.CalendarDayUTC(app.ClockNow())
	for _, account := range []domain.Account{
		{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(5000_00, "USD")},
		{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, OpeningBalance: money.New(-900_00, "USD"),
			MinPayment: money.New(220_00, "USD"), DueDayOfMonth: now.Day()},
	} {
		account.Currency, account.OwnerID, account.Scope = "USD", domain.GroupOwnerID, domain.ScopeShared
		if err := app.PutAccount(account); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(why string, open int, rest int64) {
		t.Helper()
		if _, got := agree(t, app, host, why); got != open {
			t.Errorf("%s: %d open", why, got)
		}
		page, err := host.Dashboard.Page(t.Context(), dashboard.View{})
		if err != nil || page.Spendable.Bills.Amount != money.New(rest, "USD") {
			t.Errorf("%s: %v are still to be paid, want %d, %v", why, page.Spendable.Bills.Amount, rest, err)
		}
	}
	expect("nothing was paid", 1, 220_00)
	pay := func(amount int64) (string, kernel.Receipt) {
		t.Helper()
		id := fmt.Sprint("t", amount)
		receipt, err := host.Kernel.Do(t.Context(), kernel.Command{Name: "test.pay", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return errors.Join(
				kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: id, AccountID: "card", TransferAccountID: "checking", TransferGroupID: id, Date: now, Desc: "Payment", Amount: money.New(amount, "USD")}),
				kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: id + " out", AccountID: "checking", TransferAccountID: "card", TransferGroupID: id, Date: now, Desc: "Payment", Amount: money.New(-amount, "USD")}))
		}})
		if err != nil {
			t.Fatal(err)
		}
		return id, receipt
	}
	_, part := pay(100_00)
	expect("a part was paid", 1, 120_00)
	id, whole := pay(120_00)
	expect("both parts are there", 0, 0)
	if _, err := host.Kernel.Undo(t.Context(), whole); err != nil {
		t.Fatal(err)
	}
	expect("the second part was undone", 1, 120_00)
	if _, err := host.Kernel.Undo(t.Context(), part); err != nil {
		t.Fatal(err)
	}
	if id, _ = pay(500_00); id == "" {
		t.Fatal("no payment")
	}
	expect("more than the minimum", 0, 0)
	if err := app.DeleteTransactionWithTransferPair(id); err != nil {
		t.Fatal(err)
	}
	expect("the payment was deleted", 1, 220_00)
}

// The same holds for households made at random: payments in full, in parts, too small, on every side of
// the statement, a purchase or a refund for the same amount, bills marked as paid or skipped, items that
// stand for a debt and post themselves or not, and debts that are alike.
func TestThePaymentDaysOfRandomHouseholds(t *testing.T) {
	t.Parallel()
	done, open, late, waiting := 0, 0, 0, 0
	for seed := range uint64(60) {
		app, host := emptyHost(t)
		randomDebts(t, app, host, rand.New(rand.NewPCG(seed, 7)))
		d, o := agree(t, app, host, fmt.Sprint("household ", seed))
		l, w := agreeOnMissed(t, app, host, fmt.Sprint("household ", seed))
		done, open, late, waiting = done+d, open+o, late+l, waiting+w
	}
	if done < 20 || open < 20 {
		t.Errorf("%d are done and %d open: too few of one side", done, open)
	}
	if late < 5 || waiting < 5 {
		t.Errorf("%d are late and %d waited for: too few of one side", late, waiting)
	}
	t.Logf("%d are done and %d open; of the day before, %d are late and %d waited for", done, open, late, waiting)
}

// And for households whose bills say which loan they pay: with more than it asks for, and a name that says
// nothing. Without the link such a bill would be listed next to the payment of its loan.
func TestThePaymentDaysOfRandomLinkedBills(t *testing.T) {
	t.Parallel()
	linked, done, open := 0, 0, 0
	for seed := range uint64(60) {
		app, host := emptyHost(t)
		randomDebts(t, app, host, rand.New(rand.NewPCG(seed, 7)))
		for i, item := range app.Recurring() {
			id, _ := strings.CutPrefix(item.Label, "Payment ")
			if !strings.HasPrefix(id, "loan") {
				continue
			}
			linked++
			item.Label, item.PaysAccountID, item.Amount.Amount = "Bank", id, item.Amount.Amount-int64(i)*25_00
			if err := app.PutRecurring(item); err != nil {
				t.Fatal(err)
			}
		}
		why := fmt.Sprint("linked household ", seed)
		d, o := agree(t, app, host, why)
		agreeOnMissed(t, app, host, why)
		done, open = done+d, open+o
	}
	if linked < 20 || done < 20 || open < 20 {
		t.Errorf("%d bills with a link, %d payments done and %d open: too few", linked, done, open)
	}
}

func randomDebts(t *testing.T, app *appstate.App, host *Host, r *rand.Rand) {
	t.Helper()
	now := dateutil.CalendarDayUTC(app.ClockNow())
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	own := func(id string, class domain.AccountClass, kind domain.AccountType, opening int64) domain.Account {
		return domain.Account{ID: id, Name: id, Currency: "USD", Class: class, Type: kind, OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, OpeningBalance: money.New(opening, "USD")}
	}
	must(app.PutAccount(own("checking", domain.ClassAsset, domain.TypeChecking, 9000_00)))
	alike := 1 + r.IntN(28)
	for i := range 3 {
		id, kind := fmt.Sprint("card ", i), domain.TypeCreditCard
		if r.IntN(2) == 0 {
			id, kind = fmt.Sprint("loan ", i), domain.TypeLoan
		}
		least, apr := int64(100_00), float64(r.IntN(25))
		account := own(id, domain.ClassLiability, kind, -[]int64{0, 80_00, 2500_00, 9000_00}[r.IntN(4)])
		account.InterestRateAPR, account.MinPayment = &apr, money.New(least, "USD")
		if account.DueDayOfMonth = alike; r.IntN(2) == 0 {
			account.DueDayOfMonth = 1 + r.IntN(31)
		}
		if r.IntN(3) == 0 {
			account.StatementDay = 1 + r.IntN(28)
		}
		must(app.PutAccount(account))
		due := bills.NextDue(account.DueDayOfMonth, now)
		if r.IntN(2) == 0 {
			// An item that names no account is paid from the household's cash.
			from := []string{"checking", "checking", ""}[r.IntN(3)]
			must(app.PutRecurring(domain.Recurring{ID: fmt.Sprint("pay ", 2-i), Label: "Payment " + id, AccountID: from,
				Amount: money.New(-least, "USD"), Cadence: domain.CadenceMonthly, NextDue: due, Autopost: r.IntN(3) == 0, Autopay: r.IntN(4) == 0}))
		}
		if r.IntN(2) == 0 {
			// The debt was paid before, so a payment that does not come is missing.
			_, _, err := app.CreateTransferPair(appstate.TransferParams{FromAccountID: "checking", ToAccountID: id, AmountMinor: least, Date: now.AddDate(0, 0, -75), Desc: "Payment"})
			must(err)
		}
		for range r.IntN(4) {
			amount, on := []int64{least, least, least / 2, 20_00, 400_00}[r.IntN(5)], now.AddDate(0, 0, -r.IntN(50))
			switch r.IntN(4) {
			case 0:
				must(app.PutTransaction(domain.Transaction{ID: fmt.Sprint(id, on, amount, "x"), AccountID: id, Date: on, Desc: "Shop", Amount: money.New(-amount, "USD")}))
			case 1:
				must(app.PutTransaction(domain.Transaction{ID: fmt.Sprint(id, on, amount, "r"), AccountID: id, Date: on, Desc: "Refund", Amount: money.New(amount, "USD")}))
			default:
				_, _, err := app.CreateTransferPair(appstate.TransferParams{FromAccountID: "checking", ToAccountID: id, AmountMinor: amount, Date: on, Desc: "Payment"})
				must(err)
			}
		}
		if r.IntN(5) == 0 {
			_, err := host.Recurring.MarkPaid(t.Context(), id, due)
			must(err)
		}
	}
}
