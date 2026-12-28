// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// yearDebt is a debt with a bill every month, and what a ledger by hand has of it. A euro is $1.25, and all amounts are whole
// numbers of $5.00 or 4 euros, so that no conversion rounds. Amounts are in cents of the main currency.
type yearDebt struct {
	id     string
	card   bool
	euros  bool
	due    int
	amount int64
	// open is what is missing of the bills of January to the January after, and moved are the bills of other debts that were
	// paid with this one, the oldest first.
	open  [13]int64
	moved []movedBill
	// cash is what left the household for the bills of this debt, by month, also by way of a card that paid them.
	cash [12]int64
}

// movedBill is what a card paid of a bill of another debt and did not get back yet.
type movedBill struct {
	of   *yearDebt
	open int64
}

// own is an amount in the currency of the debt.
func (d *yearDebt) own(amount int64) money.Money {
	if d.euros {
		return money.New(amount/5*4, "EUR")
	}
	return dollars(amount)
}

// settle takes an amount off the bills that can be paid in a month, the oldest first, and returns what it paid and what is left of
// it. The days of a month end five days after its bill is due: what comes later is for the next one.
func (d *yearDebt) settle(month, day int, amount int64) (pays, left int64) {
	last := month
	if day > d.due+5 {
		last++
	}
	for i := 0; i <= last; i++ {
		x := min(amount, d.open[i])
		d.open[i], amount, pays = d.open[i]-x, amount-x, pays+x
	}
	return pays, amount
}

// missing is what is open of the bills up to a month.
func (d *yearDebt) missing(until int) (sum int64) {
	for _, left := range d.open[:until+1] {
		sum += left
	}
	return sum
}

// yearOf is a household in 2026 with $5,000.00 on the 1st of each month and $2,000.00 spent in cash on the 2nd.
type yearOf struct {
	c      *debtHome
	r      *rand.Rand
	debts  []*yearDebt
	counts [12]int64 // what the budget of the bills has to count of each month
	bought [12]int64 // and that of the shop
	log    []string
}

func newYear(t *testing.T, seed uint64) *yearOf {
	y := &yearOf{r: rand.New(rand.NewPCG(seed, 412))}
	set := store.Dataset{Accounts: []domain.Account{checkingOf()}, Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}, {ID: "debt", Name: "Debt", Kind: domain.KindExpense}},
		Budgets: []domain.Budget{{ID: "b", Name: "Debt", CategoryID: "debt", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(2_000_00)},
			{ID: "s", Name: "Shop", CategoryID: "shop", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(3_000_00)}}}
	set.Settings.BaseCurrency, set.Settings.FXRates = "USD", map[string]money.Rate{"EUR": rateOfText(t, "1.25")}
	for i := range 2 + y.r.IntN(2) {
		d := &yearDebt{id: fmt.Sprint("debt", i), card: i < 2 || y.r.IntN(2) == 0, euros: y.r.IntN(3) == 0, due: 3 + y.r.IntN(12), amount: (20 + y.r.Int64N(60)) * 5_00}
		for m := range d.open {
			d.open[m] = d.amount
		}
		kind := domain.TypeLoan
		if d.card {
			kind = domain.TypeCreditCard
		}
		owed := d.own(60_000_00)
		set.Accounts = append(set.Accounts, domain.Account{ID: d.id, Name: d.id, OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: kind, Currency: owed.Currency,
			OpeningBalance: owed.Neg(), DueDayOfMonth: d.due, MinPayment: d.own(d.amount)})
		set.Recurring = append(set.Recurring, domain.Recurring{ID: "bill of " + d.id, Label: d.id, Amount: d.own(d.amount).Neg(), Cadence: domain.CadenceMonthly, NextDue: onDay(2026, 1, d.due),
			AccountID: "chk", PaysAccountID: d.id, CategoryID: "debt", CreatedAt: onDay(2026, 1, 1)})
		y.debts = append(y.debts, d)
	}
	for m := time.January; m <= time.December; m++ {
		set.Transactions = append(set.Transactions,
			domain.Transaction{ID: "in" + m.String(), AccountID: "chk", CategoryID: "pay", Date: onDay(2026, m, 1), Amount: dollars(5_000_00), Payee: "Work"},
			domain.Transaction{ID: "out" + m.String(), AccountID: "chk", CategoryID: "shop", Date: onDay(2026, m, 2), Amount: dollars(-2_000_00), Payee: "Shop"})
		y.bought[m-1] = 2_000_00
	}
	y.c = newDebtHome(t, onDay(2026, 1, 1), set)
	return y
}

// step is something that happens on a day of a month.
type step struct {
	day int
	do  func(month, day int)
}

// cash pays an amount from the bank account.
func (y *yearOf) cash(d *yearDebt, amount func(month int) int64) func(month, day int) {
	return func(month, day int) {
		sum := amount(month)
		if sum <= 0 {
			return
		}
		y.c.moves("chk", d.id, time.Month(month+1), day, dollars(sum))
		y.log = append(y.log, fmt.Sprintf("%d/%d %d from the bank to %s", month+1, day, sum, d.id))
		pays, left := d.settle(month, day, sum)
		d.cash[month] += pays
		for i := range d.moved {
			bill := &d.moved[i]
			x := min(left, bill.open)
			bill.open, left, pays = bill.open-x, left-x, pays+x
			bill.of.cash[month] += x
		}
		y.counts[month] += pays
	}
}

// moves pays what is open on a debt with a card. It counts once that card is paid beyond its own bills.
func (y *yearOf) moves(from, to *yearDebt) func(month, day int) {
	return func(month, day int) {
		sum := to.missing(month)
		if sum <= 0 {
			return
		}
		y.c.moves(from.id, to.id, time.Month(month+1), day, from.own(sum))
		y.log = append(y.log, fmt.Sprintf("%d/%d %d from %s to %s", month+1, day, sum, from.id, to.id))
		to.settle(month, day, sum)
		from.moved = append(from.moved, movedBill{to, sum})
	}
}

// month draws what happens in a month: each debt is paid on its day, in parts, not at all, late with all that is open, one bill
// ahead, or with another card, and a card is also paid what was bought with it or what it lent.
func (y *yearOf) month(month int, purchases bool) {
	var steps []step
	for _, d := range y.debts {
		all := func(m int) int64 { return d.missing(m) }
		switch y.r.IntN(8) {
		case 0, 1:
			steps = append(steps, step{d.due, y.cash(d, all)})
		case 2:
			steps = append(steps, step{d.due - 1, y.cash(d, func(m int) int64 { return d.missing(m) / 15_00 * 5_00 })}, step{d.due + 4, y.cash(d, all)})
		case 3:
			steps = append(steps, step{d.due, y.cash(d, func(m int) int64 { return d.missing(m) / 10_00 * 5_00 })}) // the rest stays open
		case 4: // nothing, so the next payment is for two
		case 5:
			steps = append(steps, step{25, y.cash(d, func(m int) int64 { return d.missing(m + 1) })})
		case 6:
			steps = append(steps, step{16 + y.r.IntN(5), y.cash(d, all)})
		case 7:
			if from := y.debts[y.r.IntN(2)]; from != d {
				steps = append(steps, step{d.due, y.moves(from, d)})
			}
		}
		if d.card && y.r.IntN(3) == 0 { // it gets back what it lent
			steps = append(steps, step{20, y.cash(d, func(m int) int64 {
				sum := d.missing(m)
				for _, bill := range d.moved {
					sum += bill.open
				}
				return sum
			})})
		}
		if purchases && d.card && y.r.IntN(2) == 0 {
			amount := (1 + y.r.Int64N(30)) * 5_00
			steps = append(steps, step{2, func(m, day int) {
				y.c.on(onDay(2026, time.Month(m+1), day))
				y.c.must(y.c.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("bought", d.id, m), AccountID: d.id, CategoryID: "shop", Payee: "Shop", Desc: "Shop", Date: onDay(2026, time.Month(m+1), day), Amount: d.own(amount).Neg()}))
				y.bought[m] += amount
			}}, step{21, y.cash(d, func(m int) int64 { return d.missing(m) + amount })})
		}
	}
	slices.SortStableFunc(steps, func(a, b step) int { return a.day - b.day })
	for _, s := range steps {
		s.do(month, s.day)
	}
}

// A year in which bills of cards and loans are paid on their day, in parts, two at once, one ahead, or with another card, in two
// currencies. A ledger by hand says what each month has to count. Over the year the budgets count each bill and each purchase
// once: what is paid, what is still open, and what a card lent and did not get back yet are all the bills there were.
func TestAYearOfBudgetsCountsEveryBillAndPurchaseOnce(t *testing.T) {
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			y := newYear(t, seed)
			for month := range 12 {
				y.month(month, true)
			}
			y.check(onDay(2026, 12, 28))
			if t.Failed() {
				for _, line := range y.log {
					t.Log(line)
				}
			}
		})
	}
}

// check compares what the budgets count with the ledger.
func (y *yearOf) check(now time.Time) {
	c := y.c.on(now)
	c.t.Helper()
	bills, shop := c.periods("b", onDay(2026, 1, 1)), c.periods("s", onDay(2026, 1, 1))
	var counted, all, still goneDue
	var spent int64
	for m, got := range bills {
		want := goneDue{gone: y.counts[m]}
		if m == int(now.Month())-1 {
			for _, d := range y.debts {
				want.due += d.open[m]
			}
		}
		if got != want {
			c.t.Errorf("%s counts %v for bills, want %v", time.Month(m+1), got, want)
		}
		if shop[m].gone != y.bought[m] || shop[m].due != 0 {
			c.t.Errorf("%s counts %v in the shop, want %d", time.Month(m+1), shop[m], y.bought[m])
		}
		counted.gone, spent = counted.gone+got.gone, spent+shop[m].gone
	}
	last := int(now.Month()) - 1
	for _, d := range y.debts {
		all.gone += d.amount * int64(last+1)
		all.gone += d.amount - d.open[last+1] // what is paid ahead
		still.due += d.missing(last)
		for _, bill := range d.moved {
			still.gone += bill.open
		}
	}
	if counted.gone+still.gone+still.due != all.gone {
		c.t.Errorf("the year counts %d, %d are still to pay and %d are owed to cards that paid a bill, want %d in all", counted.gone, still.due, still.gone, all.gone)
	}
	want := goneDue{counted.gone + spent, still.due}
	if _, got := c.page(onDay(2026, 1, 1), now.AddDate(0, 1, -now.Day())); got != want {
		c.t.Errorf("the year in one view counts %v, want %v", got, want)
	}
}

// The same years without purchases. On the 1st of each month from April on, what is left for goals is what the cash has more
// after a usual month, of the three before it. When more than three bills of a debt were paid in them, late ones or one ahead,
// three count, because a usual month has one. Planning, Health and Net worth say what the months really took, with all of them.
func TestWhatIsLeftForGoalsIsWhatTheCashDoesInAYear(t *testing.T) {
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			y := newYear(t, seed)
			for month := range 12 {
				if month >= 3 {
					left, took := int64(9_000_00), int64(0)
					for _, d := range y.debts {
						paid := d.cash[month-3] + d.cash[month-2] + d.cash[month-1]
						left, took = left-min(paid, 3*d.amount), took+paid
					}
					y.c.on(onDay(2026, time.Month(month+1), 1)).usual(left/3, took/3)
				}
				y.month(month, false)
			}
			if t.Failed() {
				for _, d := range y.debts {
					t.Logf("%s: card %v, %d on the %d, in cash %v", d.id, d.card, d.amount, d.due, d.cash)
				}
				for _, line := range y.log {
					t.Log(line)
				}
			}
		})
	}
}

// usual checks the figures of a usual month in which debts took so much.
func (c *debtHome) usual(left, took int64) {
	c.t.Helper()
	book, err := kernel.Query(c.t.Context(), c.h.Kernel, func(r kernel.Reader) (saving.Book, error) { return saving.Read(r, c.now) })
	c.must(err)
	purchase, err := c.h.Planning.Purchase(c.t.Context(), planning.PurchaseTry{Price: "100"})
	c.must(err)
	score, err := c.h.Health.Page(c.t.Context())
	c.must(err)
	worth, err := c.h.NetWorth.Page(c.t.Context(), networth.View{Months: 6})
	c.must(err)
	if book.Left == nil || purchase.Pace == nil || score.Reserve == nil {
		c.t.Fatalf("on %s nobody knows the usual month", c.now.Format(time.DateOnly))
	}
	for name, at := range map[string][2]int64{
		"left for goals":                   {book.Left.Amount, left},
		"kept, on Planning":                {purchase.Pace.Kept.Amount, 3_000_00 - took},
		"what a month costs, on Health":    {score.Reserve.Month.Amount, 2_000_00 + took},
		"what a month costs, on Net worth": {worth.Reserve.Spending.Amount.Amount, 2_000_00 + took},
	} {
		if !near(at[0], at[1]) {
			c.t.Errorf("on %s, %s: %d, want %d", c.now.Format(time.DateOnly), name, at[0], at[1])
		}
	}
}
