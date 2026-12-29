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

// yearDebt is a debt that asks for money every month, and what a ledger by hand has of it. A euro is $1.25, and all amounts are
// whole numbers of $5.00 or 4 euros, so that no conversion rounds. Amounts are in cents of the main currency.
type yearDebt struct {
	id    string
	card  bool
	euros bool
	// asks are the due dates of each month in the order of their days, and last is the day of the last one.
	asks []*yearAsk
	last int
	// moved are the bills of other debts that were paid with this one, the oldest first, and itself what other cards asked for themselves.
	// That gets what is left after the bills.
	moved, itself []movedBill
	// paid says that a payment was entered at all. Without one nobody is told that the payment of the card itself is late.
	paid bool
	// By month: sent is the cash that went to it, bought and charged are what is entered on it, the interest apart, and lent is what
	// of the cash was for bills of another debt that it had paid, by the id of that.
	sent, bought, charged [36]int64
	lent                  map[string]*[36]int64
	// forBills is what of the cash paid bills of a card, when a single large payment is no usual one: see catchesUp.
	forBills *[36]int64
	// beyond is what a loan got beside its bills, by month, and waits is the interest on it that this did not give back yet.
	beyond [12]int64
	waits  int64
}

// yearAsk is what a debt asks for on a day of each month: a bill, or the payment of a card itself beside a smaller bill.
type yearAsk struct {
	bill   bool
	day    int
	amount int64
	open   [13]int64 // what is missing of January to the January after
}

// movedBill is what a card paid of a bill of another debt and did not get back yet. beyond says that a loan got it beside its bills.
type movedBill struct {
	of     *yearDebt
	open   int64
	beyond bool
}

// own is an amount in the currency of the debt.
func (d *yearDebt) own(amount int64) money.Money {
	if d.euros {
		return money.New(amount/5*4, "EUR")
	}
	return dollars(amount)
}

// asksFor adds a due date in each month.
func (d *yearDebt) asksFor(bill bool, day int, amount int64) {
	one := &yearAsk{bill: bill, day: day, amount: amount}
	for m := range one.open {
		one.open[m] = amount
	}
	d.asks, d.last = append(d.asks, one), max(d.last, day)
	slices.SortStableFunc(d.asks, func(a, b *yearAsk) int { return a.day - b.day })
}

// settle takes an amount off what can be paid in a month, the oldest first, and returns what it paid of the bills, what it paid of
// the payment of the card itself, and what is left of it. The days of a month end five days after its last due date: what comes later
// is for the next one. A bill is asked for until it is paid, and the payment of the card itself until the next due date.
func (d *yearDebt) settle(month, day int, amount int64) (bills, itself, left int64) {
	d.paid = true
	last := month
	if day > d.last+5 {
		last++
	}
	for i := 0; i <= last; i++ {
		for _, one := range d.asks {
			if !one.bill && i < last && (i < last-1 || last == month && day >= d.asks[0].day) {
				continue
			}
			x := min(amount, one.open[i])
			one.open[i], amount = one.open[i]-x, amount-x
			if one.bill {
				bills += x
			} else {
				itself += x
			}
		}
	}
	return bills, itself, amount
}

// late is what is open of the bills up to a month.
func (d *yearDebt) late(until int) (sum int64) {
	for _, one := range d.asks {
		for _, left := range one.open[:until+1] {
			if one.bill {
				sum += left
			}
		}
	}
	return sum
}

// missing is what Bills asks for until the end of a month.
func (d *yearDebt) missing(until int) int64 {
	sum := d.late(until)
	for _, one := range d.asks {
		if !one.bill {
			sum += one.open[until]
		}
	}
	return sum
}

// asked is what Home takes off for the debt at the end of a month, when all its days are over: a bill that is late for several months is
// listed once, with the first of them (bills.Outstanding).
func (d *yearDebt) asked(month int) (sum int64) {
	for _, one := range d.asks {
		if !one.bill && d.paid {
			sum += one.open[month]
		} else if at := slices.IndexFunc(one.open[:month+1], func(left int64) bool { return left > 0 }); one.bill && at >= 0 {
			sum += one.open[at]
		}
	}
	return sum
}

// each is what a month asks for.
func (d *yearDebt) each() (sum int64) {
	for _, one := range d.asks {
		sum += one.amount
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
	// interest is what the banks charged in all, and no payment on a loan gave back. The payments of the debts themselves cover it, so
	// no bill counts less.
	interest int64
	charges  bool // also a card with a bill that is its payment is charged interest
	log      []string
}

// newYear draws the household. With extra each debt asks for a payment itself, beside a bill of another size, on any day and in either
// currency. One that is smaller by a hundredth or more comes on top of that payment, and any other one is the payment.
func newYear(t *testing.T, seed uint64, extra bool) *yearOf {
	y := &yearOf{r: rand.New(rand.NewPCG(seed, 412))}
	set := store.Dataset{Accounts: []domain.Account{checkingOf()}, Categories: []domain.Category{{ID: "pay", Name: "Pay", Kind: domain.KindIncome}, {ID: "debt", Name: "Debt", Kind: domain.KindExpense}},
		Budgets: []domain.Budget{{ID: "b", Name: "Debt", CategoryID: "debt", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(2_000_00)},
			{ID: "s", Name: "Shop", CategoryID: "shop", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: dollars(3_000_00)}}}
	set.Settings.BaseCurrency, set.Settings.FXRates = "USD", map[string]money.Rate{"EUR": rateOfText(t, "1.25")}
	for i := range 2 + y.r.IntN(2) {
		d := &yearDebt{id: fmt.Sprint("debt", i), card: i < 2 || y.r.IntN(2) == 0, euros: y.r.IntN(3) == 0}
		due, amount := 3+y.r.IntN(12), (20+y.r.Int64N(60))*5_00
		day, bill, inEuros := due, amount, d.euros
		if extra {
			if y.r.IntN(2) == 0 {
				day = 3 + y.r.IntN(12)
			}
			inEuros = y.r.IntN(3) == 0
			switch y.r.IntN(6) {
			case 0: // as much
			case 1:
				bill = amount + (1+y.r.Int64N(20))*5_00
			case 2:
				amount, bill = 1_000_00, 995_00 // so little less is the payment as well
			default:
				bill = (1 + y.r.Int64N(amount/5_00-1)) * 5_00
			}
		}
		if (amount-bill)*100 >= amount {
			d.asksFor(false, due, amount)
		}
		d.asksFor(true, day, bill)
		kind := domain.TypeLoan
		if d.card {
			kind = domain.TypeCreditCard
		}
		owed := d.own(60_000_00)
		set.Accounts = append(set.Accounts, domain.Account{ID: d.id, Name: d.id, OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: kind, Currency: owed.Currency,
			OpeningBalance: owed.Neg(), DueDayOfMonth: due, MinPayment: d.own(amount)})
		if extra { // so that the records begin before the first due date, and after that of December
			set.Transactions = append(set.Transactions, domain.Transaction{ID: "before " + d.id, AccountID: d.id, Date: onDay(2025, 12, 20), Amount: d.own(-5_00), Payee: "Shop", ExcludeFromReports: true})
		}
		set.Recurring = append(set.Recurring, domain.Recurring{ID: "bill of " + d.id, Label: d.id, Amount: (&yearDebt{euros: inEuros}).own(bill).Neg(), Cadence: domain.CadenceMonthly, NextDue: onDay(2026, 1, day),
			AccountID: "chk", PaysAccountID: d.id, CategoryID: "debt", CreatedAt: onDay(2026, 1, 1)})
		y.debts = append(y.debts, d)
	}
	for _, d := range y.debts {
		d.lent = map[string]*[36]int64{}
		for _, other := range y.debts {
			d.lent[other.id] = &[36]int64{}
		}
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
		pays, itself, left := d.settle(month, day, sum)
		if !d.card { // everything that is paid on a loan is in the budget of its bill
			y.counts[month] += itself + left
			d.beyond[month] += itself + left
		}
		d.sent[month] += sum
		for i := range d.moved {
			bill := &d.moved[i]
			x := min(left, bill.open)
			bill.open, left, pays = bill.open-x, left-x, pays+x
			d.lent[bill.of.id][month] += x
			if bill.beyond {
				bill.of.beyond[month] += x
			}
		}
		for i := range d.itself {
			own := &d.itself[i]
			x := min(left, own.open)
			own.open, left = own.open-x, left-x
			d.lent[own.of.id][month] += x
		}
		y.counts[month] += pays
	}
}

// moves pays an amount on a debt with a card. It counts once that card is paid beyond its own bills. What a card asks for itself is in no
// budget, whoever pays it.
func (y *yearOf) moves(from, to *yearDebt, amount func(month int) int64) func(month, day int) {
	return func(month, day int) {
		sum := amount(month)
		if sum <= 0 {
			return
		}
		y.c.moves(from.id, to.id, time.Month(month+1), day, from.own(sum))
		y.log = append(y.log, fmt.Sprintf("%d/%d %d from %s to %s", month+1, day, sum, from.id, to.id))
		bills, itself, left := to.settle(month, day, sum)
		from.moved = append(from.moved, movedBill{of: to, open: bills})
		if to.card {
			from.itself = append(from.itself, movedBill{of: to, open: itself})
		} else {
			from.moved = append(from.moved, movedBill{of: to, open: itself + left, beyond: true})
		}
	}
}

// charge enters interest in the category of the bills. It is no more than what the debt asks for itself.
func (y *yearOf) charge(d *yearDebt, amount int64) func(month, day int) {
	return func(month, day int) {
		on := onDay(2026, time.Month(month+1), day)
		y.c.on(on)
		y.c.must(y.c.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("interest", d.id, month), AccountID: d.id, CategoryID: "debt", Payee: "Interest", Desc: "Interest", Date: on, Amount: d.own(amount).Neg()}))
		y.log = append(y.log, fmt.Sprintf("%d/%d %d of interest on %s", month+1, day, amount, d.id))
		y.counts[month], y.interest, d.charged[month] = y.counts[month]+amount, y.interest+amount, amount
	}
}

// month draws what happens in a month: each debt is paid on its day, in parts, not at all, late with all that is open, one bill
// ahead, or with another card, and a card is also paid what was bought with it or what it lent. What a debt with two due dates asks for
// is also paid for each on its own day, or for one of them only, and one of them with another card.
func (y *yearOf) month(month int, purchases bool) {
	var steps []step
	for _, d := range y.debts {
		all := func(m int) int64 { return d.missing(m) }
		does := y.r.IntN(8)
		if len(d.asks) > 1 {
			does = y.r.IntN(13)
		}
		switch does {
		case 0, 1:
			steps = append(steps, step{d.last, y.cash(d, all)})
		case 2:
			steps = append(steps, step{d.last - 1, y.cash(d, func(m int) int64 { return d.missing(m) / 15_00 * 5_00 })}, step{d.last + 4, y.cash(d, all)})
		case 3:
			steps = append(steps, step{d.last, y.cash(d, func(m int) int64 { return d.missing(m) / 10_00 * 5_00 })}) // the rest stays open
		case 4: // nothing, so the next payment is for two
		case 5:
			steps = append(steps, step{25, y.cash(d, func(m int) int64 { return d.missing(m + 1) })})
		case 6:
			steps = append(steps, step{16 + y.r.IntN(5), y.cash(d, all)})
		case 8:
			for _, one := range d.asks {
				steps = append(steps, step{one.day, y.cash(d, func(m int) int64 { return min(one.amount, d.missing(m)) })})
			}
		case 9, 10:
			one := d.asks[does-9]
			steps = append(steps, step{one.day, y.cash(d, func(m int) int64 { return min(one.amount, d.missing(m)) })})
		case 7:
			if from := y.debts[y.r.IntN(2)]; from != d {
				steps = append(steps, step{d.last, y.moves(from, d, all)})
			}
		case 11, 12: // one of the two is paid with another card, and the other one from the bank
			for i, one := range d.asks {
				part := func(m int) int64 { return min(one.amount, d.missing(m)) }
				pays := step{one.day, y.cash(d, part)}
				if from := y.debts[(slices.Index(y.debts, d)+1)%2]; from != d && i == does-11 {
					pays.do = y.moves(from, d, part)
				}
				steps = append(steps, pays)
			}
		}
		if d.card && y.r.IntN(3) == 0 { // it gets back what it lent
			steps = append(steps, step{20, y.cash(d, func(m int) int64 {
				sum := d.missing(m)
				for _, bill := range slices.Concat(d.moved, d.itself) {
					sum += bill.open
				}
				return sum
			})})
		}
		at := slices.IndexFunc(d.asks, func(one *yearAsk) bool { return !one.bill })
		if y.charges && at < 0 {
			at = 0
		}
		if purchases && at >= 0 && y.r.IntN(2) == 0 {
			steps = append(steps, step{2, y.charge(d, (1+y.r.Int64N(d.asks[at].amount/5_00))*5_00)})
		}
		if purchases && !d.card && y.r.IntN(4) == 0 { // to be done with the loan earlier
			more := (1 + y.r.Int64N(60)) * 5_00
			steps = append(steps, step{21, y.cash(d, func(m int) int64 { return d.missing(m) + more })})
		}
		if purchases && d.card && y.r.IntN(2) == 0 {
			amount := (1 + y.r.Int64N(30)) * 5_00
			steps = append(steps, step{2, func(m, day int) {
				y.c.on(onDay(2026, time.Month(m+1), day))
				y.c.must(y.c.app.PutTransaction(domain.Transaction{ID: fmt.Sprint("bought", d.id, m), AccountID: d.id, CategoryID: "shop", Payee: "Shop", Desc: "Shop", Date: onDay(2026, time.Month(m+1), day), Amount: d.own(amount).Neg()}))
				y.bought[m], d.bought[m] = y.bought[m]+amount, amount
			}}, step{21, y.cash(d, func(m int) int64 { return d.missing(m) + amount })})
		}
	}
	slices.SortStableFunc(steps, func(a, b step) int { return a.day - b.day })
	for _, s := range steps {
		s.do(month, s.day)
	}
	for _, d := range y.debts {
		if !d.card {
			d.waits += d.charged[month]
			back := min(d.waits, d.beyond[month])
			d.waits, y.counts[month], y.interest = d.waits-back, y.counts[month]-back, y.interest-back
		}
	}
}

// A year in which bills of cards and loans are paid on their day, in parts, two at once, one ahead, or with another card, in two
// currencies, and loans also with more than they ask for. A ledger by hand says what each month has to count. Over the year the budgets count each bill and each purchase
// once: what is paid, what is still open, and what a card lent and did not get back yet are all the bills there were.
func TestAYearOfBudgetsCountsEveryBillAndPurchaseOnce(t *testing.T) {
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			y := newYear(t, seed, false)
			for month := range 12 {
				y.month(month, true)
			}
			y.check(onDay(2026, 12, 28))
			y.tell()
		})
	}
}

// The same with cards and loans that ask for a payment themselves beside a bill of any size. The budgets are read at the end of every month.
func TestAYearCountsAnExtraBillOfADebtOnce(t *testing.T) {
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			y := newYear(t, seed, true)
			for month := range 12 {
				y.month(month, true)
				y.check(onDay(2026, time.Month(month+1), 28))
				if t.Failed() {
					break
				}
			}
			y.tell()
		})
	}
}

// tell says what happened when something is wrong.
func (y *yearOf) tell() {
	if !y.c.t.Failed() {
		return
	}
	for _, d := range y.debts {
		for _, one := range d.asks {
			y.c.t.Logf("%s: card %v, euros %v, bill %v: %d on the %d, open %v", d.id, d.card, d.euros, one.bill, one.amount, one.day, one.open)
		}
		y.c.t.Logf("%s got %v, bought %v, was charged %v", d.id, d.sent, d.bought, d.charged)
	}
	for _, line := range y.log {
		y.c.t.Log(line)
	}
}

// check compares what the budgets count, and what Bills and Home ask for, with the ledger.
func (y *yearOf) check(now time.Time) {
	c := y.c.on(now)
	c.t.Helper()
	bills, shop := c.periods("b", onDay(2026, 1, 1)), c.periods("s", onDay(2026, 1, 1))
	var counted, all, still goneDue
	var spent, asked int64
	for m, got := range bills {
		want := goneDue{gone: y.counts[m]}
		if m == int(now.Month())-1 {
			for _, d := range y.debts {
				want.due += d.late(m) - d.late(m-1)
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
		for _, one := range d.asks {
			if one.bill {
				all.gone += one.amount * int64(last+1)
				all.gone += one.amount - one.open[last+1] // what is paid ahead
			}
		}
		for _, more := range d.beyond {
			all.gone += more
		}
		still.due += d.late(last)
		asked += d.asked(last)
		for _, bill := range d.moved {
			still.gone += bill.open
			if bill.beyond {
				all.gone += bill.open // nobody asked for it, and beyond has it once the card is paid
			}
		}
	}
	if counted.gone-y.interest+still.gone+still.due != all.gone {
		c.t.Errorf("the year counts %d, %d are still to pay and %d are owed to cards that paid a bill, want %d in all", counted.gone, still.due, still.gone, all.gone)
	}
	if got := c.home().Spendable.BillsTotal.Amount; got != asked {
		c.t.Errorf("on %s Home takes %d off for bills, want %d; Bills has %s", now.Format(time.DateOnly), got, asked, c.show(c.dues(now.AddDate(0, 1, -now.Day()))))
	}
	want := goneDue{counted.gone + spent, still.due}
	if _, got := c.page(onDay(2026, 1, 1), now.AddDate(0, 1, -now.Day())); got != want {
		c.t.Errorf("the year in one view counts %v, want %v", got, want)
	}
}

// The same years, with interest on every debt. On the 1st of each month from April on, a usual month of the three before it costs the
// cash that went out, and what was bought or charged on a card and is not paid yet. Many pay for a month in the next one: when more
// was bought in the three months that began one month earlier, the payments were for that. The interest is never looked for a month
// earlier. What is left for goals has no more than three bills of each debt off, because a usual month has one, late ones or not.
// In every second household the debts ask for a payment themselves beside their bill.
func TestWhatIsLeftForGoalsIsWhatTheCashDoesInAYear(t *testing.T) {
	for seed := range uint64(80) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			y := newYear(t, seed/2, seed%2 == 1)
			y.charges = true
			for month := range 12 {
				if month >= 3 {
					left, took := y.usual(month)
					y.c.on(onDay(2026, time.Month(month+1), 1)).usual(left/3, took/3)
				}
				y.month(month, seed%4 >= 2)
			}
			y.tell()
		})
	}
}

// usual says of the three months before a month what they left for goals, and what debts took in them.
func (y *yearOf) usual(month int) (left, took int64) {
	sum := func(of *[36]int64, from int) (out int64) {
		for _, amount := range of[max(from, 0) : from+3] {
			out += amount
		}
		return out
	}
	left = 9_000_00
	paid, charged := map[string]int64{}, map[string]int64{} // what cash paid on each debt that is no spending yet, and its interest
	for _, d := range y.debts {
		bought := sum(&d.bought, month-3)
		charged[d.id] = sum(&d.charged, month-3)
		goesOn := max(sum(&d.sent, month-3)-max(bought, sum(&d.bought, month-4))-charged[d.id], 0)
		if d.forBills != nil {
			least := max(bought, sum(&d.bought, month-4)) + charged[d.id]
			goesOn = max(d.catchesUp(month, least), min(goesOn, sum(d.forBills, month-3)))
		}
		left, took = left-bought-charged[d.id], took+bought+charged[d.id]+goesOn
		if !d.card { // a month costs the cash that a loan got, and what it charged beyond that only makes it larger
			goesOn = sum(&d.sent, month-3) - charged[d.id]
			took += goesOn - max(goesOn, 0)
		}
		for _, other := range y.debts {
			x := max(min(goesOn, sum(d.lent[other.id], month-3)), 0)
			goesOn, paid[other.id] = goesOn-x, paid[other.id]+x
		}
		paid[d.id] += goesOn
	}
	for _, d := range y.debts {
		left -= max(min(paid[d.id], 3*d.each()-charged[d.id]), 0)
	}
	return left, took
}

// catchesUp is what three months had for a card beyond what counts already, when one payment a month that is more than twice as large as the
// others counts only as much as the next largest: nobody pays that every month.
func (d *yearDebt) catchesUp(month int, counts int64) int64 {
	paid := slices.Sorted(slices.Values(d.sent[month-3 : month]))
	if once := paid[2] - paid[1]; once > paid[1] {
		counts = max(counts, once)
	}
	return max(paid[0]+paid[1]+paid[2]-counts, 0)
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
