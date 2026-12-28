// SPDX-License-Identifier: MIT

package payoff

import (
	"fmt"
	"math"
	"sort"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Debt is one liability in a multi-debt payoff plan. Balance is the positive
// amount owed and MinPayment the required monthly minimum, both in minor units;
// AprPercent is the annual interest rate (e.g. 19.99).
type Debt struct {
	// ID tells debts with the same name apart. It may stay empty.
	ID         string
	Name       string
	Balance    int64
	AprPercent float64
	MinPayment int64
	// Ahead was already paid toward the payment of the first month, and is not in Balance any more. It
	// counts toward the minimum and the budget of that month. The other debts get their minimums even
	// when it was more than the budget. It is below zero when that payment is higher than MinPayment.
	Ahead int64
	// MoreMonths is for how many months of interest the first payment is charged besides its own, or -1 when its
	// own is charged already, as in Loan.
	MoreMonths int
	// Restated is what the interest of the first payment differs from that, as in Loan.
	Restated int64
	// Adds is what the first payment adds to the debt, when it does not cover the taxes and insurance in it.
	Adds int64
	// Term is the month in which the term of a loan ends, or zero. All that is still owed is due then,
	// so rounding the monthly payment leaves nothing for a month after it.
	Term int
	// Later are the rates that take over from AprPercent, by month. As in Loan, one with a Term gets a new
	// MinPayment with each of them, and the budget changes by the difference.
	Later []RateStep
	// Worth is what one minor unit of this debt is worth in minor units of the plan's currency, when all amounts
	// here are in another one. Zero is a debt in the currency of the plan.
	Worth money.Rate
}

// Strategy chooses which debt receives the extra payment first.
type Strategy int

const (
	// Snowball targets the smallest balance first — quick wins for momentum.
	Snowball Strategy = iota
	// Avalanche targets the highest APR first — the least total interest.
	Avalanche
)

// Plan is the outcome of a multi-debt payoff simulation.
type Plan struct {
	Months        int      // months until every debt is cleared
	TotalInterest int64    // total interest paid across all debts, minor units
	TotalPaid     int64    // principal + interest paid, minor units
	Order         []string // debt names in the order they were paid off
	ClearedMonths []int    // 1-based month each Order entry was paid off (parallel to Order)
	Schedule      []int64  // remaining total balance (minor units) at the end of each month; len == Months, last is 0
	// Debts is what the plan does with each debt that is owed, in the order they were given. The
	// amounts add up to TotalInterest and TotalPaid.
	Debts []DebtOutcome
}

// DebtOutcome is one debt's part of a plan.
type DebtOutcome struct {
	ID, Name string
	// Month is the 1-based month in which it is paid off.
	Month int
	// Interest and Paid are what it costs; Paid is its balance plus Interest.
	Interest, Paid int64
	// Rows are its months, up to the one in which it is paid off, in the money of the plan. Own has them in that of
	// the debt.
	Rows []DebtMonth
	own  []DebtMonth
}

// DebtMonth is what a plan does with one debt in one month. Left is what is owed after it, and Least the
// minimum of that month.
type DebtMonth struct{ Interest, Paid, Left, Least int64 }

// BuildPlan simulates clearing several debts together using the classic debt
// snowball/avalanche method: every month each debt accrues interest and is paid
// its minimum, then what is left of the budget (the extra plus the minimums freed by
// already-cleared debts) goes to one focus debt chosen by strategy. When the
// focus clears mid-month the leftover cascades to the next focus.
//
// The monthly budget is the sum of every debt's minimum plus extra, held constant
// as debts clear (that constancy is what accelerates payoff). Only a month in which a term ends can
// take more, when its last payment is higher than the budget covers. It returns ok=false
// when extra is negative, the budget is non-positive, or a hundred years do not clear
// the debts. What is owed in total may rise at first: a small debt with a high rate can
// be cleared, after which the budget is enough for the rest. No debts owed is ok=true
// with a zero plan.
//
// formal/lean/CashFlux/PayoffPlan.lean proves that what is paid is what was owed plus the
// interest, and that the budget is used in full and never exceeded.
func BuildPlan(debts []Debt, extra int64, strategy Strategy) (Plan, bool) {
	plan, ok, _ := BuildPlanChecked(debts, extra, strategy)
	return plan, ok
}

// PlanSummary is the outcome of a multi-debt payoff simulation without per-month schedules or rows.
type PlanSummary struct {
	Months        int   // months until every debt is cleared
	TotalInterest int64 // total interest paid across all debts, minor units
	TotalPaid     int64 // principal + interest paid, minor units
	// DebtMonths is the 1-based month each owed debt clears, in the order they were given.
	DebtMonths []int
}

// ClearsChecked reports whether debts clear within MaxPaymentMonths under extra and strategy,
// matching BuildPlanChecked's ok and error results without allocating per-month rows or schedules.
func ClearsChecked(debts []Debt, extra int64, strategy Strategy) (bool, error) {
	_, ok, err := runSummary(debts, extra, strategy, false)
	return ok, err
}

// PlanSummaryChecked is BuildPlanChecked without keeping per-month schedules, clearance orders, or
// debt rows. It returns the exact same Months, TotalInterest, TotalPaid, per-debt clear months,
// ok flag, and error as BuildPlanChecked.
func PlanSummaryChecked(debts []Debt, extra int64, strategy Strategy) (PlanSummary, bool, error) {
	return runSummary(debts, extra, strategy, true)
}

func runSummary(debts []Debt, extra int64, strategy Strategy, wantMonths bool) (PlanSummary, bool, error) {
	fail := func(operation string, err error) (PlanSummary, bool, error) {
		return PlanSummary{}, false, fmt.Errorf("payoff %s: %w", operation, err)
	}
	if extra < 0 {
		return PlanSummary{}, false, nil
	}
	run, err := newRun(debts, extra, strategy)
	if err != nil {
		return PlanSummary{}, false, err
	}
	if len(run.active) == 0 {
		return PlanSummary{}, true, nil
	}
	if run.budget <= 0 {
		return PlanSummary{}, false, nil
	}
	for run.month < MaxPaymentMonths && run.owed > 0 {
		prevOwed := run.owed
		if err := run.stepSummary(); err != nil {
			if run.month == 1 {
				return fail("first month", err)
			}
			return PlanSummary{}, false, nil
		}
		if run.owed >= prevOwed && run.neverClears() {
			return PlanSummary{}, false, nil
		}
	}
	if run.owed > 0 {
		return PlanSummary{}, false, nil
	}
	summary := PlanSummary{Months: run.month}
	if wantMonths {
		summary.DebtMonths = make([]int, len(run.active))
	}
	for i := range run.active {
		d, err := run.active[i].done()
		if err != nil {
			return fail("total interest", err)
		}
		if summary.TotalInterest, err = money.Add(summary.TotalInterest, d.Interest); err != nil {
			return fail("total interest", err)
		}
		if summary.TotalPaid, err = money.Add(summary.TotalPaid, d.Paid); err != nil {
			return fail("total payments", err)
		}
		if wantMonths {
			summary.DebtMonths[i] = d.Month
		}
	}
	return summary, true, nil
}

// BuildPlanChecked is BuildPlan with an explicit error for a rate that is no number and for
// amounts that do not fit. A plan that does not clear the debts is ok=false without an error.
func BuildPlanChecked(debts []Debt, extra int64, strategy Strategy) (Plan, bool, error) {
	fail := func(operation string, err error) (Plan, bool, error) {
		return Plan{}, false, fmt.Errorf("payoff %s: %w", operation, err)
	}
	if extra < 0 {
		return Plan{}, false, nil
	}
	run, err := newRun(debts, extra, strategy)
	if err != nil {
		return Plan{}, false, err
	}
	if len(run.active) == 0 {
		return Plan{}, true, nil
	}
	if run.budget <= 0 {
		return Plan{}, false, nil
	}
	var plan Plan
	for run.month < MaxPaymentMonths && run.owed > 0 {
		prevOwed := run.owed
		cleared, err := run.next()
		if err != nil && run.month == 1 {
			return fail("first month", err)
		}
		if err != nil {
			return Plan{}, false, nil // the debts grow beyond any amount, so the budget never clears them
		}
		for _, name := range cleared {
			plan.Order = append(plan.Order, name)
			plan.ClearedMonths = append(plan.ClearedMonths, run.month)
		}
		plan.Months = run.month
		plan.Schedule = append(plan.Schedule, run.owed)
		if run.owed >= prevOwed && run.neverClears() {
			return Plan{}, false, nil
		}
	}
	if run.owed > 0 {
		return Plan{}, false, nil
	}
	for i := range run.active {
		d, err := run.active[i].done()
		if err != nil {
			return fail("total interest", err)
		}
		if plan.TotalInterest, err = money.Add(plan.TotalInterest, d.Interest); err != nil {
			return fail("total interest", err)
		}
		if plan.TotalPaid, err = money.Add(plan.TotalPaid, d.Paid); err != nil {
			return fail("total payments", err)
		}
		plan.Debts = append(plan.Debts, d)
	}
	return plan, true, nil
}

// Months returns what a plan does with each debt that is owed in its first months, also when the plan
// never ends. The rows of a debt stop when it is paid off.
func Months(debts []Debt, extra int64, strategy Strategy, months int) ([]DebtOutcome, error) {
	run, err := newRun(debts, max(0, extra), strategy)
	if err != nil {
		return nil, err
	}
	for run.month < months && run.owed > 0 {
		if _, err := run.next(); err != nil {
			return nil, fmt.Errorf("payoff month %d: %w", run.month, err)
		}
	}
	out := make([]DebtOutcome, len(run.active))
	for i := range run.active {
		if out[i], err = run.active[i].done(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// run is a plan on its way.
type run struct {
	strategy Strategy
	active   []owing
	order    []int
	// budget is the money of each month, and first that of the first one.
	budget, first int64
	month         int
	// settled is the month from which on no term ends and no rate changes any more.
	settled int
	owed    int64
}

func newRun(debts []Debt, extra int64, strategy Strategy) (*run, error) {
	fail := func(operation string, err error) (*run, error) {
		return nil, fmt.Errorf("payoff %s: %w", operation, err)
	}
	r := &run{strategy: strategy, budget: extra}
	for _, d := range debts {
		least, err := d.Least()
		if err == nil {
			r.budget, err = money.Add(r.budget, least)
		}
		if err != nil {
			return fail("monthly budget", err)
		}
		if d.Balance <= 0 {
			continue // nothing owed, so it is not part of the plan
		}
		base, err := d.costs(d.Balance)
		if err == nil {
			r.owed, err = money.Add(r.owed, base)
		}
		if err != nil {
			return fail("opening balances", err)
		}
		rate, err := monthlyRate(d.AprPercent)
		if err != nil {
			return nil, err
		}
		r.settled = max(r.settled, d.Term, lastStep(d.Later, MaxPaymentMonths))
		r.active = append(r.active, owing{Debt: d, base: base, rate: rate, outcome: DebtOutcome{ID: d.ID, Name: d.Name}})
	}
	r.first = r.budget
	for _, d := range debts {
		ahead, err := d.In(d.Ahead)
		if err == nil {
			r.first, err = money.Sub(r.first, ahead)
		}
		if err != nil {
			return fail("first budget", err)
		}
		r.first = max(0, r.first)
	}
	least := int64(0) // what the first month needs all the same
	for i := range r.active {
		takes, err := r.active[i].reserved(1)
		if err == nil {
			least, err = money.Add(least, takes)
		}
		if err != nil {
			return fail("first minimums", err)
		}
	}
	r.first = max(r.first, least)
	r.order = make([]int, len(r.active))
	return r, nil
}

// neverClears reports when total balance is mathematically guaranteed never to decrease again:
// once past month 1, every balloon Term and every change of a rate, future payments never exceed r.budget, and clearing any
// debt can only raise the minimum active interest rate. If even floor(owed * minRate) - activeCount
// is at least r.budget, every future month's interest is at least r.budget, so owed stays >= current. A debt in another
// currency can be off by one more of its units and of the plan's for each rounding.
func (r *run) neverClears() bool {
	if r.owed <= 0 || r.month < 1 || r.month < r.settled {
		return false
	}
	minIdx := -1
	off := int64(0)
	for i := range r.active {
		if r.active[i].Balance <= 0 {
			continue
		}
		if minIdx < 0 || r.active[i].AprPercent < r.active[minIdx].AprPercent {
			minIdx = i
		}
		off++
		if r.active[i].Worth.Sign() > 0 {
			unit, err := r.active[i].costs(1)
			if err != nil || unit > r.budget {
				return false
			}
			off += 2 * (unit + 1)
		}
	}
	if minIdx < 0 || r.active[minIdx].rate.Sign() <= 0 {
		return false
	}
	floorInterest, err := r.active[minIdx].rate.Of(r.owed, money.RoundTowardZero)
	if err != nil {
		return false
	}
	return floorInterest > off && floorInterest-off >= r.budget
}

// begin starts a month and returns its money. Debts whose rate changes with it get the new one, and those
// with a term also the payment that ends them by then.
func (r *run) begin() (int64, error) {
	r.month++
	for i := range r.active {
		d := &r.active[i]
		step, changes := stepAt(d.Later, r.month)
		if !changes || d.Balance == 0 {
			continue
		}
		var err error
		if d.rate, err = monthlyRate(step.APRPercent); err != nil {
			return 0, err
		}
		d.AprPercent = step.APRPercent
		if d.Term < r.month {
			continue
		}
		least, err := LevelPayment(d.Balance, step.APRPercent, d.Term-r.month+1)
		if err != nil {
			return 0, err
		}
		was, err := d.costs(d.MinPayment)
		if err != nil {
			return 0, err
		}
		d.MinPayment = least
		if least, err = d.costs(least); err != nil {
			return 0, err
		}
		if r.budget, err = money.Add(r.budget, least-was); err != nil {
			return 0, fmt.Errorf("monthly budget: %w", err)
		}
	}
	if r.month == 1 {
		return r.first, nil
	}
	return r.budget, nil
}

// stepSummary advances one month without recording per-month rows or cleared debt name lists.
func (r *run) stepSummary() error {
	budget, err := r.begin()
	if err != nil {
		return err
	}
	owed, err := payMonth(r.active, r.order, budget, r.strategy, r.month)
	if err != nil {
		return err
	}
	for i := range r.active {
		d := &r.active[i]
		if d.outcome.Month == 0 && d.Balance == 0 {
			d.outcome.Month = r.month
		}
	}
	r.owed = owed
	return nil
}

// next pays a month and returns the names of the debts it paid off.
func (r *run) next() ([]string, error) {
	budget, err := r.begin()
	if err != nil {
		return nil, err
	}
	owed, err := payMonth(r.active, r.order, budget, r.strategy, r.month)
	if err != nil {
		return nil, err
	}
	var cleared []string
	for i := range r.active {
		d := &r.active[i]
		if d.outcome.Month > 0 {
			continue
		}
		if err := d.record(); err != nil {
			return nil, err
		}
		if d.Balance == 0 {
			d.outcome.Month = r.month
			cleared = append(cleared, d.Name)
		}
	}
	r.owed = owed
	return cleared, nil
}

// owing is a debt while the plan runs. Balance goes down to zero.
type owing struct {
	Debt
	base    int64 // what Balance is worth in the plan
	rate    money.Rate
	outcome DebtOutcome // Interest and Paid are in the currency of the debt until done
	row     DebtMonth   // of the month that is being paid, in the currency of the debt
}

// charge is the interest of a month.
func (d *owing) charge(month int) (int64, error) {
	rate := d.rate
	if month == 1 {
		var err error
		if rate, err = forMonths(rate, d.MoreMonths); err != nil {
			return 0, err
		}
	}
	interest, err := rate.Of(d.Balance, money.RoundHalfAwayFromZero)
	if err != nil || month != 1 {
		return interest, err
	}
	return money.Add(interest, d.Restated)
}

// minimum is the minimum payment of a month. In the first one what was paid ahead is off it.
func (d *owing) minimum(month int) int64 {
	least := max(0, d.MinPayment)
	if month == 1 {
		least = max(0, least-d.Ahead)
	}
	return least
}

// due is what a debt takes in a month before any extra: its minimum, all that is owed in the last month
// of its term, and never more than that.
func (d *owing) due(month int) int64 {
	if month == d.Term {
		return d.Balance
	}
	return min(d.minimum(month), d.Balance)
}

func (d *owing) pay(amount int64) (err error) {
	d.Balance -= amount
	d.row.Paid += amount // never more than the balance, which fits
	d.outcome.Paid, err = money.Add(d.outcome.Paid, amount)
	return err
}

// payMonth adds a month's interest to each debt, pays each its minimum, and gives the rest of the
// budget to one debt after another in the order of the strategy. In the first month what was paid ahead
// is off the minimums. The budget grows when a term ends and its last payment needs more. It returns
// what is still owed.
func payMonth(debts []owing, order []int, budget int64, strategy Strategy, month int) (int64, error) {
	least := int64(0)
	for i := range debts {
		d := &debts[i]
		if d.Balance == 0 {
			continue
		}
		interest, err := d.charge(month)
		if err == nil {
			d.Balance, err = money.Add(d.Balance, interest)
		}
		if err == nil && month == 1 {
			d.Balance, err = money.Add(d.Balance, max(0, d.Adds))
		}
		if err == nil {
			d.row = DebtMonth{Interest: interest, Least: d.minimum(month)}
			d.outcome.Interest, err = money.Add(d.outcome.Interest, interest)
		}
		if err != nil {
			return 0, fmt.Errorf("interest: %w", err)
		}
		takes, err := d.takes(month)
		if err == nil {
			least, err = money.Add(least, takes)
		}
		if err != nil {
			return 0, fmt.Errorf("minimums: %w", err)
		}
	}
	budget = max(budget, least)
	n := 0
	for i := range debts {
		if debts[i].Balance == 0 {
			continue
		}
		takes, err := debts[i].takes(month) // the budget is enough for all of them
		if err != nil {
			return 0, err
		}
		budget -= takes
		if err := debts[i].pay(debts[i].due(month)); err != nil {
			return 0, err
		}
		if err := debts[i].weigh(); err != nil {
			return 0, err
		}
		if debts[i].Balance > 0 {
			order[n] = i
			n++
		}
	}
	// Stable insertion sort avoids sort.SliceStable's reflectlite.Swapper allocation per month.
	for i := 1; i < n; i++ {
		cur := order[i]
		j := i - 1
		for j >= 0 && strategy.first(&debts[cur], &debts[order[j]]) {
			order[j+1] = order[j]
			j--
		}
		order[j+1] = cur
	}
	var owed int64
	for k := range n {
		i := order[k]
		if budget > 0 {
			var err error
			if budget, err = debts[i].extra(budget); err != nil {
				return 0, err
			}
			if err := debts[i].weigh(); err != nil {
				return 0, err
			}
		}
		if debts[i].Balance > 0 {
			var err error
			if owed, err = money.Add(owed, debts[i].base); err != nil {
				return 0, err
			}
		}
	}
	return owed, nil
}

// first reports whether the strategy pays a before b. Avalanche takes the higher rate and snowball
// the smaller balance; between equals the other one decides.
func (s Strategy) first(a, b *owing) bool {
	higher, smaller := a.AprPercent > b.AprPercent, a.base < b.base
	if s == Avalanche {
		return higher || a.AprPercent == b.AprPercent && smaller
	}
	return smaller || a.base == b.base && higher
}

// FocusOrder returns the debt names in the order the strategy attacks them — the
// order that answers "which do I pay first?" and drives the payoff ladder. This is
// deliberately NOT the order debts happen to clear (a tiny low-rate debt can clear
// first on its minimum alone), which would make an avalanche ladder look unsorted.
//
// Debts with a non-positive balance are dropped, and one that is worth more than any amount comes last among equals.
// The input slice is not mutated.
func FocusOrder(debts []Debt, strategy Strategy) []string {
	ordered := Focus(debts, strategy)
	names := make([]string, len(ordered))
	for i, d := range ordered {
		names[i] = d.Name
	}
	return names
}

// Focus is FocusOrder with the debts themselves, for debts that share a name.
func Focus(debts []Debt, strategy Strategy) []Debt {
	all := make([]owing, 0, len(debts))
	for _, d := range debts {
		if d.Balance <= 0 {
			continue
		}
		o := owing{Debt: d}
		if o.weigh() != nil {
			o.base = math.MaxInt64
		}
		all = append(all, o)
	}
	sort.SliceStable(all, func(i, j int) bool { return strategy.first(&all[i], &all[j]) })
	ordered := make([]Debt, len(all))
	for i, o := range all {
		ordered[i] = o.Debt
	}
	return ordered
}
