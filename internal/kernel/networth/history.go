// SPDX-License-Identifier: MIT

package networth

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// history holds the balance sheet series computed once and reused by the chart, balance sheet, and
// milestones on the same page.
type history struct {
	now           balancesheet.Point
	points        []Point
	missing       []string // the currencies without a rate in which there was money at one of points
	monthlyDays   []time.Time
	monthlySheets []balancesheet.Point
}

// buildHistory merges the chart window cutoffs, the full monthly history cutoffs, and the end of
// today into one sorted call to balancesheet.Series.
func (f *facts) buildHistory(w Window, first time.Time, accounts []domain.Account) (history, error) {
	chartDays := balancesheet.Moments(w.From, f.today, w.step()) // the point of today is the end of the day
	monthlyDays := balancesheet.Moments(first, f.today, 1)
	endToday := f.today.AddDate(0, 0, 1)

	allDays := make([]time.Time, 0, len(chartDays)+len(monthlyDays)+1)
	allDays = append(allDays, chartDays...)
	allDays = append(allDays, monthlyDays...)
	allDays = append(allDays, endToday)
	slices.SortFunc(allDays, func(a, b time.Time) int { return a.Compare(b) })
	allDays = slices.CompactFunc(allDays, func(a, b time.Time) bool { return a.Equal(b) })

	sheets, err := balancesheet.Series(accounts, f.transactions, allDays, f.rates)
	if err != nil {
		return history{}, err
	}
	byDay := make(map[int64]balancesheet.Point, len(allDays))
	for i, d := range allDays {
		byDay[d.UnixNano()] = sheets[i]
	}
	pick := func(days []time.Time) []balancesheet.Point {
		out := make([]balancesheet.Point, len(days)+1)
		for i, d := range days {
			out[i] = byDay[d.UnixNano()]
		}
		out[len(days)] = byDay[endToday.UnixNano()]
		return out
	}
	miss, err := balancesheet.MissingOver(f.accounts, f.transactions, append(slices.Clone(chartDays), endToday), f.rates)
	if err != nil {
		return history{}, err
	}
	chartSheets := pick(chartDays)
	pts := make([]Point, len(chartSheets))
	for i, sheet := range chartSheets {
		pts[i] = Point{Day: f.today, Net: f.base(sheet.NetMinor), Own: f.base(sheet.AssetsMinor), Owe: f.base(sheet.LiabilitiesMinor)}
		if i < len(chartDays) {
			pts[i].Day = chartDays[i]
		}
	}
	return history{
		now:           byDay[endToday.UnixNano()],
		points:        pts,
		missing:       miss.Net,
		monthlyDays:   monthlyDays,
		monthlySheets: pick(monthlyDays),
	}, nil
}

// step is how many months lie between two points of a window, or zero when it has one for every day.
func (w Window) step() int {
	if w.Months == 1 {
		return 0
	}
	months := (w.To.Year()-w.From.Year())*12 + int(w.To.Month()) - int(w.From.Month()) + 1
	return (months + mostPoints - 1) / mostPoints
}

// milestonesFrom derives milestones and pace from the shared monthly balance sheet series.
func (f *facts) milestonesFrom(out *Page, first time.Time, days []time.Time, sheets []balancesheet.Point) error {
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
