// SPDX-License-Identifier: MIT

package budgeting

import (
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestPeriodIndexMatchesLegacyAllBudgetKinds(t *testing.T) {
	now := mustDate("2026-06-15")
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	cats := []domain.Category{
		{ID: "food", Name: "Food", Kind: domain.KindExpense},
		{ID: "groceries", Name: "Groceries", ParentID: "food", Kind: domain.KindExpense},
		{ID: "dining", Name: "Dining", ParentID: "food", Kind: domain.KindExpense},
		{ID: "bills", Name: "Bills", Kind: domain.KindExpense},
		{ID: "travel", Name: "Travel", Kind: domain.KindExpense},
		{ID: "savings", Name: "Savings", Kind: domain.KindExpense},
		{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "chk", Date: mustDate("2026-04-10"), CategoryID: "groceries", Amount: usd(-120_00), Source: domain.TxnSourceManual},
		{ID: "t2", AccountID: "chk", Date: mustDate("2026-05-05"), CategoryID: "groceries", Amount: usd(-150_00), Source: domain.TxnSourceManual},
		{ID: "t3", AccountID: "chk", Date: mustDate("2026-05-12"), CategoryID: "dining", Amount: usd(-60_00), Source: domain.TxnSourceManual},
		{ID: "t4", AccountID: "chk", Date: mustDate("2026-05-18"), CategoryID: "bills", Amount: money.New(-100_00, "EUR"), Source: domain.TxnSourceManual},
		{ID: "t5", AccountID: "chk", Date: mustDate("2026-05-20"), CategoryID: "salary", Amount: usd(3000_00), Source: domain.TxnSourceManual},
		{ID: "t6", AccountID: "chk", Date: mustDate("2026-06-03"), CategoryID: "groceries", Amount: usd(-90_00), Source: domain.TxnSourceManual},
		{ID: "t7", AccountID: "chk", Date: mustDate("2026-06-04"), CategoryID: "groceries", Amount: usd(15_00), Source: domain.TxnSourceManual}, // refund
		{ID: "t8", AccountID: "chk", Date: mustDate("2026-06-07"), Amount: usd(-80_00), Source: domain.TxnSourceManual,
			Splits: []domain.CategorySplit{{CategoryID: "dining", Amount: usd(-50_00)}, {CategoryID: "travel", Amount: usd(-30_00)}}},
		{ID: "t9", AccountID: "chk", Date: mustDate("2026-06-09"), CategoryID: "travel", Tags: []string{"vacation"}, Amount: usd(-45_00), Source: domain.TxnSourceManual},
		{ID: "t10", AccountID: "chk", Date: mustDate("2026-06-11"), CategoryID: "savings", Amount: usd(-250_00), Source: domain.TxnSourceManual},
		{ID: "t11", AccountID: "chk", Date: mustDate("2026-06-12"), CategoryID: "bills", Amount: usd(-75_00), Source: domain.TxnSourceManual},
		{ID: "t12", AccountID: "chk", Date: mustDate("2026-06-14"), CategoryID: "salary", Amount: usd(3200_00), Source: domain.TxnSourceManual},
		{ID: "t13", AccountID: "chk", Date: mustDate("2026-06-25"), CategoryID: "groceries", Amount: usd(-40_00), Source: domain.TxnSourceManual}, // future in month
		{ID: "t14", AccountID: "chk", Date: mustDate("2026-06-10"), CategoryID: "travel", Amount: usd(-20_00), Tags: []string{"vacation"}, Source: domain.TxnSourceManual},
	}
	// Strip invalid field if needed — txns already valid.
	recs := []domain.Recurring{
		{ID: "r1", Label: "Insurance", AccountID: "chk", CategoryID: "bills", Amount: usd(-600_00), Cadence: domain.CadenceYearly, NextDue: mustDate("2026-12-01"), SmoothIntoBudgets: true},
		{ID: "r2", Label: "Internet", AccountID: "chk", CategoryID: "bills", Amount: usd(-75_00), Cadence: domain.CadenceMonthly, NextDue: mustDate("2026-06-22")},
	}
	budgets := []domain.Budget{
		{ID: "simple", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(400_00), Scope: domain.ScopeShared},
		{ID: "zb-pool", Name: "Zero-based dining", CategoryID: "dining", Period: domain.PeriodMonthly, Limit: usd(150_00), Scope: domain.ScopeShared, Methodology: string(MethodZeroBased),
			PeriodBoosts: map[string]int64{PeriodKeyWithWeekStart(domain.PeriodMonthly, now, time.Time{}, time.Monday): 25_00}},
		{ID: "zb-weekly", Name: "Zero-based weekly", CategoryID: "groceries", Period: domain.PeriodWeekly, Limit: usd(120_00), Scope: domain.ScopeShared, Methodology: string(MethodZeroBased)},
		{ID: "env", Name: "Envelope groceries", CategoryID: "groceries", Period: domain.PeriodMonthly, Limit: usd(200_00), Scope: domain.ScopeShared, Rollover: true, RolloverStart: mustDate("2026-04-01"), Methodology: string(MethodEnvelope)},
		{ID: "flex", Name: "Flex bills", CategoryID: "bills", Period: domain.PeriodMonthly, Limit: usd(200_00), Scope: domain.ScopeShared, Methodology: string(MethodFlex)},
		{ID: "save", Name: "Save target", CategoryID: "savings", Period: domain.PeriodMonthly, Limit: usd(300_00), Scope: domain.ScopeShared, Direction: domain.DirectionSave},
		{ID: "tag", Name: "Vacation", TrackedTags: []string{"vacation"}, Period: domain.PeriodQuarterly, Limit: usd(500_00), Scope: domain.ScopeShared},
	}

	netted := NewNettedLedger(txns)
	for _, method := range []Methodology{MethodSimple, MethodZeroBased, MethodEnvelope, MethodFlex} {
		for _, poolRollover := range []bool{false, true} {
			base := ViewInput{
				Ledger:          &netted,
				Period:          ViewPeriod{Anchor: now, Now: now, WeekStart: time.Monday},
				Transactions:    netted,
				Categories:      cats,
				Recurring:       recs,
				Rates:           rates,
				Base:            "USD",
				PoolRollover:    poolRollover,
				ShowPrior:       true,
				HouseholdMethod: method,
			}
			spans := make([]PeriodSpan, 0, len(budgets)*2)
			for _, b := range budgets {
				s, e := PeriodRangeAnchored(b.Period, base.Period.Anchor, base.Period.WeekStart, base.Period.PayCycleAnchor)
				ps, pe := PreviousPeriodRangeAnchored(b.Period, base.Period.Anchor, base.Period.WeekStart, base.Period.PayCycleAnchor)
				spans = append(spans, PeriodSpan{Start: s, End: e}, PeriodSpan{Start: ps, End: pe})
			}
			indexed := base
			indexed.PeriodIndex = BuildPeriodIndex(netted, spans)

			for _, b := range budgets {
				want := EvaluateViewBudget(b, base)
				got := EvaluateViewBudget(b, indexed)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("method=%s pool=%v budget=%s:\ngot:  %+v\nwant: %+v", method, poolRollover, b.ID, got, want)
				}
			}
		}
	}
}
