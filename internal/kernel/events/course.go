// SPDX-License-Identifier: MIT

package events

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (s service) Course(ctx context.Context, eventID string) (Course, error) {
	today := s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Course, error) {
		event, err := kernel.Require(r, kernel.Events, eventID)
		if err != nil {
			return Course{}, err
		}
		b, err := readBooks(r, today)
		if err != nil {
			return Course{}, err
		}
		out, err := b.course(event, today)
		if err != nil {
			return Course{}, err
		}
		out.Planned, err = b.inBase(event.Planned)
		return out, err
	})
}

// longYears is from how many years on a course has only the days with a payment.
const longYears = 10

func (b *books) course(event domain.Event, today time.Time) (Course, error) {
	paid := make(map[time.Time][]money.Money)
	for _, id := range slices.Sorted(maps.Keys(b.taken[event.ID])) {
		t, ok := b.byID[id]
		if !ok {
			continue
		}
		amount, counts, err := countedAmount(b.counter, t, b.today)
		if err != nil {
			return Course{}, err
		}
		if !counts {
			continue
		}
		day := dateutil.DayStart(t.Date)
		paid[day] = append(paid[day], amount)
	}
	days := slices.SortedFunc(maps.Keys(paid), time.Time.Compare)
	out := Course{FirstDay: event.Start, LastDay: event.End}
	if event.End.IsZero() {
		out.LastDay = later(event.Start, today)
	}
	if len(days) > 0 {
		if out.LastDay = later(out.LastDay, days[len(days)-1]); days[0].Before(out.FirstDay) {
			out.FirstDay = days[0]
		}
	}
	if out.LastDay.Before(out.FirstDay.AddDate(longYears, 0, 0)) {
		days = days[:0]
		for day := out.FirstDay; !day.After(out.LastDay); day = day.AddDate(0, 0, 1) {
			days = append(days, day)
		}
	}
	so := kernel.NewSummerIn(b.rates)
	for _, day := range days {
		one := kernel.NewSummerIn(b.rates)
		for _, amount := range paid[day] {
			if err := one.Add(amount); err != nil {
				return Course{}, err
			}
			if err := so.Add(amount); err != nil {
				return Course{}, err
			}
		}
		at := CourseDay{Day: day, Payments: len(paid[day])}
		var err error
		if at.Cost, err = costOf(one.Total()); err != nil {
			return Course{}, err
		}
		if at.Total, err = costOf(so.Total()); err != nil {
			return Course{}, err
		}
		out.Days = append(out.Days, at)
	}
	return out, nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// costOf turns what came in less what went out into a cost.
func costOf(net kernel.Total) (kernel.Total, error) {
	cost, err := net.Amount.NegChecked()
	net.Amount = cost
	return net, err
}
