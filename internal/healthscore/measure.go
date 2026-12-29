// SPDX-License-Identifier: MIT

package healthscore

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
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

// Between returns the refunded transactions in [start, end). When PrepareIndex covers start it
// slices the month index directly (zero allocations for whole calendar months); otherwise it
// filters the full refunded ledger.
func (r Records) Between(start, end time.Time) []domain.Transaction {
	if r.byMonth.covers(start) {
		return r.byMonth.between(start, end)
	}
	return within(r.refunded(), start, end)
}

func within(txns []domain.Transaction, start, end time.Time) []domain.Transaction {
	var out []domain.Transaction
	for i := range txns {
		if d := txns[i].Date; !d.Before(start) && d.Before(end) {
			out = append(out, txns[i])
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
	// Used are the same exactly, for the part of the limits that is used.
	Used  carduse.Total
	Lines []Amount
	// Net is what the household is worth, and Before what it was at the start of Since.
	Before, Net money.Money
	Since       time.Time
}

// Of returns the measure behind a factor, by the key that the factor has in Evaluate.
func (m Measures) Of(key string) Measure {
	return map[string]Measure{
		"savings": m.Kept, "emergency": m.Reserve, "debt": m.Payments, "budget": m.Budgets, "utilization": m.Cards, "nw-trend": m.Worth,
	}[key]
}

const (
	// averageMonths is how many whole months an average month is taken from.
	averageMonths = 3
	// worthMonths is how many months, the current one included, net worth is followed.
	worthMonths = 6
)

// DayPoint is one day to measure, and whether that day ends a closed month.
type DayPoint struct {
	Day    time.Time
	Closed bool
}

// MeasureSeries works out the figures for multiple days at once, reusing the monthly cashflow
// summaries, narrowed budget transaction slices, and a single balancesheet.Series sweep across all
// points. Results match calling MeasureOn separately for each point.
func MeasureSeries(records Records, points []DayPoint) []Measures {
	if len(points) == 0 {
		return nil
	}
	records = records.netted()
	inUse, rates := records.inUse(), records.View.Rates
	firstWhole, haveFirst := cashflow.FirstWholeMonth(records.refunded())
	shared := &seriesCache{
		records:    records,
		inUse:      inUse,
		rates:      rates,
		firstWhole: firstWhole,
		haveFirst:  haveFirst,
		typical:    map[time.Time]monthSummary{},
		windows:    map[periodWindow][]domain.Transaction{},
		budgets:    buildSeriesBudgets(records),
		worthByDay: buildWorthCache(inUse, records.View.Transactions, rates, points),
		heldByDay:  buildBalancesCache(inUse, records.View.Transactions, rates, points),
	}
	out := make([]Measures, len(points))
	for i, pt := range points {
		out[i] = measureWith(records, pt.Day, pt.Closed, shared)
	}
	return out
}

type monthSummary struct {
	flow    cashflow.MonthFlow
	missing []string
	err     error
}

type worthPair struct {
	before, net money.Money
	missing     []string
	since       time.Time
	short, noFX bool
}

type seriesCache struct {
	records    Records
	inUse      []domain.Account
	rates      currency.Rates
	firstWhole time.Time
	haveFirst  bool
	typical    map[time.Time]monthSummary
	cardRows   []domain.Transaction // see onCards
	windows    map[periodWindow][]domain.Transaction
	budgets    *seriesBudgets
	worthByDay map[time.Time]worthPair
	heldByDay  map[time.Time][]holding
}

func (c *seriesCache) summary(month time.Time) monthSummary {
	if hit, ok := c.typical[month]; ok {
		return hit
	}
	txns := []domain.Transaction(c.records.refunded())
	if c.records.byMonth.covers(month) {
		txns = c.records.byMonth.between(month, dateutil.AddMonths(month, 1))
	}
	flow, missing, err := cashflow.MonthSummary(txns, c.inUse, c.rates, month)
	hit := monthSummary{flow: flow, missing: missing, err: err}
	c.typical[month] = hit
	return hit
}

func (c *seriesCache) typicalFor(through time.Time) (cashflow.TypicalMonth, error) {
	end := dateutil.MonthStart(through)
	start := dateutil.AddMonths(end, -averageMonths)
	if !c.haveFirst || !c.firstWhole.Before(end) {
		zero := money.Zero(c.rates.Base)
		return cashflow.TypicalMonth{Income: zero, Spending: zero, Cost: zero}, nil
	}
	if c.firstWhole.After(start) {
		start = c.firstWhole
	}
	var flows []cashflow.MonthFlow
	var missing []string
	for month := start; month.Before(end); month = dateutil.AddMonths(month, 1) {
		part := c.summary(month)
		if part.err != nil {
			return cashflow.TypicalMonth{}, part.err
		}
		flows = append(flows, part.flow)
		missing = append(missing, part.missing...)
	}
	off, err := cashflow.PaidOffCards(c.onCards(), c.inUse, c.rates, start, end, c.records.onCards())
	if err != nil {
		return cashflow.TypicalMonth{}, err
	}
	return cashflow.AverageMonths(flows, missing, off, c.rates.Base)
}

// onCards returns the entries of the cards, which are looked for once for all months.
func (c *seriesCache) onCards() []domain.Transaction {
	if c.cardRows != nil {
		return c.cardRows
	}
	cards := map[string]bool{}
	for _, a := range c.inUse {
		cards[a.ID] = accountkind.OfType(a.Type) == accountkind.Cards
	}
	c.cardRows = []domain.Transaction{}
	refunded := c.records.refunded()
	for i := range refunded {
		if cards[refunded[i].AccountID] {
			c.cardRows = append(c.cardRows, refunded[i])
		}
	}
	return c.cardRows
}

func buildWorthCache(inUse []domain.Account, txns []domain.Transaction, rates currency.Rates, points []DayPoint) map[time.Time]worthPair {
	counted := ledger.Convertible(inUse, rates)
	first, ok := ledger.FirstDay(counted, txns)
	var cutoffs []time.Time
	seen := map[time.Time]bool{}
	addCut := func(t time.Time) {
		if !seen[t] {
			seen[t] = true
			cutoffs = append(cutoffs, t)
		}
	}
	for _, pt := range points {
		day := dateutil.DayStart(pt.Day)
		since := dateutil.AddMonths(dateutil.MonthStart(day), 1-worthMonths)
		if ok && !first.After(since) {
			addCut(since)
			addCut(day.AddDate(0, 0, 1))
		}
	}
	var byCut map[time.Time]int64
	if len(cutoffs) > 0 {
		pts, err := balancesheet.Series(counted, txns, cutoffs, rates)
		if err != nil {
			return nil // fall back to per-point measureWorth to preserve per-point errors
		}
		byCut = make(map[time.Time]int64, len(pts))
		for _, p := range pts {
			byCut[p.At] = p.NetMinor
		}
	}
	out := make(map[time.Time]worthPair, len(points))
	for _, pt := range points {
		day := dateutil.DayStart(pt.Day)
		since := dateutil.AddMonths(dateutil.MonthStart(day), 1-worthMonths)
		miss, err := balancesheet.MissingOver(inUse, txns, []time.Time{since, day.AddDate(0, 0, 1)}, rates)
		if err != nil {
			return nil // as above
		}
		if noFX := len(counted) == 0 && len(miss.Net) > 0; noFX || !ok || first.After(since) {
			out[day] = worthPair{missing: miss.Net, since: since, noFX: noFX, short: !noFX}
			continue
		}
		out[day] = worthPair{
			before:  money.New(byCut[since], rates.Base),
			net:     money.New(byCut[day.AddDate(0, 0, 1)], rates.Base),
			missing: miss.Net,
			since:   since,
		}
	}
	return out
}

// MeasureKeptFromTypical works out only the Kept (savings rate) measure from a precomputed
// cashflow.TypicalMonth, matching MeasureKept without rescanning transactions.
func MeasureKeptFromTypical(typical cashflow.TypicalMonth, rates currency.Rates, day time.Time) Measures {
	m := newGauge(rates, day)
	m.Typical = typical
	m.measureKept()
	return m.Measures
}

// onCards is what tells the entries on cards apart.
func (r Records) onCards() cashflow.Cards {
	return cashflow.Cards{Bills: repay.CardBills(r.View.Given), Categories: r.View.Categories}
}

// MeasureKept works out only the Typical month and Kept (savings rate) measure, reusing the same
// rule as MeasureOn without computing balances, budgets, cards, or net worth history.
func MeasureKept(records Records, day time.Time, closed bool) Measures {
	m := newGauge(records.View.Rates, day)
	var err error
	if m.Typical, err = cashflow.Typical(records.refunded(), records.inUse(), m.rates, m.through(closed), averageMonths, records.onCards()); err != nil {
		m.Kept.fail(err)
		return m.Measures
	}
	m.measureKept()
	return m.Measures
}

// MeasureOn works out the figures at the end of a day. closed says that the day is the last of its
// month and over, so that the month counts as a whole one. A figure that cannot be worked out is
// Unread and leaves the others alone.
func MeasureOn(records Records, day time.Time, closed bool) Measures {
	return measureWith(records.netted(), day, closed, nil)
}

// measureWith takes from shared what several days have in common. It is nil for a single day.
func measureWith(records Records, day time.Time, closed bool, shared *seriesCache) Measures {
	m := newGauge(records.View.Rates, day)
	var inUse []domain.Account
	var err error
	if shared != nil {
		inUse = shared.inUse
		m.Typical, err = shared.typicalFor(m.through(closed))
	} else {
		inUse = records.inUse()
		m.Typical, err = cashflow.Typical(records.refunded(), inUse, m.rates, m.through(closed), averageMonths, records.onCards())
	}
	if err != nil {
		for _, measure := range []*Measure{&m.Kept, &m.Reserve, &m.Payments} {
			measure.fail(err)
		}
	}
	var held []holding
	if shared != nil && shared.heldByDay != nil {
		held = shared.heldByDay[m.Day]
	} else {
		held = balancesOn(inUse, records.View.Transactions, m.rates, m.Day)
	}
	m.measureKept()
	m.measureReserve(held)
	m.measurePayments(held, records.View.Recurring)
	m.measureBudgets(records, closed, shared)
	m.measureCards(held)
	if shared != nil && shared.worthByDay != nil {
		m.applyWorth(shared.worthByDay[m.Day])
	} else {
		m.measureWorth(inUse, records.View.Transactions)
	}
	return m.Measures
}

// gauge is a set of measures in the making.
type gauge struct {
	Measures
	rates currency.Rates
}

func newGauge(rates currency.Rates, day time.Time) gauge {
	zero := money.Zero(rates.Base)
	return gauge{rates: rates, Measures: Measures{
		Day: dateutil.DayStart(day), Left: zero, Cash: zero, Payment: zero, Owed: zero, Limits: zero, Before: zero, Net: zero,
	}}
}

// through is the day in whose month the average month ends: the next one when the month is over.
func (g *gauge) through(closed bool) time.Time {
	if closed {
		return g.Day.AddDate(0, 0, 1)
	}
	return g.Day
}

func (r Records) refunded() budgeting.NettedLedger {
	if r.View.Ledger != nil {
		return *r.View.Ledger
	}
	return budgeting.NewNettedLedger(r.View.Transactions)
}

// netted keeps the refunded ledger, which is then worked out only once.
func (r Records) netted() Records {
	refunded := r.refunded()
	r.View.Ledger = &refunded
	return r
}

func (r Records) inUse() []domain.Account {
	return slices.DeleteFunc(slices.Clone(r.Accounts), func(a domain.Account) bool { return a.Archived })
}

// holding is what is in an account in the base currency; what is owed is negative.
type holding struct {
	account domain.Account
	stated  money.Money // the balance as a person reads it, in the currency of the account
	amount  money.Money // the same in the main currency
	rated   bool
	err     error
}

func buildBalancesCache(accounts []domain.Account, transactions []domain.Transaction, rates currency.Rates, points []DayPoint) map[time.Time][]holding {
	if len(points) == 0 {
		return nil
	}
	days := make([]time.Time, 0, len(points))
	for _, pt := range points {
		days = append(days, dateutil.DayStart(pt.Day))
	}
	slices.SortFunc(days, func(a, b time.Time) int { return a.Compare(b) })
	days = slices.Compact(days)

	idxByAcct := make(map[string]int, len(accounts))
	opening := make([]int64, len(accounts))
	for i, a := range accounts {
		if a.OpeningBalance.Currency != "" && a.OpeningBalance.Currency != a.Currency {
			return nil // preserve exact per-account error semantics via balancesOn
		}
		idxByAcct[a.ID] = i
		opening[i] = a.OpeningBalance.Amount
	}
	deltas := make([][]int64, len(accounts))
	for i := range accounts {
		deltas[i] = make([]int64, len(days))
	}
	for i := range transactions {
		t := &transactions[i]
		ai, ok := idxByAcct[t.AccountID]
		if !ok {
			continue
		}
		if t.Amount.Currency != accounts[ai].Currency {
			return nil
		}
		txDay := dateutil.CalendarDayUTC(t.Date)
		di, _ := slices.BinarySearchFunc(days, txDay, func(d, target time.Time) int { return d.Compare(target) })
		if di >= len(days) {
			continue
		}
		next, err := money.Add(deltas[ai][di], t.Amount.Amount)
		if err != nil {
			return nil
		}
		deltas[ai][di] = next
	}
	running := slices.Clone(opening)
	out := make(map[time.Time][]holding, len(days))
	for di, day := range days {
		held := make([]holding, len(accounts))
		for ai, a := range accounts {
			next, err := money.Add(running[ai], deltas[ai][di])
			if err != nil {
				return nil
			}
			running[ai] = next
			held[ai] = holdingOf(a, money.New(next, a.Currency), rates)
		}
		out[day] = held
	}
	return out
}

func balancesOn(accounts []domain.Account, transactions []domain.Transaction, rates currency.Rates, day time.Time) []holding {
	// An account that does not add up is missing from the balances, and only its own figures fail.
	balances, failed := ledger.BalancesThrough(accounts, transactions, day)
	out := make([]holding, 0, len(accounts))
	for _, account := range accounts {
		balance, ok := balances[account.ID]
		if !ok {
			out = append(out, holding{account: account, err: fmt.Errorf("balance of account %s: %w", account.ID, cmp.Or(failed, errNoBalance))})
			continue
		}
		out = append(out, holdingOf(account, balance, rates))
	}
	return out
}

// holdingOf values the balance of an account. Nothing is worth nothing, whatever the exchange rate.
func holdingOf(account domain.Account, balance money.Money, rates currency.Rates) holding {
	h := holding{account: account, rated: true, stated: money.Zero(account.Currency), amount: money.Zero(rates.Base)}
	switch {
	case balance.IsZero():
	case !rates.Has(account.Currency):
		h.rated = false
	default:
		if h.stated, h.err = balance.Mul(account.InflowSign()); h.err == nil {
			h.amount, h.err = rates.Convert(h.stated, rates.Base)
		}
	}
	return h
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
