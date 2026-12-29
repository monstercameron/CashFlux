// SPDX-License-Identifier: MIT

package debt_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
)

func TestFutureStartingLoanDetailIsNotPaidOff(t *testing.T) {
	future := domain.Account{
		ID:              "future",
		Name:            "Future Car Loan",
		Class:           domain.ClassLiability,
		Type:            domain.TypeLoan,
		Currency:        "USD",
		OpeningBalance:  usd(0),
		LiabilitySign:   domain.LiabilityNegativeOwed,
		OriginationDate: on(2027, 2, 1),
		TermMonths:      60,
		DueDayOfMonth:   1,
	}
	f, api := household(t, future)
	f.Clock.Set(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))

	got := detail(t, api, "future", debt.View{})
	if got.State != debt.NotStarted {
		t.Fatalf("Detail.State = %q, want %q", got.State, debt.NotStarted)
	}
}
