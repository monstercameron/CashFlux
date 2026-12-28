// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// income is what comes in every month. Some households count on gifts, and got none: then nobody can say what the rest is.
func (h *stepHome) income() budgets.Income {
	if h.random.IntN(8) == 0 {
		h.seen["no income"]++
		return budgets.Income{Kind: budgets.IncomeFrom, CategoryIDs: []string{"gifts"}, Months: 1}
	}
	return budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(2000_00 + 100_00*h.random.Int64N(40))}
}

// on is the day of the page of a month: today, or the first of another month.
func (h *stepHome) on(m time.Month) time.Time {
	switch {
	case m < time.December:
		h.seen["from the month before"]++
	case m == time.December+2:
		h.seen["from the middle of a quarter to come"]++
	case m > time.December:
		h.seen["from the month to come"]++
	default:
		return h.today
	}
	return in2026(m, 1)
}

// figure names one figure of a month, or one that is of no month.
type figure struct {
	month time.Month
	what  string
}

// kept returns the month up to which nothing may change when the budgets were changed on the page of a month. An
// amount for a quarter or a year holds for all of it, and another rhythm leaves the days before the page fewer of it.
func (h *stepHome) kept(m time.Month, records []domain.Budget) time.Month {
	h.t.Helper()
	if m == time.December+1 {
		m = time.December
	}
	until := m
	for _, b := range records {
		if h.changed != "" && h.changed != b.ID {
			continue
		}
		for _, at := range []time.Time{in2026(m, 1), in2026(m, 0)} {
			start, _ := budgeting.RangeOn(b, at, time.Sunday, time.Time{})
			if rhythm := budgeting.RhythmOn(b, start); rhythm == domain.PeriodQuarterly || rhythm == domain.PeriodYearly {
				until = min(until, start.Month()+time.Month(12*(start.Year()-2026)))
			}
		}
	}
	return until
}

// past are all figures of the months from October to before another one, by what they are.
func (h *stepHome) past(until time.Month) map[figure]string {
	out := map[figure]string{}
	line := func(m time.Month, member string, l budgets.Line) {
		out[figure{m, member + " " + l.ID}] = fmt.Sprint(day(l.From), " base ", l.Base, " carried ", l.CarriedIn, " raised ", l.Raised, " limit ", l.Limit, " spent ", l.Spent, " aside ", l.SetAside, " left ", l.Left, " ", l.Standing, " ", l.Percent, "%")
	}
	for _, member := range []string{"", "ana"} {
		for m := time.October; m < until; m++ {
			page := h.page(m, member)
			for _, l := range page.Budgets {
				line(m, member, l)
			}
			out[figure{m, member + " page"}] = fmt.Sprint("planned ", page.Planned, " spent ", page.Spent, " saved ", page.Saved, " not planned ", page.Unassigned, " ", page.Opening.Case, page.Opening.Amount)
			if page.Pool != nil {
				out[figure{m, member + " pool"}] = fmt.Sprint(page.Pool.Target, page.Pool.Spent, page.Pool.Standing)
			}
			closing, err := h.api.Closing(h.t.Context(), in2026(m, 1), member)
			h.must(kernel.Receipt{}, err)
			out[figure{m, member + " finished"}] = fmt.Sprint(closing.Over, closing.OverTotal, closing.Left)
		}
		for m := time.October; m < until; m++ {
			at := in2026(m, 1)
			year, err := h.api.Year(h.t.Context(), at.Year(), member)
			h.must(kernel.Receipt{}, err)
			month := year.Months[at.Month()-1]
			out[figure{m, member + " year"}] = fmt.Sprint(month.Planned, month.Spent, month.Over)
			for _, row := range year.Budgets {
				out[figure{m, member + " year " + row.ID}] = fmt.Sprint(row.Months[at.Month()-1].Planned, row.Months[at.Month()-1].Spent, row.Months[at.Month()-1].Over)
			}
		}
	}
	for _, id := range stepCategories {
		why, err := h.api.Why(h.t.Context(), "b-"+id, h.today)
		h.must(kernel.Receipt{}, err)
		out[figure{what: "why " + id}] = strconv.Itoa(len(why.Earlier))
		for _, p := range why.Earlier {
			ends := p.To.Month() + time.Month(12*(p.To.Year()-2026))
			out[figure{ends, "why " + id + " " + day(p.From)}] = fmt.Sprint(p.Limit, p.Spent, p.Left)
		}
	}
	return out
}

// maximum holds a plan against the most that it may give out. Only what it may not change can be more, and it says so.
func (h *stepHome) maximum(ask budgets.PlanAsk, plan budgets.Proposal) {
	h.t.Helper()
	if ask.Max == nil {
		return
	}
	if plan.Total.Amount.Amount > ask.Max.Amount && (!plan.NoRoom || plan.Fixed.Amount.Amount <= ask.Max.Amount) {
		h.fail("the plan gives out %v, at most %v, and says there is room: %v", plan.Total, ask.Max, !plan.NoRoom)
	}
	if h.seen["a maximum that holds"]++; ask.RestID != "" && plan.Unassigned == nil {
		h.seen["a maximum without a rest"]++
	}
}

// rhythm lets a budget start again more or less often, with another amount or the same. Nothing that was carried into
// the period before is lost. The old rhythm on the same day, and Undo, leave everything as it was.
func (h *stepHome) rhythm(id string, form budgets.Form, at time.Time, did func(what, format string, args ...any)) {
	old, amount := form.Draft, form.Draft.Amount
	form.Draft.Period, form.Draft.Day = allPeriods[h.random.IntN(len(allPeriods))], at
	if h.random.IntN(2) == 0 || !amount.IsPositive() { // The form refuses an amount of nothing.
		form.Draft.Amount.Amount = 5_00 * (1 + h.random.Int64N(150))
	}
	if form.Draft.Period == old.Period {
		return
	}
	did("rhythm", "%s changed on %s from %v %s to %v %s", id, day(at), amount, old.Period, form.Draft.Amount, form.Draft.Period)
	eve := in2026(at.Month()+time.Month(12*(at.Year()-2026)), 0) // the day before the month of the page
	records, before, simple, earlier := h.storedBudgets(), h.lineOn(id, at), h.simple(id, at), h.lineOn(id, eve)
	receipt := h.must(h.api.Edit(h.t.Context(), budgets.Edit{Draft: form.Draft, Stamp: form.Stamp}))
	changed, err := h.api.Form(h.t.Context(), id, at)
	if h.must(kernel.Receipt{}, err); changed.Draft.Period != form.Draft.Period || changed.Draft.Amount != form.Draft.Amount {
		h.fail("%s has %v %s in its form", id, changed.Draft.Amount, changed.Draft.Period)
	}
	if is := h.lineOn(id, eve); is.Period != earlier.Period || is.From != earlier.From {
		h.fail("%s was %s from %s on in the month before the page, and now %s from %s on", id, earlier.Period, day(earlier.From), is.Period, day(is.From))
	}
	if cut := h.lineOn(id, before.From); cut.Period == before.Period && cut.To.Before(before.To) && cut.From.Equal(before.From) && cut.State != budgets.Unavailable && before.State != budgets.Unavailable { // Without a rate nobody can say it.
		if cut.CarriedIn.Amount != before.CarriedIn.Amount {
			h.fail("%v was carried into %s from %s on, and now %v", before.CarriedIn, id, day(before.From), cut.CarriedIn)
		}
		if cut.CarriedIn.IsPositive() {
			h.seen["carried into a cut period"]++
		}
	}
	if h.random.IntN(3) == 0 && simple && amount.IsPositive() {
		did("rhythm there and back", "and back to %v %s", amount, old.Period)
		old.Day = at
		h.must(h.api.Edit(h.t.Context(), budgets.Edit{Draft: old, Stamp: changed.Stamp}))
		if is := h.lineOn(id, at); is.From != before.From || is.To != before.To || is.Limit != before.Limit || is.CarriedIn != before.CarriedIn {
			h.fail("the budget was %+v\nand is %+v", before, is)
		}
		return
	}
	if h.random.IntN(2) > 0 {
		return
	}
	did("rhythm undone", "and that was undone")
	_, err = h.f.Undo(h.t.Context(), receipt)
	if h.must(kernel.Receipt{}, err); h.storedBudgets() != records {
		h.fail("the budgets were\n%s\nand after Undo they are\n%s", records, h.storedBudgets())
	}
}

// simple reports that a budget has no one-off amounts in other periods from the month of a day on, which another
// rhythm puts together for good.
func (h *stepHome) simple(id string, at time.Time) bool {
	h.t.Helper()
	b := h.budgets()[slices.IndexFunc(h.budgets(), func(b domain.Budget) bool { return b.ID == id })]
	month, running := in2026(at.Month(), 1), budgeting.KeyOn(b, at, time.Sunday, time.Time{})
	if at.Year() > 2026 {
		month = in2026(time.December+at.Month(), 1)
	}
	for key := range b.PeriodBoosts {
		if key >= day(month) && key != running {
			return false
		}
	}
	return true
}

// budgets are the budgets as they are stored.
func (h *stepHome) budgets() []domain.Budget {
	h.t.Helper()
	all, err := kernel.Query(h.t.Context(), h.f.Kernel, func(r kernel.Reader) ([]domain.Budget, error) { return kernel.List(r, kernel.Budgets) })
	h.must(kernel.Receipt{}, err)
	return all
}

// lineOn is what Why says of a budget in its period with a day.
func (h *stepHome) lineOn(id string, at time.Time) budgets.Line {
	h.t.Helper()
	why, err := h.api.Why(h.t.Context(), id, at)
	h.must(kernel.Receipt{}, err)
	return why.Line
}
