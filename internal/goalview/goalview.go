// SPDX-License-Identifier: MIT

// Package goalview prepares the Goals page's owner-scoped picture in native Go.
// Dates are explicit inputs so deadline and pause transitions can be tested.
package goalview

import (
	"errors"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TimeKey identifies the calendar day at the place of now and the most recent goal
// deadline. The view can change when a deadline passes within a day. A pause ends
// with a day at that place (domain.Goal.IsPaused), so the day covers it.
// Stored goal changes must still invalidate the caller's data-revision key.
func TimeKey(all []domain.Goal, now time.Time) string {
	var transition time.Time
	for _, g := range all {
		if at := g.TargetDate; !at.After(now) && at.After(transition) {
			transition = at
		}
	}
	return now.Format("2006-01-02") + "|" + transition.UTC().Format(time.RFC3339Nano)
}

// Input contains the stored data and display scope needed to prepare a view.
type Input struct {
	Base, MemberID string
	Rates          currency.Rates
	Goals          []domain.Goal
	Accounts       []domain.Account
	Members        []domain.Member
	Categories     []domain.Category
	Tasks          []domain.Task
	Transactions   []domain.Transaction
	Funding        *FundingIndex
	Now            time.Time
}

// Pace carries the shared funding verdict and the base-currency figures behind it.
type Pace struct {
	Health                                 goals.Health
	RequiredMinor, FairMinor, SurplusMinor int64
}

// View is a read-only, sectioned picture of the visible goals. ExcludedCurrencies
// names currencies omitted from the summary when conversion is unavailable.
type View struct {
	Base                                                         string
	Accounts                                                     []domain.Account
	Members                                                      []domain.Member
	Categories                                                   []domain.Category
	Rows                                                         map[string]RowModel
	All, Active, Missed, Fund, Achieved                          []domain.Goal
	SavedTotal, SetAsideMin, TargetTotal, FundedTotal, LeftTotal money.Money
	OverallPct                                                   int
	Health                                                       map[string]Pace
	Overbooked                                                   map[string]bool
	ExcludedCurrencies                                           []string
	FundTargetTotal                                              money.Money
	FundExcludedCurrencies                                       []string
}

// Build scopes, classifies, sorts and totals goals without mutating its inputs.
// Only financial, in-flight goals contribute to the money summary. All figures
// use the same convertible subset so the percentage reconciles with the totals.
func Build(in Input) View {
	if in.Base == "" {
		in.Base = "USD"
	}
	v := View{Base: in.Base, Accounts: in.Accounts, Members: in.Members, Categories: in.Categories}
	tasks := goals.BuildTaskIndex(in.Tasks)
	v.Rows = make(map[string]RowModel, len(in.Goals))
	for _, g := range in.Goals {
		if !domain.InViewOf(g.OwnerID, in.MemberID) {
			continue
		}
		v.All = append(v.All, g)
		row := BuildRow(g, tasks[g.ID], in.Rates, in.Now)
		v.Rows[g.ID] = row
		switch {
		case g.Archived:
			v.Achieved = append(v.Achieved, g)
		case g.IsSinkingFund:
			v.Fund = append(v.Fund, g)
		case row.Evaluation.State == goals.StateMissed:
			v.Missed = append(v.Missed, g)
		default:
			v.Active = append(v.Active, g)
		}
	}
	sort.SliceStable(v.Active, func(i, j int) bool { return goals.LessForList(v.Active[i], v.Active[j]) })
	sort.SliceStable(v.Missed, func(i, j int) bool { return v.Missed[i].TargetDate.Before(v.Missed[j].TargetDate) })
	sort.SliceStable(v.Fund, func(i, j int) bool { return v.Fund[i].Name < v.Fund[j].Name })
	sort.SliceStable(v.Achieved, func(i, j int) bool { return v.Achieved[i].Name < v.Achieved[j].Name })
	inFlight := append(append([]domain.Goal(nil), v.Active...), v.Missed...)
	excluded := map[string]bool{}
	v.SavedTotal, v.SetAsideMin, v.TargetTotal = money.Zero(in.Base), money.Zero(in.Base), money.Zero(in.Base)
	for _, g := range inFlight {
		if !g.IsFinancial() {
			continue
		}
		if g.CurrentAmount.Currency == "" && g.CurrentAmount.Amount == 0 {
			g.CurrentAmount = money.Zero(g.TargetAmount.Currency)
		}
		saved, savedErr := in.Rates.Convert(g.CurrentAmount, in.Base)
		target, targetErr := in.Rates.Convert(g.TargetAmount, in.Base)
		setAside, asideErr := allocationTotal(g, in.Rates, in.Base)
		isRateErr := func(err error) bool {
			return errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate)
		}
		if asideErr != nil {
			if isRateErr(asideErr) {
				for _, allocation := range g.Allocations {
					if allocation.Amount.Amount == 0 {
						continue
					}
					if _, err := in.Rates.Convert(money.New(1, allocation.Amount.Currency), in.Base); isRateErr(err) {
						excluded[allocation.Amount.Currency] = true
					}
				}
				if _, err := in.Rates.Convert(money.New(1, g.TargetAmount.Currency), in.Base); isRateErr(err) {
					excluded[g.TargetAmount.Currency] = true
				}
			} else {
				for _, allocation := range g.Allocations {
					if allocation.Amount.Amount != 0 {
						excluded[allocation.Amount.Currency] = true
					}
				}
				excluded[g.TargetAmount.Currency] = true
			}
		}
		if savedErr != nil || targetErr != nil || asideErr != nil {
			if savedErr != nil {
				excluded[g.CurrentAmount.Currency] = true
			}
			if targetErr != nil {
				excluded[g.TargetAmount.Currency] = true
			}
			continue
		}
		// Checked money addition avoids showing a wrapped household total.
		s, se := v.SavedTotal.Add(saved)
		t, te := v.TargetTotal.Add(target)
		a, ae := v.SetAsideMin.Add(setAside)
		_, fundedErr := s.Add(a)
		if se != nil || te != nil || ae != nil || fundedErr != nil {
			excluded[g.TargetAmount.Currency] = true
			continue
		}
		v.SavedTotal, v.TargetTotal, v.SetAsideMin = s, t, a
	}
	for code := range excluded {
		v.ExcludedCurrencies = append(v.ExcludedCurrencies, code)
	}
	sort.Strings(v.ExcludedCurrencies)
	v.FundedTotal, _ = v.SavedTotal.Add(v.SetAsideMin)
	if v.FundedTotal.Currency == "" {
		v.FundedTotal = v.SavedTotal
	}
	// Ratio computes in integer arithmetic without overflowing funded*100.
	// Overall progress uses FundedTotal (saved + earmarked) so it agrees with
	// the "Funded so far" card and individual goal progress bars (#37).
	if v.TargetTotal.Amount > 0 && v.FundedTotal.Amount > 0 {
		if v.FundedTotal.Amount >= v.TargetTotal.Amount {
			v.OverallPct = 100
		} else {
			v.OverallPct = ratioPercent(v.FundedTotal.Amount, v.TargetTotal.Amount)
		}
	}
	v.LeftTotal, _ = v.TargetTotal.Sub(v.FundedTotal)
	if v.LeftTotal.Amount < 0 {
		v.LeftTotal = money.Zero(in.Base)
	}
	v.Health = healthFromRows(v.All, v.Rows, in.Transactions, in.Rates, in.Base, in.Now)
	for _, g := range v.All {
		r := v.Rows[g.ID]
		r.RetargetDate, r.HasRetarget = Retarget(g, r.Evaluation, v.Health[g.ID], in.Base, in.Rates, in.Now)
		v.Rows[g.ID] = r
	}
	v.FundTargetTotal, v.FundExcludedCurrencies = FundTargets(v.Fund, in.Rates, in.Base)
	if in.Funding != nil {
		v.Overbooked = in.Funding.Overbooked
	} else {
		v.Overbooked = Overbooked(in.Goals, in.Accounts, in.Transactions, in.Rates)
	}
	return v
}

// FundTargets sums financial, non-archived fund targets in base currency and
// reports currencies whose targets could not be converted or safely added.
func FundTargets(all []domain.Goal, rates currency.Rates, base string) (money.Money, []string) {
	total := money.Zero(base)
	excluded := map[string]bool{}
	for _, g := range all {
		if g.Archived || !g.IsFinancial() {
			continue
		}
		converted, err := rates.Convert(g.TargetAmount, base)
		if err == nil {
			converted, err = total.Add(converted)
		}
		if err != nil {
			excluded[g.TargetAmount.Currency] = true
			continue
		}
		total = converted
	}
	var codes []string
	for code := range excluded {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return total, codes
}

func ratioPercent(n, d int64) int {
	// n<d and both are positive: repeated remainder addition is bounded by d.
	p, remainder := 0, int64(0)
	for range 100 {
		if remainder >= d-n {
			p++
			remainder -= d - n
		} else {
			remainder += n
		}
	}
	return p
}

// Health derives pace using the same monthly-surplus model as the assistant.
// A required amount with unavailable FX produces no verdict and consumes no
// fair-share slot; it cannot invent an on-track status or penalize other goals.
func Health(all []domain.Goal, txns []domain.Transaction, rates currency.Rates, base string, now time.Time) map[string]Pace {
	rows := make(map[string]RowModel, len(all))
	for _, g := range all {
		if g.IsFinancial() {
			rows[g.ID] = BuildRow(g, goals.TaskSummary{}, rates, now)
		}
	}
	return healthFromRows(all, rows, txns, rates, base, now)
}

func healthFromRows(all []domain.Goal, rows map[string]RowModel, txns []domain.Transaction, rates currency.Rates, base string, now time.Time) map[string]Pace {
	rates.Base = base
	month, err := cashflow.TrailingMonthly(txns, rates, now, cashflow.DefaultTrailingMonths)
	if err != nil || !month.Known() {
		return map[string]Pace{} // Nobody can say what is left while spending has no exchange rate.
	}
	surplus := month.Income - month.Spending
	type need struct {
		id     string
		amount int64
	}
	var needs []need
	for _, g := range all {
		// A day that passed, or that comes before the end of the pause, leaves nothing to keep pace with.
		if g.Archived || !g.IsFinancial() || !g.TargetDate.After(goals.SavingFrom(g, now)) {
			continue
		}
		e := rows[g.ID].Evaluation
		required, ok, err := e.MonthlyNeeded, e.HasMonthlyNeeded, e.Err
		if err != nil || !ok {
			continue
		}
		if required.Currency == "" {
			required.Currency = base
		}
		converted, err := rates.Convert(required, base)
		if err != nil {
			continue
		}
		needs = append(needs, need{g.ID, converted.Amount})
	}
	fair := int64(0)
	if surplus > 0 && len(needs) > 0 {
		fair = surplus / int64(len(needs))
	}
	out := make(map[string]Pace, len(needs))
	for _, n := range needs {
		if verdict := goals.AssessHealth(n.amount, surplus, len(needs)); verdict != goals.HealthNone {
			out[n.id] = Pace{verdict, n.amount, fair, surplus}
		}
	}
	return out
}

// Overbooked finds goals reserving more money than an account currently holds.
// Reservations are compared in the account's native currency; an unknown FX
// rate is never treated as parity. Archived goals retain their reservations.
func Overbooked(all []domain.Goal, accounts []domain.Account, txns []domain.Transaction, rates currency.Rates) map[string]bool {
	balances, _ := ledger.Balances(accounts, txns)
	return BuildFunding(all, accounts, balances, rates, rates.Base).Overbooked
}
