// SPDX-License-Identifier: MIT

package recurring

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestFutureBillsShowNoFakePastPayments(t *testing.T) {
	monthly := domain.Recurring{
		ID: "far-mo", Label: "R2 far", Amount: usd(-2100), Cadence: domain.CadenceMonthly,
		NextDue: time.Date(2027, time.April, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk",
	}
	yearly := domain.Recurring{
		ID: "far-yr", Label: "Leap year", Amount: usd(-9900), Cadence: domain.CadenceYearly,
		NextDue: time.Date(2028, time.February, 29, 0, 0, 0, 0, time.UTC), AccountID: "chk",
	}
	_, api := setup(t, monthly, yearly)

	for _, id := range []string{"far-mo", "far-yr"} {
		detail, err := api.Item(t.Context(), id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if len(detail.Past) != 0 {
			t.Errorf("%s: got %d fake past payments: %+v", id, len(detail.Past), detail.Past)
		}
	}

	page, err := api.Page(t.Context(), View{From: time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2027, time.March, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range page.Agenda.Dues {
		if d.State == Settled {
			t.Errorf("calendar shows fake settled due: %+v", d)
		}
	}
}
