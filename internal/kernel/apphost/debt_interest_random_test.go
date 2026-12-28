// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/store"
)

// randomDebt is a card or a loan in a household that gets $5,000.00 a month and spends $2,000.00 of them in a shop.
type randomDebt struct {
	kind domain.AccountType
	owed int64
	apr  float64
	// least is the smallest payment of a month, and listed says that a bill of the budget is there for it.
	least  int64
	listed bool
	// interest is the words with which it is entered on the 3rd, "app" when the app books it, or empty when nobody does.
	interest string
	// monthly is what a goal gets, and byDay that it has a day instead. pays is what is paid without a goal.
	monthly, pays int64
	byDay         bool
	// fee is what the bank charges a card besides the interest every month, by the words of its entry.
	fee int64
	// due is the day of the bill and of the least payment. All is paid on the 5th.
	due int
}

func drawDebt(r *rand.Rand) randomDebt {
	d := randomDebt{kind: domain.TypeCreditCard, owed: 4_500_00 + r.Int64N(5_000_00), apr: []float64{0, 9.9, 24}[r.IntN(3)],
		least: []int64{0, 60_00, 250_00}[r.IntN(3)] + r.Int64N(50_00)}
	d.due = []int{5, 5, 20}[r.IntN(3)]
	words := []string{"", "Interest", "INTEREST CHARGE ON PURCHASES", "FINANCE CHARGE", "Bank"}
	if r.IntN(2) == 0 {
		d.kind, words = domain.TypeLoan, append(words, "app")
	}
	if d.least < 50_00 {
		d.least = 0
	}
	d.listed = d.least > 0 && r.IntN(3) > 0
	if d.apr > 0 {
		d.interest = words[r.IntN(len(words))]
	}
	switch r.IntN(4) {
	case 0:
		d.byDay = true
	case 1:
		d.pays = d.least + []int64{0, 200_00}[r.IntN(2)]
	default:
		d.monthly = 400_00 + r.Int64N(600_00)
	}
	if d.kind == domain.TypeCreditCard && r.IntN(3) == 0 {
		d.fee = 35_00
	}
	return d
}

func (d randomDebt) goal() bool { return d.byDay || d.monthly > 0 }

func (d randomDebt) home(t *testing.T) *debtHome {
	account := domain.Account{ID: "debt", Name: "Debt", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: d.kind, Currency: "USD",
		OpeningBalance: dollars(-d.owed), InterestRateAPR: aprOf(d.apr), DueDayOfMonth: d.due, MinPayment: dollars(d.least)}
	set := store.Dataset{Accounts: []domain.Account{checkingOf(), account},
		Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}, {ID: "debt", Name: "Debt", Kind: domain.KindExpense}, {ID: "costs", Name: "Interest", Kind: domain.KindExpense}},
		Budgets:    []domain.Budget{{ID: "debt", Name: "Debt", CategoryIDs: []string{"debt", "costs"}, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(3_000_00)}}}
	if d.listed {
		bill := monthlyBill("bill", d.least, onDay(2026, 1, d.due))
		bill.PaysAccountID, bill.CategoryID = "debt", "debt"
		set.Recurring = []domain.Recurring{bill}
	}
	for m := time.January; m <= time.April; m++ {
		set.Transactions = append(set.Transactions,
			domain.Transaction{ID: "in" + m.String(), AccountID: "chk", CategoryID: "pay", Date: onDay(2026, m, 1), Amount: dollars(5_000_00), Payee: "Work"},
			domain.Transaction{ID: "out" + m.String(), AccountID: "chk", CategoryID: "shop", Date: onDay(2026, m, 2), Amount: dollars(-2_000_00), Payee: "Shop"})
	}
	c := newDebtHome(t, onDay(2026, 1, 2), set)
	if !d.goal() {
		return c
	}
	target := dollars(d.owed)
	draft := goals.Draft{ID: "g", Name: "Debt gone", Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "debt", OwnerID: goals.Shared}
	if d.byDay {
		draft.Day = onDay(2026, 12, 31)
	} else {
		amount := dollars(d.monthly)
		draft.Monthly = &amount
	}
	_, err := c.h.Goals.Add(t.Context(), draft)
	c.must(err)
	return c
}

// charge enters the interest of a month on the 3rd, unless the app books it or nobody does, and the fee.
func (d randomDebt) charge(c *debtHome) {
	if d.fee > 0 {
		c.must(c.app.PutTransaction(domain.Transaction{ID: "fee" + c.now.Month().String(), AccountID: "debt", CategoryID: "debt", Date: onDay(2026, c.now.Month(), 3), Payee: "Bank", Desc: "Late payment fee", Amount: dollars(-d.fee)}))
	}
	amount := (c.debt("debt").Owed.Amount*int64(d.apr*10) + 6000) / 12000
	if d.interest == "" || d.interest == "app" || amount == 0 {
		return
	}
	row := domain.Transaction{ID: "interest" + c.now.Month().String(), AccountID: "debt", CategoryID: "debt", Date: onDay(2026, c.now.Month(), 3), Payee: d.interest, Desc: d.interest, Amount: dollars(-amount)}
	if d.interest == "Bank" {
		row.CategoryID = "costs" // only its category says what it is
	}
	c.must(c.app.PutTransaction(row))
}

// pay pays what is asked for on the 5th, and gives a category to what the app books with it. It returns the payment.
func (d randomDebt) pay(c *debtHome) int64 {
	pays := d.pays
	if d.goal() {
		goal := c.goal()
		pays = goal.Needs.Amount + goal.Due.Amount
	}
	if pays > 0 {
		c.send("chk", "debt", dollars(pays), onDay(2026, c.now.Month(), 5))
	}
	for _, row := range c.rows() {
		if row.AccountID == "debt" && !row.IsTransfer() && row.CategoryID == "" {
			row.CategoryID = "debt"
			c.must(c.app.PutTransaction(row))
		}
	}
	return pays
}

// charged is the interest that is entered on the debt in a month, with the fee.
func (c *debtHome) charged(m time.Month) (sum int64) {
	for _, row := range c.rows() {
		if row.AccountID == "debt" && !row.IsTransfer() && row.Date.Month() == m {
			sum -= row.Amount.Amount
		}
	}
	return sum
}

func near(got, want int64) bool { return got >= want-4 && got <= want+4 } // each month is rounded

// Cards and loans, with a goal or without, with a bill or without, and with interest that somebody enters, that the bank
// names in its own words or that the app books, and cards with a late fee every month. By hand, what leaves the household for the debt is its bill, or the interest when
// that is more, and never both. Whoever pays what a goal asks for reads the same last month on Goals, Budgets, Planning and Debt.
func TestInterestLeavesTheMoneyOnceForEveryDebt(t *testing.T) {
	for seed := range uint64(150) {
		d := drawDebt(rand.New(rand.NewPCG(seed, 2028)))
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			c := d.home(t)
			var paid, charged int64
			for m := time.January; m <= time.March; m++ {
				d.charge(c.on(onDay(2026, m, 3)))
				paid += d.pay(c.on(onDay(2026, m, 5)))
				charged += c.charged(m)
			}
			paid, charged = paid/3, charged/3
			d.charge(c.on(onDay(2026, 4, 3)))
			c.on(onDay(2026, 4, 4))
			d.left(c, paid, charged)
			d.month(c, "before the payment", 0)
			if d.goal() {
				goal := c.goal()
				d.finish(c, goal.Needs.Amount+goal.Due.Amount)
			}
			april := d.pay(c.on(onDay(2026, 4, 5)))
			c.on(onDay(2026, 4, 6))
			d.month(c, "after the payment", april)
			if d.goal() {
				d.finish(c, april)
				d.finish(c.on(onDay(2026, 4, 25)), april) // the bill's day has passed too, and the interest may still not be entered
			}
			if t.Failed() {
				t.Logf("%+v, %d paid and %d charged in a usual month:\n%s", d, paid, charged, c.book("debt"))
			}
		})
	}
}

// left checks the figures of a usual month in which so much was paid and charged.
func (d randomDebt) left(c *debtHome, paid, charged int64) {
	book, err := kernel.Query(c.t.Context(), c.h.Kernel, func(r kernel.Reader) (saving.Book, error) { return saving.Read(r, c.now) })
	c.must(err)
	everyday, err := book.Everyday()
	c.must(err)
	costs, beside := min(paid, d.least), int64(0)
	if !d.goal() {
		costs = max(costs, charged)
	}
	if d.least == 0 || !d.goal() {
		beside = max(charged-d.least, 0) // no payment on the list covers it
	}
	if book.Left == nil || !near(book.Left.Amount, 3_000_00-costs) {
		c.t.Errorf("%v is left for goals, want %d", book.Left, 3_000_00-costs)
	}
	if everyday == nil || !near(everyday.Amount, 2_000_00+beside) {
		c.t.Errorf("the everyday spending is %v, want %d", everyday, 2_000_00+beside)
	}
}

// month checks what April still takes, when so much of it is paid.
func (d randomDebt) month(c *debtHome, when string, paid int64) {
	home := c.home().Spendable
	due := max(d.least-paid, 0)
	asks := due
	if d.monthly > 0 {
		asks = max(d.monthly-paid, due)
	} else if d.byDay {
		goal := c.goal()
		if asks = goal.Needs.Amount + due; paid > 0 && goal.Needs.Amount != 0 {
			c.t.Errorf("%s the goal asks for %v", when, goal.Needs)
		}
	}
	if home.Bills.Amount.Amount != due || home.Left.Amount.Amount != home.Cash.Amount.Amount-asks {
		c.t.Errorf("%s you can spend %v of %v with %v for bills, want %d for bills and %d in all", when, home.Left.Amount, home.Cash.Amount, home.Bills.Amount, due, asks)
	}
	page, err := c.h.Budgets.Page(c.t.Context(), budgets.View{})
	c.must(err)
	want := c.charged(time.April)
	if d.listed {
		goes := d.least
		if d.kind == domain.TypeLoan {
			goes = max(paid, d.least) // all that is paid on a loan is its payment
		}
		want = max(want, goes)
	}
	line := page.Budgets[0]
	if gone := line.Spent.Amount + line.PaidByTransfer.Amount + line.BillsDue.Amount.Amount; gone != want || line.Free.Amount != 3_000_00-want {
		c.t.Errorf("%s %d leaves the budget, want %d: %v spent, %v by transfer, %v to pay, %v free", when, gone, want, line.Spent, line.PaidByTransfer, line.BillsDue.Amount, line.Free)
	}
	if whole := page.Whole; whole == nil || whole.Spent.Amount.Amount+whole.PaidByTransfer.Amount+whole.Bills.Amount.Amount != want {
		c.t.Errorf("%s all budgets together: %+v, want %d", when, whole, want)
	}
}

// finish checks that every page names the same last month when so much is paid each month.
func (d randomDebt) finish(c *debtHome, monthly int64) {
	row, err := c.h.Goals.Goal(c.t.Context(), "g")
	c.must(err)
	first, last, asked := onDay(2026, 4, 1), onDay(2026, 4, 1), false
	months := c.goalMonths(min(dateutil.MonthsBetween(first, row.Finish)+2, 24)) // Planning looks two years ahead
	for i := range months.budgets {
		plans := months.planning[i]
		if i > 0 {
			plans -= months.planning[i-1]
		}
		if months.budgets[i] != plans {
			c.t.Errorf("%d months from now Budgets asks for %d and Planning for %d", i, months.budgets[i], plans)
		}
		if months.budgets[i] > 0 {
			last, asked = dateutil.AddMonths(first, i), true
		}
	}
	// The bill alone can pay the rest a month after the last amount of the goal, or all of it when it is more than the goal needs.
	if row.Finish.Before(last) || row.Finish.After(last) && asked && (d.least == 0 || row.Finish.After(dateutil.AddMonths(last, 1))) {
		c.t.Errorf("Goals ends in %s, and Budgets and Planning ask until %s", row.Finish.Format("Jan 2006"), last.Format("Jan 2006"))
	}
	if d.least == 0 || monthly < d.least {
		return // Debt plans with the least payment of a debt
	}
	page, err := c.h.Debt.Page(c.t.Context(), debt.View{Extra: fmt.Sprintf("%d.%02d", (monthly-d.least)/100, (monthly-d.least)%100)})
	c.must(err)
	if page.Plan == nil {
		c.t.Fatalf("Debt has no plan: %+v", page.Answer)
	}
	done := dateutil.MonthStart(page.Plan.Chosen.Done)
	if done != row.Finish {
		c.t.Errorf("on 4/%d Goals ends in %s, and Debt in %s with %d a month", c.now.Day(), row.Finish.Format("Jan 2006"), done.Format("Jan 2006"), monthly)
	}
}
