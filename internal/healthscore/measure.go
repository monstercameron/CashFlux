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

// Between returns the refunded transactions in [start, end). When PrepareIndex covers start it
// slices the month index directly (zero allocations for whole calendar months); otherwise it
// filters the full refunded ledger.
func (r Records) Between(start, end time.Time) []domain.Transaction {
	if r.byMonth != nil && (r.byMonth.since.IsZero() || !start.Before(r.byMonth.since)) {
		return r.byMonth.between(start, end)
	}
	all := r.refunded()
	var out []domain.Transaction
	for i := range all {
		d := all[i].Date
		if !d.Before(start) && d.Before(end) {
			out = append(out, all[i])
		}
	}
	return out
}

type yearMonth struct {
	year  int
	month time.Month
}

func (a yearMonth) cmp(b yearMonth) int {
	if a.year != b.year {
		return cmp.Compare(a.year, b.year)
	}
	return cmp.Compare(a.month, b.month)
}

type monthSpan struct {
	ym    yearMonth
	start int
	end   int
}

// monthIndex stores transactions >= since in one contiguous slice grouped by calendar month,
// so any whole-month window [start, end) is returned as a zero-copy subslice.
type monthIndex struct {
	since time.Time
	flat  []domain.Transaction
	spans []monthSpan // sorted by ym
}

func buildMonthIndex(txns []domain.Transaction, since time.Time) *monthIndex {
	idx := &monthIndex{since: since}
	total := 0
	minYM, maxYM := yearMonth{}, yearMonth{}
	for i := range txns {
		d := txns[i].Date
		if !since.IsZero() && d.Before(since) {
			continue
		}
		y, m, _ := d.Date()
		ym := yearMonth{y, m}
		if total == 0 {
			minYM, maxYM = ym, ym
		} else {
			if ym.cmp(minYM) < 0 {
				minYM = ym
			}
			if ym.cmp(maxYM) > 0 {
				maxYM = ym
			}
		}
		total++
	}
	if total == 0 {
		return idx
	}
	baseOrd := minYM.year*12 + int(minYM.month) - 1
	spanLen := maxYM.year*12 + int(maxYM.month) - 1 - baseOrd + 1
	// Guard against extreme bogus dates (e.g., year 0001..9999) by falling back to map-based indexing.
	if spanLen <= 0 || spanLen > 2400 {
		return buildMonthIndexMap(txns, since)
	}
	counts := make([]int, spanLen)
	for i := range txns {
		d := txns[i].Date
		if !since.IsZero() && d.Before(since) {
			continue
		}
		y, m, _ := d.Date()
		counts[y*12+int(m)-1-baseOrd]++
	}
	nonEmpty := 0
	for _, n := range counts {
		if n > 0 {
			nonEmpty++
		}
	}
	idx.spans = make([]monthSpan, 0, nonEmpty)
	cursor := make([]int, spanLen)
	offset := 0
	for k, n := range counts {
		if n == 0 {
			continue
		}
		ord := baseOrd + k
		ym := yearMonth{year: ord / 12, month: time.Month(ord%12 + 1)}
		idx.spans = append(idx.spans, monthSpan{ym: ym, start: offset, end: offset + n})
		cursor[k] = offset
		offset += n
	}
	idx.flat = make([]domain.Transaction, total)
	for i := range txns {
		d := txns[i].Date
		if !since.IsZero() && d.Before(since) {
			continue
		}
		y, m, _ := d.Date()
		k := y*12 + int(m) - 1 - baseOrd
		pos := cursor[k]
		idx.flat[pos] = txns[i]
		cursor[k] = pos + 1
	}
	return idx
}

func buildMonthIndexMap(txns []domain.Transaction, since time.Time) *monthIndex {
	counts := make(map[yearMonth]int)
	total := 0
	for i := range txns {
		d := txns[i].Date
		if !since.IsZero() && d.Before(since) {
			continue
		}
		y, m, _ := d.Date()
		counts[yearMonth{y, m}]++
		total++
	}
	idx := &monthIndex{since: since}
	if total == 0 {
		return idx
	}
	keys := make([]yearMonth, 0, len(counts))
	for ym := range counts {
		keys = append(keys, ym)
	}
	slices.SortFunc(keys, func(a, b yearMonth) int { return a.cmp(b) })
	idx.spans = make([]monthSpan, len(keys))
	cursor := make(map[yearMonth]int, len(keys))
	offset := 0
	for i, ym := range keys {
		n := counts[ym]
		idx.spans[i] = monthSpan{ym: ym, start: offset, end: offset + n}
		cursor[ym] = offset
		offset += n
	}
	idx.flat = make([]domain.Transaction, total)
	for i := range txns {
		d := txns[i].Date
		if !since.IsZero() && d.Before(since) {
			continue
		}
		y, m, _ := d.Date()
		ym := yearMonth{y, m}
		pos := cursor[ym]
		idx.flat[pos] = txns[i]
		cursor[ym] = pos + 1
	}
	return idx
}

func isMonthStart(t time.Time) bool {
	return t.Day() == 1 && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0
}

func (idx *monthIndex) between(start, end time.Time) []domain.Transaction {
	if idx == nil || len(idx.spans) == 0 || !end.After(start) {
		return nil
	}
	sy, sm, _ := start.Date()
	ey, em, _ := end.Date()
	startYM := yearMonth{sy, sm}
	endYM := yearMonth{ey, em}
	// Exact whole calendar-month range: return contiguous flat subslice with zero allocations.
	if isMonthStart(start) && isMonthStart(end) {
		lo, _ := slices.BinarySearchFunc(idx.spans, startYM, func(s monthSpan, target yearMonth) int {
			return s.ym.cmp(target)
		})
		hi, _ := slices.BinarySearchFunc(idx.spans, endYM, func(s monthSpan, target yearMonth) int {
			return s.ym.cmp(target)
		})
		if lo >= hi {
			return nil
		}
		return idx.flat[idx.spans[lo].start:idx.spans[hi-1].end]
	}
	lo, _ := slices.BinarySearchFunc(idx.spans, startYM, func(s monthSpan, target yearMonth) int {
		return s.ym.cmp(target)
	})
	lastYM := endYM
	if isMonthStart(end) {
		lastYM = yearMonth{end.AddDate(0, 0, -1).Year(), end.AddDate(0, 0, -1).Month()}
	}
	total := 0
	for i := lo; i < len(idx.spans) && idx.spans[i].ym.cmp(lastYM) <= 0; i++ {
		sp := idx.spans[i]
		for j := sp.start; j < sp.end; j++ {
			d := idx.flat[j].Date
			if !d.Before(start) && d.Before(end) {
				total++
			}
		}
	}
	if total == 0 {
		return nil
	}
	out := make([]domain.Transaction, 0, total)
	for i := lo; i < len(idx.spans) && idx.spans[i].ym.cmp(lastYM) <= 0; i++ {
		sp := idx.spans[i]
		for j := sp.start; j < sp.end; j++ {
			d := idx.flat[j].Date
			if !d.Before(start) && d.Before(end) {
				out = append(out, idx.flat[j])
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
	inUse := slices.DeleteFunc(slices.Clone(records.Accounts), func(a domain.Account) bool { return a.Archived })
	rates := records.View.Rates
	refunded := records.refunded()
	firstWhole, haveFirst := cashflow.FirstWholeMonth(refunded)
	shared := &seriesCache{
		inUse:       inUse,
		rates:       rates,
		refunded:    refunded,
		firstWhole:  firstWhole,
		haveFirst:   haveFirst,
		typical:     map[time.Time]monthSummary{},
		periodCache: map[periodWindow][]domain.Transaction{},
		budgets:     buildSeriesBudgets(records),
		worthByDay:  buildWorthCache(inUse, records.View.Transactions, rates, points),
		heldByDay:   buildBalancesCache(inUse, records.View.Transactions, rates, points),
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
	inUse       []domain.Account
	rates       currency.Rates
	refunded    budgeting.NettedLedger
	firstWhole  time.Time
	haveFirst   bool
	typical     map[time.Time]monthSummary
	cardRows    []domain.Transaction // see onCards
	periodCache map[periodWindow][]domain.Transaction
	budgets     *seriesBudgets
	worthByDay  map[time.Time]worthPair
	heldByDay   map[time.Time][]holding
}

func (c *seriesCache) monthOf(records Records, month time.Time) monthSummary {
	if hit, ok := c.typical[month]; ok {
		return hit
	}
	txns := []domain.Transaction(c.refunded)
	if records.byMonth != nil && (records.byMonth.since.IsZero() || !month.Before(records.byMonth.since)) {
		txns = records.byMonth.between(month, dateutil.AddMonths(month, 1))
	}
	flow, missing, err := cashflow.MonthSummary(txns, c.inUse, c.rates, month)
	hit := monthSummary{flow: flow, missing: missing, err: err}
	c.typical[month] = hit
	return hit
}

func (c *seriesCache) typicalFor(records Records, through time.Time) (cashflow.TypicalMonth, error) {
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
		part := c.monthOf(records, month)
		if part.err != nil {
			return cashflow.TypicalMonth{}, part.err
		}
		flows = append(flows, part.flow)
		missing = append(missing, part.missing...)
	}
	off, err := cashflow.PaidOffCards(c.onCards(), c.inUse, c.rates, start, end)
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
	for i := range c.refunded {
		if cards[c.refunded[i].AccountID] {
			c.cardRows = append(c.cardRows, c.refunded[i])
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
	day = dateutil.DayStart(day)
	zero := money.Zero(rates.Base)
	m := gauge{rates: rates, Measures: Measures{
		Day: day, Typical: typical, Left: zero, Cash: zero, Payment: zero, Owed: zero, Limits: zero, Before: zero, Net: zero,
	}}
	m.measureKept()
	return m.Measures
}

// MeasureKept works out only the Typical month and Kept (savings rate) measure, reusing the same
// rule as MeasureOn without computing balances, budgets, cards, or net worth history.
func MeasureKept(records Records, day time.Time, closed bool) Measures {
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
	m.Typical, err = cashflow.Typical(records.refunded(), inUse, rates, through, averageMonths)
	if err != nil {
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
	return measureWith(records, day, closed, nil)
}

func measureWith(records Records, day time.Time, closed bool, shared *seriesCache) Measures {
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
	var inUse []domain.Account
	var err error
	if shared != nil {
		inUse = shared.inUse
		m.Typical, err = shared.typicalFor(records, through)
	} else {
		inUse = slices.DeleteFunc(slices.Clone(records.Accounts), func(a domain.Account) bool { return a.Archived })
		m.Typical, err = cashflow.Typical(records.refunded(), inUse, rates, through, averageMonths)
	}
	if err != nil {
		for _, measure := range []*Measure{&m.Kept, &m.Reserve, &m.Payments} {
			measure.fail(err)
		}
	}
	var held []holding
	if shared != nil && shared.heldByDay != nil {
		held = shared.heldByDay[day]
	} else {
		held = balancesOn(inUse, records.View.Transactions, rates, day)
	}
	m.measureKept()
	m.measureReserve(held)
	m.measurePayments(held, records.View.Recurring)
	var periodCache map[periodWindow][]domain.Transaction
	var budgets *seriesBudgets
	if shared != nil {
		periodCache = shared.periodCache
		budgets = shared.budgets
	}
	m.measureBudgetsWith(records, closed, periodCache, budgets)
	m.measureCards(held)
	if shared != nil && shared.worthByDay != nil {
		m.applyWorth(shared.worthByDay[day])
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

func (r Records) refunded() budgeting.NettedLedger {
	if r.View.Ledger != nil {
		return *r.View.Ledger
	}
	return budgeting.NewNettedLedger(r.View.Transactions)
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
