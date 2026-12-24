// SPDX-License-Identifier: MIT

// Package recurringview prepares checked recurring-flow amounts and schedule
// occurrences for the Bills & Recurring surface. It has no UI or store access.
package recurringview

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	budgetrecurring "github.com/monstercameron/CashFlux/internal/budgetview/recurring"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// FlowFact carries the original schedule and its checked monthly amount in the
// selected base currency. A failure is attached to this flow so other readable
// rows can keep their own known values.
type FlowFact struct {
	Recurring        domain.Recurring
	MonthlyAmount    int64
	MonthlyAvailable bool
	MonthlyError     error
	YearlyAmount     int64
	YearlyAvailable  bool
	SharePercent     float64
	ShareAvailable   bool
}

// OccurrenceFact is one overdue or upcoming occurrence projected from a flow.
// Amount is expressed in the model's base currency when AmountAvailable is true.
type OccurrenceFact struct {
	Recurring       domain.Recurring
	Date            time.Time
	Overdue         bool
	Amount          money.Money
	AmountAvailable bool
	AmountError     error
}

// Model is an immutable set of prepared recurring facts. Aggregate availability
// is separate from row availability: one bad currency or amount must not hide
// unrelated flow definitions or their individually known amounts.
type Model struct {
	Base string

	Flows                             []FlowFact
	MonthlyIn, MonthlyOut, MonthlyNet int64
	MonthlyAvailable                  bool
	MonthlyError                      error
	MonthlyMissing                    []string
	IncomeShareAvailable              bool
	ExpenseShareAvailable             bool

	Occurrences             []OccurrenceFact
	UpcomingIn, UpcomingOut int64
	UpcomingTotalsAvailable bool
	UpcomingTotalsError     error
	UpcomingMissing         []string
}

// MonthlyExpenseTotal sums the positive magnitudes of known negative-flow
// monthly facts. It is used for the subscription lens subtotal.
func MonthlyExpenseTotal(flows []FlowFact) (int64, error) {
	var total int64
	for _, flow := range flows {
		if !flow.MonthlyAvailable {
			if flow.MonthlyError != nil {
				return 0, fmt.Errorf("recurring %q monthly amount: %w", flow.Recurring.ID, flow.MonthlyError)
			}
			return 0, fmt.Errorf("recurring %q monthly amount unavailable", flow.Recurring.ID)
		}
		if flow.MonthlyAmount >= 0 {
			continue
		}
		magnitude, err := money.Abs(flow.MonthlyAmount)
		if err != nil {
			return 0, fmt.Errorf("recurring %q monthly magnitude: %w", flow.Recurring.ID, err)
		}
		total, err = money.Add(total, magnitude)
		if err != nil {
			return 0, fmt.Errorf("recurring expense total: %w", err)
		}
	}
	return total, nil
}

// AnnualizeMonthly scales a monthly minor-unit amount to twelve months with a
// checked wide intermediate.
func AnnualizeMonthly(monthly int64) (int64, error) {
	return money.MulDiv(monthly, 12, 1, money.RoundTowardZero)
}

// SegmentSummary holds the monthly and annualized totals for the active
// recurring lineup segment ("all", "bills", "subs", or "income").
type SegmentSummary struct {
	Label   string
	Monthly int64
	Annual  int64
}

// SummarizeSegment totals the active filtered flows for the selected lineup
// segment so the summary badge always matches the active tab rather than
// staying pinned to subscriptions (#191) and leaves out paused or cancelled
// flows (#533). When every active matching flow carries a checked yearly
// amount, the monthly total is rounded once from the yearly sum.
func SummarizeSegment(segment string, flows []FlowFact) (SegmentSummary, error) {
	label := "Net"
	switch segment {
	case "subs":
		label = "Subscriptions"
	case "bills":
		label = "Bills"
	case "income":
		label = "Income"
	}
	var monthlyTotal, yearlyTotal int64
	matched := 0
	allYearly := true
	for _, f := range flows {
		if !f.Recurring.Active() {
			continue
		}
		if !f.MonthlyAvailable {
			return SegmentSummary{Label: label}, f.MonthlyError
		}
		var mVal, yVal int64
		var err error
		switch segment {
		case "subs", "bills":
			if f.MonthlyAmount >= 0 {
				continue
			}
			mVal, err = money.Abs(f.MonthlyAmount)
			if err == nil && f.YearlyAvailable {
				yVal, err = money.Abs(f.YearlyAmount)
			}
		case "income":
			if f.MonthlyAmount <= 0 {
				continue
			}
			mVal = f.MonthlyAmount
			yVal = f.YearlyAmount
		default:
			mVal = f.MonthlyAmount
			yVal = f.YearlyAmount
		}
		if err != nil {
			return SegmentSummary{Label: label}, err
		}
		matched++
		monthlyTotal, err = money.Add(monthlyTotal, mVal)
		if err != nil {
			return SegmentSummary{Label: label}, err
		}
		if f.YearlyAvailable && allYearly {
			yearlyTotal, err = money.Add(yearlyTotal, yVal)
			if err != nil {
				allYearly = false
			}
		} else {
			allYearly = false
		}
	}
	if matched == 0 {
		return SegmentSummary{Label: label}, nil
	}
	if allYearly {
		month, err := Monthly(money.New(yearlyTotal, ""))
		if err != nil {
			return SegmentSummary{Label: label}, err
		}
		return SegmentSummary{Label: label, Monthly: month.Amount, Annual: yearlyTotal}, nil
	}
	a, err := AnnualizeMonthly(monthlyTotal)
	return SegmentSummary{Label: label, Monthly: monthlyTotal, Annual: a}, err
}

func unknownRateCode(err error, code string) string {
	if !errors.Is(err, currency.ErrUnknownRate) {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(code))
}

func compactSorted(codes []string) []string {
	if len(codes) == 0 {
		return nil
	}
	slices.Sort(codes)
	return slices.Compact(codes)
}

// Build prepares checked monthly facts and the overdue/upcoming 30-day
// occurrences for the recurring surface. Paused and cancelled flows stay in
// Flows with their own row figures so they remain visible, but are excluded
// from totals, shares, missing-rate lists, and occurrences (#533). Monthly
// totals round once from the summed yearly amounts when each active flow fits
// in a yearly int64. Occurrences include the cutoff date and retain the
// eight-per-flow safety cap.
func Build(flows []domain.Recurring, now time.Time, base string, rates currency.Rates) Model {
	if base == "" {
		base = rates.Base
	}
	if base == "" {
		base = "USD"
	}
	rates.Base = base
	model := Model{
		Base: base, MonthlyAvailable: true, UpcomingTotalsAvailable: true,
		IncomeShareAvailable: true, ExpenseShareAvailable: true,
	}
	model.Flows = make([]FlowFact, 0, len(flows))
	monthlyIn, monthlyOut := int64(0), int64(0)
	yearlyIn, yearlyOut := int64(0), int64(0)
	allYearlyIn, allYearlyOut := true, true
	var monthlyMissing []string

	for _, flow := range flows {
		fact := FlowFact{Recurring: flow}
		code := flow.Amount.Currency
		if code == "" {
			code = base
		}
		var err error
		if yearly, yErr := Yearly(flow.Amount, flow.Cadence); yErr == nil {
			yearly.Currency = code
			var converted money.Money
			converted, err = rates.Convert(yearly, base)
			if err == nil {
				fact.YearlyAmount = converted.Amount
				fact.YearlyAvailable = true
				var month money.Money
				month, err = Monthly(converted)
				if err == nil {
					fact.MonthlyAmount = month.Amount
					fact.MonthlyAvailable = true
				}
			}
		} else {
			monthly, mErr := budgetrecurring.MonthlyEquivalent(flow)
			err = mErr
			if err == nil {
				var converted money.Money
				converted, err = rates.Convert(money.New(monthly, code), base)
				if err == nil {
					fact.MonthlyAmount = converted.Amount
					fact.MonthlyAvailable = true
				}
			}
		}
		if err != nil {
			fact.MonthlyError = fmt.Errorf("recurring %q monthly amount: %w", flow.ID, err)
			if !flow.Active() {
				model.Flows = append(model.Flows, fact)
				continue
			}
			model.MonthlyAvailable = false
			model.MonthlyError = errors.Join(model.MonthlyError, fact.MonthlyError)
			if missing := unknownRateCode(err, code); missing != "" {
				monthlyMissing = append(monthlyMissing, missing)
			}
			if flow.Amount.Amount >= 0 {
				model.IncomeShareAvailable = false
			} else {
				model.ExpenseShareAvailable = false
			}
			model.Flows = append(model.Flows, fact)
			continue
		}
		if !flow.Active() {
			model.Flows = append(model.Flows, fact)
			continue
		}
		if fact.MonthlyAmount >= 0 {
			monthlyIn, err = money.Add(monthlyIn, fact.MonthlyAmount)
			if err != nil {
				model.IncomeShareAvailable = false
			}
			if fact.YearlyAvailable && allYearlyIn {
				var yErr error
				yearlyIn, yErr = money.Add(yearlyIn, fact.YearlyAmount)
				if yErr != nil {
					allYearlyIn = false
				}
			} else {
				allYearlyIn = false
			}
		} else {
			magnitude, absErr := money.Abs(fact.MonthlyAmount)
			err = absErr
			if err == nil {
				monthlyOut, err = money.Add(monthlyOut, magnitude)
			}
			if err != nil {
				model.ExpenseShareAvailable = false
			}
			if fact.YearlyAvailable && allYearlyOut {
				yMag, yErr := money.Abs(fact.YearlyAmount)
				if yErr == nil {
					yearlyOut, yErr = money.Add(yearlyOut, yMag)
				}
				if yErr != nil {
					allYearlyOut = false
				}
			} else {
				allYearlyOut = false
			}
		}
		if err != nil {
			model.MonthlyAvailable = false
			model.MonthlyError = errors.Join(model.MonthlyError, fmt.Errorf("recurring monthly total: %w", err))
		}
		model.Flows = append(model.Flows, fact)
	}
	if allYearlyIn && model.IncomeShareAvailable {
		if m, err := Monthly(money.New(yearlyIn, base)); err == nil {
			monthlyIn = m.Amount
		}
	}
	if allYearlyOut && model.ExpenseShareAvailable {
		if m, err := Monthly(money.New(yearlyOut, base)); err == nil {
			monthlyOut = m.Amount
		}
	}
	model.MonthlyMissing = compactSorted(monthlyMissing)
	if model.MonthlyAvailable {
		if monthlyNet, err := money.Sub(monthlyIn, monthlyOut); err == nil {
			model.MonthlyIn, model.MonthlyOut, model.MonthlyNet = monthlyIn, monthlyOut, monthlyNet
		} else {
			model.MonthlyAvailable = false
			model.MonthlyError = errors.Join(model.MonthlyError, fmt.Errorf("recurring monthly total: %w", err))
		}
	}
	for i := range model.Flows {
		fact := &model.Flows[i]
		if !fact.Recurring.Active() || !fact.MonthlyAvailable {
			continue
		}
		if fact.MonthlyAmount >= 0 && model.IncomeShareAvailable {
			fact.ShareAvailable = true
			if allYearlyIn && fact.YearlyAvailable && yearlyIn > 0 {
				fact.SharePercent = float64(fact.YearlyAmount) / float64(yearlyIn) * 100
			} else if monthlyIn > 0 {
				fact.SharePercent = float64(fact.MonthlyAmount) / float64(monthlyIn) * 100
			}
		} else if fact.MonthlyAmount < 0 && model.ExpenseShareAvailable {
			fact.ShareAvailable = true
			if allYearlyOut && fact.YearlyAvailable && yearlyOut > 0 {
				if magnitude, err := money.Abs(fact.YearlyAmount); err == nil {
					fact.SharePercent = float64(magnitude) / float64(yearlyOut) * 100
				}
			} else if magnitude, err := money.Abs(fact.MonthlyAmount); err == nil && monthlyOut > 0 {
				fact.SharePercent = float64(magnitude) / float64(monthlyOut) * 100
			}
		}
	}

	today := calendarDay(now)
	cutoff := today.AddDate(0, 0, 30)
	upcomingIn, upcomingOut := int64(0), int64(0)
	var upcomingMissing []string
	for _, flow := range flows {
		if !flow.Active() {
			continue
		}
		for _, date := range shownDates(flow, cutoff) {
			fact := OccurrenceFact{
				Recurring: flow,
				Date:      date,
				Overdue:   calendarDay(date).Before(today),
			}
			amount := flow.Amount
			if amount.Currency == "" {
				amount.Currency = base
			}
			fact.Amount, fact.AmountError = rates.Convert(amount, base)
			fact.AmountAvailable = fact.AmountError == nil
			if fact.AmountError != nil {
				if missing := unknownRateCode(fact.AmountError, amount.Currency); missing != "" {
					upcomingMissing = append(upcomingMissing, missing)
				}
				fact.AmountError = fmt.Errorf("recurring %q occurrence amount: %w", flow.ID, fact.AmountError)
				model.UpcomingTotalsAvailable = false
				model.UpcomingTotalsError = errors.Join(model.UpcomingTotalsError, fact.AmountError)
			} else if fact.Amount.Amount >= 0 {
				var sumErr error
				upcomingIn, sumErr = money.Add(upcomingIn, fact.Amount.Amount)
				if sumErr != nil {
					model.UpcomingTotalsAvailable = false
					model.UpcomingTotalsError = errors.Join(model.UpcomingTotalsError, fmt.Errorf("recurring upcoming income total: %w", sumErr))
				}
			} else {
				var magnitude int64
				magnitude, err := money.Abs(fact.Amount.Amount)
				if err == nil {
					upcomingOut, err = money.Add(upcomingOut, magnitude)
				}
				if err != nil {
					model.UpcomingTotalsAvailable = false
					model.UpcomingTotalsError = errors.Join(model.UpcomingTotalsError, fmt.Errorf("recurring upcoming expense total: %w", err))
				}
			}
			model.Occurrences = append(model.Occurrences, fact)
		}
	}
	model.UpcomingMissing = compactSorted(upcomingMissing)
	sort.SliceStable(model.Flows, func(i, j int) bool {
		return model.Flows[i].Recurring.NextDue.Before(model.Flows[j].Recurring.NextDue)
	})
	sort.SliceStable(model.Occurrences, func(i, j int) bool {
		return model.Occurrences[i].Date.Before(model.Occurrences[j].Date)
	})
	if model.UpcomingTotalsAvailable {
		model.UpcomingIn, model.UpcomingOut = upcomingIn, upcomingOut
	}
	return model
}

// shownDates returns when the next payments of a flow are due, up to a day.
func shownDates(flow domain.Recurring, cutoff time.Time) []time.Time {
	var out []time.Time
	date := flow.NextDue
	for i := 0; i < 8 && !calendarDay(date).After(cutoff); i++ {
		if !flow.MovedAway(date) {
			out = append(out, date)
		}
		date = flow.DueAfter(date)
	}
	for _, moved := range flow.MovedIn(time.Time{}, cutoff) {
		out = append(out, moved.Day)
	}
	return out
}
