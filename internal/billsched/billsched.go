// SPDX-License-Identifier: MIT

// Package billsched aligns WHEN bills get paid with the pay cycle. Two honest,
// distinct levers:
//
//  1. CONSOLIDATION (the smart schedule): a due date is a deadline, not an
//     instruction — you can always pay EARLIER. The plan moves every movable
//     bill ONTO a payday at or before its due date, so scattered due dates
//     become clean per-paycheck buckets ("pay these on the 1st, these on the
//     15th"), balanced so every check carries a similar load and no check is
//     "free" (the one people overspend). Some bills necessarily jump into an
//     earlier paycheck than the one their due date belongs to — those are the
//     true PAY-AHEAD moves (Move.CycleAhead), fronted once; after that the
//     schedule repeats on the same cadence. Constraint: the plan never pushes
//     the projected low below the raw schedule's low (or below the configured
//     keep floor), and never schedules after the due date.
//
//  2. BILLER-SIDE SUGGESTIONS: moving a due date LATER — just past a payday —
//     is what genuinely lifts the low point, and only the biller can do it.
//     Suggest returns the shifts worth asking for, each with its measured gain.
//     Autopay bills (the biller pulls on the due date) can only be helped here.
//
// Deterministic and explainable: greedy placement over candidate paydays,
// scored by simulating the daily balance curve — no black boxes. Pure Go, no
// syscall/js.
package billsched

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	recurringview "github.com/monstercameron/CashFlux/internal/budgetview/recurring"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// IncomePerPayday converts active positive recurring income to the base
// currency, sums exact yearly amounts (rounded once at the end, #533), then
// scales to the pay cycle. Any cadence, FX, or arithmetic failure makes the
// result unavailable.
func IncomePerPayday(flows []domain.Recurring, rates currency.Rates, frequency string) (int64, error) {
	base := rates.Base
	if base == "" {
		base = "USD"
	}
	rates.Base = base
	var yearlyTotal, monthlyTotal int64
	allYearly := true
	for _, flow := range flows {
		if !flow.Active() || flow.Amount.Amount <= 0 {
			continue
		}
		var monthVal int64
		if yearly, yErr := money.Mul(flow.Amount.Amount, flow.Cadence.TimesAYear()); yErr == nil {
			convYear, err := rates.Convert(money.New(yearly, flow.Amount.Currency), base)
			if err != nil {
				return 0, fmt.Errorf("recurring income FX: %w", err)
			}
			month, err := money.MulDiv(convYear.Amount, 1, 12, money.RoundHalfAwayFromZero)
			if err != nil {
				return 0, fmt.Errorf("recurring income cadence: %w", err)
			}
			monthVal = month
			if allYearly {
				yearlyTotal, err = money.Add(yearlyTotal, convYear.Amount)
				if err != nil {
					allYearly = false
				}
			}
		} else {
			allYearly = false
			monthly, err := recurringview.MonthlyEquivalent(flow)
			if err != nil {
				return 0, fmt.Errorf("recurring income cadence: %w", err)
			}
			converted, err := rates.Convert(money.New(monthly, flow.Amount.Currency), base)
			if err != nil {
				return 0, fmt.Errorf("recurring income FX: %w", err)
			}
			monthVal = converted.Amount
		}
		var err error
		monthlyTotal, err = money.Add(monthlyTotal, monthVal)
		if err != nil {
			return 0, fmt.Errorf("recurring income total: %w", err)
		}
	}
	periods := int64(26)
	switch frequency {
	case "weekly":
		periods = 52
	case "semimonthly":
		periods = 24
	case "monthly":
		periods = 12
	}
	if allYearly {
		if periods == 12 {
			return money.MulDiv(yearlyTotal, 1, 12, money.RoundHalfAwayFromZero)
		}
		return money.MulDiv(yearlyTotal, 1, periods, money.RoundTowardZero)
	}
	return money.MulDiv(monthlyTotal, 12, periods, money.RoundTowardZero)
}

// Prepare converts bill occurrences and spendable cash balances into
// rates.Base for Optimize. Bills or liquid accounts whose currency lacks an
// exchange rate are left out of the sums rather than counted as base currency,
// and their currency codes are returned in missing (sorted, unique) (#760).
func Prepare(occurrences []bills.Bill, accounts []domain.Account, txns []domain.Transaction, rates currency.Rates, idOf func(bills.Bill) string) (liquidMinor int64, items []Item, missing []string) {
	base := rates.Base
	if base == "" {
		base = "USD"
	}
	rates.Base = base
	items = make([]Item, 0, len(occurrences))
	for _, b := range occurrences {
		amt, err := rates.Convert(b.Amount, base)
		if err != nil {
			if code := b.Amount.Currency; code != "" {
				missing = append(missing, code)
			}
			continue
		}
		id := b.AccountID
		if idOf != nil {
			id = idOf(b)
		}
		items = append(items, Item{
			ID: id, Name: b.Name, Amount: amt.Abs().Amount, Due: b.DueDate, Movable: !b.Autopay,
		})
	}
	for _, a := range accounts {
		if a.Archived {
			continue
		}
		switch a.Type {
		case domain.TypeChecking, domain.TypeDebit, domain.TypeSavings, domain.TypeCash:
		default:
			continue
		}
		bal, err := ledger.Balance(a, txns)
		if err != nil {
			continue
		}
		conv, err := rates.Convert(bal, base)
		if err != nil {
			code := bal.Currency
			if code == "" {
				code = a.Currency
			}
			if code != "" {
				missing = append(missing, code)
			}
			continue
		}
		if sum, err := money.Add(liquidMinor, conv.Amount); err == nil {
			liquidMinor = sum
		}
	}
	slices.Sort(missing)
	missing = slices.Compact(missing)
	return liquidMinor, items, missing
}

// Item is one schedulable obligation inside the horizon.
type Item struct {
	ID      string // stable identity (e.g. account|due|name)
	Name    string
	Amount  int64     // amount owed, positive minor units
	Due     time.Time // the raw deadline (never pay after this)
	Movable bool      // false when the biller controls the charge date (autopay)
}

// Move pairs an item with its recommended pay-on date (strictly before Due —
// unmoved items are not reported as moves). CycleAhead marks the moves that
// jump the payment into an EARLIER pay period than the one the due date
// belongs to — real "pay ahead" money the user fronts once; a move within the
// due date's own period is just consolidation onto that period's payday.
type Move struct {
	Item       Item
	PayOn      time.Time
	CycleAhead bool
}

// PeriodLoad is the billed total assigned to one pay period (the span from a
// payday up to the next).
type PeriodLoad struct {
	Payday time.Time
	Total  int64
}

// Metrics summarizes one schedule's simulated balance curve.
type Metrics struct {
	Low     int64 // minimum projected balance over the horizon
	LowDate time.Time
	Loads   []PeriodLoad
}

// Suggestion is one biller-side due-date shift worth asking for: moving the due
// date to just after a payday, with the measured low-point improvement.
type Suggestion struct {
	Item         Item
	NewDue       time.Time
	LowGainMinor int64 // how much the projected low rises with this one shift
}

// Result is the optimizer's output: the raw-schedule metrics, the pay-ahead
// smart-schedule metrics, the recommended moves, the heaviest-paycheck
// improvement, and any biller-side suggestions.
type Result struct {
	Raw   Metrics
	Smart Metrics
	Moves []Move
	// EvenGainMinor is how much lighter the heaviest pay period got under the
	// smart plan (maxLoad(raw) − maxLoad(smart), ≥ 0) — the pay-ahead headline.
	EvenGainMinor int64
	// Suggestions are biller-side due-date shifts (the lever that can actually
	// lift the low point), best gain first.
	Suggestions []Suggestion
	// PayOnByID maps every item ID to its scheduled date under the smart plan
	// (= Due for unmoved items), so callers can render the full schedule.
	PayOnByID map[string]time.Time
	// AheadByID marks the occurrence IDs whose payment jumps a pay cycle ahead
	// (see Move.CycleAhead), so views can flag exactly those rows.
	AheadByID map[string]bool
}

// Paydays generates the paydays covering [from, from+horizonDays] from a known
// anchor payday and a frequency: "weekly", "biweekly", "semimonthly" (the
// anchor's day and that day +15, clamped into the month), or "monthly" (the
// anchor's day each month). The anchor may be in the past or future; the cycle
// is stepped onto the window. An unknown frequency defaults to biweekly. A zero
// anchor yields no paydays (the caller should treat that as "not configured").
func Paydays(anchor time.Time, freq string, from time.Time, horizonDays int) []time.Time {
	if anchor.IsZero() || from.IsZero() || horizonDays <= 0 {
		return nil
	}
	from = midnight(from)
	end := from.AddDate(0, 0, horizonDays)
	anchor = midnight(anchor)

	var out []time.Time
	add := func(t time.Time) {
		if !t.Before(from) && !t.After(end) {
			out = append(out, t)
		}
	}
	switch freq {
	case "monthly":
		day := anchor.Day()
		for m := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, from.Location()); !m.After(end); m = m.AddDate(0, 1, 0) {
			add(clampDay(m.Year(), m.Month(), day, from.Location()))
		}
	case "semimonthly":
		d1 := anchor.Day()
		d2 := d1 + 15
		if d2 > 28 {
			d2 -= 28 // keep both dates inside every month (e.g. anchor 20th → 20th + 7th)
		}
		for m := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, from.Location()); !m.After(end); m = m.AddDate(0, 1, 0) {
			add(clampDay(m.Year(), m.Month(), d1, from.Location()))
			add(clampDay(m.Year(), m.Month(), d2, from.Location()))
		}
	case "weekly":
		out = stepDays(anchor, 7, from, end)
	default: // biweekly
		out = stepDays(anchor, 14, from, end)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return dedupe(out)
}

// stepDays walks a fixed-interval cycle from the anchor onto [from, end].
func stepDays(anchor time.Time, every int, from, end time.Time) []time.Time {
	t := anchor
	for t.After(from) {
		t = t.AddDate(0, 0, -every)
	}
	for t.Before(from) {
		t = t.AddDate(0, 0, every)
	}
	var out []time.Time
	for !t.After(end) {
		out = append(out, t)
		t = t.AddDate(0, 0, every)
	}
	return out
}

// clampDay returns year/month at the given day, clamped into [1, monthLength].
func clampDay(y int, m time.Month, day int, loc *time.Location) time.Time {
	if day < 1 {
		day = 1
	}
	last := time.Date(y, m+1, 0, 0, 0, 0, 0, loc).Day()
	if day > last {
		day = last
	}
	return time.Date(y, m, day, 0, 0, 0, 0, loc)
}

// midnight canonicalizes a time to its calendar day at UTC midnight. Callers
// mix locations (liability due dates are built in local time, parsed anchors
// are UTC), and comparing midnights across locations makes "same day" read as
// "before" — a bill due ON a payday would be reported as a move the views then
// disagree about. Everything inside this package compares canonical days.
func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// canonDays maps a payday list onto canonical UTC calendar days.
func canonDays(ts []time.Time) []time.Time {
	out := make([]time.Time, len(ts))
	for i, t := range ts {
		out[i] = midnight(t)
	}
	return out
}

func dedupe(ts []time.Time) []time.Time {
	out := ts[:0]
	for i, t := range ts {
		if i == 0 || !t.Equal(ts[i-1]) {
			out = append(out, t)
		}
	}
	return out
}

// Optimize builds the pay-ahead smart schedule. startLiquid is today's liquid
// cash (minor units); incomePerPayday is the expected net deposit landing on
// each payday; minKeep is a floor the plan must not dip below (it also never
// goes below the raw schedule's own low — paying ahead must not create a crunch
// that didn't exist). The simulation covers [from, from+horizonDays], crediting
// income on paydays before debiting same-day bills. Items are never scheduled
// after their due date or before `from`. With no paydays the raw schedule is
// returned unchanged (nothing to align to).
func Optimize(startLiquid int64, items []Item, paydays []time.Time, incomePerPayday int64, from time.Time, horizonDays int, minKeep int64) Result {
	h := newHorizon(startLiquid, items, paydays, incomePerPayday, from, horizonDays)
	payOn := h.dueDates()
	raw := h.measure(payOn)
	if len(h.paydays) == 0 || len(items) == 0 {
		return Result{Raw: raw, Smart: raw, PayOnByID: payOn}
	}

	// The plan may never make the low point worse than the raw schedule already
	// is, nor dip below the keep floor when the raw schedule respects it.
	floor := raw.Low
	if minKeep > 0 {
		floor = min(floor, minKeep)
	}
	h.consolidate(payOn, floor)

	res := Result{Raw: raw, Smart: h.measure(payOn), PayOnByID: payOn, Suggestions: h.suggest()}
	res.EvenGainMinor = max(0, maxLoad(raw.Loads)-maxLoad(res.Smart.Loads))
	res.Moves, res.AheadByID = h.moves(payOn)
	return res
}

// horizon is what every schedule of one question has in common: the cash to
// start with, the bills, the paydays, and the days that are looked at.
type horizon struct {
	start   int64
	items   []Item
	paydays []time.Time // midnights
	income  int64       // what lands on each payday
	from    time.Time   // midnight
	days    int
}

func newHorizon(start int64, items []Item, paydays []time.Time, income int64, from time.Time, days int) horizon {
	return horizon{start: start, items: items, paydays: canonDays(paydays), income: income, from: midnight(from), days: days}
}

// clamp keeps a date inside the horizon (a bill that was due before it is
// treated as payable today).
func (h horizon) clamp(t time.Time) time.Time { return clampToWindow(t, h.from, h.days) }

// dueDates pays every bill on the day it is due.
func (h horizon) dueDates() map[string]time.Time {
	payOn := make(map[string]time.Time, len(h.items))
	for _, it := range h.items {
		payOn[it.ID] = h.clamp(it.Due)
	}
	return payOn
}

// period is the paycheck a date belongs to: the latest payday on or before it.
// Dates before the first payday belong to a leading period that starts at from.
func (h horizon) period(t time.Time) time.Time {
	start := h.from
	for _, p := range h.paydays {
		if !p.Before(start) && !p.After(t) {
			start = p
		}
	}
	return start
}

// measureWith measures the schedule as it would be with one bill paid on another day.
func (h horizon) measureWith(payOn map[string]time.Time, id string, day time.Time) Metrics {
	before := payOn[id]
	payOn[id] = day
	m := h.measure(payOn)
	payOn[id] = before
	return m
}

// consolidate puts every movable item ON a payday (never after its due date;
// paying ON a payday is safe because income credits before same-day bills) and
// balances the buckets: two greedy passes, each item taking the payday that
// most evens the pay-period loads, subject to the low-point floor. The plan's
// output is "pay these on the 1st, these on the 15th" — scattered due dates
// become per-paycheck buckets. An item keeps its due date only when no payday
// precedes it or when every payday would push the balance below the floor (cash
// too tight to front anything).
func (h horizon) consolidate(payOn map[string]time.Time, floor int64) {
	movable := slices.DeleteFunc(slices.Clone(h.items), func(it Item) bool { return !it.Movable })
	// Largest bills first — they dominate the loads, so placing them first gives
	// the greedy pass the most leverage. Ties break by ID for determinism.
	slices.SortStableFunc(movable, func(a, b Item) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), cmp.Compare(a.ID, b.ID))
	})
	for range 2 {
		for _, it := range movable {
			if day, ok := h.evenest(payOn, it, floor); ok {
				payOn[it.ID] = day
			}
		}
	}
}

// evenest is the payday until the item is due that evens the loads the most
// without a balance below the floor; ok is false when there is none.
func (h horizon) evenest(payOn map[string]time.Time, it Item, floor int64) (best time.Time, ok bool) {
	due := h.clamp(it.Due)
	var bestM Metrics
	for _, p := range h.paydays {
		if p.Before(h.from) || p.After(due) {
			continue
		}
		m := h.measureWith(payOn, it.ID, p)
		if m.Low >= floor && (!ok || evener(m, bestM, p, best)) {
			best, bestM, ok = p, m, true
		}
	}
	return best, ok
}

// moves lists the items that are paid before they are due, the earliest first,
// and marks those that are paid from an EARLIER paycheck than the due date's
// own (fronted money), as opposed to consolidated onto that paycheck's payday.
func (h horizon) moves(payOn map[string]time.Time) ([]Move, map[string]bool) {
	var moves []Move
	ahead := map[string]bool{}
	for _, it := range h.items {
		due, day := h.clamp(it.Due), payOn[it.ID]
		if !it.Movable || !day.Before(due) {
			continue
		}
		move := Move{Item: it, PayOn: day, CycleAhead: day.Before(h.period(due))}
		moves = append(moves, move)
		if move.CycleAhead {
			ahead[it.ID] = true
		}
	}
	slices.SortStableFunc(moves, func(a, b Move) int {
		return cmp.Or(a.PayOn.Compare(b.PayOn), cmp.Compare(a.Item.ID, b.Item.ID))
	})
	return moves, ahead
}

// OptimizeChecked runs the same scheduler as Optimize after proving a
// conservative bound for all daily balances and reported low-point deltas.
// It rejects malformed negative inputs and inputs whose gross flows could
// overflow any candidate schedule. Optimize remains the legacy unchecked API.
func OptimizeChecked(startLiquid int64, items []Item, paydays []time.Time, incomePerPayday int64, from time.Time, horizonDays int, minKeep int64) (Result, error) {
	if incomePerPayday < 0 || minKeep < 0 {
		return Result{}, fmt.Errorf("bills schedule contains a negative income or keep floor")
	}
	bound, err := money.Money{Amount: startLiquid}.AbsChecked()
	if err != nil {
		return Result{}, fmt.Errorf("bills starting balance: %w", err)
	}
	total := bound.Amount
	for _, item := range items {
		if item.Amount < 0 {
			return Result{}, fmt.Errorf("bills schedule contains a negative obligation")
		}
		total, err = money.Add(total, item.Amount)
		if err != nil {
			return Result{}, fmt.Errorf("bills obligations: %w", err)
		}
	}
	if horizonDays >= 0 {
		from = midnight(from)
		paydays = canonDays(paydays)
		end := from.AddDate(0, 0, horizonDays)
		for _, payday := range paydays {
			if !payday.Before(from) && !payday.After(end) {
				total, err = money.Add(total, incomePerPayday)
				if err != nil {
					return Result{}, fmt.Errorf("bills income: %w", err)
				}
			}
		}
	}
	// Suggestion gains subtract two lows, so keep the gross bound within half
	// the signed range as well as ensuring every individual balance is safe.
	if total > math.MaxInt64/2 {
		return Result{}, fmt.Errorf("bills schedule exceeds safe arithmetic range: %w", money.ErrOverflow)
	}
	return Optimize(startLiquid, items, paydays, incomePerPayday, from, horizonDays, minKeep), nil
}

// evener reports whether metrics a (with candidate date da) beat metrics b
// (holding date db) for the pay-ahead objective: a more even load spread
// (lexicographically smaller sorted-descending load vector — lighter heaviest
// period, then lighter second-heaviest, …), then a higher low point, then the
// later date (keep money longer). Comparing the whole vector rather than the
// single max is what lets the greedy pass even out month B while month A still
// holds the global maximum — otherwise a two-heavy-month horizon deadlocks
// (no single move improves the max, so no move is ever accepted).
func evener(a, b Metrics, da, db time.Time) bool {
	if av, bv := loadVector(a.Loads), loadVector(b.Loads); !vectorsEqual(av, bv) {
		return lessVector(av, bv)
	}
	if a.Low != b.Low {
		return a.Low > b.Low
	}
	return da.After(db)
}

// loadVector returns the period totals sorted descending — the canonical shape
// for "how even is this schedule".
func loadVector(loads []PeriodLoad) []int64 {
	v := make([]int64, len(loads))
	for i, l := range loads {
		v[i] = l.Total
	}
	sort.Slice(v, func(i, j int) bool { return v[i] > v[j] })
	return v
}

// lessVector is the lexicographic order on sorted-descending load vectors: a
// beats b when its first differing (heaviest-first) entry is smaller. A missing
// trailing entry counts as zero, so fewer loaded periods beats more.
func lessVector(a, b []int64) bool {
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	at := func(v []int64, i int) int64 {
		if i < len(v) {
			return v[i]
		}
		return 0
	}
	for i := 0; i < n; i++ {
		if av, bv := at(a, i), at(b, i); av != bv {
			return av < bv
		}
	}
	return false
}

func vectorsEqual(a, b []int64) bool {
	return !lessVector(a, b) && !lessVector(b, a)
}

// Suggest finds biller-side due-date shifts that lift the projected low point:
// for each bill due in the seven days BEFORE a payday, it measures moving the
// due date to the day after that payday. Only strictly-improving shifts are
// returned, best gain first (capped at five so the list stays actionable).
// This is the only lever that helps autopay bills.
func Suggest(startLiquid int64, items []Item, paydays []time.Time, incomePerPayday int64, from time.Time, horizonDays int) []Suggestion {
	return newHorizon(startLiquid, items, paydays, incomePerPayday, from, horizonDays).suggest()
}

func (h horizon) suggest() []Suggestion {
	payOn := h.dueDates()
	raw := h.measure(payOn)
	end := h.from.AddDate(0, 0, h.days)

	var out []Suggestion
	for _, it := range h.items {
		due := h.clamp(it.Due)
		best := Suggestion{Item: it}
		for _, p := range h.paydays {
			shifted := p.AddDate(0, 0, 1)
			// Only bills due shortly BEFORE a payday benefit.
			if gap := int(p.Sub(due).Hours() / 24); gap <= 0 || gap > 7 || shifted.After(end) {
				continue
			}
			if gain := h.measureWith(payOn, it.ID, shifted).Low - raw.Low; gain > best.LowGainMinor {
				best.NewDue, best.LowGainMinor = shifted, gain
			}
		}
		if best.LowGainMinor > 0 {
			out = append(out, best)
		}
	}
	slices.SortStableFunc(out, func(a, b Suggestion) int {
		return cmp.Or(cmp.Compare(b.LowGainMinor, a.LowGainMinor), cmp.Compare(a.Item.ID, b.Item.ID))
	})
	return out[:min(len(out), 5)]
}

func maxLoad(loads []PeriodLoad) int64 {
	var m int64
	for _, l := range loads {
		if l.Total > m {
			m = l.Total
		}
	}
	return m
}

// clampToWindow keeps a date inside [from, from+horizonDays] (bills already due
// before `from` are treated as payable today).
func clampToWindow(t time.Time, from time.Time, horizonDays int) time.Time {
	t = midnight(t)
	if t.Before(from) {
		return from
	}
	if end := from.AddDate(0, 0, horizonDays); t.After(end) {
		return end
	}
	return t
}

// measure walks the daily balance of one schedule and returns the curve's
// minimum (and its date) plus the billed load per pay period.
func (h horizon) measure(payOn map[string]time.Time) Metrics {
	m := Metrics{Low: h.start, LowDate: h.from, Loads: []PeriodLoad{}}
	for _, d := range h.walk(payOn) {
		if d.ClosingMinor < m.Low {
			m.Low, m.LowDate = d.ClosingMinor, d.Date
		}
	}
	for _, it := range h.items {
		payday := h.period(h.clamp(payOn[it.ID]))
		i, found := slices.BinarySearchFunc(m.Loads, payday, func(l PeriodLoad, t time.Time) int { return l.Payday.Compare(t) })
		if !found {
			m.Loads = slices.Insert(m.Loads, i, PeriodLoad{Payday: payday})
		}
		m.Loads[i].Total += it.Amount
	}
	return m
}

// ─── WF9: the day-by-day curve, exposed ─────────────────────────────────────
//
// The simulation has always walked a daily balance; it only ever reported the
// low point. A calendar needs the whole line, and building a second simulator to
// get it would guarantee the two eventually disagreed about the same month —
// so the walk is extracted and both callers share it.

// Day is one day of a projected balance curve.
type Day struct {
	Date time.Time
	// InMinor and OutMinor are what lands and what leaves that day, so a surface
	// can explain a drop rather than only draw one.
	InMinor, OutMinor int64
	// ClosingMinor is the balance at the end of the day.
	ClosingMinor int64
}

// Short reports whether the day ends in the red.
func (d Day) Short() bool { return d.ClosingMinor < 0 }

// Projection is a whole horizon's curve with the readings that matter.
type Projection struct {
	Days []Day
	// LowMinor and LowDate are the worst point, and FirstShortDate the FIRST day
	// the balance goes negative.
	//
	// The two are different questions and people ask the second one: "when does
	// this break" is actionable in a way that "how bad does it get" is not, and
	// the deepest point is often weeks after the first trouble.
	LowMinor       int64
	LowDate        time.Time
	FirstShortDate time.Time
	// DaysShort is how many days end negative.
	DaysShort int
}

// AnyShortfall reports whether the horizon dips below zero at all.
func (p Projection) AnyShortfall() bool { return !p.FirstShortDate.IsZero() }

// Project walks a starting balance forward day by day.
//
// Reports ok=false for a non-positive horizon rather than an empty curve, so a
// caller can tell "nothing projected" from "projected, and it is flat".
func Project(startMinor int64, items []Item, assign map[string]time.Time,
	paydays []time.Time, incomePerPayday int64, from time.Time, horizonDays int) (Projection, bool) {

	if horizonDays <= 0 || from.IsZero() {
		return Projection{}, false
	}
	h := newHorizon(startMinor, items, paydays, incomePerPayday, from, horizonDays)

	pr := Projection{Days: h.walk(assign), LowMinor: h.start, LowDate: h.from}
	for _, d := range pr.Days {
		if d.ClosingMinor < pr.LowMinor {
			pr.LowMinor, pr.LowDate = d.ClosingMinor, d.Date
		}
		if d.Short() {
			pr.DaysShort++
			if pr.FirstShortDate.IsZero() {
				pr.FirstShortDate = d.Date
			}
		}
	}
	return pr, true
}

// walk is the shared day-by-day fold: income lands on paydays first, then that
// day's scheduled bills debit.
func (h horizon) walk(payOn map[string]time.Time) []Day {
	dayKey := func(t time.Time) string { return t.Format("2006-01-02") }
	end := h.from.AddDate(0, 0, h.days)
	in, out := map[string]int64{}, map[string]int64{}
	for _, p := range h.paydays {
		if !p.Before(h.from) && !p.After(end) {
			in[dayKey(p)] += h.income
		}
	}
	for _, it := range h.items {
		out[dayKey(h.clamp(payOn[it.ID]))] += it.Amount
	}

	days := make([]Day, 0, h.days+1)
	balance := h.start
	for i := 0; i <= h.days; i++ {
		date := h.from.AddDate(0, 0, i)
		day := Day{Date: date, InMinor: in[dayKey(date)], OutMinor: out[dayKey(date)]}
		balance += day.InMinor - day.OutMinor
		day.ClosingMinor = balance
		days = append(days, day)
	}
	return days
}
