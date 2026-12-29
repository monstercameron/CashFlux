// SPDX-License-Identifier: MIT

package repay

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Before interest went by due dates, an entry was named by the month of its payment. March was paid on April 2, so its
// interest has the name of April. The payment of April is charged by itself and leaves it alone, also when it was
// matched with a statement.
func TestInterestNamedByThePaymentStaysWithIt(t *testing.T) {
	const february, march = InterestPrefix + "car-2026-02", InterestPrefix + "car-2026-04"
	for name, cleared := range map[string]bool{"estimated": false, "matched with a statement": true} {
		t.Run(name, func(t *testing.T) {
			loan := dueLoan("car", 5_000_00, 1_500_00, 6, 28)
			seed := []domain.Transaction{
				payRow("feb", "car", day(2026, 2, 28), 1_500_00),
				{ID: february, AccountID: "car", Date: day(2026, 2, 28), Amount: money.New(-25_00, "USD")},
				payRow("mar", "car", day(2026, 4, 2), 1_500_00),
				{ID: march, AccountID: "car", Date: day(2026, 4, 2), Amount: money.New(-17_63, "USD"), Cleared: cleared},
			}
			rows, _, owed := runPayments(t, loan, nil, seed, payRow("apr", "car", day(2026, 4, 28), 1_500_00))
			// 5,000.00 costs 25.00, 3,525.00 costs 17.63 and 2,042.63 costs 10.21.
			want := map[string]int64{"2026-02-28": -25_00, "2026-04-02": -17_63, "2026-04-28": -10_21}
			got := map[string]int64{}
			for _, row := range rows {
				if IsShare("car", row.ID) {
					got[row.Date.Format("2006-01-02")] += row.Amount.Amount
				}
			}
			for on, amount := range want {
				if got[on] != amount {
					t.Errorf("the interest of %s is %d, want %d", on, got[on], amount)
				}
			}
			if len(got) != len(want) || owed != 552_84 {
				t.Errorf("booked are %v and %d is owed, want %v and 55284", got, owed, want)
			}
		})
	}
}
