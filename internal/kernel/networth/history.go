// SPDX-License-Identifier: MIT

package networth

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// series returns the balance sheet at those moments and at the end of today.
func (f *facts) series(days []time.Time, accounts []domain.Account) ([]balancesheet.Point, error) {
	return balancesheet.Series(accounts, f.transactions, append(slices.Clone(days), f.today.AddDate(0, 0, 1)), f.rates)
}

// step is how many months lie between two points of a window, or zero when it has one for every day.
func (w Window) step() int {
	if w.Months == 1 {
		return 0
	}
	months := (w.To.Year()-w.From.Year())*12 + int(w.To.Month()) - int(w.From.Month()) + 1
	return (months + mostPoints - 1) / mostPoints
}

// points is the history over a window.
func (f *facts) points(w Window, accounts []domain.Account) ([]Point, error) {
	days := balancesheet.Moments(w.From, f.today, w.step()) // the point of today is the end of the day
	sheets, err := f.series(days, accounts)
	if err != nil {
		return nil, err
	}
	out := make([]Point, len(sheets))
	for i, sheet := range sheets {
		out[i] = Point{Day: f.today, Net: f.base(sheet.NetMinor), Own: f.base(sheet.AssetsMinor), Owe: f.base(sheet.LiabilitiesMinor)}
		if i < len(days) {
			out[i].Day = days[i]
		}
	}
	return out, nil
}

// milestones reads the whole history, a month at a time.
func (f *facts) milestones(out *Page, first time.Time, accounts []domain.Account) error {
	days := balancesheet.Moments(first, f.today, 1)
	sheets, err := f.series(days, accounts)
	if err != nil {
		return err
	}
	pace := balancesheet.BuildPace(sheets)
	reached := map[int]map[int64]int{}
	for i, rung := range pace.Rungs {
		if reached[rung.AtIndex] == nil {
			reached[rung.AtIndex] = map[int64]int{}
		}
		reached[rung.AtIndex][rung.ValueMinor] = i
	}
	for _, mark := range pace.Marks {
		row := Milestone{Day: f.today, Amount: f.base(mark.ValueMinor), From: f.base(mark.FromMinor)}
		if mark.AtIndex < len(days) {
			row.Day = days[mark.AtIndex].AddDate(0, 0, -1)
		}
		switch mark.Kind {
		case balancesheet.MilestoneKindPositive:
			row.Kind = Above
		case balancesheet.MilestoneKindNegative:
			row.Kind = Below
		case balancesheet.MilestoneKindHigh:
			row.Kind = High
		case balancesheet.MilestoneKindReversal:
			row.Kind = Fall
		default:
			row.Kind = Back
			if mark.Up {
				row.Kind = Passed
				if rung := reached[mark.AtIndex][mark.ValueMinor]; rung > 0 {
					row.From, row.Months = f.base(pace.Rungs[rung-1].ValueMinor), pace.Rungs[rung].Months
				}
			}
		}
		out.Milestones = append(out.Milestones, row)
	}
	slices.Reverse(out.Milestones)
	// Less than a month says nothing about a month.
	if first.AddDate(0, 1, 0).After(f.today) {
		return nil
	}
	next := pace.Next
	out.Stalled = next.Stalled
	if next.OK {
		out.Next = &Next{Amount: f.base(next.ValueMinor), PerMonth: f.base(next.PerMonthMinor), Months: next.Months, Average: next.LookbackMonths}
	}
	return nil
}
