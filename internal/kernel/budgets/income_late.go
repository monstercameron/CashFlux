// SPDX-License-Identifier: MIT

package budgets

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// incomeConcern compares what came in with what the budgets allow, once half of the days are over: their
// plan and what was changed for these periods only. It is about the days in view, as the plan is.
func (p picture) incomeConcern(r kernel.Reader, about map[ConcernKind][]Concern, page *Page) error {
	gone := dateutil.DaysBetween(page.From, page.Today) + 1
	if page.MemberID != "" || page.Phase != Current || gone*2 < dateutil.DaysBetween(page.From, page.To)+1 || !page.Income.Complete() || !page.Received.Complete() ||
		!page.CarriedIn.Complete() || !page.Planned.Complete() || !page.Saved.Complete() {
		return nil
	}
	late, err := page.Income.Amount.Sub(page.Received.Amount)
	if err != nil || !late.IsPositive() {
		return err
	}
	has, err := page.Received.Amount.Add(page.CarriedIn.Amount)
	if err != nil {
		return err
	}
	once := page.Once.Amount
	short, err := page.Planned.Amount.Add(page.Saved.Amount)
	if err == nil {
		short, err = short.Add(once)
	}
	if err == nil {
		short, err = short.Sub(has)
	}
	if err != nil || !short.IsPositive() {
		return err
	}
	c := Concern{Amount: late}
	if c.Hundredths, err = p.cutFor(r, p.inView(), once, short); err != nil {
		return err
	}
	about[IncomeLate] = []Concern{c}
	return nil
}

// inView returns the budgets that the page is about.
func (p picture) inView() []domain.Budget {
	out := make([]domain.Budget, len(p.views))
	for i, v := range p.views {
		out[i] = v.Budget
	}
	return out
}

// changedOnce adds up what was given to budgets, or taken from them, for one period only. A period that
// is only partly in view counts with the part of its limit that counts, see budgeting.RaiseInWindow.
func (p picture) changedOnce(r kernel.Reader, budgets []domain.Budget) (kernel.Total, error) {
	var amounts []money.Money
	for _, b := range budgets {
		if b.TrackingOnly {
			continue
		}
		keys := make([]string, 0, len(b.PeriodBoosts)+len(b.PeriodPoolCovers))
		for k := range b.PeriodBoosts {
			keys = append(keys, k)
		}
		for k := range b.PeriodPoolCovers {
			if _, ok := b.PeriodBoosts[k]; !ok {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		for _, key := range keys {
			day, err := time.Parse(time.DateOnly, key)
			if err != nil {
				continue // Nothing reads a change without a day.
			}
			by, err := money.Sub(b.PeriodBoosts[key], b.PeriodPoolCovers[key])
			if err != nil {
				return kernel.Total{}, err
			}
			if by == 0 {
				continue
			}
			part, err := p.partInView(b, day, by)
			if err != nil {
				return kernel.Total{}, err
			}
			amounts = append(amounts, part)
		}
	}
	return p.sum(r, amounts)
}

// partInView returns the part of a change for the period that begins on a day which belongs to the days in
// view. A day on which no period of the budget begins has no part: the change was for another kind of period.
func (p picture) partInView(b domain.Budget, day time.Time, by int64) (money.Money, error) {
	start, end := budgeting.RangeOn(b, day, p.weekStart, p.payday)
	if start.Format(time.DateOnly) != day.Format(time.DateOnly) || !start.Before(p.to) || !end.After(p.from) {
		return money.Zero(b.Limit.Currency), nil
	}
	return budgeting.RaiseInWindow(b, money.New(by, b.Limit.Currency), start, end, p.from, p.to, p.rates)
}

// cutFor returns the change for AdjustAll, in hundredths of a percent and for this period only, after which
// the budgets in view allow at least an amount less. It is zero when none can. once is what was changed so far.
func (p picture) cutFor(r kernel.Reader, inView []domain.Budget, once, short money.Money) (int, error) {
	in := p.calendar
	in.day = dateutil.DayStart(p.now)
	budgets, overlays, err := in.adjustable(budgeting.ViewBudgets(p.all, p.member), p.figures, false)
	if err != nil {
		return 0, err
	}
	enough := func(hundredths int64) (bool, error) {
		changes := make(map[string]int64, len(budgets))
		for _, line := range budgeting.AdjustAllPreviewBPS(budgets, hundredths, budgeting.AdjustThisPeriod, overlays).Lines {
			changes[line.Budget.ID] = line.Delta()
		}
		after := slices.Clone(inView)
		for i, b := range after {
			if after[i], err = b.WithPeriodBoostChecked(in.of(b).start(b), changes[b.ID]); err != nil {
				return false, err
			}
		}
		then, err := p.changedOnce(r, after)
		if err != nil {
			return false, err
		}
		less, err := once.Sub(then.Amount)
		return less.Amount >= short.Amount, err
	}
	// The least cut that is enough: a larger one never takes less.
	least, most := int64(1), int64(-budgeting.AdjustMinPct*100)
	if ok, err := enough(-most); err != nil || !ok {
		return 0, err
	}
	for least < most {
		middle := (least + most) / 2
		ok, err := enough(-middle)
		if err != nil {
			return 0, err
		}
		if ok {
			most = middle
		} else {
			least = middle + 1
		}
	}
	return int(-least), nil
}
