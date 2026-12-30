// SPDX-License-Identifier: MIT

package investments

import (
	"encoding/json"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// keyIndex is where the household's index has always been kept.
const keyIndex = "cashflux:benchmark-series"

// opens returns the day whose end opens a window of so many months.
func (s scene) opens(months int) time.Time {
	first, ok := ledger.FirstDay(s.counted, s.transactions)
	if !ok || first.After(s.today) {
		return s.today // nothing is known about any day before
	}
	if months == AllTime {
		return first
	}
	if from := dateutil.AddMonthsClamped(s.today, -months); from.After(first) {
		return from
	}
	return first
}

// missingSince names the currencies without a rate in which the counted accounts held money since the end of a day. A
// result needs them all, because it is about every movement.
func (s scene) missingSince(from time.Time) ([]string, error) {
	return balancesheet.MissingDuring(s.counted, s.transactions, from.AddDate(0, 0, 1), s.today, s.rates)
}

// development fills in what happened in the window.
func (s scene) development(out *Page) error {
	index, err := readIndex(s.r)
	if err != nil {
		return err
	}
	if index != nil {
		out.IndexName = index.Name
	}
	out.From = s.opens(s.view.Months)
	if out.ResultMissing, err = s.missingSince(out.From); err != nil || len(out.ResultMissing) > 0 || !out.From.Before(s.today) {
		return err
	}
	days := s.days(out.From, s.view.Months)
	last, compared := s.lastCompared(index, out.From)
	asked := days
	if compared {
		asked = append(append([]time.Time{}, days...), last)
	}
	h, err := s.history(window{accounts: ledger.Convertible(s.counted, s.rates), from: out.From, adjustment: s.view.Adjustment}, asked)
	if err != nil {
		return err
	}
	if err := kernel.Turn(s.r); err != nil {
		return err
	}
	start := h[0].worth
	for _, day := range days {
		state := h.at(day)
		paid, err := state.paidIn(start)
		if err != nil {
			return err
		}
		point, err := s.point(day, state.worth, paid)
		if err != nil {
			return err
		}
		out.Points = append(out.Points, point)
	}
	if out.Result, err = s.result(h); err != nil || !compared {
		return err
	}
	if err := kernel.Turn(s.r); err != nil {
		return err
	}
	out.Index, err = s.compare(h.until(last), *index, days)
	return err
}

func (b *books) point(day time.Time, worth, paid int64) (Point, error) {
	gain, err := money.Sub(worth, paid)
	return Point{Day: day, Worth: b.base(worth), PaidIn: b.base(paid), Gain: b.base(gain)}, err
}

// result says what happened over a history, and how good that was.
func (b *books) result(h history) (*Result, error) {
	first, last := h[0], h[len(h)-1]
	paid, err := last.paidIn(first.worth)
	if err != nil {
		return nil, err
	}
	earned, err := money.Sub(last.worth, paid)
	if err != nil {
		return nil, err
	}
	prices, err := money.Sub(earned, last.income)
	if err == nil {
		prices, err = money.Add(prices, last.fees)
	}
	if err != nil {
		return nil, err
	}
	out := &Result{
		Start: b.base(first.worth), In: b.base(last.in), Out: b.base(last.out), Income: b.base(last.income),
		Prices: b.base(prices), Fees: b.base(last.fees), Now: b.base(last.worth), Earned: b.base(earned),
		Days: dateutil.DaysBetween(first.day, last.day),
	}
	worths, flows, err := h.flows()
	if err != nil {
		return nil, err
	}
	growth, ok, err := holdings.TimeWeighted(worths, flows)
	if err != nil {
		return nil, err
	}
	if ok {
		out.Return = &growth
	}
	if growth, ok := holdings.MoneyWeighted(worths[0], worths[len(worths)-1], flows); ok {
		out.Yours = &growth
	}
	if out.Days < 365 {
		return out, nil
	}
	out.Yearly = true
	for _, growth := range []**int64{&out.Return, &out.Yours} {
		if *growth == nil {
			continue
		}
		if yearly, ok := holdings.Yearly(**growth, first.day, last.day); ok {
			*growth = &yearly
		} else {
			*growth = nil
		}
	}
	return out, nil
}

// lastYear is what the accounts earned in the last 12 months, and over how many of them that is.
func (s scene) lastYear() (*money.Money, int, error) {
	from := s.opens(12)
	months := 1
	for months < 12 && dateutil.AddMonthsClamped(s.today, -months).After(from) {
		months++
	}
	if missing, err := s.missingSince(from); err != nil || len(missing) > 0 || !from.Before(s.today) {
		return nil, months, err
	}
	h, err := s.history(window{accounts: ledger.Convertible(s.counted, s.rates), from: from, adjustment: s.view.Adjustment}, nil)
	if err != nil {
		return nil, 0, err
	}
	result, err := s.result(h)
	if err != nil {
		return nil, 0, err
	}
	return &result.Earned, months, nil
}

// readIndex returns the index of the household, nil when there is none. One that cannot be read counts
// as none, so that the page works and somebody can enter another one.
func readIndex(r kernel.Reader) (*holdings.Index, error) {
	raw, _, err := kernel.Value(r, kernel.SettingValues, keyIndex)
	if err != nil {
		return nil, err
	}
	var index holdings.Index
	if json.Unmarshal([]byte(raw), &index) != nil || len(index.Points) == 0 {
		return nil, nil
	}
	return &index, nil
}

// lastCompared returns the last day on which a window can be compared with an index. It is false
// without a value on or before the first day or without one after it.
func (b *books) lastCompared(index *holdings.Index, from time.Time) (time.Time, bool) {
	if index == nil {
		return time.Time{}, false
	}
	first, last, ok := index.Span()
	if !ok || first.After(from) {
		return time.Time{}, false
	}
	if _, ok := index.At(b.today); ok {
		last = b.today
	}
	_, known := index.At(last)
	return last, known && last.After(from)
}

// compare says what the money of a history would have become in an index.
func (b *books) compare(h history, index holdings.Index, days []time.Time) (*Comparison, error) {
	worths, flows, err := h.flows()
	if err != nil {
		return nil, err
	}
	last := h[len(h)-1]
	out := &Comparison{Until: last.day, Ended: last.day.Before(b.today)}
	add := func(day time.Time) (bool, error) {
		same, ok, err := index.SameMoney(worths[0], flows, day)
		if !ok || err != nil {
			return ok, err
		}
		point, err := b.point(day, h.at(day).worth, same)
		out.Points = append(out.Points, point)
		return err == nil, err
	}
	for _, day := range days {
		if day.Before(last.day) {
			if ok, err := add(day); !ok {
				return nil, err
			}
		}
	}
	if ok, err := add(last.day); !ok {
		return nil, err
	}
	out.Worth = out.Points[len(out.Points)-1].PaidIn
	out.Gap, err = out.Worth.Sub(b.base(last.worth))
	return out, err
}
