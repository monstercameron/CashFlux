// SPDX-License-Identifier: MIT

package cardpayment

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestStatementPeriodCalendarMonth(t *testing.T) {
	acct := domain.Account{ID: "c1"} // no due day -> calendar month
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	p := StatementPeriod(acct, now)
	if !p.Start.Equal(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("start = %v", p.Start)
	}
	if !p.End.Equal(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("end = %v", p.End)
	}
}

func TestStatementPeriodDueDay(t *testing.T) {
	acct := domain.Account{ID: "c1", DueDayOfMonth: 20}
	// now before the 20th -> window is [prev 20th, this 20th)
	now := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)
	p := StatementPeriod(acct, now)
	if !p.Start.Equal(time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("before-day start = %v", p.Start)
	}
	if !p.End.Equal(time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("before-day end = %v", p.End)
	}
	// now on/after the 20th -> window is [this 20th, next 20th)
	now2 := time.Date(2026, 7, 25, 0, 0, 0, 0, time.UTC)
	p2 := StatementPeriod(acct, now2)
	if !p2.Start.Equal(time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("after-day start = %v", p2.Start)
	}
}

func TestCompute(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	mid := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)

	card := domain.Account{ID: "c1", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard}
	other := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking}

	cats := []domain.Category{
		{ID: "groceries", Name: "Groceries", Kind: domain.KindExpense},
		{ID: "dining", Name: "Dining", Kind: domain.KindExpense},
	}
	// Only groceries is budgeted.
	budgets := []domain.Budget{{ID: "b1", CategoryID: "groceries", Limit: money.New(50000, "USD")}}

	txns := []domain.Transaction{
		{ID: "1", AccountID: "c1", Date: mid, CategoryID: "groceries", Amount: money.New(-30000, "USD")},  // funded
		{ID: "2", AccountID: "c1", Date: mid, CategoryID: "dining", Amount: money.New(-12000, "USD")},     // unfunded (no budget)
		{ID: "3", AccountID: "chk", Date: mid, CategoryID: "groceries", Amount: money.New(-5000, "USD")},  // wrong account
		{ID: "4", AccountID: "c1", Date: mid, Amount: money.New(-40000, "USD"), TransferAccountID: "chk"}, // payment, excluded
	}

	got, err := Compute([]domain.Account{card, other}, txns, budgets, cats, rates, now, budgeting.MethodEnvelope)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 card, got %d", len(got))
	}
	f := got[0]
	if f.StatementMinor != 42000 {
		t.Errorf("statement = %d, want 42000", f.StatementMinor)
	}
	if f.FundedMinor != 30000 {
		t.Errorf("funded = %d, want 30000", f.FundedMinor)
	}
	if f.FullyFunded() {
		t.Error("should not be fully funded")
	}
	if f.UnfundedMinor() != 12000 {
		t.Errorf("unfunded = %d, want 12000", f.UnfundedMinor())
	}
}

func TestComputeScopedToEnvelopeFlex(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	card := domain.Account{ID: "c1", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard}
	txns := []domain.Transaction{
		{ID: "1", AccountID: "c1", Date: now, CategoryID: "g", Amount: money.New(-100, "USD")},
	}
	for _, m := range []budgeting.Methodology{budgeting.MethodSimple, budgeting.MethodZeroBased} {
		got, err := Compute([]domain.Account{card}, txns, nil, nil, rates, now, m)
		if err != nil {
			t.Fatalf("compute %s: %v", m, err)
		}
		if got != nil {
			t.Errorf("method %s should yield no funding, got %+v", m, got)
		}
	}
	got, err := Compute([]domain.Account{card}, txns, nil, nil, rates, now, budgeting.MethodFlex)
	if err != nil {
		t.Fatalf("compute flex: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("flex should compute, got %+v", got)
	}
}

func TestComputeRespectsEnvelopeFundsAndSharedCards137(t *testing.T) {
	rates := currency.Rates{Base: "USD"}
	now := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	mid := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)
	card1 := domain.Account{ID: "c1", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard}
	card2 := domain.Account{ID: "c2", Name: "Amex", Class: domain.ClassLiability, Type: domain.TypeCreditCard}
	cats := []domain.Category{{ID: "dining", Name: "Dining", Kind: domain.KindExpense}}

	for _, tc := range []struct {
		name         string
		assigned     int64
		wantFunded   int64
		wantUnfunded int64
		wantFull     bool
	}{
		{"partially funded", 5000, 5000, 10000, false},
		{"zero assigned", 0, 0, 15000, false},
		{"fully funded", 15000, 15000, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budgets := []domain.Budget{{ID: "b1", CategoryID: "dining", Limit: money.New(tc.assigned, "USD")}}
			txns := []domain.Transaction{{ID: "t1", AccountID: "c1", Date: mid, CategoryID: "dining", Amount: money.New(-15000, "USD")}}
			got, err := Compute([]domain.Account{card1}, txns, budgets, cats, rates, now, budgeting.MethodEnvelope)
			if err != nil || len(got) != 1 {
				t.Fatalf("Compute = (%+v, %v)", got, err)
			}
			if got[0].FundedMinor != tc.wantFunded || got[0].UnfundedMinor() != tc.wantUnfunded || got[0].FullyFunded() != tc.wantFull {
				t.Fatalf("got funded=%d unfunded=%d full=%v, want %d/%d/%v", got[0].FundedMinor, got[0].UnfundedMinor(), got[0].FullyFunded(), tc.wantFunded, tc.wantUnfunded, tc.wantFull)
			}
		})
	}

	// Two cards drawing on one $150 envelope ($100 each) -> total funded across both cards is $150.
	budgets := []domain.Budget{{ID: "b1", CategoryID: "dining", Limit: money.New(15000, "USD")}}
	txns := []domain.Transaction{
		{ID: "t1", AccountID: "c1", Date: mid, CategoryID: "dining", Amount: money.New(-10000, "USD")},
		{ID: "t2", AccountID: "c2", Date: mid, CategoryID: "dining", Amount: money.New(-10000, "USD")},
	}
	got, err := Compute([]domain.Account{card1, card2}, txns, budgets, cats, rates, now, budgeting.MethodEnvelope)
	if err != nil || len(got) != 2 {
		t.Fatalf("two-card Compute = (%+v, %v)", got, err)
	}
	totalFunded := got[0].FundedMinor + got[1].FundedMinor
	totalUnfunded := got[0].UnfundedMinor() + got[1].UnfundedMinor()
	if totalFunded != 15000 || totalUnfunded != 5000 {
		t.Fatalf("two-card totals = funded:%d unfunded:%d, want 15000/5000", totalFunded, totalUnfunded)
	}
}
