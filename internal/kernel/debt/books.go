// SPDX-License-Identifier: MIT

package debt

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
)

// books is what every answer of this area is worked out from.
type books struct {
	*kernelread.Debts
	snapCached  bool
	statedMap   map[string]statedValue
	hasRowsMap  map[string]bool
	hasBillMap  map[string]bool
	unbookedMap map[string]int64
	unbookedErr map[string]error
	pastOwed    []kernelread.DayOwed
	pastErr     error
	late        []kernelread.Late // of the whole household
	// all are the accounts that owe something, by name.
	all []kernelread.PlannedDebt
	// planned are those in the plan, by id, so that the id decides between equals.
	planned      []kernelread.PlannedDebt
	saved        kernelread.DebtPlan
	stamp        kernel.Stamp
	base         string
	alone        ending // each debt by itself at its minimum
	payoffDebts  []payoff.Debt
	payoffClocks []clock
	canEdit      bool
	turn         func() error
}

func (b *books) yield() error {
	if b.turn == nil {
		return nil
	}
	return b.turn()
}

func booksFromSnapshot(s debtSnapshot, canEdit bool) *books {
	return &books{
		Debts:       &kernelread.Debts{Today: s.today, Rates: s.rates, InUse: s.inUse},
		snapCached:  true,
		statedMap:   s.stated,
		hasRowsMap:  s.hasRows,
		hasBillMap:  s.hasBill,
		unbookedMap: s.unbooked,
		unbookedErr: s.unbookedErr,
		pastOwed:    s.past,
		pastErr:     s.pastErr,
		late:        s.late,
		all:         s.all,
		planned:     s.planned,
		saved:       s.saved,
		stamp:       s.stamp,
		base:        s.rates.Base,
		canEdit:     canEdit,
	}
}

func (s service) read(r kernel.Reader) (*books, error) {
	snap, err := cachedSnapshot(r, s.k.Now())
	if err != nil {
		return nil, err
	}
	return booksFromSnapshot(snap, s.k.Allows(kernel.EditRecords)), nil
}

func (s service) readUncached(r kernel.Reader) (*books, error) {
	debts, err := kernelread.ReadDebts(r, s.k.Now())
	if err != nil {
		return nil, err
	}
	b := &books{Debts: debts, base: debts.Rates.Base, canEdit: s.k.Allows(kernel.EditRecords)}
	if b.all, err = debts.PlannedDebts(); err != nil {
		return nil, err
	}
	for _, d := range b.all {
		if d.Outside == kernelread.InPlan {
			b.planned = append(b.planned, d)
		}
	}
	slices.SortFunc(b.planned, func(x, y kernelread.PlannedDebt) int { return strings.Compare(x.Account.ID, y.Account.ID) })
	if b.saved, err = kernelread.ReadDebtPlan(r); err != nil {
		return nil, err
	}
	b.stamp, err = stampOf(r)
	return b, err
}

func (b *books) Stated(account domain.Account) (int64, bool) {
	if b.snapCached {
		v := b.statedMap[account.ID]
		return v.amount, v.ok
	}
	return b.Debts.Stated(account)
}

func (b *books) hasRows(accountID string) bool {
	if b.snapCached {
		return b.hasRowsMap[accountID]
	}
	return len(b.Debts.Rows(accountID)) > 0
}

func (b *books) hasBill(account domain.Account) bool {
	if b.snapCached {
		return b.hasBillMap[account.ID]
	}
	return b.Debts.HasBill(account)
}

func (b *books) Unbooked(account domain.Account) (int64, error) {
	if b.snapCached {
		if err := b.unbookedErr[account.ID]; err != nil {
			return 0, err
		}
		return b.unbookedMap[account.ID], nil
	}
	return b.Debts.Unbooked(account)
}

func (b *books) Past(accounts []domain.Account, months int) ([]kernelread.DayOwed, error) {
	if b.snapCached && months == pastMonths {
		return b.pastOwed, b.pastErr
	}
	return b.Debts.Past(accounts, months)
}

// stampOf is the stamp of the saved plan. The base currency is part of it, because the extra is in it.
func stampOf(r kernel.Reader) (kernel.Stamp, error) {
	raw, _, err := kernel.Value(r, kernel.Values, kernelread.DebtPlanKey)
	if err != nil {
		return "", err
	}
	household, err := kernel.Settings(r)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(household.BaseCurrency + "\n" + raw))
	return kernel.Stamp(hex.EncodeToString(sum[:16])), nil
}

func (b *books) amount(minor int64) money.Money { return money.New(minor, b.base) }

// debts are the debts in the plan as payoff takes them.
func (b *books) debts() []payoff.Debt {
	if b.payoffDebts == nil && len(b.planned) > 0 {
		out := make([]payoff.Debt, len(b.planned))
		for i, d := range b.planned {
			out[i] = d.Own
		}
		align(out, b.clocks())
		b.payoffDebts = out
	}
	return b.payoffDebts
}

// sameMoney are the debts for a plan that is compared with that of an order: the extra of a month that is not over is spent
// in both or in none of them (payoff.Debt.TakesExtra).
func (b *books) sameMoney(as payoff.Strategy) []payoff.Debt {
	out := slices.Clone(b.debts())
	if target := payoff.Target(out, as); target >= 0 {
		out[target].TakesExtra = true
	}
	return out
}

// align says for each debt how many months of the plan pass before its first payment. The plan begins with the earliest
// one, so that a month of it is the same calendar month for every debt.
func align(debts []payoff.Debt, when []clock) {
	earliest := time.Time{}
	for _, c := range when {
		if earliest.IsZero() || c.first.Before(earliest) {
			earliest = c.first
		}
	}
	for i, c := range when {
		debts[i].Starts = repay.Months(earliest, c.first)
	}
}

// waits is for how many months of the plan a debt in it still waits for its first payment.
func waits(debts []payoff.Debt) int {
	most := 0
	for _, d := range debts {
		most = max(most, d.Starts)
	}
	return most
}

// minimums is what the debts in the plan take each month at least.
func (b *books) minimums() (int64, error) { return minimums(b.debts()) }

func minimums(debts []payoff.Debt) (int64, error) {
	sum := int64(0)
	for _, d := range debts {
		least, err := d.Least()
		if err != nil {
			return 0, err
		}
		if sum, err = money.Add(sum, least); err != nil {
			return 0, err
		}
	}
	return sum, nil
}

// clock is when the payments of a debt fall.
type clock struct {
	first time.Time
	day   int
	// on is the day on which the first one is really due, or zero (repay.Terms.On).
	on time.Time
}

// at is the day of the k-th payment from now on; the next one is the first.
func (c clock) at(k int) time.Time {
	if k == 1 && !c.on.IsZero() {
		return c.on
	}
	return bills.NextDue(c.day, time.Date(c.first.Year(), c.first.Month()+time.Month(k-1), 1, 0, 0, 0, 0, time.UTC))
}

func clockOf(d kernelread.PlannedDebt) clock {
	return clock{first: d.Terms.First, day: d.Terms.Day, on: d.Terms.On}
}

func clocks(debts []kernelread.PlannedDebt) []clock {
	out := make([]clock, len(debts))
	for i, d := range debts {
		out[i] = clockOf(d)
	}
	return out
}

// ending is how a way of paying ends. When it does not, everything but ends is empty.
type ending struct {
	ends bool
	plan payoff.Plan
	repay.Outcome
}

// run works out a plan for debts whose payments fall by clocks.
func run(debts []payoff.Debt, when []clock, extra int64, by payoff.Strategy) (ending, error) {
	plan, ok, err := payoff.BuildPlanChecked(debts, extra, by)
	if err != nil || !ok {
		return ending{}, err
	}
	out := ending{ends: true, plan: plan, Outcome: repay.Outcome{Interest: plan.TotalInterest}}
	for i, d := range plan.Debts {
		if last := when[i].at(d.Month); last.After(out.Last) {
			out.Last = last
		}
	}
	return out, nil
}

func (b *books) clocks() []clock {
	if b.payoffClocks == nil && len(b.planned) > 0 {
		b.payoffClocks = clocks(b.planned)
	}
	return b.payoffClocks
}

func (b *books) run(extra int64, by payoff.Strategy) (ending, error) {
	return run(b.debts(), b.clocks(), extra, by)
}

// runSummary is run without the months, for debts as payoff takes them.
func (b *books) runSummary(debts []payoff.Debt, extra int64, by payoff.Strategy) (ending, error) {
	sum, ok, err := payoff.PlanSummaryChecked(debts, extra, by)
	if err != nil || !ok {
		return ending{}, err
	}
	when := b.clocks()
	out := ending{ends: true, Outcome: repay.Outcome{Interest: sum.TotalInterest}}
	for i, months := range sum.DebtMonths {
		if last := when[i].at(months); last.After(out.Last) {
			out.Last = last
		}
	}
	return out, nil
}

// byThemselves is each debt at today's minimum until it is gone, without handing anything on.
func (b *books) byThemselves() (ending, error) {
	out := ending{ends: true}
	debts, when := b.debts(), b.clocks()
	for i := range debts {
		if err := b.yield(); err != nil {
			return ending{}, err
		}
		one, err := run(debts[i:i+1], when[i:i+1], 0, payoff.Avalanche)
		if err != nil || !one.ends {
			return ending{}, err
		}
		if one.Last.After(out.Last) {
			out.Last = one.Last
		}
		if out.Interest, err = money.Add(out.Interest, one.Interest); err != nil {
			return ending{}, err
		}
		out.plan.Months = max(out.plan.Months, one.plan.Months)
		out.plan.Debts = append(out.plan.Debts, one.plan.Debts...)
	}
	return out, nil
}

// needed is the highest amount a month that never clears the debts, for an extra that does not. It
// looks for an extra that does by doubling, and then halves the distance.
func (b *books) needed(extra int64, by payoff.Strategy) (int64, error) {
	least, err := b.minimums()
	if err != nil {
		return 0, err
	}
	debts := b.debts()
	clears := func(extra int64) bool {
		ok, err := payoff.ClearsChecked(debts, extra, by)
		return ok && err == nil
	}
	low := extra
	step := max(int64(1), least/10)
	high, err := money.Add(low, step)
	if err != nil {
		step = 1
		high, err = money.Add(low, step)
	}
	for err == nil && !clears(high) {
		if step > math.MaxInt64/2 {
			return 0, money.ErrOverflow
		}
		low, step = high, step*2
		high, err = money.Add(low, step)
	}
	if err != nil {
		return 0, err
	}
	for high-low > 1 {
		if middle := low + (high-low)/2; clears(middle) {
			high = middle
		} else {
			low = middle
		}
	}
	return money.Add(least, low)
}

// isDebt reports whether an account is a card or a loan, whatever is owed on it.
func isDebt(account domain.Account) bool {
	return account.IsLiability() && account.Type != domain.TypeUtilities
}

// isCard reports whether an account is a credit card, matching HasCards, Detail.IsCard, and Credit.Page.
func isCard(account domain.Account) bool { return account.Type == domain.TypeCreditCard }
