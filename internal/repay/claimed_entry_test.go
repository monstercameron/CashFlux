// SPDX-License-Identifier: MIT

package repay

import (
	"reflect"
	"slices"
	"testing"
	"time"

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

// Two names in a row are those of the payments. February was paid on March 3 and March on April 2, so their interest has
// the names of March and April. The payment of April is charged by itself, and leaves both alone.
func TestInterestOfTwoLatePaymentsStaysWithThem(t *testing.T) {
	loan := dueLoan("car", 12_000_00, 2_500_00, 9, 15)
	entry := func(month string, on time.Time, amount int64) domain.Transaction {
		return domain.Transaction{ID: InterestPrefix + "car-" + month, AccountID: "car", Date: on, Amount: money.New(-amount, "USD")}
	}
	seed := []domain.Transaction{
		payRow("jan", "car", day(2026, 1, 15), 2_500_00), entry("2026-01", day(2026, 1, 15), 90_00),
		payRow("feb", "car", day(2026, 3, 3), 2_500_00), entry("2026-03", day(2026, 3, 3), 71_93),
		payRow("mar", "car", day(2026, 4, 2), 2_500_00), entry("2026-04", day(2026, 4, 2), 53_71),
	}
	if rates, err := NewBook(loan, seed, day(2026, 4, 15)).ratesFor(day(2026, 4, 15), day(2026, 4, 15)); err != nil || !slices.Equal(rates, []float64{9}) {
		t.Errorf("the payment of April is said to cost %v (%v), want one month at 9 %%", rates, err)
	}
	apr := payRow("apr", "car", day(2026, 4, 15), 2_500_00)
	book := NewBook(loan, append(slices.Clone(seed), apr), day(2026, 4, 15))
	if at := book.FindInterestShare("2026-04"); at >= 0 {
		t.Errorf("%s is said to be the interest of April, which has none yet", book.Rows[at].ID)
	}
	if payment, _ := book.Anchor("2026-04"); payment.ID != apr.ID {
		t.Errorf("%s is said to pay the interest of April, want %s", payment.ID, apr.ID)
	}
	rows, _, owed := runPayments(t, loan, nil, seed, apr)
	// 12,000.00 costs 90.00, 9,590.00 costs 71.93, 7,161.93 costs 53.71 and 4,715.64 costs 35.37.
	want := []domain.Transaction{seed[1], seed[3], seed[5], entry("2026-04-next", day(2026, 4, 15), 35_37)}
	var got []domain.Transaction
	for _, row := range rows {
		if IsShare("car", row.ID) {
			got = append(got, row)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("booked is\n%v\nwant\n%v", got, want)
	}
	if owed != 2_251_01 {
		t.Errorf("%d is owed, want 225101", owed)
	}
}
