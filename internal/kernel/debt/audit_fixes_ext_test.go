// SPDX-License-Identifier: MIT

package debt_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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

func TestDebtPlanRowsKeepWrongBalanceBeyondThreeConcerns(t *testing.T) {
	grows := owes("grows", 10000_00, 25, 100_00, 15)
	makeLoan := func(id string, owed int64) domain.Account {
		return with(owes(id, owed, 12, 300_00, 15), func(a *domain.Account) {
			a.Type = domain.TypeLoan
			a.BalanceAsOf = on(2026, 1, 1)
		})
	}
	l1, l2, l3 := makeLoan("l1", 10000_00), makeLoan("l2", 8000_00), makeLoan("l3", 6000_00)
	f, api := household(t, grows, l1, l2, l3)
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(50000_00)}
	kerneltest.Seed(t, f, kernel.Accounts, chk)
	for _, id := range []string{"l1", "l2", "l3"} {
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: id + "-out", AccountID: "chk", Date: on(2026, 2, 15), Amount: usd(-300_00), TransferAccountID: id, TransferGroupID: id + "-p"},
			domain.Transaction{ID: id + "-in", AccountID: id, Date: on(2026, 2, 15), Amount: usd(300_00), TransferAccountID: "chk", TransferGroupID: id + "-p"},
		)
	}
	got := page(t, api, debt.View{})
	if len(got.Concerns) != 3 {
		t.Fatalf("len(Concerns) = %d, want capped at 3", len(got.Concerns))
	}
	found := 0
	for _, r := range got.Planned.Rows {
		if r.AccountID == "l1" || r.AccountID == "l2" || r.AccountID == "l3" {
			if r.WrongBalance == nil || !r.WrongBalance.IsPositive() {
				t.Errorf("row %s missing WrongBalance: %+v", r.AccountID, r)
			} else {
				found++
			}
		}
	}
	if found != 3 {
		t.Fatalf("found %d loan rows with WrongBalance, want 3", found)
	}
}
