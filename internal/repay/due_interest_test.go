// SPDX-License-Identifier: MIT

package repay

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func dueLoan(id string, owed, minPay int64, apr float64, dueDay int) domain.Account {
	return domain.Account{
		ID: id, Name: id, Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		LiabilitySign: domain.LiabilityNegativeOwed, OpeningBalance: money.New(-owed, "USD"),
		InterestRateAPR: &apr, MinPayment: money.New(minPay, "USD"), DueDayOfMonth: dueDay,
	}
}

func payRow(id, loanID string, on time.Time, amount int64) domain.Transaction {
	return domain.Transaction{
		ID: id, AccountID: loanID, TransferAccountID: "checking", TransferGroupID: id,
		Date: on, Amount: money.New(amount, "USD"),
	}
}

// runPayments saves each payment in chronological order through PreviewAdded and returns all rows,
// booked interest entries by id suffix (positive), and the final owed amount.
func runPayments(t *testing.T, loan domain.Account, home *Household, seed []domain.Transaction, pays ...domain.Transaction) ([]domain.Transaction, map[string]int64, int64) {
	t.Helper()
	rows := slices.Clone(seed)
	now := day(2028, 12, 31)
	for _, p := range pays {
		var h *Household
		if home != nil {
			copyH := *home
			cur := rows
			copyH.Rows = func(id string) []domain.Transaction {
				if id == loan.ID {
					return cur
				}
				return nil
			}
			h = &copyH
		}
		var err error
		rows, err = PreviewAdded(loan, rows, []domain.Transaction{p}, now, h)
		if err != nil {
			t.Fatalf("PreviewAdded %s (%s): %v", p.ID, p.Date.Format(time.DateOnly), err)
		}
	}
	got := map[string]int64{}
	prefix := InterestPrefix + loan.ID + "-"
	for _, r := range rows {
		if key, ok := strings.CutPrefix(r.ID, prefix); ok {
			got[key] = -r.Amount.Amount
		}
	}
	bal, err := ledger.BalanceThrough(loan, rows, now)
	if err != nil {
		t.Fatal(err)
	}
	return rows, got, -bal.Amount
}

func expectInterestMap(t *testing.T, got, want map[string]int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("interest entries = %v, want %v", got, want)
	}
	for k, w := range want {
		if got[k] != w {
			t.Fatalf("interest[%s] = %d, want %d (all=%v)", k, got[k], w, got)
		}
	}
}

// Twelve paper-worked loans verifying the due-date interest rule month by month against exact bank figures.
func TestPaperLoansDueDateInterest(t *testing.T) {
	t.Run("1. once early then on time (200k mortgage paid Dec 29 for Jan 10)", func(t *testing.T) {
		loan := dueLoan("home", 200_000_00, 1_500_00, 6.0, 10)
		loan.BalanceAsOf = day(2026, 12, 20)
		rows, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "home", day(2026, 12, 29), 1_500_00),
			payRow("p2", "home", day(2027, 2, 10), 1_500_00),
			payRow("p3", "home", day(2027, 3, 10), 1_500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2027-01": 1_000_00, "2027-02": 997_50, "2027-03": 994_99})
		if owed != 198_492_49 {
			t.Fatalf("owed = %d, want 19849249", owed)
		}
		// After Dec 29 only, the next open payment (Feb 10) must show 1 month ($997.50), not 2 ($1,995.00).
		decOnly, _, _ := runPayments(t, loan, nil, nil, payRow("p1", "home", day(2026, 12, 29), 1_500_00))
		h := household(day(2026, 12, 29), -199_500_00, nil, decOnly, nil, loan)
		open, ok, err := h.Begin(loan, loan.MinPayment)
		if err != nil || !ok {
			t.Fatalf("Begin: ok=%v err=%v", ok, err)
		}
		if !open.Due.Equal(day(2027, 2, 10)) || open.MoreMonths != 0 || len(open.Rates) != 1 {
			t.Fatalf("Begin after Dec 29: due=%s MoreMonths=%d Rates=%v, want 2027-02-10, 0, [6]",
				open.Due.Format(time.DateOnly), open.MoreMonths, open.Rates)
		}
		// Compare against paying every due date on its exact day: identical interest and balance.
		_, onTime, onTimeOwed := runPayments(t, loan, nil, nil,
			payRow("p1", "home", day(2027, 1, 10), 1_500_00),
			payRow("p2", "home", day(2027, 2, 10), 1_500_00),
			payRow("p3", "home", day(2027, 3, 10), 1_500_00),
		)
		expectInterestMap(t, got, onTime)
		if owed != onTimeOwed || len(rows) == 0 {
			t.Fatalf("early owed %d != on-time owed %d", owed, onTimeOwed)
		}
	})

	t.Run("2. always early before turn of month", func(t *testing.T) {
		loan := dueLoan("early", 10_000_00, 500_00, 12.0, 3)
		loan.BalanceAsOf = day(2026, 12, 15)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "early", day(2026, 12, 29), 500_00),
			payRow("p2", "early", day(2027, 1, 29), 500_00),
			payRow("p3", "early", day(2027, 2, 27), 500_00),
			payRow("p4", "early", day(2027, 3, 29), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{
			"2027-01": 100_00, "2027-02": 96_00, "2027-03": 91_96, "2027-04": 87_88,
		})
		if owed != 8_375_84 {
			t.Fatalf("owed = %d, want 837584", owed)
		}
	})

	t.Run("3. always late across turn of month", func(t *testing.T) {
		loan := dueLoan("late", 10_000_00, 500_00, 12.0, 28)
		loan.BalanceAsOf = day(2026, 12, 28)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "late", day(2027, 2, 5), 500_00),
			payRow("p2", "late", day(2027, 3, 8), 500_00),
			payRow("p3", "late", day(2027, 4, 5), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2027-01": 100_00, "2027-02": 96_00, "2027-03": 91_96})
		if owed != 8_787_96 {
			t.Fatalf("owed = %d, want 878796", owed)
		}
	})

	t.Run("4. on time and then early (two due dates paid in March)", func(t *testing.T) {
		loan := dueLoan("mix", 10_000_00, 500_00, 12.0, 3)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "mix", day(2026, 3, 3), 500_00),
			payRow("p2", "mix", day(2026, 3, 30), 500_00),
			payRow("p3", "mix", day(2026, 5, 3), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2026-03": 100_00, "2026-04": 96_00, "2026-05": 91_96})
		if owed != 8_787_96 {
			t.Fatalf("owed = %d, want 878796", owed)
		}
	})

	t.Run("5. two payments in one month for the same due date", func(t *testing.T) {
		loan := dueLoan("parts", 10_000_00, 500_00, 12.0, 15)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1a", "parts", day(2026, 3, 5), 200_00),
			payRow("p1b", "parts", day(2026, 3, 15), 300_00),
			payRow("p2", "parts", day(2026, 4, 15), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2026-03": 100_00, "2026-04": 96_00})
		if owed != 9_196_00 {
			t.Fatalf("owed = %d, want 919600", owed)
		}
	})

	t.Run("6. missed month charged with next payment", func(t *testing.T) {
		loan := dueLoan("miss", 10_000_00, 500_00, 12.0, 10)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "miss", day(2026, 1, 10), 500_00),
			payRow("p3", "miss", day(2026, 3, 10), 500_00),
			payRow("p4", "miss", day(2026, 4, 10), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2026-01": 100_00, "2026-03": 192_00, "2026-04": 92_92})
		if owed != 8_884_92 {
			t.Fatalf("owed = %d, want 888492", owed)
		}
	})

	t.Run("7. extra payment between two due dates costs no extra interest", func(t *testing.T) {
		loan := dueLoan("extra", 10_000_00, 500_00, 12.0, 10)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "extra", day(2026, 1, 10), 500_00),
			payRow("x1", "extra", day(2026, 1, 20), 200_00),
			payRow("x2", "extra", day(2026, 1, 25), 100_00),
			payRow("p2", "extra", day(2026, 2, 10), 500_00),
			payRow("p3", "extra", day(2026, 3, 10), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2026-01": 100_00, "2026-02": 96_00, "2026-03": 88_96})
		if owed != 8_484_96 {
			t.Fatalf("owed = %d, want 848496", owed)
		}
	})

	t.Run("8. due day 1 (Jan 24 payment for Feb 1 due date)", func(t *testing.T) {
		loan := dueLoan("first", 4_000_00, 195_07, 6.0, 1)
		loan.BalanceAsOf = day(2026, 1, 2)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "first", day(2026, 1, 24), 195_07),
			payRow("p2", "first", day(2026, 3, 1), 195_07),
		)
		expectInterestMap(t, got, map[string]int64{"2026-02": 20_00, "2026-03": 19_12})
		if owed != 3_648_98 {
			t.Fatalf("owed = %d, want 364898", owed)
		}
	})

	t.Run("9. due day 31 across short months and leap February", func(t *testing.T) {
		loan := dueLoan("end", 10_000_00, 500_00, 12.0, 31)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "end", day(2026, 1, 31), 500_00),
			payRow("p2", "end", day(2026, 2, 26), 500_00),
			payRow("p3", "end", day(2026, 3, 31), 500_00),
			payRow("p4", "end", day(2026, 4, 28), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{
			"2026-01": 100_00, "2026-02": 96_00, "2026-03": 91_96, "2026-04": 87_88,
		})
		if owed != 8_375_84 {
			t.Fatalf("owed = %d, want 837584", owed)
		}
		leap := dueLoan("leap", 10_000_00, 500_00, 12.0, 31)
		_, gotLeap, _ := runPayments(t, leap, nil, nil,
			payRow("p1", "leap", day(2028, 1, 31), 500_00),
			payRow("p2", "leap", day(2028, 2, 29), 500_00),
			payRow("p3", "leap", day(2028, 3, 31), 500_00),
		)
		expectInterestMap(t, gotLeap, map[string]int64{"2028-01": 100_00, "2028-02": 96_00, "2028-03": 91_96})
	})

	t.Run("10. rate change uses the rate of each due date", func(t *testing.T) {
		loan := dueLoan("rate", 10_000_00, 500_00, 6.0, 10)
		loan = loan.WithRateChange(12.0, day(2026, 2, 1))
		// Jan 29 pays Feb 10 early -> Feb 10 has 12%, not Jan 29's 6%.
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "rate", day(2026, 1, 10), 500_00),
			payRow("p2", "rate", day(2026, 1, 29), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2026-01": 50_00, "2026-02": 95_50})
		if owed != 9_145_50 {
			t.Fatalf("owed = %d, want 914550", owed)
		}
		// Late payment across a rate change: 6% on Feb 10, 12% from Mar 1; Feb 10 paid Mar 2 still gets Feb 10's 6%.
		lateLoan := dueLoan("rate-late", 10_000_00, 500_00, 6.0, 10).WithRateChange(12.0, day(2026, 3, 1))
		_, gotLate, _ := runPayments(t, lateLoan, nil, nil,
			payRow("p1", "rate-late", day(2026, 1, 10), 500_00),
			payRow("p2", "rate-late", day(2026, 3, 2), 500_00),
		)
		expectInterestMap(t, gotLate, map[string]int64{"2026-01": 50_00, "2026-02": 47_75})
	})

	t.Run("11. balance confirmed in between skips missed earlier due date", func(t *testing.T) {
		loan := dueLoan("conf", 10_000_00, 500_00, 12.0, 10)
		rows, got, _ := runPayments(t, loan, nil, nil, payRow("p1", "conf", day(2026, 1, 10), 500_00))
		expectInterestMap(t, got, map[string]int64{"2026-01": 100_00})
		// Feb 10 is missed, then balance is confirmed on Feb 20 at -$9,696.00.
		loan.BalanceAsOf = day(2026, 2, 20)
		rows = append(rows, domain.Transaction{
			ID: "adj", AccountID: "conf", Date: day(2026, 2, 20), Amount: money.New(-96_00, "USD"),
		})
		_, got2, owed2 := runPayments(t, loan, nil, rows, payRow("p3", "conf", day(2026, 3, 10), 500_00))
		expectInterestMap(t, got2, map[string]int64{"2026-01": 100_00, "2026-03": 96_96})
		if owed2 != 9_292_96 {
			t.Fatalf("owed = %d, want 929296", owed2)
		}
	})

	t.Run("12. loan with two bills per month books once per due date", func(t *testing.T) {
		loan := dueLoan("twobill", 10_000_00, 500_00, 12.0, 15)
		items := []domain.Recurring{
			{ID: "b1", Label: "First half", AccountID: "checking", PaysAccountID: "twobill", Amount: money.New(-250_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(2026, 3, 1)},
			{ID: "b2", Label: "Second half", AccountID: "checking", PaysAccountID: "twobill", Amount: money.New(-250_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(2026, 3, 15)},
		}
		h := household(day(2026, 5, 1), -10_000_00, nil, nil, items, loan)
		_, got, owed := runPayments(t, loan, &h, nil,
			payRow("p1a", "twobill", day(2026, 3, 1), 250_00),
			payRow("p1b", "twobill", day(2026, 3, 15), 250_00),
			payRow("p2a", "twobill", day(2026, 3, 30), 250_00),
			payRow("p2b", "twobill", day(2026, 4, 15), 250_00),
		)
		expectInterestMap(t, got, map[string]int64{"2026-03": 100_00, "2026-04": 96_00})
		if owed != 9_196_00 {
			t.Fatalf("owed = %d, want 919600", owed)
		}
	})

	t.Run("13. already-booked legacy entry stays untouched and next due date charges one month", func(t *testing.T) {
		loan := dueLoan("legacy", 200_000_00, 1_500_00, 6.0, 10)
		loan.BalanceAsOf = day(2026, 12, 20)
		// Saved under the old calendar-month id "loan-interest-legacy-2026-12".
		seed := []domain.Transaction{
			payRow("p1", "legacy", day(2026, 12, 29), 1_500_00),
			{ID: "loan-interest-legacy-2026-12", AccountID: "legacy", Date: day(2026, 12, 29), Amount: money.New(-1_000_00, "USD")},
		}
		_, got, owed := runPayments(t, loan, nil, seed, payRow("p2", "legacy", day(2027, 2, 10), 1_500_00))
		expectInterestMap(t, got, map[string]int64{"2026-12": 1_000_00, "2027-02": 997_50})
		if owed != 198_997_50 {
			t.Fatalf("owed = %d, want 19899750", owed)
		}
	})

	t.Run("14. loan without a due day keeps calendar-month rule", func(t *testing.T) {
		loan := dueLoan("noday", 10_000_00, 500_00, 12.0, 0)
		_, got, _ := runPayments(t, loan, nil, nil,
			payRow("p1", "noday", day(2026, 12, 29), 500_00),
			payRow("p2", "noday", day(2027, 2, 10), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2026-12": 100_00, "2027-02": 192_00})
	})

	t.Run("15. loan beginning later charges nothing before OriginationDate", func(t *testing.T) {
		loan := dueLoan("future", 10_000_00, 500_00, 12.0, 10)
		loan.OriginationDate = day(2026, 5, 10)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("early", "future", day(2026, 4, 10), 500_00),
			payRow("first", "future", day(2026, 5, 10), 500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2026-05": 95_00})
		if owed != 9_095_00 {
			t.Fatalf("owed = %d, want 909500", owed)
		}
	})

	t.Run("16. loan added or confirmed on its due date still charges a payment for that due date", func(t *testing.T) {
		// Added on Jan 15 (due day 15) and paid on Jan 15 -> Jan 15 costs 1 month, Feb 15 costs 1 month.
		loan := dueLoan("ondue", 200_000_00, 1_500_00, 6.0, 15)
		loan.BalanceAsOf = day(2026, 1, 15)
		_, got, owed := runPayments(t, loan, nil, nil,
			payRow("p1", "ondue", day(2026, 1, 15), 1_500_00),
			payRow("p2", "ondue", day(2026, 2, 15), 1_500_00),
		)
		expectInterestMap(t, got, map[string]int64{"2026-01": 1_000_00, "2026-02": 997_50})
		if owed != 198_997_50 {
			t.Fatalf("owed = %d, want 19899750", owed)
		}
		// Added on Jan 15 (already paid Jan 15 before CashFlux) and first payment is Feb 15 -> still 1 month, not 2!
		_, gotSkip, owedSkip := runPayments(t, loan, nil, nil,
			payRow("p2", "ondue", day(2026, 2, 15), 1_500_00),
		)
		expectInterestMap(t, gotSkip, map[string]int64{"2026-02": 1_000_00})
		if owedSkip != 199_500_00 {
			t.Fatalf("owedSkip = %d, want 19950000", owedSkip)
		}
	})

	t.Run("17. legacy household with two months booked in one entry keeps December across Missing, older edits, and transition", func(t *testing.T) {
		loan := dueLoan("leg2", 10_000_00, 500_00, 12.0, 10)
		loan.BalanceAsOf = day(2026, 11, 1)
		// Old calendar-month rule booked Nov 10 (2026-11: -$100), skipped Nov 28 (same calendar month),
		// and booked two months on Jan 10 (2027-01: -$182 on $9,100).
		seed := []domain.Transaction{
			payRow("pNov", "leg2", day(2026, 11, 10), 500_00),
			{ID: "loan-interest-leg2-2026-11", AccountID: "leg2", Date: day(2026, 11, 10), Amount: money.New(-100_00, "USD")},
			payRow("pDecEarly", "leg2", day(2026, 11, 28), 500_00),
			payRow("pJan", "leg2", day(2027, 1, 10), 500_00),
			{ID: "loan-interest-leg2-2027-01", AccountID: "leg2", Date: day(2027, 1, 10), Amount: money.New(-182_00, "USD")},
		}
		// 1. Opening under the new rule must not claim December is missing (already inside 2027-01).
		if missing, err := NewBook(loan, seed, day(2027, 1, 15)).Missing(day(2027, 1, 15)); err != nil || missing != 0 {
			t.Fatalf("Missing = %d (err %v), want 0", missing, err)
		}
		// 2. Adding Feb 10 leaves 2026-11 and 2027-01 untouched and charges 1 month for Feb 10 ($87.82).
		_, gotNext, owedNext := runPayments(t, loan, nil, seed, payRow("pFeb", "leg2", day(2027, 2, 10), 500_00))
		expectInterestMap(t, gotNext, map[string]int64{"2026-11": 100_00, "2027-01": 182_00, "2027-02": 87_82})
		if owedNext != 8_369_82 {
			t.Fatalf("owedNext = %d, want 836982", owedNext)
		}
		// 3. Adding an older extra payment ($50 on Nov 12) restates 2027-01 to 2 months on $9,050 ($181.00), never dropping Dec!
		_, gotOld, owedOld := runPayments(t, loan, nil, seed, payRow("pOldExtra", "leg2", day(2026, 11, 12), 50_00))
		expectInterestMap(t, gotOld, map[string]int64{"2026-11": 100_00, "2027-01": 181_00})
		if owedOld != 8_731_00 {
			t.Fatalf("owedOld = %d, want 873100", owedOld)
		}
		// 4. Transition before Jan 10 is paid: Nov 10 booked, Nov 28 unbooked -> Jan 10 carries Dec + Jan ($182.00).
		beforeJan := seed[:3]
		if missing, err := NewBook(loan, beforeJan, day(2026, 12, 15)).Missing(day(2026, 12, 15)); err != nil || missing != 0 {
			t.Fatalf("beforeJan Missing = %d (err %v), want 0", missing, err)
		}
		_, gotTrans, owedTrans := runPayments(t, loan, nil, beforeJan,
			payRow("pJan", "leg2", day(2027, 1, 10), 500_00),
			payRow("pFeb", "leg2", day(2027, 2, 10), 500_00),
		)
		expectInterestMap(t, gotTrans, map[string]int64{"2026-11": 100_00, "2027-01": 182_00, "2027-02": 87_82})
		if owedTrans != 8_369_82 {
			t.Fatalf("owedTrans = %d, want 836982", owedTrans)
		}
	})

	t.Run("18. backdated early payment before a later confirmation does not skip that post-confirmation due date", func(t *testing.T) {
		loan := dueLoan("backconf", 10_000_00, 500_00, 12.0, 10)
		loan.BalanceAsOf = day(2026, 1, 1)
		rows, _, _ := runPayments(t, loan, nil, nil, payRow("p1", "backconf", day(2026, 1, 10), 500_00))
		loan.PastConfirmed = []time.Time{day(2026, 1, 1)}
		loan.BalanceAsOf = day(2026, 1, 20)
		_, got, owed := runPayments(t, loan, nil, rows,
			payRow("p2_backdated", "backconf", day(2026, 1, 18), 500_00), // early for Feb 10, suppressed by Jan 20 confirmation
			payRow("p3", "backconf", day(2026, 3, 10), 500_00),
		)
		// Feb 10 (after Jan 20 confirmation) was not booked on Jan 18, so Mar 10 carries Feb 10 + Mar 10 ($182.00 on $9,100).
		expectInterestMap(t, got, map[string]int64{"2026-01": 100_00, "2026-03": 182_00})
		if owed != 8_782_00 {
			t.Fatalf("owed = %d, want 878200", owed)
		}
	})
}

// Random-loan law: across 200 random loans, paying each due date early, in parts, or with extra never
// costs more total interest or ends later than paying each due date on its day.
func TestRandomLoanPayingEarlyOrMoreNeverCostsMore(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261229, 232323))
	dueDays := []int{1, 3, 5, 10, 15, 22, 28, 30, 31}

	totalInterest := func(rows []domain.Transaction, loanID string) int64 {
		prefix := InterestPrefix + loanID + "-"
		var sum int64
		for _, r := range rows {
			if strings.HasPrefix(r.ID, prefix) {
				sum -= r.Amount.Amount
			}
		}
		return sum
	}

	for trial := range 200 {
		dueDay := dueDays[rng.IntN(len(dueDays))]
		owed := int64(2_000_00 + rng.IntN(40_000_00))
		apr := float64(100+rng.IntN(1800)) / 100.0
		// Choose a payment comfortably above one month's interest.
		mInt, _ := Interest(owed, apr, 1)
		minPay := max(mInt+100_00, owed/12)
		loan := dueLoan("r", owed, minPay, apr, dueDay)
		loan.BalanceAsOf = day(2026, 12, 2)
		firstDue := bills.NextDue(dueDay, day(2026, 12, 3))
		months := 4 + rng.IntN(6)

		var onTimePays, earlyPays, morePays []domain.Transaction
		curDue := firstDue
		for m := range months {
			onTimePays = append(onTimePays, payRow(fmt.Sprintf("o%d", m), "r", curDue, minPay))
			// Pay 0..12 days early (still strictly after BalanceAsOf and after prior due date's grace period).
			shift := rng.IntN(13)
			earlyDay := curDue.AddDate(0, 0, -shift)
			prev := previous(dueDay, curDue).AddDate(0, 0, GraceDays+1)
			if earlyDay.Before(prev) {
				earlyDay = prev
			}
			if !earlyDay.After(loan.BalanceAsOf) {
				earlyDay = loan.BalanceAsOf.AddDate(0, 0, 1)
			}
			earlyPays = append(earlyPays, payRow(fmt.Sprintf("e%d", m), "r", earlyDay, minPay))
			extra := int64(rng.IntN(200_00))
			morePays = append(morePays, payRow(fmt.Sprintf("m%d", m), "r", earlyDay, minPay+extra))
			curDue = bills.NextDue(dueDay, curDue.AddDate(0, 0, 1))
		}

		onTimeRows, _, onTimeOwed := runPayments(t, loan, nil, nil, onTimePays...)
		earlyRows, _, earlyOwed := runPayments(t, loan, nil, nil, earlyPays...)
		moreRows, _, moreOwed := runPayments(t, loan, nil, nil, morePays...)

		intOnTime := totalInterest(onTimeRows, "r")
		intEarly := totalInterest(earlyRows, "r")
		intMore := totalInterest(moreRows, "r")
		if intEarly > intOnTime {
			t.Fatalf("trial %d (due=%d apr=%.2f): paying early cost %d > on-time %d", trial, dueDay, apr, intEarly, intOnTime)
		}
		if earlyOwed > onTimeOwed {
			t.Fatalf("trial %d (due=%d apr=%.2f): paying early left %d > on-time %d", trial, dueDay, apr, earlyOwed, onTimeOwed)
		}
		if intMore > intEarly {
			t.Fatalf("trial %d (due=%d apr=%.2f): paying more cost %d > early %d", trial, dueDay, apr, intMore, intEarly)
		}
		if moreOwed > earlyOwed {
			t.Fatalf("trial %d (due=%d apr=%.2f): paying more left %d > early %d", trial, dueDay, apr, moreOwed, earlyOwed)
		}
		// Check that Loans/Debt schedule remaining interest + booked interest also never exceeds on-time.
		today := curDue.AddDate(0, 0, -5)
		onTimeRem := remainingInterest(t, loan, onTimeRows, today)
		earlyRem := remainingInterest(t, loan, earlyRows, today)
		moreRem := remainingInterest(t, loan, moreRows, today)
		if intEarly+earlyRem > intOnTime+onTimeRem {
			t.Fatalf("trial %d: total early interest %d+%d > on-time %d+%d", trial, intEarly, earlyRem, intOnTime, onTimeRem)
		}
		if intMore+moreRem > intEarly+earlyRem {
			t.Fatalf("trial %d: total more interest %d+%d > early %d+%d", trial, intMore, moreRem, intEarly, earlyRem)
		}
	}
}

func remainingInterest(t *testing.T, loan domain.Account, rows []domain.Transaction, today time.Time) int64 {
	t.Helper()
	bal, err := ledger.BalanceThrough(loan, rows, today)
	if err != nil {
		t.Fatal(err)
	}
	if bal.Amount >= 0 {
		return 0
	}
	h := household(today, bal.Amount, nil, rows, nil, loan)
	open, ok, err := h.Begin(loan, loan.MinPayment)
	if err != nil || !ok {
		return 0
	}
	_, sum, err := OfSummary(loan, bal.Amount, 0, open)
	if err != nil {
		t.Fatal(err)
	}
	return sum.Interest
}

// Each pass of claimInterest has its own purpose: canonical due-month id, legacy payment-month id on
// the anchor payment's day, legacy payment-month id on another part of the same due date, and legacy
// payment-month id on another day of the same month (after a payment date edit).
func TestClaimInterestMatchingRules(t *testing.T) {
	now := day(2027, 6, 1)

	t.Run("legacy entry on anchor payment day is claimed by that anchor", func(t *testing.T) {
		loan := dueLoan("day-match", 10_000_00, 500_00, 12.0, 10)
		rows := []domain.Transaction{
			payRow("p1", "day-match", day(2026, 12, 29), 500_00), // early for Jan 10 (key 2027-01)
			{ID: "loan-interest-day-match-2026-12", AccountID: "day-match", Date: day(2026, 12, 29), Amount: money.New(-100_00, "USD")},
		}
		plan, err := NewBook(loan, rows, now).newDuePlan()
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.anchors) != 1 || plan.anchors[0].entry != "loan-interest-day-match-2026-12" {
			t.Fatalf("anchors = %+v, want legacy entry claimed by Jan 10 anchor", plan.anchors)
		}
	})

	t.Run("legacy entry on a later part of a split due date in another month stays claimed", func(t *testing.T) {
		loan := dueLoan("part-leg", 10_000_00, 500_00, 12.0, 28)
		rows := []domain.Transaction{
			payRow("p1a", "part-leg", day(2026, 1, 20), 200_00), // part 1 of Jan 28
			payRow("p1b", "part-leg", day(2026, 2, 1), 300_00),  // part 2 of Jan 28 (inside grace, in Feb)
			{ID: "loan-interest-part-leg-2026-02", AccountID: "part-leg", Date: day(2026, 2, 1), Amount: money.New(-100_00, "USD")},
		}
		plan, err := NewBook(loan, rows, now).newDuePlan()
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.anchors) != 1 || plan.anchors[0].key != "2026-01" || plan.anchors[0].entry != "loan-interest-part-leg-2026-02" {
			t.Fatalf("anchors = %+v, want 2026-01 anchor claiming legacy 2026-02 entry on p1b", plan.anchors)
		}
	})

	t.Run("legacy entry stays claimed when its payment moves to another day of the same month", func(t *testing.T) {
		loan := dueLoan("moved-day", 10_000_00, 500_00, 12.0, 10)
		// Payment was moved from Dec 28 to Dec 29; legacy entry still carries Dec 28 and id 2026-12.
		rows := []domain.Transaction{
			payRow("p1", "moved-day", day(2026, 12, 29), 500_00),
			{ID: "loan-interest-moved-day-2026-12", AccountID: "moved-day", Date: day(2026, 12, 28), Amount: money.New(-100_00, "USD")},
		}
		plan, err := NewBook(loan, rows, now).newDuePlan()
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.anchors) != 1 || plan.anchors[0].key != "2027-01" || plan.anchors[0].entry != "loan-interest-moved-day-2026-12" {
			t.Fatalf("anchors = %+v, want 2027-01 anchor claiming shifted legacy 2026-12 entry", plan.anchors)
		}
	})
}

// Ten years of payments (5x two years) must keep assignment work linear in the number of payments,
// including when simulating future payments via Charges and OnTheirDays.
func TestTenYearLoanInterestWorkGrowsLinearly(t *testing.T) {
	measure := func(months int) int {
		loan := dueLoan("lin", 300_000_00, 1_800_00, 6.0, 10)
		start := day(2016, 12, 15)
		loan.BalanceAsOf = start
		var rows []domain.Transaction
		curDue := day(2017, 1, 10)
		for i := range months {
			p := payRow(fmt.Sprintf("p%03d", i), "lin", curDue, 1_800_00)
			rows = append(rows, p, domain.Transaction{
				ID: ShareID(InterestPrefix, "lin", curDue), AccountID: "lin",
				Date: p.Date, Amount: money.New(-1_000_00, "USD"),
			})
			curDue = bills.NextDue(10, curDue.AddDate(0, 0, 1))
		}
		today := curDue.AddDate(0, 0, -5)
		item := domain.Recurring{
			ID: "bill-lin", Label: "Mortgage", AccountID: "checking", PaysAccountID: "lin",
			Amount: money.New(-1_800_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: curDue,
		}
		h := household(today, -200_000_00, nil, rows, []domain.Recurring{item}, loan)
		var open []bills.Bill
		d := curDue
		for range 6 {
			open = append(open, bills.Bill{
				AccountID: bills.RecurringBill(item.ID), AnchorAccountID: "lin",
				Name: item.Label, Amount: money.New(1_800_00, "USD"), DueDate: d,
			})
			d = bills.NextDue(10, d.AddDate(0, 0, 1))
		}
		steps := 0
		assignStepHook = func() { steps++ }
		defer func() { assignStepHook = nil }()
		if _, err := h.Charges(loan, loan.MinPayment); err != nil {
			t.Fatal(err)
		}
		if _, err := h.OnTheirDays(loan, open, nil); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := h.Begin(loan, loan.MinPayment); err != nil || !ok {
			t.Fatalf("Begin(%d): ok=%v err=%v", months, ok, err)
		}
		return steps
	}

	steps2y := measure(24)
	steps10y := measure(120)
	// 5x as many payments: linear growth is ~5x, quadratic would be ~25x.
	if steps10y > steps2y*8+60 {
		t.Fatalf("assignment steps grew super-linearly: 2y=%d, 10y=%d (ratio %.1fx)",
			steps2y, steps10y, float64(steps10y)/float64(max(1, steps2y)))
	}
}

// A partial payment dated before BalanceAsOf for a due date strictly after BalanceAsOf carries no
// interest on the pre-confirmation day, so the post-confirmation payment that completes that due
// date must still carry its interest (and ratesFor / PreviewAdded must agree).
func TestPartialPreConfirmationPaymentCompletingAfterConfirmationCarriesInterest(t *testing.T) {
	loan := dueLoan("escrow", 5_000_00, 150_00, 6.0, 5)
	loan.BalanceAsOf = day(2026, 6, 20)
	// $149.99 paid on June 18 (< BalanceAsOf) toward the July 5 due date; $0.01 left for July 5.
	early := payRow("p-early", "escrow", day(2026, 6, 18), 149_99)
	now := day(2026, 6, 20)
	book := NewBook(loan, []domain.Transaction{early}, now)

	rates, err := book.ratesFor(day(2026, 7, 5), day(2026, 7, 5))
	if err != nil {
		t.Fatal(err)
	}
	if len(rates) != 1 || rates[0] != 6.0 {
		t.Fatalf("ratesFor(Jul 5, Jul 5) = %v, want [6]", rates)
	}

	finish := payRow("p-finish", "escrow", day(2026, 7, 5), 1)
	afterRows, err := PreviewAdded(loan, []domain.Transaction{early}, []domain.Transaction{finish}, day(2026, 7, 5), nil)
	if err != nil {
		t.Fatal(err)
	}
	var gotInterest *domain.Transaction
	for _, row := range afterRows {
		if strings.HasPrefix(row.ID, InterestPrefix) {
			r := row
			gotInterest = &r
		}
	}
	if gotInterest == nil {
		t.Fatalf("PreviewAdded(Jul 5) booked no interest, want 1 month of interest on Jul 5 (rows=%+v)", afterRows)
	}
	if !gotInterest.Date.Equal(day(2026, 7, 5)) {
		t.Fatalf("booked interest date = %s, want 2026-07-05", gotInterest.Date.Format(time.DateOnly))
	}
	// Running FollowAll afterwards must keep that booked interest entry rather than dropping it.
	replayed := NewBook(loan, afterRows, day(2026, 7, 5))
	var dropped bool
	if err := replayed.FollowAll([]Change{{Before: &finish, After: &finish}}, Scope{All: true}, func(part Part, booked []Booked) error {
		for _, b := range booked {
			if part == InterestPart && b.After == nil && b.Before != nil && b.Before.ID == gotInterest.ID {
				dropped = true
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if dropped {
		t.Fatal("FollowAll dropped the booked July 5 interest entry")
	}
}

// A damaged household with a zero-date payment or charge on a loan must not pull the loan's start
// back to year 1 or double-charge interest on the first dated payment.
func TestZeroDateDamagedRowDoesNotDoubleChargeLoanInterest(t *testing.T) {
	loan := dueLoan("dmg", 10_000_00, 500_00, 12.0, 10)
	// Damaged zero-date payment lowers owed to $9,500; first dated payment on Feb 10 should carry
	// 1 month of interest ($95.00), not 2 months ($190.00).
	zeroPay := payRow("p-zero", "dmg", time.Time{}, 500_00)
	_, got, owed := runPayments(t, loan, nil, []domain.Transaction{zeroPay},
		payRow("p-feb", "dmg", day(2026, 2, 10), 500_00),
	)
	expectInterestMap(t, got, map[string]int64{"2026-02": 95_00})
	if owed != 9_095_00 {
		t.Fatalf("owed with zero-date payment = %d, want 909500", owed)
	}
}

// When multiple payments arrive on the same day and one payment straddles two due-date anchors
// (finishing an earlier month and starting the next), owedAfterSameDay must deduct only the share
// allocated to the earlier anchor, not the whole straddling payment before charging the later anchor.
func TestSameDayStraddlingPaymentDeductsOnlyEarlierAnchorShare(t *testing.T) {
	loan := dueLoan("straddle", 10_000_00, 300_00, 12.0, 10)
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	bill := domain.Recurring{
		ID: "b1", Label: "Loan payment", Amount: money.New(-300_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: day(2026, 2, 10),
		AccountID: "checking", PaysAccountID: "straddle",
	}
	home := Household{
		Accounts: []domain.Account{loan, chk},
		Items:    []domain.Recurring{bill},
		Rows:     func(string) []domain.Transaction { return nil },
		Stated:   func(domain.Account) (int64, bool) { return -10_000_00, true },
		Today:    day(2026, 4, 15),
		Now:      day(2026, 4, 15),
		Dealt:    func(string, time.Time) (bool, error) { return false, nil },
	}
	p1 := payRow("p1", "straddle", day(2026, 2, 10), 100_00)
	p2 := payRow("p2", "straddle", day(2026, 4, 10), 350_00)
	p3 := payRow("p3", "straddle", day(2026, 4, 10), 350_00)
	_, got, _ := runPayments(t, loan, &home, nil, p1, p2, p3)
	expectInterestMap(t, got, map[string]int64{
		"2026-02": 100_00,
		"2026-03": 100_00,
		"2026-04": 98_00,
	})
}

// Damaged loan records with mistyped years (0000 or 9999) must be skipped by loan interest and
// payment allocation instead of iterating across millennia.
func TestMistypedExtremeDatesDoNotBlowUpLoanInterest(t *testing.T) {
	loan := dueLoan("dmg-yr", 10_000_00, 500_00, 12.0, 10)
	loan.BalanceAsOf = day(2025, 12, 20)
	existing := []domain.Transaction{
		{ID: "y0-chg", AccountID: "dmg-yr", Date: time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), Amount: money.New(-5_00, "USD")},
		payRow("y0-pay", "dmg-yr", time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), 50_00),
		payRow("y9999-pay", "dmg-yr", time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC), 50_00),
	}
	pay := payRow("p-jan", "dmg-yr", day(2026, 1, 10), 500_00)
	after, err := PreviewAdded(loan, existing, []domain.Transaction{pay}, day(2026, 1, 10), nil)
	if err != nil {
		t.Fatalf("PreviewAdded: %v", err)
	}
	var ints []domain.Transaction
	for _, r := range after {
		if strings.HasPrefix(r.ID, InterestPrefix+"dmg-yr-") {
			ints = append(ints, r)
		}
	}
	if len(ints) != 1 || ints[0].Amount.Amount != -99_55 {
		t.Fatalf("interest rows = %+v, want 1 row of -9955 (1%% of 9955.00)", ints)
	}
}

func TestShareMonthOfAndFollowRowsSuffixedMonthCount(t *testing.T) {
	for _, tc := range []struct {
		id     string
		month  string
		ok     bool
		expect bool
	}{
		{"loan-interest-car-2026-01", "2026-01", true, true},
		{"loan-interest-car-2026-01-next", "2026-01", true, true},
		{"loan-interest-car-2026-01-next-2", "2026-01", true, true},
		{"loan-interest-other-2026-01", "", false, false},
		{"loan-included-car-2026-01", "", false, false},
	} {
		got, ok := ShareMonthOf(InterestPrefix, "car", tc.id)
		if got != tc.month || ok != tc.ok {
			t.Errorf("ShareMonthOf(%q) = (%q, %v), want (%q, %v)", tc.id, got, ok, tc.month, tc.ok)
		}
		if gotFor := IsShareFor(InterestPrefix, "car", "2026-01", tc.id); gotFor != tc.expect {
			t.Errorf("IsShareFor(2026-01, %q) = %v, want %v", tc.id, gotFor, tc.expect)
		}
	}
	// FollowRows replacing a -next share with canonical on a rate change must count 1 changed month, not 2.
	before := dueLoan("car", 10_000_00, 500_00, 12.0, 10)
	before.BalanceAsOf = day(2025, 12, 20)
	after := before
	apr6 := 6.0
	after.InterestRateAPR = &apr6
	rows := []domain.Transaction{
		payRow("p1", "car", day(2026, 1, 10), 500_00),
		{ID: InterestPrefix + "car-2026-01-next", AccountID: "car", Date: day(2026, 1, 10), Amount: money.New(-100_00, "USD")},
	}
	_, months, delta, err := FollowRows(before, after, rows, rows, day(2026, 1, 10), nil)
	if err != nil {
		t.Fatalf("FollowRows: %v", err)
	}
	if months != 1 || delta != -50_00 {
		t.Fatalf("FollowRows(months, delta) = (%d, %d), want (1, -5000)", months, delta)
	}
}

func TestChargesAheadSkipsLenderChargedMissedMonth(t *testing.T) {
	// Loan due on the 5th at 12% APR: April 5 was missed and already charged by the lender ($100
	// on Apr 6); May 5 was missed without a lender charge. On May 25, a $1,500 payment covers
	// Apr 5, May 5, and Jun 5: the app books May + Jun (2 months on $10,100 = $202.00), of which
	// May ($101.00) belongs to Charge.Interest and Jun ($101.00) belongs to Charge.Ahead.
	loan := dueLoan("car", 10_500_00, 500_00, 12.0, 5)
	loan.BalanceAsOf = day(2026, 3, 20)
	prior := payRow("p-mar", loan.ID, day(2026, 3, 5), 500_00)
	lenderApr := domain.Transaction{
		ID: "lender-apr", AccountID: loan.ID, Date: day(2026, 4, 6),
		Payee: "Interest charge", Amount: money.New(-100_00, "USD"),
	}
	today := day(2026, 5, 25)
	h := household(today, -10_100_00, nil, []domain.Transaction{prior, lenderApr}, nil, loan)
	got, err := h.Charges(loan, money.New(1_500_00, "USD"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Interest.Amount != 101_00 || got.Ahead.Amount != 101_00 {
		t.Fatalf("Charges = {Interest:%d Ahead:%d}, want {Interest:10100 Ahead:10100}", got.Interest.Amount, got.Ahead.Amount)
	}
}

// TestUnifiedDueDateInterestAndTaxes verifies that interest and taxes & insurance agree on every
// due date across early, extra, partial, missed, paid-ahead, marked, and legacy cases, and that
// preview/Begin ("before") equals what is booked.
func TestUnifiedDueDateInterestAndTaxes(t *testing.T) {
	escrow := money.New(200_00, "USD")
	mortgage := func(id string, dueDay int) domain.Account {
		loan := dueLoan(id, 200_000_00, 1_400_00, 6.0, dueDay)
		loan.PaymentIncludes = &escrow
		loan.BalanceAsOf = day(2026, 12, 29)
		return loan
	}
	splitShares := func(loanID string, rows []domain.Transaction) (ints, taxes map[string]int64) {
		ints, taxes = map[string]int64{}, map[string]int64{}
		for _, r := range rows {
			if k, ok := strings.CutPrefix(r.ID, InterestPrefix+loanID+"-"); ok {
				ints[k] = -r.Amount.Amount
			}
			if k, ok := strings.CutPrefix(r.ID, IncludedPrefix+loanID+"-"); ok {
				taxes[k] = -r.Amount.Amount
			}
		}
		return ints, taxes
	}

	t.Run("Dec 29 then Jan 15 does not double-book taxes for Jan 15", func(t *testing.T) {
		loan := mortgage("home", 15)
		// Step 1: Dec 29 ($1,400) pays Jan 15 -> $1,000 interest + $200 taxes, owed $199,800.
		rows1, _, owed1 := runPayments(t, loan, nil, nil, payRow("p1", "home", day(2026, 12, 29), 1_400_00))
		int1, tax1 := splitShares("home", rows1)
		expectInterestMap(t, int1, map[string]int64{"2027-01": 1_000_00})
		expectInterestMap(t, tax1, map[string]int64{"2026-12": 200_00})
		if owed1 != 199_800_00 {
			t.Fatalf("after Dec 29 owed = %d, want 19980000", owed1)
		}
		// Step 2: Jan 15 ($1,400) is inside Jan 15's already-paid window -> extra principal: $0 interest, $0 taxes, owed $198,400.
		rows2, _, owed2 := runPayments(t, loan, nil, rows1, payRow("p2", "home", day(2027, 1, 15), 1_400_00))
		int2, tax2 := splitShares("home", rows2)
		expectInterestMap(t, int2, map[string]int64{"2027-01": 1_000_00})
		expectInterestMap(t, tax2, map[string]int64{"2026-12": 200_00})
		if owed2 != 198_400_00 {
			t.Fatalf("after Jan 15 owed = %d, want 19840000", owed2)
		}
		// Step 3a: Continuing monthly on Feb 15 ($1,400) books Feb 15 interest ($992) + Feb 15 taxes ($200), owed $198,192.
		rowsFeb, _, owedFeb := runPayments(t, loan, nil, rows2, payRow("p3", "home", day(2027, 2, 15), 1_400_00))
		intFeb, taxFeb := splitShares("home", rowsFeb)
		expectInterestMap(t, intFeb, map[string]int64{"2027-01": 1_000_00, "2027-02": 992_00})
		expectInterestMap(t, taxFeb, map[string]int64{"2026-12": 200_00, "2027-02": 200_00})
		if owedFeb != 198_192_00 {
			t.Fatalf("after Feb 15 owed = %d, want 19819200", owedFeb)
		}
		// Step 3b: Skipping Feb (because Bills says Feb 15 is paid) and paying Mar 15: Begin == booked (2 mos int $1,984 + $200 tax).
		h2 := household(day(2027, 1, 16), -owed2, nil, rows2, nil, loan)
		open2, ok, err := h2.Begin(loan, loan.MinPayment)
		if err != nil || !ok || !open2.Due.Equal(day(2027, 3, 15)) || open2.Includes != 200_00 || open2.Interest == nil || *open2.Interest != 1_984_00 {
			t.Fatalf("Begin after Jan 15 = %+v (ok=%v err=%v), want due 2027-03-15 int 198400 tax 20000", open2, ok, err)
		}
		rowsMar, _, owedMar := runPayments(t, loan, nil, rows2, payRow("p3", "home", day(2027, 3, 15), 1_400_00))
		intMar, taxMar := splitShares("home", rowsMar)
		expectInterestMap(t, intMar, map[string]int64{"2027-01": 1_000_00, "2027-03": 1_984_00})
		expectInterestMap(t, taxMar, map[string]int64{"2026-12": 200_00, "2027-03": 200_00})
		if owedMar != 199_184_00 {
			t.Fatalf("after Mar 15 owed = %d, want 19918400", owedMar)
		}
	})

	t.Run("paid ahead 1, 2, 3 months via named bill bookings carries interest and taxes for each due date", func(t *testing.T) {
		loan := mortgage("named", 15)
		bill := domain.Recurring{
			ID: "m", Label: "Mortgage", AccountID: "checking", PaysAccountID: "named",
			Amount: money.New(-1_400_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(2027, 1, 15),
		}
		h := household(day(2026, 12, 29), -200_000_00, nil, nil, []domain.Recurring{bill}, loan)
		namedPay := func(due time.Time) domain.Transaction {
			id := transfer.RowID(bills.BookingID("m", due), "in")
			return payRow(id, "named", day(2026, 12, 29), 1_400_00)
		}
		rows, _, owed := runPayments(t, loan, &h, nil,
			namedPay(day(2027, 1, 15)),
			namedPay(day(2027, 2, 15)),
			namedPay(day(2027, 3, 15)),
			namedPay(day(2027, 4, 15)),
		)
		ints, taxes := splitShares("named", rows)
		expectInterestMap(t, ints, map[string]int64{"2027-01": 1_000_00, "2027-02": 999_00, "2027-03": 998_00, "2027-04": 996_99})
		expectInterestMap(t, taxes, map[string]int64{"2026-12": 200_00, "2026-12-next": 200_00, "2026-12-next-2": 200_00, "2026-12-next-3": 200_00})
		if owed != 199_193_99 {
			t.Fatalf("named 4 months ahead owed = %d, want 19919399", owed)
		}
	})

	t.Run("always early once a month books one interest and one taxes per due date", func(t *testing.T) {
		loan := mortgage("early", 3)
		rows, _, _ := runPayments(t, loan, nil, nil,
			payRow("p1", "early", day(2026, 12, 29), 1_400_00),
			payRow("p2", "early", day(2027, 1, 29), 1_400_00),
			payRow("p3", "early", day(2027, 2, 27), 1_400_00),
		)
		ints, taxes := splitShares("early", rows)
		expectInterestMap(t, ints, map[string]int64{"2027-01": 1_000_00, "2027-02": 999_00, "2027-03": 998_00})
		expectInterestMap(t, taxes, map[string]int64{"2026-12": 200_00, "2027-01": 200_00, "2027-02": 200_00})
	})

	t.Run("payment in parts books interest on first part and taxes on completing part", func(t *testing.T) {
		loan := mortgage("parts", 15)
		rows, _, owed := runPayments(t, loan, nil, nil,
			payRow("p1a", "parts", day(2026, 12, 29), 700_00),
			payRow("p1b", "parts", day(2027, 1, 15), 700_00),
			payRow("p2a", "parts", day(2027, 1, 18), 700_00), // partial extra in Jan 15 window -> carries to Feb 15
			payRow("p2b", "parts", day(2027, 2, 15), 700_00), // completes Feb 15
		)
		ints, taxes := splitShares("parts", rows)
		expectInterestMap(t, ints, map[string]int64{"2027-01": 1_000_00, "2027-02": 995_50})
		expectInterestMap(t, taxes, map[string]int64{"2027-01": 200_00, "2027-02": 200_00})
		if owed != 199_595_50 {
			t.Fatalf("parts owed = %d, want 19959550", owed)
		}
	})

	t.Run("missed month then two payments books both months' interest and taxes", func(t *testing.T) {
		loan := mortgage("missed", 15)
		rows, _, _ := runPayments(t, loan, nil, nil,
			payRow("p1", "missed", day(2027, 2, 10), 1_400_00), // late for Jan 15
			payRow("p2", "missed", day(2027, 2, 15), 1_400_00), // on time for Feb 15
		)
		ints, taxes := splitShares("missed", rows)
		expectInterestMap(t, ints, map[string]int64{"2027-01": 1_000_00, "2027-02": 999_00})
		expectInterestMap(t, taxes, map[string]int64{"2027-02": 200_00, "2027-02-next": 200_00})
	})

	t.Run("loan without due day keeps calendar-month rule for both interest and taxes", func(t *testing.T) {
		loan := mortgage("noday", 0)
		rows, _, _ := runPayments(t, loan, nil, nil,
			payRow("p1", "noday", day(2026, 12, 29), 1_400_00),
			payRow("p2", "noday", day(2027, 1, 15), 1_400_00),
		)
		ints, taxes := splitShares("noday", rows)
		expectInterestMap(t, ints, map[string]int64{"2026-12": 1_000_00, "2027-01": 999_00})
		expectInterestMap(t, taxes, map[string]int64{"2026-12": 200_00, "2027-01": 200_00})
	})

	t.Run("legacy household with old second taxes booking keeps existing entries untouched", func(t *testing.T) {
		loan := mortgage("legacy", 15)
		// Already saved under old code: Dec 29 ($1,000 int + $200 tax), Jan 15 ($0 int + $200 tax).
		seed := []domain.Transaction{
			payRow("p1", "legacy", day(2026, 12, 29), 1_400_00),
			{ID: InterestPrefix + "legacy-2027-01", AccountID: "legacy", Date: day(2026, 12, 29), Amount: money.New(-1_000_00, "USD")},
			{ID: IncludedPrefix + "legacy-2026-12", AccountID: "legacy", Date: day(2026, 12, 29), Amount: money.New(-200_00, "USD")},
			payRow("p2", "legacy", day(2027, 1, 15), 1_400_00),
			{ID: IncludedPrefix + "legacy-2027-01", AccountID: "legacy", Date: day(2027, 1, 15), Amount: money.New(-200_00, "USD")},
		}
		if missing, err := NewBook(loan, seed, day(2027, 1, 20)).Missing(day(2027, 1, 20)); err != nil || missing != 0 {
			t.Fatalf("legacy Missing = %d (err %v), want 0", missing, err)
		}
		// Paying Feb 15 leaves the already-booked 2027-01 taxes entry untouched (never silently deleted) and books Feb 15.
		rows, _, owed := runPayments(t, loan, nil, seed, payRow("p3", "legacy", day(2027, 2, 15), 1_400_00))
		ints, taxes := splitShares("legacy", rows)
		expectInterestMap(t, ints, map[string]int64{"2027-01": 1_000_00, "2027-02": 993_00})
		expectInterestMap(t, taxes, map[string]int64{"2026-12": 200_00, "2027-01": 200_00, "2027-02": 200_00})
		if owed != 198_393_00 {
			t.Fatalf("legacy after Feb 15 owed = %d, want 19839300", owed)
		}
	})
}

// Regression test (debt seed 243): removing an early payment that had booked a later due month's
// interest leaves that stale-dated entry before the surviving earlier anchor's date; parkStale
// must exclude it before recalculating the earlier anchor so it does not compound into it.
func TestRemovingEarlyPaymentDoesNotIncludeStaleLaterAnchorInterest(t *testing.T) {
	loan := dueLoan("park", 172_869_80, 1_440_00, 6.0, 8)
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	bill := domain.Recurring{
		ID: "b1", Label: "Loan payment", Amount: money.New(-1_440_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: day(2026, 3, 8),
		AccountID: "checking", PaysAccountID: "park",
	}
	home := Household{
		Accounts: []domain.Account{loan, chk},
		Items:    []domain.Recurring{bill},
		Rows:     func(string) []domain.Transaction { return nil },
		Stated:   func(domain.Account) (int64, bool) { return -172_869_80, true },
		Today:    day(2026, 4, 1),
		Now:      day(2026, 4, 1),
		Dealt:    func(string, time.Time) (bool, error) { return false, nil },
	}
	p0 := payRow("p0", "park", day(2026, 3, 14), 2_615_70)
	p1 := payRow("p1", "park", day(2026, 3, 22), 264_30)
	p2 := payRow("p2", "park", day(2026, 3, 28), 1_440_00)
	rows, got, _ := runPayments(t, loan, &home, nil, p0, p1, p2)
	// Before removing p0: p0 (Mar 14) catches up Mar 8 ($1,440) and spills into Apr 8 ($1,175.70),
	// booking 2 months of interest ($1,728.70) under loan-interest-park-2026-04 dated Mar 14.
	expectInterestMap(t, got, map[string]int64{"2026-04": 1_728_70})

	// Remove p0: p1 (Mar 22) now anchors 2026-03 on $172,869.80 ($864.35, NOT $872.99!),
	// and p2 (Mar 28) restates 2026-04 on $172,869.80 + $864.35 - $264.30 = $173,469.85 ($867.35).
	without := make([]domain.Transaction, 0, len(rows))
	for _, r := range rows {
		if r.ID != "p0" {
			without = append(without, r)
		}
	}
	home.Rows = func(id string) []domain.Transaction {
		if id == "park" {
			return without
		}
		return nil
	}
	book := NewBook(loan, without, day(2026, 4, 1))
	book.home = &home
	if _, err := book.Follow(InterestPart, []Change{{Before: &p0}}, Scope{}); err != nil {
		t.Fatalf("Follow after removing p0: %v", err)
	}
	ints := map[string]int64{}
	prefix := InterestPrefix + "park-"
	for _, r := range book.Rows {
		if k, ok := strings.CutPrefix(r.ID, prefix); ok {
			ints[k] = -r.Amount.Amount
		}
	}
	expectInterestMap(t, ints, map[string]int64{
		"2026-03": 864_35,
		"2026-04": 867_35,
	})
}

// Regression test (debt seed 317): moving an extra bill's due date can reassign an earlier payment
// to the previous month so a later payment becomes the new anchor of the same due month; interest
// for that month must be restated on the new anchor's lower balance and later date.
func TestMovingBillRestatesInterestWhenAnchorPaymentChanges(t *testing.T) {
	loan := dueLoan("move-anchor", 14_401_330, 120_000, 6.0, 27)
	loan.RateHistory = []domain.RateChange{{APR: 7.25}, {From: day(2026, 11, 3), APR: 6.0}}
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	extraBefore := domain.Recurring{
		ID: "x", Label: "On top", Amount: money.New(-10_000, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: day(2026, 10, 22), Moves: []domain.DueMove{{From: day(2026, 11, 22), To: day(2026, 11, 18)}},
		AccountID: "checking", PaysAccountID: "move-anchor", Autopost: true,
	}
	dealt := map[string]time.Time{"recurring:x|2026-10-22": day(2026, 10, 16)}
	makeHome := func(item domain.Recurring, rows []domain.Transaction) *Household {
		h := Household{
			Accounts: []domain.Account{chk, loan},
			Items:    []domain.Recurring{item},
			Rows: func(id string) []domain.Transaction {
				if id == "move-anchor" {
					return rows
				}
				return nil
			},
			Stated: func(domain.Account) (int64, bool) { return -14_483_573, true },
			Today:  day(2026, 12, 19), Now: day(2026, 12, 19),
			Dealt: func(billID string, due time.Time) (bool, error) {
				_, ok := dealt[billID+"|"+due.Format(time.DateOnly)]
				return ok, nil
			},
			DealtOn: func(billID string, due time.Time) (time.Time, error) {
				return dealt[billID+"|"+due.Format(time.DateOnly)], nil
			},
		}
		return &h
	}
	pOct := payRow(transfer.RowID(bills.BookingID("x", day(2026, 10, 22)), "in"), "move-anchor", day(2026, 10, 16), 10_000)
	rows, got, _ := runPayments(t, loan, makeHome(extraBefore, nil), nil,
		payRow("p0", "move-anchor", day(2026, 9, 27), 120_000),
		pOct,
		payRow("p1", "move-anchor", day(2026, 11, 24), 20_000),
		payRow("p2", "move-anchor", day(2026, 12, 4), 13_700),
	)
	expectInterestMap(t, got, map[string]int64{
		"2026-09": 87_008,
		"2026-10": 86_809,
		"2026-11": 72_226,
	})

	// Move x 2026-11-22 from 2026-11-18 to 2026-12-19: p1 (Nov 24) now falls before Nov 27 and
	// pays late October, while p2 (Dec 4) becomes the anchor of 2026-11 with $721.26 interest.
	extraAfter := extraBefore
	extraAfter.Moves = []domain.DueMove{{From: day(2026, 11, 22), To: day(2026, 12, 19)}}
	was := NewBook(loan, rows, day(2026, 12, 19)).AskedBy(makeHome(extraBefore, rows))
	now := NewBook(loan, slices.Clone(rows), day(2026, 12, 19)).AskedBy(makeHome(extraAfter, rows))
	if _, err := now.Follow(InterestPart, nil, Scope{Was: was}); err != nil {
		t.Fatalf("Follow after moving x: %v", err)
	}
	ints := map[string]int64{}
	prefix := InterestPrefix + "move-anchor-"
	for _, r := range now.Rows {
		if k, ok := strings.CutPrefix(r.ID, prefix); ok {
			ints[k] = -r.Amount.Amount
		}
	}
	expectInterestMap(t, ints, map[string]int64{
		"2026-09": 87_008,
		"2026-10": 86_809,
		"2026-11": 72_126,
	})
}

// Regression test (loans_terms seed 213): deleting the earliest payment leaves its unprotected
// interest share in b.Rows until Follow drops it; allocateForInterest and payments must not let
// that doomed share hold p.first open and split surviving payments into phantom earlier due months.
func TestDeletingEarliestPaymentDoesNotLetOrphanedShareHoldFirstDayOpen(t *testing.T) {
	loan := dueLoan("first-day", 90_000, 150_000, 6.0, 12)
	p1 := payRow("p1", "first-day", day(2026, 3, 8), 29_166)
	p2 := payRow("p2", "first-day", day(2026, 4, 20), 20_000)
	p3 := payRow("p3", "first-day", day(2026, 5, 23), 130_000)
	rows, _, _ := runPayments(t, loan, nil, nil, p1, p2, p3)

	withoutP1 := make([]domain.Transaction, 0, len(rows))
	for _, r := range rows {
		if r.ID != "p1" {
			withoutP1 = append(withoutP1, r)
		}
	}
	book := NewBook(loan, withoutP1, day(2026, 7, 31))
	if _, err := book.Follow(InterestPart, []Change{{Before: &p1}}, Scope{}); err != nil {
		t.Fatalf("Follow after removing p1: %v", err)
	}
	// Compare against a fresh loan that only ever had p2 and p3: interest entries must match exactly.
	_, want, _ := runPayments(t, loan, nil, nil, p2, p3)
	got := map[string]int64{}
	prefix := InterestPrefix + "first-day-"
	for _, r := range book.Rows {
		if k, ok := strings.CutPrefix(r.ID, prefix); ok && r.Amount.Amount != 0 {
			got[k] = -r.Amount.Amount
		}
	}
	expectInterestMap(t, got, want)
}

// Regression test (loans_terms seed 216): when a loan's MinPayment was 0 (saved in PastPayments)
// and later becomes positive, monthOf must still treat past months with PaymentOn(due) == 0 as
// having no minimum bill so a later payment or Undo never deletes already-booked past interest.
func TestSettingMinPaymentFromZeroDoesNotRewritePastMonthAsks(t *testing.T) {
	loan := dueLoan("zero-min", 500_000, 0, 6.0, 20)
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	bill := domain.Recurring{
		ID: "b", Label: "Loan", Amount: money.New(-50_000, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: day(2026, 3, 20), AccountID: "checking", PaysAccountID: "zero-min",
	}
	makeHome := func(a domain.Account, rows []domain.Transaction) *Household {
		h := Household{
			Accounts: []domain.Account{chk, a},
			Items:    []domain.Recurring{bill},
			Rows: func(id string) []domain.Transaction {
				if id == a.ID {
					return rows
				}
				return nil
			},
			Stated: func(domain.Account) (int64, bool) { return -500_000, true },
			Today:  day(2026, 6, 8), Now: day(2026, 6, 8),
			Dealt: func(string, time.Time) (bool, error) { return false, nil },
		}
		return &h
	}
	p1 := payRow("p1", "zero-min", day(2026, 4, 30), 180_000)
	p2 := payRow("p2", "zero-min", day(2026, 5, 11), 75_000)
	p3 := payRow("p3", "zero-min", day(2026, 5, 31), 180_000)
	rows, beforeInts, _ := runPayments(t, loan, makeHome(loan, nil), nil, p1, p2, p3)
	if len(beforeInts) != 2 {
		t.Fatalf("before setting MinPayment: interest = %v, want 2 entries", beforeInts)
	}
	afterLoan := loan
	afterLoan.MinPayment = money.New(160_000, "USD")
	afterLoan.PastPayments = []domain.PastPayment{{Until: day(2026, 6, 7), Amount: money.Zero("USD")}}
	book := NewBook(afterLoan, slices.Clone(rows), day(2026, 6, 8)).AskedBy(makeHome(afterLoan, rows))
	diffs, err := book.Follow(InterestPart, nil, Scope{Was: NewBook(loan, rows, day(2026, 6, 8)).AskedBy(makeHome(loan, rows))})
	if err != nil {
		t.Fatalf("Follow after setting MinPayment: %v", err)
	}
	if len(diffs) != 0 {
		t.Fatalf("setting MinPayment from 0 rewrote past interest: %+v", diffs)
	}
}

// Regression test (loans_terms seed 218): when two payments arrive on the same day and the larger
// payment spans two due months, anchorsFromAlloc must pick the larger payment first (matching
// assign.go) regardless of whether its ID sorts before or after the smaller payment's ID.
func TestSameDayAnchorOrderUsesLargestFirstIndependentOfID(t *testing.T) {
	loan := dueLoan("same-day-id", 3_000_000, 150_000, 6.0, 1)
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	extra := domain.Recurring{
		ID: "b", Label: "Extra", Amount: money.New(-5_000, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: day(2026, 3, 1), AccountID: "checking", PaysAccountID: "same-day-id",
	}
	makeHome := func(rows []domain.Transaction) *Household {
		h := Household{
			Accounts: []domain.Account{chk, loan},
			Items:    []domain.Recurring{extra},
			Rows: func(id string) []domain.Transaction {
				if id == loan.ID {
					return rows
				}
				return nil
			},
			Stated: func(domain.Account) (int64, bool) { return -3_000_000, true },
			Today:  day(2026, 4, 2), Now: day(2026, 4, 2),
			Dealt: func(string, time.Time) (bool, error) { return false, nil },
		}
		return &h
	}
	small := payRow("transfer-a-in", "same-day-id", day(2026, 4, 2), 20_000)
	_, gotEarlyID, owedEarly := runPayments(t, loan, makeHome(nil), nil, small, payRow("a-big", "same-day-id", day(2026, 4, 2), 135_000))
	_, gotLateID, owedLate := runPayments(t, loan, makeHome(nil), nil, small, payRow("~planned-0", "same-day-id", day(2026, 4, 2), 135_000))
	expectInterestMap(t, gotEarlyID, map[string]int64{"2026-04": 30_000})
	expectInterestMap(t, gotLateID, map[string]int64{"2026-04": 30_000})
	if owedEarly != owedLate || owedLate != 2_875_000 {
		t.Fatalf("owed mismatch across same-day IDs: early=%d late=%d want=2875000", owedEarly, owedLate)
	}
}

// Regression test (loans_terms seed 254): when two due-date anchors share the same payment date
// and marking an extra bill paid shrinks the earlier anchor's allocated share on that day,
// reconcileShiftedAnchors must touch and restate the second same-day anchor's interest.
func TestMarkPaidRestatesSecondSameDayAnchorWhenEarlierShareShrinks(t *testing.T) {
	loan := dueLoan("same-day-mark", 1_000_000, 160_000, 6.0, 29)
	chk := domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	extra := domain.Recurring{
		ID: "b", Label: "Extra", Amount: money.New(-5_000, "USD"), Cadence: domain.CadenceMonthly,
		NextDue: day(2026, 6, 29), AccountID: "checking", PaysAccountID: "same-day-mark",
	}
	makeHome := func(marked bool, rows []domain.Transaction) *Household {
		h := Household{
			Accounts: []domain.Account{chk, loan},
			Items:    []domain.Recurring{extra},
			Rows: func(id string) []domain.Transaction {
				if id == loan.ID {
					return rows
				}
				return nil
			},
			Stated: func(domain.Account) (int64, bool) { return -1_000_000, true },
			Today:  day(2026, 7, 10), Now: day(2026, 7, 10),
			Dealt: func(billID string, due time.Time) (bool, error) {
				return marked && billID == "recurring:b" && due.Equal(day(2026, 6, 29)), nil
			},
			DealtOn: func(billID string, due time.Time) (time.Time, error) {
				if marked && billID == "recurring:b" && due.Equal(day(2026, 6, 29)) {
					return day(2026, 6, 29), nil
				}
				return time.Time{}, nil
			},
		}
		return &h
	}
	p1 := payRow("p1", "same-day-mark", day(2026, 7, 5), 141_140)
	p2 := payRow("p2", "same-day-mark", day(2026, 7, 5), 130_000)
	rows, gotBefore, _ := runPayments(t, loan, makeHome(false, nil), nil, p1, p2)
	// Before marking extra Jun 29 paid: Jun takes $1,650 from Jul 5 -> Jul interest on $10,000 + $50 - $1,650 = $8,400 -> $42.00 (4200).
	expectInterestMap(t, gotBefore, map[string]int64{"2026-06": 5_000, "2026-07": 4_200})

	// After marking extra Jun 29 paid on Jun 29: Jun takes only $1,600 from Jul 5 -> Jul interest on $8,450 -> $42.25 (4225).
	was := NewBook(loan, rows, day(2026, 7, 10)).AskedBy(makeHome(false, rows))
	now := NewBook(loan, slices.Clone(rows), day(2026, 7, 10)).AskedBy(makeHome(true, rows))
	if _, err := now.Follow(InterestPart, nil, Scope{Was: was}); err != nil {
		t.Fatalf("Follow after MarkPaid: %v", err)
	}
	gotAfter := map[string]int64{}
	prefix := InterestPrefix + "same-day-mark-"
	for _, r := range now.Rows {
		if k, ok := strings.CutPrefix(r.ID, prefix); ok {
			gotAfter[k] = -r.Amount.Amount
		}
	}
	expectInterestMap(t, gotAfter, map[string]int64{"2026-06": 5_000, "2026-07": 4_225})
}

// TestSameDayPartialAndPayoffBooksOneIncludedIndependentOfID pins two invariants when a same-day
// partial payment is followed by a payoff payment that completes the open due date and spills over
// into the next due date:
//  1. Only the completed due date books taxes & insurance (not a second set via isLast on spillover).
//  2. The result is identical regardless of whether the payoff payment's ID sorts before or after
//     the earlier partial payment's ID (matching "~planned-0" vs any transfer UUID).
func TestSameDayPartialAndPayoffBooksOneIncludedIndependentOfID(t *testing.T) {
	apr := 0.0
	inc := money.New(10_000, "USD")
	loan := domain.Account{
		ID: "loan", Name: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-500_000, "USD"), InterestRateAPR: &apr,
		MinPayment: money.New(130_000, "USD"), PaymentIncludes: &inc,
		PastPayments:  []domain.PastPayment{{Until: day(2026, 4, 16), Amount: money.Zero("USD")}},
		DueDayOfMonth: 8, TermMonths: 36, OriginationDate: day(2026, 1, 8),
	}
	bill := domain.Recurring{
		ID: "bill", Label: "Loan payment", Amount: money.New(-180_000, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: day(2026, 3, 8), AccountID: "dollars", PaysAccountID: "loan",
		CreatedAt: day(2026, 3, 1),
	}
	existing := []domain.Transaction{
		payRow("transfer-2492-in", "loan", day(2026, 3, 31), 75_000),
		payRow("transfer-8c71-in", "loan", day(2026, 5, 1), 75_000),
		payRow("transfer-b9a0-in", "loan", day(2026, 5, 5), 150_000),
		{ID: "loan-included-loan-2026-05", AccountID: "loan", Date: day(2026, 5, 5), Amount: money.New(-10_000, "USD")},
		payRow("transfer-8604-in", "loan", day(2026, 7, 3), 124_730),
	}
	home := Household{
		Accounts: []domain.Account{loan},
		Items:    []domain.Recurring{bill},
		Rows:     func(string) []domain.Transaction { return existing },
		Stated:   func(domain.Account) (int64, bool) { return -85_270, true },
		Dealt:    func(string, time.Time) (bool, error) { return false, nil },
		Today:    day(2026, 7, 3), Now: day(2026, 7, 3),
	}
	for _, tc := range []struct {
		name string
		tx   domain.Transaction
	}{
		{"planned", domain.Transaction{ID: "~planned-0", AccountID: "loan", TransferAccountID: "~planned", Date: day(2026, 7, 3), Amount: money.New(95_270, "USD")}},
		{"id-before", domain.Transaction{ID: "transfer-0000-in", AccountID: "loan", TransferAccountID: "dollars", Date: day(2026, 7, 3), Amount: money.New(95_270, "USD")}},
		{"id-after", domain.Transaction{ID: "transfer-zzzz-in", AccountID: "loan", TransferAccountID: "dollars", Date: day(2026, 7, 3), Amount: money.New(95_270, "USD")}},
	} {
		h := home.Remembering()
		after, err := PreviewAdded(loan, existing, []domain.Transaction{tc.tx}, day(2026, 7, 3), &h)
		if err != nil {
			t.Fatalf("%s: PreviewAdded: %v", tc.name, err)
		}
		var julTaxes int64
		for _, r := range after {
			if strings.HasPrefix(r.ID, IncludedPrefix+"loan-2026-07") {
				julTaxes -= r.Amount.Amount
			}
		}
		if julTaxes != 10_000 {
			t.Errorf("%s: booked July taxes = %d, want 10000", tc.name, julTaxes)
		}
	}
	// Begin must agree: payoff is $852.70 owed + $100.00 taxes = $952.70 total.
	h := home.Remembering()
	open, ok, err := h.Begin(loan, money.New(180_000, "USD"))
	if err != nil || !ok {
		t.Fatalf("Begin: ok=%v err=%v", ok, err)
	}
	if len(open.Lines) != 1 || open.Lines[0].Amount != 95_270 || open.Lines[0].Includes != 10_000 {
		t.Fatalf("Begin Lines = %+v, want 1 line of Amount=95270 Includes=10000", open.Lines)
	}
}

// TestUndoDoesNotTriggerLostIncludedForLocalUnenteredDue pins that when an earlier due date was
// completed locally without a taxes entry (e.g., paid before PaymentIncludes was raised, or its
// entry was deleted by hand) and a later payment in the same calendar month booked taxes for the
// next due date, undoing that later payment does not trigger LostIncluded for the local earlier
// payment, while a synced-in payment (knownBefore == false) still triggers LostIncluded.
func TestUndoDoesNotTriggerLostIncludedForLocalUnenteredDue(t *testing.T) {
	apr := 0.0
	inc := money.New(20_000, "USD")
	loan := domain.Account{
		ID: "loan", Name: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-2_000_000, "USD"), InterestRateAPR: &apr,
		MinPayment: money.New(150_000, "USD"), PaymentIncludes: &inc,
		PastPayments:  []domain.PastPayment{{Until: day(2026, 6, 11), Amount: money.New(150_000, "USD")}},
		DueDayOfMonth: 20,
	}
	pJun := payRow("p-jun", "loan", day(2026, 6, 3), 150_000)
	pJul := payRow("p-jul", "loan", day(2026, 6, 28), 150_000)
	taxJul := domain.Transaction{ID: IncludedPrefix + "loan-2026-06", AccountID: "loan", Date: day(2026, 6, 28), Amount: money.New(-20_000, "USD")}

	beforeUndo := []domain.Transaction{pJun, pJul, taxJul}
	afterUndo := []domain.Transaction{pJun}
	wasBook := NewBook(loan, beforeUndo, day(2026, 6, 28))
	nowBook := NewBook(loan, afterUndo, day(2026, 6, 28))
	changes := []Change{{Before: &pJul}, {Before: &taxJul}}

	// 1. p-jun was entered locally before p-jul: LostIncluded must be false (exact Undo stays exact).
	lost, err := nowBook.LostIncluded(changes, Scope{Was: wasBook}, func(id string) bool { return id == "p-jun" })
	if err != nil {
		t.Fatalf("LostIncluded(local): %v", err)
	}
	if lost {
		t.Fatalf("LostIncluded(local) = true, want false")
	}

	// 2. p-jun arrived from another device via sync (not in local history): LostIncluded must be true.
	lostSync, err := nowBook.LostIncluded(changes, Scope{Was: wasBook}, func(string) bool { return false })
	if err != nil {
		t.Fatalf("LostIncluded(sync): %v", err)
	}
	if !lostSync {
		t.Fatalf("LostIncluded(sync) = false, want true")
	}
}

// TestPastZeroMinPaymentKeepsAutopostBillOpenInAt pins that when a loan's MinPayment was raised
// from zero (recording PastPayments with Amount: 0 for earlier months), Household.at treats those
// earlier months the same as when !hasBill(account) so an autopost recurring bill in those months
// is not falsely settled or zeroed in Rest by unrelated earlier transfers.
func TestPastZeroMinPaymentKeepsAutopostBillOpenInAt(t *testing.T) {
	apr := 6.0
	loan := domain.Account{
		ID: "loan", Name: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-2_000_000, "USD"), InterestRateAPR: &apr,
		MinPayment:    money.New(140_000, "USD"),
		PastPayments:  []domain.PastPayment{{Until: day(2026, 7, 1), Amount: money.Zero("USD")}},
		DueDayOfMonth: 20,
	}
	bill := domain.Recurring{
		ID: "bill", Label: "Loan payment", Amount: money.New(-150_000, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: day(2026, 3, 20), AccountID: "dollars", PaysAccountID: "loan",
		Autopost: true, CreatedAt: day(2026, 3, 1),
	}
	rows := []domain.Transaction{
		payRow("p1", "loan", day(2026, 3, 30), 133_143),
	}
	home := Household{
		Accounts: []domain.Account{
			{ID: "dollars", Name: "dollars", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
			loan,
		},
		Items:  []domain.Recurring{bill},
		Rows:   func(string) []domain.Transaction { return rows },
		Stated: func(domain.Account) (int64, bool) { return -1_866_857, true },
		Dealt:  func(string, time.Time) (bool, error) { return false, nil },
		Today:  day(2026, 8, 1), Now: day(2026, 8, 1),
	}
	settled, err := home.Settled("recurring:bill", day(2026, 3, 20))
	if err != nil {
		t.Fatalf("Settled: %v", err)
	}
	if settled {
		t.Fatalf("Settled(recurring:bill, 2026-03-20) = true, want false")
	}
	rest, err := home.Rest(bills.Bill{AccountID: "recurring:bill", Amount: money.New(150_000, "USD"), DueDate: day(2026, 3, 20)})
	if err != nil {
		t.Fatalf("Rest: %v", err)
	}
	if rest.Amount != 150_000 {
		t.Fatalf("Rest(recurring:bill, 2026-03-20) = %v, want 150000 USD", rest)
	}
}

// TestMarkPaidMovesTaxesEntryWhenCompletingPaymentShifts pins that when marking an earlier
// late-settled due date as paid frees a late payment to complete the next due date together with
// a later payment, Follow(IncludedPart) with nil transaction changes moves the taxes entry to the
// new completing payment's month and date.
func TestMarkPaidMovesTaxesEntryWhenCompletingPaymentShifts(t *testing.T) {
	apr := 6.0
	inc := money.New(20_000, "USD")
	loan := domain.Account{
		ID: "loan", Name: "loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD",
		OpeningBalance: money.New(-2_000_000, "USD"), InterestRateAPR: &apr,
		MinPayment: money.New(150_000, "USD"), PaymentIncludes: &inc, DueDayOfMonth: 20,
	}
	bill := domain.Recurring{
		ID: "bill", Label: "Loan payment", Amount: money.New(-150_000, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: day(2026, 3, 20), AccountID: "dollars", PaysAccountID: "loan",
		CreatedAt: day(2026, 3, 1),
	}
	rows := []domain.Transaction{
		payRow("p1", "loan", day(2026, 3, 15), 38_936),
		payRow("p2", "loan", day(2026, 3, 20), 75_000),
		payRow("p3", "loan", day(2026, 3, 31), 75_000),
		payRow("p4", "loan", day(2026, 4, 19), 75_000),
		{ID: IncludedPrefix + "loan-2026-03", AccountID: "loan", Date: day(2026, 3, 31), Amount: money.New(-20_000, "USD")},
	}
	makeHome := func(marked bool) *Household {
		h := Household{
			Accounts: []domain.Account{loan},
			Items:    []domain.Recurring{bill},
			Rows:     func(string) []domain.Transaction { return rows },
			Stated:   func(domain.Account) (int64, bool) { return -1_756_064, true },
			Today:    day(2026, 4, 19), Now: day(2026, 4, 19),
			Dealt: func(billID string, due time.Time) (bool, error) {
				return marked && billID == "recurring:bill" && due.Equal(day(2026, 3, 20)), nil
			},
			DealtOn: func(billID string, due time.Time) (time.Time, error) {
				if marked && billID == "recurring:bill" && due.Equal(day(2026, 3, 20)) {
					return day(2026, 3, 20), nil
				}
				return time.Time{}, nil
			},
		}
		return &h
	}
	was := NewBook(loan, rows, day(2026, 4, 19)).AskedBy(makeHome(false))
	now := NewBook(loan, slices.Clone(rows), day(2026, 4, 19)).AskedBy(makeHome(true))
	if _, err := now.Follow(IncludedPart, nil, Scope{Was: was}); err != nil {
		t.Fatalf("Follow(IncludedPart): %v", err)
	}
	var got []string
	for _, r := range now.Rows {
		if strings.HasPrefix(r.ID, IncludedPrefix) {
			got = append(got, fmt.Sprintf("%s@%s=%d", r.ID, r.Date.Format("01-02"), -r.Amount.Amount))
		}
	}
	want := []string{IncludedPrefix + "loan-2026-04@04-19=20000"}
	if !slices.Equal(got, want) {
		t.Fatalf("taxes after MarkPaid = %v, want %v", got, want)
	}
}

// TestDeletedUserInterestInSameCalendarMonthIsNotRebooked pins F1: when two due dates are paid in
// the same calendar month (p2 on Mar 2 for Feb 15, p3 on Mar 20 for Mar 15) and the user deletes
// p3's interest entry (loan-interest-l1-2026-03), the next payment on Apr 15 must charge only one
// month of interest (-$95.99), not re-book the deleted March interest (-$191.98).
func TestDeletedUserInterestInSameCalendarMonthIsNotRebooked(t *testing.T) {
	loan := dueLoan("l1", 10_000_00, 200_00, 12.0, 15)
	loan.BalanceAsOf = day(2026, 1, 15)
	rows, got, _ := runPayments(t, loan, nil, nil,
		payRow("p1", "l1", day(2026, 1, 15), 200_00),
		payRow("p2", "l1", day(2026, 3, 2), 200_00),
		payRow("p3", "l1", day(2026, 3, 20), 200_00),
	)
	expectInterestMap(t, got, map[string]int64{"2026-01": 100_00, "2026-02": 99_00, "2026-03": 97_99})

	marID := InterestPrefix + "l1-2026-03"
	idx := slices.IndexFunc(rows, func(r domain.Transaction) bool { return r.ID == marID })
	if idx < 0 {
		t.Fatalf("missing %s", marID)
	}
	removed := rows[idx]
	rows = slices.Delete(rows, idx, idx+1)
	b := NewBook(loan, rows, day(2026, 4, 20))
	if _, err := b.Follow(InterestPart, []Change{{Before: &removed}}, Scope{}); err != nil {
		t.Fatalf("Follow after delete: %v", err)
	}

	_, got, owed := runPayments(t, loan, nil, b.Rows, payRow("p4", "l1", day(2026, 4, 15), 200_00))
	expectInterestMap(t, got, map[string]int64{"2026-01": 100_00, "2026-02": 99_00, "2026-04": 95_99})
	if owed != 9_494_99 {
		t.Fatalf("owed = %d, want 949499", owed)
	}
}
