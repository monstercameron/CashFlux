// SPDX-License-Identifier: MIT
package planning

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/forecast"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCheckedPlanIntegerOverflowIsUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name string
		plan domain.Plan
	}{
		{"max plus one", domain.Plan{StartBalance: math.MaxInt64, HorizonMonths: 1, Items: []domain.PlanItem{recItem("in", 1)}}},
		{"min minus one", domain.Plan{StartBalance: math.MinInt64, HorizonMonths: 1, Items: []domain.PlanItem{oneItem("out", 1, -1)}}},
		{"monthly cancellation overflow", domain.Plan{HorizonMonths: 1, Items: []domain.PlanItem{recItem("max", math.MaxInt64), recItem("one", 1), recItem("cancel", -1)}}},
		{"compounding flow order", domain.Plan{StartBalance: math.MaxInt64, HorizonMonths: 1, AnnualReturnPct: -1e-20, Items: []domain.PlanItem{recItem("first", 1), recItem("later", -1)}}},
		{"return balance overflow", domain.Plan{StartBalance: math.MaxInt64, HorizonMonths: 1, AnnualReturnPct: 12}},
		{"return conversion overflow", domain.Plan{StartBalance: math.MaxInt64, HorizonMonths: 1, AnnualReturnPct: math.MaxFloat64}},
		{"growth conversion overflow", domain.Plan{HorizonMonths: 13, Items: []domain.PlanItem{growItem("growth", 1, math.MaxFloat64)}}},
		{"growth factor overflow", domain.Plan{HorizonMonths: 25, Items: []domain.PlanItem{growItem("growth", 1, math.MaxFloat64)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			curve, err := ProjectChecked(tc.plan)
			if curve != nil || !errors.Is(err, money.ErrOverflow) {
				t.Fatalf("overflow curve %v: %v", curve, err)
			}
			summary, err := EvaluateChecked(tc.plan)
			if summary != (Summary{}) || !errors.Is(err, money.ErrOverflow) {
				t.Fatalf("overflow summary %+v %v", summary, err)
			}
		})
	}
}
func TestCheckedPlanRatesOnlyRejectWhenUsed(t *testing.T) {
	for _, rate := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		for _, p := range []domain.Plan{{StartBalance: 1, HorizonMonths: 1, AnnualReturnPct: rate}, {HorizonMonths: 13, Items: []domain.PlanItem{growItem("rate", 1, rate)}}} {
			curve, err := ProjectChecked(p)
			if curve != nil || !errors.Is(err, ErrInvalidAssumption) {
				t.Fatalf("invalid rate used: %v %v", curve, err)
			}
		}
		for _, p := range []domain.Plan{{StartBalance: -1, HorizonMonths: 2, AnnualReturnPct: rate}, {HorizonMonths: 12, Items: []domain.PlanItem{growItem("no anniversary", 1, rate)}}, {HorizonMonths: 13, Items: []domain.PlanItem{growItem("zero", 0, rate)}}, {HorizonMonths: 2, Items: []domain.PlanItem{{Kind: domain.PlanItemOneTime, Amount: 1, Month: 1, AnnualGrowthPct: rate}}}} {
			if _, err := ProjectChecked(p); err != nil {
				t.Fatalf("unused rate blocked known amounts: %v", err)
			}
		}
	}
}
func TestCheckedPlanBoundsKindsAndZeroAreDistinct(t *testing.T) {
	for _, p := range []domain.Plan{{HorizonMonths: forecast.MaxProjectionMonths + 1}, {HorizonMonths: 1200, Items: make([]domain.PlanItem, 1000)}} {
		curve, err := ProjectChecked(p)
		if curve != nil || !errors.Is(err, forecast.ErrProjectionBounds) {
			t.Fatalf("bounds curve %v: %v", curve, err)
		}
	}
	p := domain.Plan{HorizonMonths: 2, Items: []domain.PlanItem{{Kind: "future", Amount: 1}}}
	if _, err := ProjectChecked(p); !errors.Is(err, ErrInvalidAssumption) {
		t.Fatalf("unknown kind: %v", err)
	}
	summary, err := EvaluateChecked(domain.Plan{HorizonMonths: 2})
	if err != nil || summary != (Summary{}) {
		t.Fatalf("valid zero unavailable: %+v %v", summary, err)
	}
}

// What is added up in between must fit too: the monthly sum does not, though the balances would.
func TestAPartialSummaryIsNeverReturned(t *testing.T) {
	p := domain.Plan{StartBalance: math.MinInt64 + 10, HorizonMonths: 1, AnnualReturnPct: 1, Items: []domain.PlanItem{recItem("max", math.MaxInt64), recItem("hundred", 100), recItem("offset", -math.MaxInt64)}}
	if curve, err := ProjectChecked(p); err != nil || !reflect.DeepEqual(curve, []int64{math.MinInt64 + 110}) {
		t.Fatalf("balances %v: %v", curve, err)
	}
	if summary, err := EvaluateChecked(p); summary != (Summary{}) || !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("partial summary %+v %v", summary, err)
	}
}

func TestAShareOfMoreThanEverythingIsRefused(t *testing.T) {
	for _, p := range []domain.Plan{
		{StartBalance: 100, HorizonMonths: 1, AnnualReturnPct: -100.5},
		{HorizonMonths: 13, Items: []domain.PlanItem{growItem("pay", 100, -101)}},
	} {
		if curve, err := ProjectChecked(p); curve != nil || !errors.Is(err, ErrInvalidAssumption) {
			t.Errorf("%+v: %v, %v", p, curve, err)
		}
	}
}
