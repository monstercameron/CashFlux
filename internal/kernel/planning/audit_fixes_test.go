// SPDX-License-Identifier: MIT

package planning

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAssumptionsCheckRejectsZeroYearWhenUnset(t *testing.T) {
	today := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	zero := 0
	err := (Assumptions{Year: &zero}).check(today, "USD", storedAssumptions{})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("expected *kernel.InvalidError for Year=0, got %v", err)
	}
	if len(invalid.Problems) != 1 || invalid.Problems[0].Code != ProblemYear {
		t.Fatalf("problems = %+v, want single %s", invalid.Problems, ProblemYear)
	}
}

func TestStepForMinInt64UnitOneDoesNotOverflow(t *testing.T) {
	units := currency.Units{}
	got := stepFor(money.New(math.MinInt64, "JPY"), units)
	if got.Amount <= 0 {
		t.Fatalf("stepFor(MinInt64) = %v, want positive step", got)
	}
}
