// SPDX-License-Identifier: MIT

package taxgather

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestGatherMoneyBack(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, time.April, d, 0, 0, 0, 0, time.UTC) }
	cats := []domain.Category{
		{ID: "office", Name: "Office", Kind: domain.KindExpense, Deductible: true},
		{ID: "charity", Name: "Charitable Giving", Kind: domain.KindExpense},
	}
	txns := []domain.Transaction{
		{ID: "o1", CategoryID: "office", Date: day(2), Payee: "Desk", Amount: money.New(-200_00, "USD"), Attachments: []domain.AttachmentRef{{ArtifactID: "a1"}}},
		{ID: "o2", CategoryID: "office", Date: day(4), Payee: "Desk", Amount: money.New(35_00, "USD"), MoneyBack: true},
		{ID: "c1", CategoryID: "charity", Date: day(5), Payee: "Red Cross", Amount: money.New(-100_00, "USD"), Attachments: []domain.AttachmentRef{{ArtifactID: "a2"}}},
		{ID: "c2", CategoryID: "charity", Date: day(6), Payee: "Red Cross", Amount: money.New(20_00, "USD"), MoneyBack: true},
	}
	sum, err := Gather(txns, cats, 2026, day(1), time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC), currency.Rates{Base: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Deductible.Total != 165_00 {
		t.Fatalf("Deductible.Total = %d, want 16500", sum.Deductible.Total)
	}
	if sum.Charitable.Total != 80_00 || sum.Charitable.Count != 1 {
		t.Fatalf("Charitable = %+v, want Total=8000 Count=1", sum.Charitable)
	}
	if len(sum.Gaps) != 0 {
		t.Fatalf("Gaps = %+v, want none (money back does not require a receipt)", sum.Gaps)
	}
}
