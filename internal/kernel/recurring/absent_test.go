// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// It is March 18, and pay of February 20 and March 6 did not come. The page counts both with their sum, and the
// drawer of the pay begins with the first one and says that one more is missing.
func TestTheDrawerBeginsWithThePayThatDidNotCome(t *testing.T) {
	pay := domain.Recurring{ID: "paycheck", Label: "Paycheck", Cadence: domain.CadenceBiweekly, Amount: usd(2_500_00), NextDue: day(2, 20), AccountID: "chk"}
	_, api := setup(t, pay)
	page, err := api.Page(t.Context(), View{SkipReview: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Absent) != 2 || !page.AbsentTotal.Complete() || page.AbsentTotal.Amount != usd(5_000_00) {
		t.Errorf("%d missing, %v", len(page.Absent), page.AbsentTotal)
	}
	missing := func(when string, first time.Time, more int) {
		t.Helper()
		detail, err := api.Item(t.Context(), "paycheck")
		if err != nil {
			t.Fatal(err)
		}
		if detail.Bill == nil || !detail.Bill.Day.Equal(first) || detail.Bill.Missed != more {
			t.Errorf("%s: %+v", when, detail.Bill)
		}
	}
	missing("both", day(2, 20), 1)
	if _, err := api.Skip(t.Context(), "paycheck", day(2, 20)); err != nil {
		t.Fatal(err)
	}
	missing("the first did not come", day(3, 6), 0)
}
