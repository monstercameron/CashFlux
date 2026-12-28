// SPDX-License-Identifier: MIT

package repay_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

func parseInt64Fields(t *testing.T, line string, want int) []int64 {
	t.Helper()
	parts := strings.Split(line, "\t")
	if len(parts) != want {
		t.Fatalf("expected %d fields, got %d in %q", want, len(parts), line)
	}
	out := make([]int64, want)
	for i, s := range parts {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatalf("field %d (%q) in %q: %v", i, s, line, err)
		}
		out[i] = v
	}
	return out
}

func testCurrency(id int64) string {
	switch id {
	case 1:
		return "JPY"
	case 2:
		return "KWD"
	default:
		return "USD"
	}
}

func TestTermsMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "loan-pages-terms.tsv")
	var kind0, kind1 int
	for idx, line := range lines {
		switch {
		case strings.HasPrefix(line, "0\t"):
			kind0++
			f := parseInt64Fields(t, line, 19)
			owed, aprBps, payment, extra := f[2], f[3], f[4], f[5]
			workedOut := f[6] == 1
			leftTerm, moreMonths, ahead, dueDay := int(f[7]), int(f[8]), f[9], int(f[10])
			restated := f[11]
			wantMonths, wantInt, wantPaid, wantPrin := int(f[12]), f[13], f[14], f[15]
			wantClears, wantLeftAtTerm, wantYears := f[16] == 1, f[17], int(f[18])

			first := bills.NextDue(dueDay, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
			terms := repay.Terms{
				Standing:   repay.Ends,
				Owed:       owed,
				Payment:    payment,
				WorkedOut:  workedOut,
				APR:        float64(aprBps) / 100,
				HasRate:    true,
				First:      first,
				Day:        dueDay,
				MoreMonths: moreMonths,
				Ahead:      ahead,
				Restated:   restated,
				Left:       leftTerm,
			}
			plan, err := terms.With(extra)
			if err != nil {
				t.Fatalf("line %d: Terms.With: %v", idx+1, err)
			}
			sum, err := terms.Summary(extra)
			if err != nil {
				t.Fatalf("line %d: Terms.Summary: %v", idx+1, err)
			}
			if !plan.Clears {
				terms.Standing = repay.Never
			}

			// 1. Schedule matches the proved model.
			if len(plan.Rows) != wantMonths || plan.Interest != wantInt || plan.Paid != wantPaid || plan.Clears != wantClears {
				t.Fatalf("line %d: With=(months=%d int=%d paid=%d clears=%v), want=(%d %d %d %v)",
					idx+1, len(plan.Rows), plan.Interest, plan.Paid, plan.Clears, wantMonths, wantInt, wantPaid, wantClears)
			}
			// 2. Principal of every row conserves payment, and principal sum matches the proved model (and equals owed when cleared).
			var prinSum, intSum, paidSum int64
			yearsSeen := map[int]bool{}
			for rIdx, r := range plan.Rows {
				if r.PrincipalMinor+r.InterestMinor != r.PaymentMinor {
					t.Fatalf("line %d row %d: principal(%d) + interest(%d) != payment(%d)",
						idx+1, rIdx, r.PrincipalMinor, r.InterestMinor, r.PaymentMinor)
				}
				prinSum += r.PrincipalMinor
				intSum += r.InterestMinor
				paidSum += r.PaymentMinor
				yearsSeen[r.Date.Year()] = true
			}
			if prinSum != wantPrin || intSum != plan.Interest || paidSum != plan.Paid {
				t.Fatalf("line %d: sums=(prin=%d int=%d paid=%d), want=(%d %d %d)",
					idx+1, prinSum, intSum, paidSum, wantPrin, plan.Interest, plan.Paid)
			}
			if plan.Clears && prinSum != owed {
				t.Fatalf("line %d: cleared principal sum %d != owed %d", idx+1, prinSum, owed)
			}
			if len(yearsSeen) != wantYears {
				t.Fatalf("line %d: calendar years=%d, want %d", idx+1, len(yearsSeen), wantYears)
			}
			// 3. Summary equals the schedule.
			if sum.Months != len(plan.Rows) || sum.Interest != plan.Interest || sum.Paid != plan.Paid || sum.Clears != plan.Clears {
				t.Fatalf("line %d: Summary=(%d %d %d %v) != With=(%d %d %d %v)",
					idx+1, sum.Months, sum.Interest, sum.Paid, sum.Clears, len(plan.Rows), plan.Interest, plan.Paid, plan.Clears)
			}
			// 4. What is left at the end of the term equals what the schedule says.
			gotLeft := terms.LeftAtTerm(plan)
			if gotLeft != wantLeftAtTerm {
				t.Fatalf("line %d: LeftAtTerm=%d, want %d", idx+1, gotLeft, wantLeftAtTerm)
			}
			if plan.Clears && sum.AtBalance != gotLeft {
				t.Fatalf("line %d: Summary.AtBalance=%d != LeftAtTerm=%d", idx+1, sum.AtBalance, gotLeft)
			}

		case strings.HasPrefix(line, "1\t"):
			kind1++
			f := parseInt64Fields(t, line, 16)
			cur := testCurrency(f[1])
			owed, aprBps, recordedPay := f[2], f[3], f[4]
			workedOut := f[5] == 1
			leftTerm, dueDay, moreMonths := int(f[6]), int(f[7]), int(f[8])
			missed := float64(f[9]) / 100
			f = f[2:]
			wantPayment, wantMonths, wantInt, wantPaid := f[8], int(f[9]), f[10], f[11]
			wantClears, wantAtBal := f[12] == 1, f[13]

			apr := float64(aprBps) / 100
			var rates []float64 // the same rate for every month needs none
			if missed != apr {
				rates = make([]float64, 1+moreMonths)
				for i := range rates {
					rates[i] = missed
				}
				if moreMonths >= 0 {
					rates[moreMonths] = apr
				}
			}
			first := bills.NextDue(dueDay, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
			acct := domain.Account{
				ID:              "loan-later",
				Class:           domain.ClassLiability,
				Type:            domain.TypeLoan,
				Currency:        cur,
				OpeningBalance:  money.New(-owed, cur),
				LiabilitySign:   domain.LiabilityNegativeOwed,
				InterestRateAPR: &apr,
				DueDayOfMonth:   dueDay,
				OriginationDate: first,
				TermMonths:      leftTerm + 1,
			}
			if !workedOut {
				acct.MinPayment = money.New(recordedPay, cur)
			}
			next := bills.NextDue(dueDay, first.AddDate(0, 0, 1))
			open := repay.Open{Due: next, Day: dueDay, MoreMonths: moreMonths, Rates: rates}
			planTerms, plan, err := repay.OfPlan(acct, -owed, 0, open)
			if err != nil {
				t.Fatalf("line %d: OfPlan: %v", idx+1, err)
			}
			sumTerms, sum, err := repay.OfSummary(acct, -owed, 0, open)
			if err != nil {
				t.Fatalf("line %d: OfSummary: %v", idx+1, err)
			}
			if planTerms.Payment != wantPayment || sumTerms.Payment != wantPayment {
				t.Fatalf("line %d: Payment=(%d, %d), want %d", idx+1, planTerms.Payment, sumTerms.Payment, wantPayment)
			}
			if len(plan.Rows) != wantMonths || plan.Interest != wantInt || plan.Paid != wantPaid || plan.Clears != wantClears {
				t.Fatalf("line %d: OfPlan=(%d %d %d %v), want=(%d %d %d %v)",
					idx+1, len(plan.Rows), plan.Interest, plan.Paid, plan.Clears, wantMonths, wantInt, wantPaid, wantClears)
			}
			if sum.Months != len(plan.Rows) || sum.Interest != plan.Interest || sum.Paid != plan.Paid || sum.Clears != plan.Clears || sum.AtBalance != wantAtBal {
				t.Fatalf("line %d: OfSummary=(%d %d %d %v at=%d), want=(%d %d %d %v at=%d)",
					idx+1, sum.Months, sum.Interest, sum.Paid, sum.Clears, sum.AtBalance,
					len(plan.Rows), plan.Interest, plan.Paid, plan.Clears, wantAtBal)
			}

		default:
			t.Fatalf("line %d: unexpected kind in %q", idx+1, line)
		}
	}
	if kind0 < 100 || kind1 < 20 {
		t.Fatalf("unexpectedly few vectors: kind0=%d kind1=%d", kind0, kind1)
	}
}

func TestPaymentsMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "loan-pages-payments.tsv")
	epoch2025 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	epoch2026 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	verdictOf := func(code int64) repay.Verdict {
		switch code {
		case 0:
			return repay.Paid
		case 1:
			return repay.Missed
		case 2:
			return repay.Waiting
		case 3:
			return repay.Unsure
		default:
			return repay.Unjudged
		}
	}

	var kind0, kind1, withPayment int
	var sawNoDoubleCount bool
	for idx, line := range lines {
		switch {
		case strings.HasPrefix(line, "0\t"):
			kind0++
			f := parseInt64Fields(t, line, 29)
			dueDay, stmtDay, ym := int(f[1]), int(f[2]), int(f[3])
			today := epoch2025.AddDate(0, 0, int(f[4]))
			minPay := f[5]
			known, statedToday, marked := f[6] == 1, f[7], f[8] == 1
			firstOff := f[9]
			p1Off, p1Amt := int(f[10]), f[11]
			p2Off, p2Amt := int(f[12]), f[13]
			u1Off, u1Amt := int(f[14]), f[15]
			wantFrom := epoch2025.AddDate(0, 0, int(f[16]))
			wantTo := epoch2025.AddDate(0, 0, int(f[17]))
			wantOnAmt, wantDaysAfter := f[18], int(f[19])
			wantVerdict := verdictOf(f[20])
			wantPaidCurr, wantDoneCurr, wantPaidOnCurr := f[21], f[22] == 1, f[23]
			wantNextFrom := epoch2025.AddDate(0, 0, int(f[24]))
			wantPaidNext, wantDoneNext, wantPaidOnNext := f[25], f[26] == 1, f[27]
			settledOff := int(f[28])

			acct := domain.Account{
				ID:            "card-1",
				Class:         domain.ClassLiability,
				Type:          domain.TypeCreditCard,
				Currency:      "USD",
				LiabilitySign: domain.LiabilityNegativeOwed,
				DueDayOfMonth: dueDay,
				StatementDay:  stmtDay,
				MinPayment:    money.New(minPay, "USD"),
			}
			if stmtDay == 0 {
				acct.Type = domain.TypeLoan // a loan has no statement to wait for
			}
			var rows []domain.Transaction
			var inflow int64
			if firstOff >= 0 {
				rows = append(rows, domain.Transaction{
					ID: "buy-0", AccountID: "card-1", Date: epoch2025.AddDate(0, 0, int(firstOff)),
					Amount: money.New(-100_00, "USD"), Desc: "Grocery",
				})
			}
			if p1Amt > 0 {
				d1 := epoch2025.AddDate(0, 0, p1Off)
				if !d1.After(today) {
					inflow += p1Amt
				}
				rows = append(rows, domain.Transaction{
					ID: "pay-1", AccountID: "card-1", Date: d1,
					Amount: money.New(p1Amt, "USD"), TransferAccountID: "chk", TransferGroupID: "g1",
				})
			}
			if p2Amt > 0 {
				d2 := epoch2025.AddDate(0, 0, p2Off)
				if !d2.After(today) {
					inflow += p2Amt
				}
				rows = append(rows, domain.Transaction{
					ID: "pay-2", AccountID: "card-1", Date: d2,
					Amount: money.New(p2Amt, "USD"), TransferAccountID: "chk", TransferGroupID: "g2",
				})
			}
			if u1Amt > 0 {
				rows = append(rows, domain.Transaction{
					ID: "cred-1", AccountID: "card-1", Date: epoch2025.AddDate(0, 0, u1Off),
					Amount: money.New(u1Amt, "USD"), Desc: "Mystery credit",
				})
			}

			due := bills.NextDue(dueDay, time.Date(ym/12, time.Month(ym%12+1), 1, 0, 0, 0, 0, time.UTC))
			nextYM := ym + 1
			nextDue := bills.NextDue(dueDay, time.Date(nextYM/12, time.Month(nextYM%12+1), 1, 0, 0, 0, 0, time.UTC))

			settled := func(d time.Time) (bool, error) {
				return marked && d.Equal(due), nil
			}
			p, err := repay.NewPayments(acct, rows, nil, statedToday, known, today, settled)
			if err != nil {
				t.Fatalf("line %d: NewPayments: %v", idx+1, err)
			}
			if settledOff >= 0 {
				withPayment++
				p, err = repay.Household{Accounts: []domain.Account{acct}, Today: today,
					Rows:   func(string) []domain.Transaction { return rows },
					Stated: func(domain.Account) (int64, bool) { return statedToday, known },
					Dealt:  func(_ string, d time.Time) (bool, error) { return settled(d) },
					DealtOn: func(string, time.Time) (time.Time, error) {
						return epoch2025.AddDate(0, 0, settledOff), nil
					}}.Payments(acct)
				if err != nil {
					t.Fatalf("line %d: Household.Payments: %v", idx+1, err)
				}
			}
			got, err := p.On(due)
			if err != nil {
				t.Fatalf("line %d: On(due): %v", idx+1, err)
			}
			gotNext, err := p.On(nextDue)
			if err != nil {
				t.Fatalf("line %d: On(nextDue): %v", idx+1, err)
			}
			paidCurr, err := p.PaidFor(due)
			if err != nil {
				t.Fatalf("line %d: PaidFor(due): %v", idx+1, err)
			}
			paidNext, err := p.PaidFor(nextDue)
			if err != nil {
				t.Fatalf("line %d: PaidFor(nextDue): %v", idx+1, err)
			}
			if paidCurr.Currency != acct.Currency || paidNext.Currency != acct.Currency {
				t.Fatalf("line %d: PaidFor is in %s and %s, want %s", idx+1, paidCurr.Currency, paidNext.Currency, acct.Currency)
			}
			done, err := p.Done(due)
			if err != nil {
				t.Fatalf("line %d: Done(due): %v", idx+1, err)
			}
			doneNext, err := p.Done(nextDue)
			if err != nil {
				t.Fatalf("line %d: Done(nextDue): %v", idx+1, err)
			}
			paidOn, err := p.PaidOn(due)
			if err != nil {
				t.Fatalf("line %d: PaidOn(due): %v", idx+1, err)
			}
			paidOnNext, err := p.PaidOn(nextDue)
			if err != nil {
				t.Fatalf("line %d: PaidOn(nextDue): %v", idx+1, err)
			}

			// 1. Payments.On window, amount, days after, and verdict match the proved model.
			if !got.From.Equal(wantFrom) || !got.To.Equal(wantTo) {
				t.Fatalf("line %d: On window=[%s, %s], want [%s, %s]",
					idx+1, got.From.Format("2006-01-02"), got.To.Format("2006-01-02"),
					wantFrom.Format("2006-01-02"), wantTo.Format("2006-01-02"))
			}
			if got.Amount != wantOnAmt || got.DaysAfter() != wantDaysAfter || got.Verdict != wantVerdict {
				t.Fatalf("line %d: On=(amt=%d after=%d verdict=%s), want=(%d %d %s)",
					idx+1, got.Amount, got.DaysAfter(), got.Verdict, wantOnAmt, wantDaysAfter, wantVerdict)
			}
			// 2. Consecutive On windows never overlap.
			if !gotNext.From.Equal(wantNextFrom) || !got.To.Before(gotNext.From) {
				t.Fatalf("line %d: On windows overlap or mismatch: curr.To=%s next.From=%s (want %s)",
					idx+1, got.To.Format("2006-01-02"), gotNext.From.Format("2006-01-02"), wantNextFrom.Format("2006-01-02"))
			}
			// 3. Once-per-cent oldest-first PaidFor & Done match the proved model and conserve inflow.
			if paidCurr.Amount != wantPaidCurr || paidNext.Amount != wantPaidNext {
				t.Fatalf("line %d: PaidFor=(curr=%d next=%d), want=(%d %d)", idx+1, paidCurr.Amount, paidNext.Amount, wantPaidCurr, wantPaidNext)
			}
			if paidCurr.Amount+paidNext.Amount > inflow {
				t.Fatalf("line %d: PaidFor conservation violated: %d + %d > inflow %d", idx+1, paidCurr.Amount, paidNext.Amount, inflow)
			}
			if done != wantDoneCurr || doneNext != wantDoneNext {
				t.Fatalf("line %d: Done=(curr=%v next=%v), want=(%v %v)", idx+1, done, doneNext, wantDoneCurr, wantDoneNext)
			}
			if !marked && p1Amt > 0 && p2Amt == 0 && statedToday < 0 && done && !doneNext && got.Verdict == repay.Missed {
				sawNoDoubleCount = true
			}
			// 4. PaidOn for both due and nextDue matches the proved model and lies inside [From, To].
			checkPaidOn := func(label string, gotDay time.Time, wantOff int64, win repay.Due) {
				if wantOff < 0 {
					if !gotDay.IsZero() {
						t.Fatalf("line %d: PaidOn(%s)=%s, want zero", idx+1, label, gotDay.Format("2006-01-02"))
					}
				} else {
					wantDay := epoch2025.AddDate(0, 0, int(wantOff))
					if !gotDay.Equal(wantDay) {
						t.Fatalf("line %d: PaidOn(%s)=%s, want %s", idx+1, label, gotDay.Format("2006-01-02"), wantDay.Format("2006-01-02"))
					}
					if gotDay.Before(win.From) || gotDay.After(win.To) {
						t.Fatalf("line %d: PaidOn(%s)=%s outside On window [%s, %s]", idx+1, label, gotDay, win.From, win.To)
					}
				}
			}
			checkPaidOn("curr", paidOn, wantPaidOnCurr, got)
			checkPaidOn("next", paidOnNext, wantPaidOnNext, gotNext)

		case strings.HasPrefix(line, "1\t"):
			kind1++
			f := parseInt64Fields(t, line, 8)
			b1Day, b1Amt, b2Day, b2Amt := int(f[1]), f[2], int(f[3]), f[4]
			cDay, cAmt, wantRefund := int(f[5]), f[6], f[7] == 1

			acct := domain.Account{
				ID:            "card-ref",
				Class:         domain.ClassLiability,
				Type:          domain.TypeCreditCard,
				Currency:      "USD",
				LiabilitySign: domain.LiabilityNegativeOwed,
				DueDayOfMonth: 25,
			}
			// Place an opening purchase well before the window so records cover the bill.
			rows := []domain.Transaction{{
				ID: "open", AccountID: "card-ref", Date: time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC),
				Amount: money.New(-500_00, "USD"), Desc: "Other Store",
			}}
			if b1Amt > 0 {
				rows = append(rows, domain.Transaction{
					ID: "b1", AccountID: "card-ref", Date: epoch2026.AddDate(0, 0, b1Day),
					Amount: money.New(-b1Amt, "USD"), Desc: "Target #123",
				})
			}
			if b2Amt > 0 {
				rows = append(rows, domain.Transaction{
					ID: "b2", AccountID: "card-ref", Date: epoch2026.AddDate(0, 0, b2Day),
					Amount: money.New(-b2Amt, "USD"), Desc: "Target #456",
				})
			}
			rows = append(rows, domain.Transaction{
				ID: "cred", AccountID: "card-ref", Date: epoch2026.AddDate(0, 0, cDay),
				Amount: money.New(cAmt, "USD"), Desc: "TARGET",
			})
			today := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)
			due := time.Date(2026, 1, 25, 0, 0, 0, 0, time.UTC)
			p, err := repay.NewPayments(acct, rows, nil, -500_00, true, today, nil)
			if err != nil {
				t.Fatalf("line %d: NewPayments: %v", idx+1, err)
			}
			got, err := p.On(due)
			if err != nil {
				t.Fatalf("line %d: On: %v", idx+1, err)
			}
			isRef := len(got.Unsure) == 0
			if isRef != wantRefund {
				t.Fatalf("line %d: isRefund=%v (unsure=%d), want %v", idx+1, isRef, len(got.Unsure), wantRefund)
			}

		case strings.HasPrefix(line, "2\t"): // TestOpenBillsMatchTheProvedModel
		default:
			t.Fatalf("line %d: unexpected kind in %q", idx+1, line)
		}
	}
	if kind0 < 100 || kind1 < 5 || withPayment < 50 {
		t.Fatalf("unexpectedly few vectors: kind0=%d kind1=%d", kind0, kind1)
	}
	if !sawNoDoubleCount {
		t.Fatal("expected at least one vector confirming a single late payment pays only one due date")
	}
}
