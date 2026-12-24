// SPDX-License-Identifier: MIT

package healthscore

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Records are what the figures behind the score are taken from.
type Records struct {
	Accounts []domain.Account
	Budgets  []domain.Budget
	// View is what evaluating a budget needs. Its transactions, refunds, categories and exchange rates
	// serve the other figures too. Its Period.Anchor and Now are set by Measure.
	View    budgeting.ViewInput
	byMonth *monthIndex
}

// PrepareIndex buckets the netted transactions once by calendar month so repeated MeasureOn calls
// (such as a 12-month history sparkline) avoid rescanning the entire ledger per month.
// When since is non-zero, only months overlapping [since, +inf) are indexed.
func (r *Records) PrepareIndex(since time.Time) {
	if r == nil || r.byMonth != nil {
		return
	}
	r.byMonth = buildMonthIndex(r.refunded(), since)
}

type yearMonth struct {
	year  int
	month time.Month
}

type monthIndex struct {
	since   time.Time
	buckets map[yearMonth][]domain.Transaction
}

func buildMonthIndex(txns []domain.Transaction, since time.Time) *monthIndex {
	idx := &monthIndex{since: since, buckets: make(map[yearMonth][]domain.Transaction)}
	for i := range txns {
		d := txns[i].Date
		if !since.IsZero() && d.Before(since) {
			continue
		}
		y, m, _ := d.Date()
		key := yearMonth{y, m}
		idx.buckets[key] = append(idx.buckets[key], txns[i])
	}
	return idx
}

func (idx *monthIndex) between(start, end time.Time) []domain.Transaction {
	if idx == nil || !end.After(start) {
		return nil
	}
	// Exact single calendar-month window: return the bucket directly with zero allocations.
	if start.Day() == 1 && start.Hour() == 0 && start.Minute() == 0 && start.Second() == 0 && start.Nanosecond() == 0 &&
		end.Equal(dateutil.AddMonths(start, 1)) {
		y, mo, _ := start.Date()
		return idx.buckets[yearMonth{y, mo}]
	}
	var out []domain.Transaction
	for m := dateutil.MonthStart(start); m.Before(end); m = dateutil.AddMonths(m, 1) {
		y, mo, _ := m.Date()
		bucket := idx.buckets[yearMonth{y, mo}]
		for i := range bucket {
			d := bucket[i].Date
			if !d.Before(start) && d.Before(end) {
				out = append(out, bucket[i])
			}
		}
	}
	return out
}

// Reason says why a figure does not count.
type Reason string

// The reasons.
const (
	// NoMonth: there is no whole month of records.
	NoMonth Reason = "month"
	// NothingMoved: nothing came in and nothing went out in those months.
	NothingMoved Reason = "nothing"
	// NoSpending: nothing had to be paid in those months.
	NoSpending Reason = "spending"
	// NoPayments: something is owed, and nobody entered a payment for any of it.
	NoPayments Reason = "payments"
	// NoBudgets: no budget limits spending.
	NoBudgets Reason = "budgets"
	// NoCards: there is no card.
	NoCards Reason = "cards"
	// NoLimits: no card has a limit.
	NoLimits Reason = "limits"
	// Below: more was owed than owned six months ago, so a share says nothing.
	Below Reason = "below"
	// Short: there are no records from six months ago.
	Short Reason = "short"
	// NoRate: nothing is left without the amounts that have no exchange rate.
	NoRate Reason = "rate"
	// Unread: it could not be worked out.
	Unread Reason = "unread"
)

// Measure is one figure behind the score.
type Measure struct {
	// Why is empty when the figure counts, and Err what went wrong when it is Unread.
	Why Reason
	Err error
	// Missing lists the currencies, sorted, of amounts that are left out.
	Missing []string
	// Value is in whole percent, in tenths of a month for Reserve and in tenths of a percent for Worth.
	// It never reads as the target, or as nothing, when it is not.
	Value int
	// Met reports whether it is good.
	Met bool
	// Short is the least amount that would make it good: more of Left, Cash and Net, less of Payment and
	// Owed. It is zero when the figure is good, when no amount alone would do, and for Budgets.
	Short money.Money
}

func (m *Measure) fail(err error) {
	if err != nil && m.Err == nil {
		m.Why, m.Err, m.Met, m.Value, m.Short = Unread, err, false, 0, money.Money{}
	}
}

// Amount is what one account or budget contributes, in the base currency.
type Amount struct {
	ID, Name string
	Amount   money.Money
	// Known is false when nobody entered it. Limit is that of a card.
	Known bool
	Limit money.Money
}

// Measures are the six figures on one day, with what they are made of.
type Measures struct {
	Day     time.Time
	Typical cashflow.TypicalMonth

	Kept, Reserve, Payments, Budgets, Cards, Worth Measure

	// Left is what is kept in an average month.
	Left money.Money
	// Cash is what can be spent, and Funds the accounts it is in, largest first.
	Cash  money.Money
	Funds []Amount
	// Payment is what goes to Debts in a month.
	Payment money.Money
	Debts   []Amount
	// Held budgets of Limited were kept, and Over went over. Prior reports that these are the budgets of
	// the month before, because this one has just started. Month is the day they were looked at.
	Held, Limited int
	Over          []Amount
	Prior         bool
	Month         time.Time
	// Owed is what is owed on the cards with a limit, and Limits what those come to.
	Owed, Limits money.Money
	Lines        []Amount
	// Net is what the household is worth, and Before what it was at the start of Since.
	Before, Net money.Money
	Since       time.Time
}

const (
	// averageMonths is how many whole months an average month is taken from.
	averageMonths = 3
	// worthMonths is how many months, the current one included, net worth is followed.
	worthMonths = 6
)

// MeasureOn works out the figures at the end of a day. closed says that the day is the last of its
// month and over, so that the month counts as a whole one. A figure that cannot be worked out is
// Unread and leaves the others alone.
func MeasureOn(records Records, day time.Time, closed bool) Measures {
	day = dateutil.DayStart(day)
	rates := records.View.Rates
	zero := money.Zero(rates.Base)
	m := gauge{rates: rates, Measures: Measures{
		Day: day, Left: zero, Cash: zero, Payment: zero, Owed: zero, Limits: zero, Before: zero, Net: zero,
	}}
	through := day
	if closed {
		through = day.AddDate(0, 0, 1)
	}
	inUse := slices.DeleteFunc(slices.Clone(records.Accounts), func(a domain.Account) bool { return a.Archived })
	var err error
	if m.Typical, err = cashflow.Typical(records.refunded(), inUse, rates, through, averageMonths); err != nil {
		for _, measure := range []*Measure{&m.Kept, &m.Reserve, &m.Payments} {
			measure.fail(err)
		}
	}
	held := balancesOn(inUse, records.View.Transactions, rates, day)
	m.measureKept()
	m.measureReserve(held)
	m.measurePayments(held)
	m.measureBudgets(records, closed)
	m.measureCards(held)
	m.measureWorth(inUse, records.View.Transactions)
	return m.Measures
}

// gauge is a set of measures in the making.
type gauge struct {
	Measures
	rates currency.Rates
}

func (r Records) refunded() budgeting.NettedLedger {
	if r.View.Ledger != nil {
		return *r.View.Ledger
	}
	return budgeting.NewNettedLedger(r.View.Transactions)
}

// holding is what is in an account in the base currency; what is owed is negative.
type holding struct {
	account domain.Account
	amount  money.Money
	rated   bool
	err     error
}

func balancesOn(accounts []domain.Account, transactions []domain.Transaction, rates currency.Rates, day time.Time) []holding {
	// An account that does not add up is missing from the balances, and only its own figures fail.
	balances, failed := ledger.BalancesThrough(accounts, transactions, day)
	out := make([]holding, 0, len(accounts))
	for _, account := range accounts {
		h := holding{account: account, rated: rates.Has(account.Currency)}
		balance, ok := balances[account.ID]
		if !ok {
			h.err = fmt.Errorf("balance of account %s: %w", account.ID, cmp.Or(failed, errNoBalance))
		} else if h.rated {
			if h.amount, h.err = balance.Mul(account.InflowSign()); h.err == nil {
				h.amount, h.err = rates.Convert(h.amount, rates.Base)
			}
		}
		out = append(out, h)
	}
	return out
}

var errNoBalance = errors.New("it is not known")

// Inputs turns the measures into what Evaluate judges. With partial, a figure counts without the
// amounts that have no exchange rate; a caller that does so has to name them, from Missing. Without
// it, such a figure is unavailable.
func (m Measures) Inputs(partial bool) Inputs {
	in := Inputs{Unavailable: map[string]error{}, Skipped: map[string]bool{}, BudgetAdherenceWindow: WindowCurrentPeriod}
	in.TooSoon = !m.Typical.Known() && m.Kept.Why != Unread
	counts := func(key string, measure Measure) bool {
		switch {
		case measure.Why == Unread:
			in.Unavailable[key] = fmt.Errorf("health %s: %w", key, measure.Err)
		case len(measure.Missing) > 0 && (!partial || measure.Why == NoRate):
			in.Unavailable[key] = fmt.Errorf("health %s: %w: %s", key, currency.ErrUnknownRate, strings.Join(measure.Missing, ", "))
		}
		in.Skipped[key] = measure.Why != ""
		return in.Unavailable[key] == nil && measure.Why == ""
	}
	if counts("savings", m.Kept) {
		in.SavingsRatePct, in.Overspent = m.Kept.Value, m.Left.IsNegative()
	}
	if counts("debt", m.Payments) {
		in.ObligationRatioPct, in.HasLiabilities = m.Payments.Value, len(m.Debts) > 0
	}
	in.HasIncome = m.Typical.Income.IsPositive()
	in.SpentOnly = !in.HasIncome && m.Typical.Known()
	if counts("emergency", m.Reserve) {
		in.EmergencyMonths, in.HasLiquidData = float64(m.Reserve.Value)/10, true
	}
	if counts("budget", m.Budgets) {
		in.BudgetAdherencePct, in.HasBudgets = m.Budgets.Value, true
	}
	if m.Prior {
		in.BudgetAdherenceWindow = WindowPriorPeriod
	}
	if counts("utilization", m.Cards) {
		in.AggUtilizationPct, in.HasCredit = m.Cards.Value, true
	}
	if counts("nw-trend", m.Worth) {
		in.NWTrendPct, in.HasNWTrend = float64(m.Worth.Value)/10, true
	}
	return in
}
