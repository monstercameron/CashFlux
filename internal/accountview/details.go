// SPDX-License-Identifier: MIT

package accountview

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/acctproject"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// historyPoint is one transaction of an account. Whole seconds are enough, because the days that it is
// compared with begin on one.
type historyPoint struct {
	second int64
	amount int64
}

// History prepares one account's immutable chronological balance index. Callers
// can request individual chart windows without filtering and sorting again.
// Its arithmetic preserves accountflow.BalanceSeries, including imported rows
// excluded from reports and transactions stored in a different currency.
type History struct {
	points []historyPoint
	sums   []int64 // opening balance, then the balance after each ordered point
	first  time.Time
	// overflowed is set when a running balance did not fit in int64 and wrapped.
	overflowed bool
}

// PrepareHistory copies and indexes an account's dated amounts once. Like
// accountflow.BalanceSeries, it keeps the legacy raw-minor-unit arithmetic, which
// wraps on overflow; Overflowed reports when that happened, and hosts must also
// verify the exact ledger balance before displaying its series.
func PrepareHistory(account domain.Account, transactions []domain.Transaction) *History {
	return PrepareHistories([]domain.Account{account}, transactions)[0]
}

// moment is when a transaction is dated, and its place in the list.
type moment struct {
	second int64
	nano   int32
	at     int32
}

// PrepareHistories is PrepareHistory for several accounts. It reads the transactions once and copies
// none of them. The histories are in the order of the accounts.
func PrepareHistories(accounts []domain.Account, transactions []domain.Transaction) []*History {
	places := make(map[string]int, len(accounts))
	for _, account := range accounts {
		if _, ok := places[account.ID]; !ok {
			places[account.ID] = len(places)
		}
	}
	const elsewhere = -1
	placeOf := make([]int32, len(transactions))
	starts := make([]int, len(places)+1)
	for i := range transactions {
		placeOf[i] = elsewhere
		if place, ok := places[transactions[i].AccountID]; ok {
			placeOf[i] = int32(place) // #nosec G115 -- no household has 2^31 accounts.
			starts[place+1]++
		}
	}
	for place := range len(places) {
		starts[place+1] += starts[place]
	}
	moments := make([]moment, starts[len(places)])
	next := slices.Clone(starts)
	for i := range transactions {
		if place := placeOf[i]; place != elsewhere {
			date := transactions[i].Date
			moments[next[place]] = moment{second: date.Unix(), nano: int32(date.Nanosecond()), at: int32(i)} // #nosec G115 -- nanoseconds are below 1e9, and no household has 2^31 transactions.
			next[place]++
		}
	}
	out := make([]*History, len(accounts))
	for i, account := range accounts {
		place := places[account.ID]
		out[i] = historyOf(account, transactions, moments[starts[place]:starts[place+1]])
	}
	return out
}

// historyOf puts the transactions of an account in order: by their time, then by id, then as listed.
func historyOf(account domain.Account, transactions []domain.Transaction, mine []moment) *History {
	slices.SortFunc(mine, func(a, b moment) int {
		if a.second != b.second {
			return cmp.Compare(a.second, b.second)
		}
		if a.nano != b.nano {
			return cmp.Compare(a.nano, b.nano)
		}
		return cmp.Or(cmp.Compare(transactions[a.at].ID, transactions[b.at].ID), cmp.Compare(a.at, b.at))
	})
	h := &History{points: make([]historyPoint, len(mine)), sums: make([]int64, len(mine)+1), first: firstDay(transactions, mine)}
	h.sums[0] = account.OpeningBalance.Amount
	for i, m := range mine {
		var amount int64
		if counted := transactions[m.at].Amount; ledger.Countable(account, counted) {
			amount = counted.Amount
		}
		h.points[i] = historyPoint{second: m.second, amount: amount}
		sum, err := money.Add(h.sums[i], amount)
		if err != nil {
			h.overflowed = true
			sum = h.sums[i] + amount
		}
		h.sums[i+1] = sum
	}
	return h
}

// firstDay is the earliest calendar day of transactions in order of time. Two of them can be on days in
// the other order, when they were dated in different places, but not when they are two days apart.
func firstDay(transactions []domain.Transaction, inOrder []moment) time.Time {
	const twoDays = 2 * 24 * 60 * 60
	var first time.Time
	var latest int64
	for _, m := range inOrder {
		date := transactions[m.at].Date
		if date.IsZero() {
			continue
		}
		if !first.IsZero() && m.second > latest {
			break
		}
		if first.IsZero() {
			latest = m.second + twoDays
		}
		if day := dateutil.CalendarDayUTC(date); !day.IsZero() && (first.IsZero() || day.Before(first)) {
			first = day
		}
	}
	return first
}

// FirstDay returns the day of the account's first transaction, or false when it has none with a date.
func (h *History) FirstDay() (time.Time, bool) { return h.first, !h.first.IsZero() }

// Overflowed reports whether any running balance exceeded the int64 range. The
// series values after that point are wrapped and must not be displayed.
func (h *History) Overflowed() bool { return h != nil && h.overflowed }

// Series returns the same end-of-day points as accountflow.BalanceSeries. Only
// the requested window is allocated; the prepared index is never modified.
func (h *History) Series(asOf time.Time, days int) []int64 {
	if days <= 0 {
		return nil
	}
	first := dateutil.DayStart(asOf).AddDate(0, 0, -(days - 1))
	out := make([]int64, days)
	i := sort.Search(len(h.points), func(i int) bool { return h.points[i].second >= first.AddDate(0, 0, 1).Unix() })
	for d := range out {
		end := first.AddDate(0, 0, d+1).Unix()
		for i < len(h.points) && h.points[i].second < end {
			i++
		}
		out[d] = h.sums[i]
	}
	return out
}

// ProjectionInputs indexes recurring rows once for an entire account snapshot.
// It preserves ProjectAccount's existing occurrence and raw account-currency
// conventions; the prepared exact ledger balance is supplied separately.
type ProjectionInputs struct{ byAccount map[string][]domain.Recurring }

// ProjectionWindow holds one independently checked recurring projection.
// Err is nil for both valid projections and valid no-flow windows; Projection.Known
// distinguishes those cases from a forecast with drivers.
type ProjectionWindow struct {
	Projection acctproject.Projection
	Err        error
}

type projectionOccurrence struct {
	acctproject.Driver
	Currency string
}

// PrepareProjectionInputs copies the recurring rows that can move an account's
// cash into an immutable account index. Zero-amount rows, paused rows and
// services are skipped, as services.MonthlyTotal and safespend skip them: a
// service is never auto-posted and stays out of forecasts.
func PrepareProjectionInputs(recurring []domain.Recurring) ProjectionInputs {
	p := ProjectionInputs{byAccount: make(map[string][]domain.Recurring)}
	for _, row := range recurring {
		if !row.Amount.IsZero() && row.Active() && !row.Service {
			p.byAccount[row.AccountID] = append(p.byAccount[row.AccountID], row)
		}
	}
	return p
}

// Project expands only this account's recurring occurrences and applies them to
// balance exactly as given; ProjectFor normalises a liability's stored balance first. Occurrences are
// selected by calendar day, so a bill due at any time today is in the window
// whatever time of day asOf carries, and a bill whose next due date has already
// passed lands today, as acctproject.Project treats an overdue flow.
func (p ProjectionInputs) Project(accountID string, balance money.Money, asOf time.Time, horizonDays int) (acctproject.Projection, error) {
	drivers := p.occurrences(accountID, asOf, horizonDays)
	return projectWindow(balance, asOf, drivers, horizonDays)
}

// ProjectFor projects an account in the stated convention (positive is money you
// have, negative is money you owe): the stored balance of a liability is
// normalised through reconcile.Stated with the account's own LiabilitySign
// before the recurring flows are applied. A card holding +500 owed therefore
// starts at -500 and a -600 charge takes it to -1,100, where Project would start
// from the raw +500. An asset projects exactly as Project does.
func (p ProjectionInputs) ProjectFor(account domain.Account, balance money.Money, asOf time.Time, horizonDays int) (acctproject.Projection, error) {
	return p.Project(account.ID, statedStart(account, balance), asOf, horizonDays)
}

// ProjectPairFor is ProjectPair with the starting balance normalised as in
// ProjectFor.
func (p ProjectionInputs) ProjectPairFor(account domain.Account, balance money.Money, asOf time.Time, firstHorizonDays, secondHorizonDays int) (ProjectionWindow, ProjectionWindow) {
	return p.ProjectPair(account.ID, statedStart(account, balance), asOf, firstHorizonDays, secondHorizonDays)
}

func statedStart(account domain.Account, balance money.Money) money.Money {
	balance.Amount = reconcile.Stated(balance.Amount, reconcile.ConventionFor(account))
	return balance
}

// ProjectPair expands an account's recurring occurrences once through the longer
// requested horizon, then filters each window against its own last calendar day
// so occurrences past a shorter window's end do not leak in from the longer one.
// The two returned projections follow the order of the requested horizons.
func (p ProjectionInputs) ProjectPair(accountID string, balance money.Money, asOf time.Time, firstHorizonDays, secondHorizonDays int) (ProjectionWindow, ProjectionWindow) {
	maxHorizon := max(firstHorizonDays, secondHorizonDays)
	drivers := p.occurrences(accountID, asOf, maxHorizon)
	firstProjection, firstErr := projectWindow(balance, asOf, drivers, firstHorizonDays)
	secondProjection, secondErr := projectWindow(balance, asOf, drivers, secondHorizonDays)
	first := ProjectionWindow{Projection: firstProjection, Err: firstErr}
	second := ProjectionWindow{Projection: secondProjection, Err: secondErr}
	return first, second
}

// secondsPerDay converts the difference of two UTC-midnight Unix times to days.
// Subtracting Unix seconds, unlike time.Time.Sub, does not saturate for dates
// more than about 292 years apart, such as a zero NextDue.
const secondsPerDay = 24 * 60 * 60

// maxCadenceSteps bounds the stepping loops so a misconfigured cadence cannot spin.
const maxCadenceSteps = 5000

func (p ProjectionInputs) occurrences(accountID string, asOf time.Time, horizonDays int) []projectionOccurrence {
	if horizonDays <= 0 {
		return nil
	}
	startDay := dateutil.DayStart(asOf)
	endDay := startDay.AddDate(0, 0, horizonDays)
	var drivers []projectionOccurrence
	for _, row := range p.byAccount[accountID] {
		for _, due := range occurrenceDates(row, startDay, endDay) {
			drivers = append(drivers, projectionOccurrence{
				Driver:   acctproject.Driver{Label: row.Label, Date: due, Amount: row.Amount.Amount},
				Currency: row.Amount.Currency,
			})
		}
	}
	return drivers
}

// occurrenceDates lists the dates a recurring row falls due in [startDay, endDay],
// both UTC-midnight calendar days. A NextDue before startDay is overdue and is
// listed once, at its own date, which acctproject lands on the start day; the
// cadence is then fast-forwarded to its first occurrence on or after startDay, so
// a bill overdue by any length of time still projects its future occurrences.
// Month-based cadences step from the original day of the month, clamped per
// month, so a bill due on the 31st returns to the 31st after a short month.
//
// A payment that was put on another day is listed on that one.
func occurrenceDates(row domain.Recurring, startDay, endDay time.Time) []time.Time {
	out := slices.DeleteFunc(rhythmDates(row, startDay, endDay), row.MovedAway)
	for _, moved := range row.MovedIn(time.Time{}, endDay.AddDate(0, 0, 1).Add(-1)) {
		out = append(out, moved.Day)
	}
	return out
}

func rhythmDates(row domain.Recurring, startDay, endDay time.Time) []time.Time {
	due := row.NextDue
	var out []time.Time
	if dateutil.DayStart(due).Before(startDay) {
		out = append(out, due)
		var ok bool
		if due, ok = firstOnOrAfter(row, due, startDay); !ok {
			return out
		}
	}
	for i := 0; i < maxCadenceSteps && !dateutil.DayStart(due).After(endDay); i++ {
		out = append(out, due)
		next := row.DueAfter(due)
		if !next.After(due) {
			break
		}
		due = next
	}
	return out
}

// firstOnOrAfter returns the first occurrence after due whose calendar day is on
// or after startDay. Fixed-length cadences jump there arithmetically; the rest
// step. ok is false when the cadence never reaches startDay.
func firstOnOrAfter(row domain.Recurring, due, startDay time.Time) (time.Time, bool) {
	if length := fixedCadenceDays(row.Cadence); length > 0 {
		gap := int((startDay.Unix() - dateutil.DayStart(due).Unix()) / secondsPerDay)
		steps := (gap + length - 1) / length
		return due.AddDate(0, 0, steps*length), true
	}
	for i := 0; i < maxCadenceSteps; i++ {
		next := row.DueAfter(due)
		if !next.After(due) {
			return time.Time{}, false
		}
		due = next
		if !dateutil.DayStart(due).Before(startDay) {
			return due, true
		}
	}
	return time.Time{}, false
}

// fixedCadenceDays is the constant length in days of a day-based cadence, or 0
// for the cadences that follow the calendar.
func fixedCadenceDays(c domain.RecurringCadence) int {
	return c.Days()
}

func projectWindow(start money.Money, asOf time.Time, drivers []projectionOccurrence, horizonDays int) (acctproject.Projection, error) {
	if horizonDays <= 0 {
		return acctproject.Project(start.Amount, asOf, nil, horizonDays)
	}
	endDay := dateutil.DayStart(asOf).AddDate(0, 0, horizonDays)
	withinWindow := make([]acctproject.Driver, 0, len(drivers))
	for _, driver := range drivers {
		if !dateutil.DayStart(driver.Driver.Date).After(endDay) {
			if driver.Currency != start.Currency {
				return acctproject.Projection{}, fmt.Errorf("%w: recurring %q is %s, account is %s", money.ErrCurrencyMismatch, driver.Driver.Label, driver.Currency, start.Currency)
			}
			withinWindow = append(withinWindow, driver.Driver)
		}
	}
	return acctproject.Project(start.Amount, asOf, withinWindow, horizonDays)
}
