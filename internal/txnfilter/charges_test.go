// SPDX-License-Identifier: MIT

package txnfilter

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestChargesOnlyFilter(t *testing.T) {
	day := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	txns := []domain.Transaction{
		{ID: "fee", Date: day, Desc: "Monthly maintenance fee", Amount: money.New(-1200, "USD")},
		{ID: "interest", Date: day, Payee: "Chase", CategoryID: "c-int", Amount: money.New(-3500, "USD")},
		{ID: "coffee", Date: day, Desc: "Coffee shop", Amount: money.New(-500, "USD")},
		{ID: "income-fee", Date: day, Desc: "Fee refund", Amount: money.New(1200, "USD")},
		{ID: "excl-fee", Date: day, Desc: "Overdraft fee", Amount: money.New(-3500, "USD"), ExcludeFromReports: true},
	}
	labels := Labels{Category: map[string]string{"c-int": "Interest charges"}}
	f := Criteria{ChargesOnly: true}
	got := ApplyWithLabels(txns, f, labels)
	if len(got) != 2 || got[0].ID != "fee" || got[1].ID != "interest" {
		t.Fatalf("got %+v, want [fee interest]", got)
	}
	af := f.PageFilters()
	if len(af) != 1 || af[0].Field != FieldChargesOnly {
		t.Fatalf("PageFilters = %+v, want one FieldChargesOnly chip", af)
	}
	if f.Without(FieldChargesOnly).ChargesOnly {
		t.Fatal("Without(FieldChargesOnly) did not clear ChargesOnly")
	}
	if f.ClearPageFilters().ChargesOnly {
		t.Fatal("ClearPageFilters did not clear ChargesOnly")
	}
}
