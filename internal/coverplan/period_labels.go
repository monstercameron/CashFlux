// SPDX-License-Identifier: MIT

package coverplan

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// PeriodWindowLabel formats one budget cadence window in plain English
// (e.g. "Jan 2027", "Q1 2027 (Jan–Mar 2027)", "Dec 7–Dec 13, 2026", "2027").
func PeriodWindowLabel(period domain.Period, start, end time.Time) string {
	if start.IsZero() {
		return ""
	}
	switch period {
	case domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly:
		last := start.AddDate(0, 0, 6)
		if !end.IsZero() && end.After(start) {
			last = end.AddDate(0, 0, -1)
		}
		if start.Year() != last.Year() {
			return fmt.Sprintf("%s–%s", start.Format("Jan 2, 2006"), last.Format("Jan 2, 2006"))
		}
		return fmt.Sprintf("%s–%s", start.Format("Jan 2"), last.Format("Jan 2, 2006"))
	case domain.PeriodQuarterly:
		q := (int(start.Month())-1)/3 + 1
		qStart := time.Date(start.Year(), time.Month((q-1)*3+1), 1, 0, 0, 0, 0, start.Location())
		qEnd := qStart.AddDate(0, 2, 0)
		return fmt.Sprintf("Q%d %d (%s–%s %d)", q, start.Year(), qStart.Format("Jan"), qEnd.Format("Jan"), start.Year())
	case domain.PeriodYearly:
		return fmt.Sprintf("%d", start.Year())
	default:
		return start.Format("Jan 2006")
	}
}

// NextPeriodOptionText returns the cadence-accurate option label for borrowing
// from the destination budget's following period (#126).
func NextPeriodOptionText(o Over, t func(string, ...any) string) string {
	window := PeriodWindowLabel(o.Period, o.NextStart, o.NextEnd)
	switch o.Period {
	case domain.PeriodWeekly:
		if window != "" {
			return t("coverAll.sourceNextWeekWindow", window)
		}
		return t("coverAll.sourceNextWeek")
	case domain.PeriodQuarterly:
		if window != "" {
			return t("coverAll.sourceNextQuarterWindow", window)
		}
		return t("coverAll.sourceNextQuarter")
	case domain.PeriodYearly:
		if window != "" {
			return t("coverAll.sourceNextYearWindow", window)
		}
		return t("coverAll.sourceNextYear")
	case domain.PeriodBiweekly, domain.PeriodSemimonthly:
		if window != "" {
			return t("coverAll.sourceNextPaycheckWindow", window)
		}
		return t("coverAll.sourceNextPaycheck")
	default:
		if window != "" {
			return t("coverAll.sourceNextMonthWindow", window)
		}
		return t("coverAll.sourceNextMonth")
	}
}

// NextPeriodImpactText describes the before/after limits for both affected
// periods when covering an overage from the budget's own next period (#126).
func NextPeriodImpactText(o Over, t func(string, ...any) string, fmtM func(money.Money) string) string {
	if o.Shortfall.Amount <= 0 || o.Limit.Amount <= 0 {
		return ""
	}
	thisLabel := PeriodWindowLabel(o.Period, o.ThisStart, o.ThisEnd)
	nextLabel := PeriodWindowLabel(o.Period, o.NextStart, o.NextEnd)
	if thisLabel == "" || nextLabel == "" {
		return ""
	}
	thisAfter := money.New(o.Limit.Amount+o.Shortfall.Amount, o.Limit.Currency)
	nextAfterAmt := o.Limit.Amount - o.Shortfall.Amount
	if nextAfterAmt < 0 {
		nextAfterAmt = 0
	}
	nextAfter := money.New(nextAfterAmt, o.Limit.Currency)
	return t("coverAll.nextPeriodImpact", thisLabel, fmtM(o.Limit), fmtM(thisAfter), nextLabel, fmtM(o.Limit), fmtM(nextAfter))
}
