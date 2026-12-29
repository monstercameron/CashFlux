// SPDX-License-Identifier: MIT

package budgeting

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/txnclassify"
)

// interestTrail follows the interest on one debt through all periods of a budget, from the first entry of the debt on. What was charged
// waits until a payment covers it, however long that takes: a loan can be on hold for years. The entries are read once, only those of
// the debt, and what is open at the end of each period is kept. So a later period goes on from there.
// See waiting in CashFlux.BillParts.
type interestTrail struct {
	one        billCounter
	debt       domain.Account
	recurrings []domain.Recurring
	paying     []domain.Recurring // those that can pay the debt
	known      Known
	byID       map[string]domain.Account
	payers     bills.Payers
	code       string
	rates      currency.Rates
	rows       []domain.Transaction // what is booked on the debt and paid to it, by day
	next       int                  // the first of the rows that no period of ends has
	ends       []time.Time          // when each period with such entries was over
	left       []openDebt           // what was open then
}

// openDebt is what of a debt is spent and not paid yet: its interest, and what was bought with a card. What a card gets beyond its bills
// is for that first, and only the rest covers interest: whatever was bought is spent as well, so the same money cannot be for both.
type openDebt struct {
	openInterest
	bought int64
}

// trails keeps the trails of a household, so that each is followed once. What they are made of has to stay as it is.
type trails struct {
	byKey map[string]*interestTrail
	// funds are what is put aside for the bills that are spread over months.
	funds map[string]smoothing.Fund
}

// trailOf returns the trail of a debt in a budget. It knows nothing of the time before a period without Known.Earlier.
func (one billCounter) trailOf(debt domain.Account, recurrings []domain.Recurring, known Known, byID map[string]domain.Account, code string, rates currency.Rates) (*interestTrail, error) {
	key := ""
	if known.trails != nil {
		var ids strings.Builder
		for _, r := range recurrings {
			if one.counts(r) {
				ids.WriteString(r.ID + "\n")
			}
		}
		key = fmt.Sprintf("%s\n%s\n%d\n%+v\n%s\n%s", debt.ID, code, len(recurrings), one.budget, one.several, ids.String())
		if trail := known.trails.byKey[key]; trail != nil {
			return trail, nil
		}
	}
	trail := &interestTrail{one: one, debt: debt, recurrings: recurrings, known: known, byID: byID, code: code, rates: rates, payers: bills.PayersOf(known.Accounts, recurrings, rates)}
	for _, r := range recurrings {
		to, linked := txnclassify.DebtPaidBy(r, known.Accounts)
		if one.counts(r) && !r.Amount.IsZero() && !r.Smooths() && (to.ID == debt.ID || !linked) {
			trail.paying = append(trail.paying, r)
		}
	}
	if err := trail.read(); err != nil {
		return nil, err
	}
	if known.trails != nil {
		known.trails.byKey[key] = trail
	}
	return trail, nil
}

// read finds the entries, unless nothing was ever charged. A payment to a card can have paid a bill for this debt: see
// repay.Given.Later.
func (l *interestTrail) read() error {
	if l.known.Earlier == nil {
		return nil
	}
	first := farOff
	l.known.Earlier(time.Time{}, farOff, func(t *domain.Transaction) bool {
		if t.AccountID == l.debt.ID && t.Date.Before(first) && lookback.PaidWithDebt(l.debt, *t, nameOf(l.known.Categories, t.CategoryID)) {
			first = t.Date
		}
		return false
	})
	if first.Equal(farOff) {
		return nil
	}
	given, err := l.known.told()
	if err != nil {
		return err
	}
	from := time.Time{} // what was bought with a card can be from before
	if !l.debtIsCard() {
		from, _ = l.period(first)
		from = earliest(from, dateutil.MonthStart(first))
	}
	rows := l.known.Earlier(from, farOff, func(t *domain.Transaction) bool {
		return t.AccountID == l.debt.ID || t.TransferAccountID == l.debt.ID || t.IsTransfer() && l.pays(given[t.ID])
	})
	l.rows = WithWorth(rows, l.code, l.rates)
	slices.SortStableFunc(l.rows, func(a, b domain.Transaction) int { return a.Date.Compare(b.Date) })
	return nil
}

// pays reports whether a transfer paid a bill that can be one for the debt.
func (l *interestTrail) pays(given repay.Given) bool {
	return len(given.Bills) > 0 && slices.ContainsFunc(l.paying, func(r domain.Recurring) bool { return given.Bills[r.ID] > 0 })
}

// farOff is after every entry.
var farOff = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// between returns the entries of the debt from start to before end.
func (l *interestTrail) between(start, end time.Time) []domain.Transaction {
	return l.rows[l.at(start):max(l.at(end), l.at(start))]
}

// at is the first of the rows that is not before a day.
func (l *interestTrail) at(day time.Time) int {
	i, _ := slices.BinarySearchFunc(l.rows, day, func(t domain.Transaction, day time.Time) int { return t.Date.Compare(day) })
	return i
}

// before is the interest that is open when a period begins: what all periods before it had in what was spent, and no payment in
// them gave back. When the days in view begin within a period, the first days of that are one of their own.
func (l *interestTrail) before(start time.Time) (openDebt, error) {
	for l.next < len(l.rows) {
		_, end := l.period(l.rows[l.next].Date)
		if end.After(start) {
			break
		}
		left := openDebt{}
		if last := len(l.left) - 1; last >= 0 {
			left = l.left[last]
		}
		first, _ := l.period(l.rows[l.next].Date)
		left, err := l.through(left, first, end)
		if err != nil {
			return openDebt{}, err
		}
		l.next, l.ends, l.left = l.at(end), append(l.ends, end), append(l.left, left)
	}
	done, exact := slices.BinarySearchFunc(l.ends, start, time.Time.Compare)
	if exact {
		done++
	}
	left, from := openDebt{}, time.Time{}
	if done > 0 {
		left, from = l.left[done-1], l.ends[done-1]
	}
	if i := l.at(from); i < len(l.rows) && l.rows[i].Date.Before(start) {
		first, _ := l.period(l.rows[i].Date)
		return l.through(left, first, start)
	}
	return left, nil
}

// after is what is left at the end of several periods, looked at as one, of the interest that was open at their start and that was
// charged in them. A payment does not give back what is charged in a later period, or the whole would count less than its periods. There
// is nothing to find out for a single period.
func (l *interestTrail) after(open openDebt, start, end time.Time) (left openInterest, several bool, err error) {
	if _, first := l.period(start); l.known.Earlier == nil || !first.Before(end) {
		return openInterest{}, false, nil
	}
	for i := l.at(start); i < len(l.rows) && l.rows[i].Date.Before(end); {
		first, until := l.period(l.rows[i].Date)
		if open, err = l.through(open, latest(first, start), earliest(until, end)); err != nil {
			return openInterest{}, true, err
		}
		i = l.at(until)
	}
	return open.openInterest, true, nil
}

// period is the one of the budget with a day.
func (l *interestTrail) period(day time.Time) (start, end time.Time) {
	return RangeOn(l.one.budget, day, l.known.Weeks.WeekStart, l.known.Weeks.Payday)
}

// through adds what is charged from start to before end to the interest that was open, and takes off what the payments of these days
// cover.
func (l *interestTrail) through(left openDebt, start, end time.Time) (openDebt, error) {
	start, active := ActiveRange(l.one.budget, start, end)
	if !active {
		return left, nil
	}
	rows := l.between(start, end)
	charged, err := l.charged(rows, start, end)
	if err == nil {
		left.openInterest, err = left.and(charged)
	}
	if err == nil {
		left.bought, err = l.buys(left.bought, rows)
	}
	if err != nil || left == (openDebt{}) {
		return left, err
	}
	given, err := l.known.told()
	if err != nil {
		return left, err
	}
	if !slices.ContainsFunc(rows, func(t domain.Transaction) bool { return t.IsTransfer() && t.Amount.IsNegative() }) {
		return left, nil
	}
	posted, from := rows, l.paying
	if l.debtIsCard() && slices.ContainsFunc(rows, func(t domain.Transaction) bool { return l.untold(t, given) }) {
		// Only what the bill still asks for counts then, and any other entry can have paid a part of that.
		posted, from = WithWorth(l.known.Earlier(start, end, nil), l.code, l.rates), l.recurrings
	}
	claimed := make([]bool, len(posted))
	for _, r := range from {
		if !l.one.counts(r) || r.Amount.IsZero() || r.Smooths() {
			continue
		}
		bill, err := l.one.paidIn(r, l.recurrings, posted, claimed, l.known, l.byID, start, end, l.code, l.rates)
		if err != nil {
			return left, fmt.Errorf("interest on debt %q that waits for its bill: %w", l.debt.ID, err)
		}
		if bill.debt.id == l.debt.ID {
			left.cover(bill.towards, bill.beyond)
		}
	}
	beyond, err := beyondBills(l.one.budget, l.debt.ID, posted, l.known, l.code, l.rates)
	if err != nil {
		return left, err
	}
	paid := min(left.bought, beyond)
	left.bought -= paid
	if left.bills > 0 {
		left.cover(beyond-paid, 0)
	}
	return left, nil
}

// bought reports whether an entry on a card is something that was bought, or money back for it.
func bought(t domain.Transaction) bool {
	return !t.IsTransfer() && !t.IsBalanceCheckpoint() && t.CountsInReports() && (t.Amount.IsNegative() || t.IsMoneyBack())
}

// buys adds what was bought with a card, less what shops gave back, to what of that is not paid yet.
func (l *interestTrail) buys(open int64, rows []domain.Transaction) (int64, error) {
	if !l.debtIsCard() {
		return 0, nil
	}
	for _, t := range rows {
		if t.AccountID != l.debt.ID || !bought(t) || lookback.IsCharge(t, nameOf(l.known.Categories, t.CategoryID)) {
			continue
		}
		amount, err := l.rates.Convert(t.Amount, l.code)
		if currency.NoRate(err) {
			continue
		}
		if err == nil {
			open, err = money.Sub(open, amount.Amount)
		}
		if err != nil {
			return 0, fmt.Errorf("what was bought with card %q: %w", l.debt.ID, err)
		}
	}
	return max(open, 0), nil
}

func (l *interestTrail) debtIsCard() bool {
	return accountkind.OfType(l.debt.Type) == accountkind.Cards
}

// untold reports whether an entry is a payment to the debt of which nobody knows what it was for.
func (l *interestTrail) untold(t domain.Transaction, given map[string]repay.Given) bool {
	_, told := given[t.ID]
	return !told && t.TransferAccountID == l.debt.ID && t.Amount.IsNegative()
}

// charged is the interest that the bills for the debt have to cover, and what it asks for itself beside them. That covers the
// interest first: of $400.00 with $120.00 of interest nothing is left for a bill of $100.00 on top, which counts in full. Below zero, the
// bank gave more back than it charged in these days. See interestForBills in CashFlux.BillParts.
func (l *interestTrail) charged(posted []domain.Transaction, start, end time.Time) (openInterest, error) {
	whole, err := l.one.interestOf(l.debt, posted, l.known.Categories, start, end, l.code, l.rates)
	if err != nil {
		return openInterest{}, err
	}
	left := int64(0)
	for month := dateutil.MonthStart(start); month.Before(end); month = dateutil.AddMonths(month, 1) {
		more, err := l.beyondAsks(posted, month, start, end)
		if err == nil {
			left, err = money.Add(left, more)
		}
		if err != nil {
			return openInterest{}, err
		}
	}
	if l.debtIsCard() {
		return openInterest{bills: left}, nil
	}
	itself, err := money.Sub(whole, left)
	return openInterest{bills: left, itself: itself}, err
}

// beyondAsks is the interest of a month, as far as it is charged from start to before end, that is more than what the debt asks for
// itself in that month. What was charged in the month before start took its part of that already, so the interest is
// the same however a month is cut into periods: see cut_anywhere in CashFlux.BillParts.
func (l *interestTrail) beyondAsks(posted []domain.Transaction, month, start, end time.Time) (int64, error) {
	next := dateutil.AddMonths(month, 1)
	now, err := l.one.interestOf(l.debt, posted, l.known.Categories, latest(start, month), earliest(end, next), l.code, l.rates)
	if err != nil || now == 0 {
		return 0, err
	}
	before := int64(0)
	if month.Before(start) {
		if before, err = l.one.interestOf(l.debt, l.between(month, start), l.known.Categories, month, start, l.code, l.rates); err != nil {
			return 0, err
		}
	}
	asks, beside := l.payers.BesideIn(l.debt, month)
	if !beside {
		asks = money.Zero(l.code)
	}
	if asks, err = l.rates.Convert(asks, l.code); err != nil {
		return 0, fmt.Errorf("what debt %q asks for itself: %w", l.debt.ID, err)
	}
	whole, err := money.Add(before, now)
	return forBills(whole, asks.Amount) - forBills(before, asks.Amount), err
}

// forBills is the part of some interest that is more than what the debt asks for itself. What the bank gives back later comes off the
// same way as it was charged.
func forBills(interest, asks int64) int64 {
	if interest < 0 {
		return min(interest+asks, 0)
	}
	return max(interest-asks, 0)
}
