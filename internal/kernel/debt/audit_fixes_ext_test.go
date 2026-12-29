// SPDX-License-Identifier: MIT

package debt_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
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

func TestRoadDaysAreStrictlyIncreasingWhenPaymentIsLate(t *testing.T) {
	c := with(owes("late-card", 400_00, 20, 50_00, 25), func(a *domain.Account) {
		a.BalanceAsOf = on(2026, 11, 25)
	})
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5000_00)}
	f, api := household(t, chk, c)
	f.Clock.Set(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "buy", AccountID: "late-card", Date: on(2026, 11, 1), Amount: usd(-450_00)},
		domain.Transaction{ID: "p-out", AccountID: "chk", Date: on(2026, 11, 25), Amount: usd(-50_00), TransferAccountID: "late-card", TransferGroupID: "nov"},
		domain.Transaction{ID: "p-in", AccountID: "late-card", Date: on(2026, 11, 25), Amount: usd(50_00), TransferAccountID: "chk", TransferGroupID: "nov"},
	)
	got := page(t, api, debt.View{})
	days := got.Plan.Chosen.Road.Days
	if len(days) == 0 || !days[0].Equal(on(2026, 12, 29)) {
		t.Fatalf("Road.Days[0] = %v, want 2026-12-29", days)
	}
	for i := 1; i < len(days); i++ {
		if !days[i].After(days[i-1]) {
			t.Errorf("Road.Days[%d] = %s not after Road.Days[%d] = %s", i, days[i].Format(time.DateOnly), i-1, days[i-1].Format(time.DateOnly))
		}
	}
}

func TestCanPayAndCanMoveWithoutFundingAccount(t *testing.T) {
	soloChecking := domain.Account{ID: "solo", Name: "Solo Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(-35_00)}
	_, api1 := household(t, soloChecking)
	p1 := page(t, api1, debt.View{})
	if !p1.CanEdit || p1.CanPay || p1.CanMove {
		t.Fatalf("solo checking: CanEdit=%v CanPay=%v CanMove=%v, want true/false/false", p1.CanEdit, p1.CanPay, p1.CanMove)
	}
	if d1 := detail(t, api1, "solo", debt.View{}); d1.CanPay {
		t.Fatalf("solo checking detail CanPay=true, want false")
	}

	soloCard := owes("solo-card", 400_00, 20, 50_00, 15)
	_, api2 := household(t, soloCard)
	p2 := page(t, api2, debt.View{})
	if !p2.CanEdit || p2.CanPay || p2.CanMove {
		t.Fatalf("solo card: CanEdit=%v CanPay=%v CanMove=%v, want true/false/false", p2.CanEdit, p2.CanPay, p2.CanMove)
	}
	if d2 := detail(t, api2, "solo-card", debt.View{}); d2.CanPay {
		t.Fatalf("solo card detail CanPay=true, want false")
	}
}

func TestLineOfCreditIsNotTaggedCardInFrame(t *testing.T) {
	loc := with(owes("heloc", 1000_00, 10, 50_00, 15), func(a *domain.Account) {
		a.Type = domain.TypeLineOfCredit
		a.CreditLimit = usd(5000_00)
	})
	_, api := household(t, loc)
	fr, err := api.Frame(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if fr.HasCards || len(fr.Planned) != 1 || fr.Planned[0].Card {
		t.Fatalf("Frame for line of credit: HasCards=%v Planned=%+v, want false", fr.HasCards, fr.Planned)
	}
	if d := detail(t, api, "heloc", debt.View{}); d.IsCard {
		t.Fatalf("Detail.IsCard = true for line of credit, want false")
	}
}

func TestDetailHasBillIncludesRecurringBill(t *testing.T) {
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(5000_00)}
	noMin := owes("nomin", 500_00, 15, 0, 0)
	f, api := household(t, chk, noMin)
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{
		ID: "bill-1", Label: "Pay nomin", AccountID: "chk", PaysAccountID: "nomin",
		Amount: usd(-50_00), Cadence: domain.CadenceMonthly, NextDue: on(2026, 7, 15),
	})
	if d := detail(t, api, "nomin", debt.View{}); !d.HasBill {
		t.Fatalf("Detail.HasBill = false for account paid by recurring bill, want true")
	}
}

func TestCombineAndEstimateRejectOversizedAmounts(t *testing.T) {
	_, api := household(t, visa(), store())
	rate := percent(t, 10)
	count := 24
	for name, fee := range map[string]money.Money{
		"maxInt64":      usd(math.MaxInt64),
		"aboveMaxMinor": usd(money.MaxMinor + 1),
		"zeroWrongCur":  money.New(0, "EUR"),
		"zeroBlankCur":  money.New(0, ""),
	} {
		_, err := api.Combine(t.Context(), debt.Offer{AccountIDs: []string{"visa", "store"}, Rate: rate, Count: &count, Fee: &fee})
		var inv *kernel.InvalidError
		if !errors.As(err, &inv) || len(inv.Problems) != 1 || inv.Problems[0].Field != "fee" || inv.Problems[0].Code != debt.ProblemFee {
			t.Errorf("Combine(%s): got %v, want InvalidError(fee, %s)", name, err, debt.ProblemFee)
		}
	}
	huge := usd(math.MaxInt64)
	above := usd(money.MaxMinor + 1)
	for name, single := range map[string]struct {
		s     debt.Single
		field string
		code  string
	}{
		"owedMaxInt64":    {debt.Single{Owed: &huge, Payment: &huge, Rate: rate}, "owed", debt.ProblemOwed},
		"owedAboveMax":    {debt.Single{Owed: &above, Payment: ptr(usd(100_00)), Rate: rate}, "owed", debt.ProblemOwed},
		"paymentAboveMax": {debt.Single{Owed: ptr(usd(1000_00)), Payment: &above, Rate: rate}, "payment", debt.ProblemPayment},
	} {
		_, err := api.Estimate(t.Context(), single.s)
		var inv *kernel.InvalidError
		if !errors.As(err, &inv) || len(inv.Problems) == 0 || inv.Problems[0].Field != single.field || inv.Problems[0].Code != single.code {
			t.Errorf("Estimate(%s): got %v, want InvalidError(%s, %s)", name, err, single.field, single.code)
		}
	}
}

func TestSetPlanRejectsUnknownOrder(t *testing.T) {
	f, api := household(t, visa(), store())
	before := f.Store.Dump()
	edit := page(t, api, debt.View{}).Plan.Edit
	edit.Extra = usd(50_00)
	edit.By = debt.Order("garbage")
	_, err := api.SetPlan(t.Context(), edit)
	var inv *kernel.InvalidError
	if !errors.As(err, &inv) || len(inv.Problems) != 1 || inv.Problems[0].Field != "by" {
		t.Fatalf("SetPlan(garbage) err = %v, want InvalidError on field 'by'", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("refused SetPlan modified store")
	}
}
