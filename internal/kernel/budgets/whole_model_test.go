// SPDX-License-Identifier: MIT

package budgets

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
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
	if len(lines) < 170 {
		t.Fatalf("budgets-whole.tsv has only %d lines, want >= 170", len(lines))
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

func checkWholeLimitPeriodsVector(t *testing.T, row int, v []int64) {
	t.Helper()
	planned := v[1]
	b0, c0, hasC0, ov0, pd0 := v[2], v[3], v[4] == 1, int(v[5]), int(v[6])
	b1, c1, ov1, pd1 := v[7], v[8], int(v[9]), int(v[10])
	b2, c2, ov2, pd2 := v[11], v[12], int(v[13]), int(v[14])
	wantLimit := v[15]
	baseCur := wholeVectorCurrency(t, v[16])

	// Construct 3 contiguous periods overlapping [viewFrom, viewTo) with exact overlap/period lengths.
	viewFrom := time.Date(2026, time.March, 1, 0, 0, 0, 0, time.UTC)
	p0Start := viewFrom.AddDate(0, 0, -(pd0 - ov0))
	p0End := p0Start.AddDate(0, 0, pd0)
	p1Start := p0End
	p1End := p1Start.AddDate(0, 0, pd1)
	p2Start := p1End
	p2End := p2Start.AddDate(0, 0, pd2)
	viewTo := p2Start.AddDate(0, 0, ov2)
	if ov1 != pd1 {
		t.Fatalf("row %d: expected full middle period", row)
	}

	e0, err := periodExtra(b0, baseCur, money.New(c0, baseCur), hasC0, true, p0Start, p0End, viewFrom, viewTo)
	if err != nil {
		t.Fatalf("row %d (%s) p0: %v", row, baseCur, err)
	}
	e1, err := periodExtra(b1, baseCur, money.New(c1, baseCur), true, false, p1Start, p1End, viewFrom, viewTo)
	if err != nil {
		t.Fatalf("row %d (%s) p1: %v", row, baseCur, err)
	}
	e2, err := periodExtra(b2, baseCur, money.New(c2, baseCur), true, false, p2Start, p2End, viewFrom, viewTo)
	if err != nil {
		t.Fatalf("row %d (%s) p2: %v", row, baseCur, err)
	}
	if e0.Currency != baseCur || e1.Currency != baseCur || e2.Currency != baseCur {
		t.Fatalf("row %d (%s): currency drift e0=%s e1=%s e2=%s", row, baseCur, e0.Currency, e1.Currency, e2.Currency)
	}
	got := planned + e0.Amount + e1.Amount + e2.Amount
	if got != wantLimit {
		t.Fatalf("row %d (%s): wholeLimit = %d, want %d (e0=%d e1=%d e2=%d)", row, baseCur, got, wantLimit, e0.Amount, e1.Amount, e2.Amount)
	}
}
