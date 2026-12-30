// SPDX-License-Identifier: MIT

package budgets

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestBudgetsWholeMatchProvedModel compares whole.go's guidance, runsOutAfter, and
// multi-period wholeLimit arithmetic against formal/lean/CashFlux/BudgetsWhole.lean
// via formal/lean/vectors/budgets-whole.tsv.
func TestBudgetsWholeMatchProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budgets-whole.tsv")
	if len(lines) < 270 {
		t.Fatalf("budgets-whole.tsv has only %d lines, want >= 270", len(lines))
	}
	for idx, line := range lines {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		v := make([]int64, len(fields))
		for j, s := range fields {
			var err error
			v[j], err = strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", idx+1, j, err)
			}
		}
		switch v[0] {
		case 0:
			checkWholeGuidanceAndRunsOutVector(t, idx+1, v)
		case 1:
			checkWholeLimitPeriodsVector(t, idx+1, v)
		case 2:
			checkRaiseVector(t, idx+1, v)
		default:
			t.Fatalf("line %d: unknown kind %d", idx+1, v[0])
		}
	}
}

func wholeVectorCurrency(t *testing.T, code int64) string {
	t.Helper()
	switch code {
	case 0:
		return "USD"
	case 1:
		return "JPY"
	case 2:
		return "KWD"
	default:
		t.Fatalf("unknown currency code %d", code)
		return ""
	}
}

func checkWholeGuidanceAndRunsOutVector(t *testing.T, row int, v []int64) {
	t.Helper()
	lim, sp, bLate, b1, b2, bSmooth, pbt, proj := v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8]
	daysLeft := int(v[9])
	wantLeft, wantBills, wantFree, wantPerDay := v[10], v[11], v[12], v[13]
	wantEndsWith, wantLasts, wantHasRO, wantRO := v[14], v[15] == 1, v[16] == 1, int(v[17])
	baseCur := wholeVectorCurrency(t, v[18])

	limitM := money.New(lim, baseCur)
	spentM := money.New(sp, baseCur)
	leftM, err := limitM.Sub(spentM)
	if err != nil {
		t.Fatalf("row %d (%s): left: %v", row, baseCur, err)
	}
	if leftM.Amount != wantLeft || leftM.Currency != baseCur {
		t.Fatalf("row %d (%s): Left = %v, want %d %s", row, baseCur, leftM, wantLeft, baseCur)
	}
	billsM := money.New(bLate+b1+b2+bSmooth, baseCur)
	if billsM.Amount != wantBills {
		t.Fatalf("row %d (%s): Bills = %d, want %d", row, baseCur, billsM.Amount, wantBills)
	}
	pbtM := money.New(pbt, baseCur)
	projM := money.New(proj, baseCur)

	endsWith, free, lasts, err := wholeEndsAndFree(limitM, leftM, billsM, pbtM, projM)
	if err != nil {
		t.Fatalf("row %d (%s): wholeEndsAndFree: %v", row, baseCur, err)
	}
	perDay := wholePerDay(free, daysLeft)
	if endsWith != money.New(wantEndsWith, baseCur) || free != money.New(wantFree, baseCur) || lasts != wantLasts || perDay != money.New(wantPerDay, baseCur) {
		t.Fatalf("row %d (%s): got ends=%v free=%v lasts=%v perDay=%v, want %d %d %v %d",
			row, baseCur, endsWith, free, lasts, perDay, wantEndsWith, wantFree, wantLasts, wantPerDay)
	}
	// Check conservation and PerDay never overpromises.
	if spentM.Amount+leftM.Amount != limitM.Amount {
		t.Fatalf("row %d (%s): spent + left != limit", row, baseCur)
	}
	if free.Amount <= 0 && perDay.Amount != 0 {
		t.Fatalf("row %d (%s): negative/zero free produced non-zero perDay %d", row, baseCur, perDay.Amount)
	}
	if free.Amount > 0 && perDay.Amount*int64(daysLeft+1) > free.Amount {
		t.Fatalf("row %d (%s): perDay*days (%d) > free (%d)", row, baseCur, perDay.Amount*int64(daysLeft+1), free.Amount)
	}

	// Verify real picture.runsOutAfter on the exact calendar grid (today 12:00 UTC -> today+daysLeft+1 00:00 UTC).
	today := time.Date(2026, time.March, 10, 0, 0, 0, 0, time.UTC)
	from := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	to := today.AddDate(0, 0, daysLeft+1)
	now := today.Add(12 * time.Hour)

	var recs []domain.Recurring
	var open []budgeting.CommittedItem
	addBill := func(id string, amt int64, due time.Time, smoothed bool) {
		if amt == 0 {
			return
		}
		recs = append(recs, domain.Recurring{
			ID: id, Label: id, Amount: money.New(-amt, baseCur),
			Cadence: domain.CadenceMonthly, NextDue: due, SmoothIntoBudgets: smoothed,
		})
		open = append(open, budgeting.CommittedItem{
			RecurringID: id, Label: id, Amount: money.New(amt, baseCur), Due: due, Smoothed: smoothed,
			Payments: []budgeting.OpenPayment{{Day: due, Amount: money.New(amt, baseCur)}},
		})
	}
	addBill("late", bLate, time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC), false)
	addBill("b1", b1, today.AddDate(0, 0, 2), false)
	addBill("b2", b2, today.AddDate(0, 0, 8), false)
	addBill("smooth", bSmooth, today.AddDate(0, 4, 0), true)

	pic := picture{
		calendar: calendar{now: now, base: baseCur},
		from:     from,
		to:       to,
		figures:  budgeting.ViewInput{Recurring: recs},
	}
	w := Whole{
		Limit: kernel.Total{Amount: limitM},
		Spent: kernel.Total{Amount: spentM},
		Left:  kernel.Total{Amount: leftM},
		Bills: kernel.Total{Amount: billsM},
		Lasts: lasts,
	}
	var gotRO time.Time
	if !w.Lasts {
		gotRO, err = pic.runsOutAfter(w, budgeting.Pace{Projected: projM}, open, pbtM)
		if err != nil {
			t.Fatalf("row %d (%s): runsOutAfter: %v", row, baseCur, err)
		}
	}
	if !gotRO.IsZero() != wantHasRO {
		t.Fatalf("row %d (%s): RunsOut = %v, want has=%v (offset=%d)", row, baseCur, gotRO, wantHasRO, wantRO)
	}
	if wantHasRO {
		wantDay := today.AddDate(0, 0, wantRO)
		if !gotRO.Equal(wantDay) {
			t.Fatalf("row %d (%s): RunsOut = %v, want %v (offset %d)", row, baseCur, gotRO, wantDay, wantRO)
		}
	}
}

// checkWholeLimitPeriodsVector takes the first, the second and the last week of a real month with as many days as the row
// says. The week begins on the weekday that gives the first one its days in the month.
func checkWholeLimitPeriodsVector(t *testing.T, row int, v []int64) {
	t.Helper()
	cur := wholeVectorCurrency(t, v[13])
	month := map[int64]time.Month{28: time.February, 30: time.April, 31: time.March}[v[2]]
	in := picture{from: date26(month, 1), to: date26(month+1, 1)}
	weekStart := in.from.AddDate(0, 0, int(v[6])).Weekday()
	weekly := domain.Budget{ID: "b", Period: domain.PeriodWeekly, Limit: money.New(10000, cur)}
	got := v[1]
	for i, part := range []struct {
		day                   time.Time
		boost, carry, carried int64
	}{{in.from, v[3], v[4], v[5]}, {in.from.AddDate(0, 0, int(v[6])), v[7], v[8], 1}, {in.to.AddDate(0, 0, -1), v[9], v[10], 1}} {
		start, end := budgeting.RangeOn(weekly, part.day, weekStart, time.Time{})
		view := budgeting.ViewBudget{Budget: weekly, Start: start, End: end, Boost: part.boost, Carry: money.New(part.carry, cur), HasCarry: part.carried == 1}
		view.Status.Limit = weekly.Limit
		more, err := in.periodExtra(view, i == 0)
		if err != nil || more.Currency != cur {
			t.Fatalf("row %d (%s) week %d: %v, %v", row, cur, i, more, err)
		}
		got += more.Amount
	}
	if got != v[12] {
		t.Fatalf("row %d (%s): wholeLimit = %d, want %d", row, cur, got, v[12])
	}
}

func date26(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

// checkRaiseVector compares what was added to one period of any rhythm, also of one that another rhythm cut short.
func checkRaiseVector(t *testing.T, row int, v []int64) {
	t.Helper()
	day := func(number int64) time.Time {
		return time.Date(int(number/10000), time.Month(number/100%100), int(number%100), 0, 0, 0, 0, time.UTC)
	}
	cur := wholeVectorCurrency(t, v[9])
	rhythm := []domain.Period{domain.PeriodWeekly, domain.PeriodBiweekly, domain.PeriodSemimonthly, domain.PeriodMonthly, domain.PeriodQuarterly, domain.PeriodYearly}[v[1]]
	b := domain.Budget{ID: "b", Period: rhythm, Limit: money.New(10000, cur)}
	if v[6] == 1 {
		b.Period, b.PeriodHistory = domain.PeriodSemimonthly, map[string]domain.Period{"2026-01-01": rhythm, day(v[3]).Format(time.DateOnly): domain.PeriodSemimonthly}
	}
	got, err := budgeting.RaiseInWindow(b, money.New(v[7], cur), day(v[2]), day(v[3]), day(v[4]), day(v[5]), currency.Rates{Base: cur})
	if err != nil || got != money.New(v[8], cur) {
		t.Fatalf("row %d (%s, %s): %v, %v, want %d", row, rhythm, cur, got, err, v[8])
	}
}
