// SPDX-License-Identifier: MIT

package debt_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
)

func TestUtilitiesExcludedFromDebtArea(t *testing.T) {
	yes := true
	power := domain.Account{
		ID: "power", Name: "City Power", Class: domain.ClassLiability, Type: domain.TypeUtilities, Currency: "USD",
		OpeningBalance: usd(-150_00), InterestRateAPR: ptr(18.0), MinPayment: usd(150_00),
		DueDayOfMonth: 15, BalanceAsOf: on(2026, 6, 20), IncludeInPayoff: &yes,
	}
	water := domain.Account{
		ID: "water", Name: "Metro Water", Class: domain.ClassLiability, Type: domain.TypeUtilities, Currency: "USD",
		OpeningBalance: usd(0), DueDayOfMonth: 20, BalanceAsOf: on(2026, 6, 20),
	}
	_, api := household(t, power, water)

	frame, err := api.Frame(t.Context())
	if err != nil {
		t.Fatalf("Frame: %v", err)
	}
	if frame.HasDebts {
		t.Errorf("Frame.HasDebts = true, want false for utility-only household")
	}
	if len(frame.Planned) != 0 {
		t.Errorf("Frame.Planned = %+v, want empty", frame.Planned)
	}

	gotPage := page(t, api, debt.View{})
	if len(gotPage.Planned.Rows) != 0 || len(gotPage.Outside.Rows) != 0 {
		t.Errorf("Page rows: planned=%+v outside=%+v, want both empty", gotPage.Planned.Rows, gotPage.Outside.Rows)
	}
	if gotPage.Answer.Case != debt.Nothing {
		t.Errorf("Page.Answer.Case = %q, want %q", gotPage.Answer.Case, debt.Nothing)
	}

	for _, id := range []string{"power", "water"} {
		if d := detail(t, api, id, debt.View{}); !d.Gone {
			t.Errorf("Detail(%q).Gone = false, want true", id)
		}
		_, err := api.SetInPlan(t.Context(), id, true)
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 || invalid.Problems[0].Code != debt.ProblemNotDebt {
			t.Errorf("SetInPlan(%q) error = %v, want %s", id, err, debt.ProblemNotDebt)
		}
	}
}
