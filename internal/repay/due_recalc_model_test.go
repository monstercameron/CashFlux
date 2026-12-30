// SPDX-License-Identifier: MIT

package repay

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestDueDateRecalcMatchesTheProvedModel compares Go's due-date loan interest booking (loans WITH
// DueDayOfMonth > 0) against generated vectors from CashFlux.Loans.recalcByDue
// (formal/lean/vectors/loan-due-recalc.tsv), covering early and late payments across month
// boundaries, missed due dates, dated rate changes, and person-corrected entries.
func TestDueDateRecalcMatchesTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "loan-due-recalc.tsv")
	if len(lines) < 250 {
		t.Fatalf("too few vectors in loan-due-recalc.tsv: %d", len(lines))
	}
	parse := func(line string) []int64 {
		parts := strings.Split(line, "\t")
		if len(parts) != 23 {
			t.Fatalf("expected 23 fields, got %d in %q", len(parts), line)
		}
		out := make([]int64, 23)
		for i, s := range parts {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatalf("field %d (%q): %v", i, s, err)
			}
			out[i] = n
		}
		return out
	}
	monthStart := func(m int) time.Time { return time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC) }
	dueOn := func(dueDay, m int) time.Time { return bills.NextDue(dueDay, monthStart(m)) }

	for idx, line := range lines {
		v := parse(line)
		dueDay := int(v[0])
		opening := v[1]
		m1, s1, p1, r1, c1 := int(v[2]), int(v[3]), v[4], v[5], v[6]
		m2, s2, p2, r2, c2 := int(v[7]), int(v[8]), v[9], v[10], v[11]
		m3, s3, p3, r3, c3 := int(v[12]), int(v[13]), v[14], v[15], v[16]
		from2, from3 := int(v[17]), int(v[18])
		wantI1, wantI2, wantI3, wantBal := v[19], v[20], v[21], v[22]

		d1, d2, d3 := dueOn(dueDay, m1), dueOn(dueDay, m2), dueOn(dueDay, m3)
		pay1Day := d1.AddDate(0, 0, s1)
		pay2Day := d2.AddDate(0, 0, s2)
		pay3Day := d3.AddDate(0, 0, s3)

		apr1 := float64(r1) / 100
		minPay := min(p1, p2, p3)
		loan := dueLoan("vec", opening, minPay, apr1, dueDay)
		// Confirm balance strictly before both the first due date and the first payment so m1 is the first due date that costs interest.
		loan.BalanceAsOf = minTime(d1, pay1Day).AddDate(0, 0, -1)
		if from2 > 0 && r2 != r1 {
			loan = loan.WithRateChange(float64(r2)/100, monthStart(from2))
		}
		if from3 > 0 && r3 != r2 {
			loan = loan.WithRateChange(float64(r3)/100, monthStart(from3))
		}

		// Apply payments chronologically, honoring any person-corrected interest entry just as the UI does.
		var rows []domain.Transaction
		now := day(2028, 12, 31)
		steps := []struct {
			id   string
			due  time.Time
			on   time.Time
			paid int64
			corr int64
		}{
			{"p1", d1, pay1Day, p1, c1},
			{"p2", d2, pay2Day, p2, c2},
			{"p3", d3, pay3Day, p3, c3},
		}
		for _, st := range steps {
			var err error
			rows, err = PreviewAdded(loan, rows, []domain.Transaction{payRow(st.id, "vec", st.on, st.paid)}, now, nil)
			if err != nil {
				t.Fatalf("line %d step %s: %v", idx+1, st.id, err)
			}
			if st.corr >= 0 {
				intID := ShareID(InterestPrefix, "vec", st.due)
				if at := slices.IndexFunc(rows, func(r domain.Transaction) bool { return r.ID == intID }); at >= 0 {
					rows[at].Amount = money.New(-st.corr, "USD")
					rows[at].ShareSource = domain.ShareByPerson
				} else {
					rows = append(rows, domain.Transaction{
						ID: intID, AccountID: "vec", Date: st.on,
						Amount: money.New(-st.corr, "USD"), ShareSource: domain.ShareByPerson,
					})
				}
			}
		}

		gotMap := map[string]int64{}
		prefix := InterestPrefix + "vec-"
		for _, r := range rows {
			if k, ok := strings.CutPrefix(r.ID, prefix); ok {
				gotMap[k] = -r.Amount.Amount
			}
		}
		gotI1, gotI2, gotI3 := gotMap[MonthOf(d1)], gotMap[MonthOf(d2)], gotMap[MonthOf(d3)]
		bal, err := ledger.BalanceThrough(loan, rows, now)
		if err != nil {
			t.Fatalf("line %d balance: %v", idx+1, err)
		}
		gotBal := max(int64(0), -bal.Amount)
		if gotI1 != wantI1 || gotI2 != wantI2 || gotI3 != wantI3 || gotBal != wantBal {
			t.Fatalf("line %d (due=%d open=%d m=[%d,%d,%d] s=[%d,%d,%d] r=[%d,%d,%d] from=[%d,%d] c=[%d,%d,%d]): got=(%d,%d,%d bal=%d), want=(%d,%d,%d bal=%d) map=%v",
				idx+1, dueDay, opening, m1, m2, m3, s1, s2, s3, r1, r2, r3, from2, from3, c1, c2, c3,
				gotI1, gotI2, gotI3, gotBal, wantI1, wantI2, wantI3, wantBal, gotMap)
		}
	}
}

// TestIndependentDueDateOracle500Loans checks 500 random due-date loans against a short independent
// calculation derived directly from the rule ("every due date costs one month of interest at that
// due date's rate, carried by the first payment that is for it"), not from interest_due.go.
func TestIndependentDueDateOracle500Loans(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261229, 600500))
	dueDays := []int{1, 2, 5, 10, 15, 20, 28, 29, 30, 31}

	for trial := range 500 {
		dueDay := dueDays[rng.IntN(len(dueDays))]
		owed := int64(5_000_00 + rng.IntN(95_000_00))
		apr := float64(200+rng.IntN(1600)) / 100.0
		mInt, _ := Interest(owed, apr, 1)
		minPay := max(mInt+100_00, owed/20)
		loan := dueLoan(fmt.Sprintf("ind%d", trial), owed, minPay, apr, dueDay)
		startDate := day(2026, 1, 1)
		loan.BalanceAsOf = startDate
		if rng.IntN(3) == 0 {
			newApr := float64(200+rng.IntN(1600)) / 100.0
			loan = loan.WithRateChange(newApr, day(2026, time.Month(2+rng.IntN(8)), 1+rng.IntN(25)))
		}

		// First open due date on or after startDate (asks.go: !due.Before(confirmed)).
		firstDue := bills.NextDue(dueDay, startDate)
		firstMissedFloor := bills.NextDue(dueDay, startDate.AddDate(0, 0, 1))
		numDues := 3 + rng.IntN(8)
		curDue := firstMissedFloor

		type op struct {
			id  string
			on  time.Time
			amt int64
			win time.Time
		}
		var pays []op
		var txns []domain.Transaction
		seq := 0
		for m := range numDues {
			winStart := previous(dueDay, curDue).AddDate(0, 0, GraceDays+1)
			if !winStart.After(startDate) {
				winStart = startDate.AddDate(0, 0, 1)
			}
			winEnd := curDue.AddDate(0, 0, GraceDays)
			span := max(1, int(winEnd.Sub(winStart).Hours()/24))
			mode := rng.IntN(6)
			if m == numDues-1 && mode == 5 {
				mode = 0
			}
			switch mode {
			case 0: // on time
				seq++
				pays = append(pays, op{fmt.Sprintf("p%d", seq), curDue, minPay, curDue})
			case 1: // early
				d := winStart.AddDate(0, 0, rng.IntN(max(1, int(curDue.Sub(winStart).Hours()/24))))
				seq++
				pays = append(pays, op{fmt.Sprintf("p%d", seq), d, minPay, curDue})
			case 2: // late within grace
				d := curDue.AddDate(0, 0, 1+rng.IntN(GraceDays))
				seq++
				pays = append(pays, op{fmt.Sprintf("p%d", seq), d, minPay, curDue})
			case 3: // two halves
				d1 := winStart.AddDate(0, 0, rng.IntN(max(1, span/2)))
				d2 := minTime(winEnd, d1.AddDate(0, 0, 1+rng.IntN(max(1, span/2))))
				h1 := minPay / 2
				seq++
				pays = append(pays, op{fmt.Sprintf("p%d", seq), d1, h1, curDue})
				seq++
				pays = append(pays, op{fmt.Sprintf("p%d", seq), d2, minPay - h1, curDue})
			case 4: // regular + small extra in same window
				d1 := winStart.AddDate(0, 0, rng.IntN(max(1, span/2)))
				d2 := minTime(winEnd, d1.AddDate(0, 0, 1))
				seq++
				pays = append(pays, op{fmt.Sprintf("p%d", seq), d1, minPay, curDue})
				seq++
				pays = append(pays, op{fmt.Sprintf("p%d", seq), d2, 50_00 + int64(rng.IntN(100_00)), curDue})
			case 5: // missed
			}
			curDue = bills.NextDue(dueDay, curDue.AddDate(0, 0, 1))
		}
		if len(pays) == 0 {
			continue
		}
		for _, p := range pays {
			txns = append(txns, payRow(p.id, loan.ID, p.on, p.amt))
		}

		// Independent calculation purely from the rule sentence:
		bal := owed
		chargedDue := map[time.Time]bool{}
		duePaid := map[time.Time]int64{}
		var oracleInt int64
		for _, p := range pays {
			prevD := previous(dueDay, p.win)
			var targets []time.Time
			rem := p.amt
			if !prevD.Before(firstDue) && p.on.Before(p.win) && duePaid[prevD] < minPay {
				take := min(rem, minPay-duePaid[prevD])
				duePaid[prevD] += take
				rem -= take
				targets = append(targets, prevD)
			}
			if rem > 0 {
				if duePaid[p.win] >= minPay {
					nextD := bills.NextDue(dueDay, p.win.AddDate(0, 0, 1))
					duePaid[nextD] += rem
				} else {
					duePaid[p.win] += rem
				}
				targets = append(targets, p.win)
			}
			highest := targets[len(targets)-1]
			if !chargedDue[highest] {
				var rates []float64
				for d := firstMissedFloor; d.Before(highest); d = bills.NextDue(dueDay, d.AddDate(0, 0, 1)) {
					if !chargedDue[d] && !d.After(p.on) {
						rates = append(rates, loan.RateAPROnOrZero(d))
						chargedDue[d] = true
					}
				}
				rates = append(rates, loan.RateAPROnOrZero(highest))
				chargedDue[highest] = true
				if bal > 0 {
					c, _ := InterestAt(bal, rates)
					oracleInt += c
					bal += c
				}
			}
			bal -= p.amt
		}

		rows, _, gotOwed := runPayments(t, loan, nil, nil, txns...)
		var gotInt int64
		prefix := InterestPrefix + loan.ID + "-"
		for _, r := range rows {
			if strings.HasPrefix(r.ID, prefix) {
				gotInt -= r.Amount.Amount
			}
		}
		if gotInt != oracleInt || gotOwed != bal {
			t.Fatalf("trial %d (due=%d apr=%.2f): got=(int=%d owed=%d) != oracle=(int=%d owed=%d)",
				trial, dueDay, apr, gotInt, gotOwed, oracleInt, bal)
		}
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// TestDueDateConfirmedPartialMatchesProvedModel compares Go's pre-confirmation partial-payment
// promotion (7a9d33b9d) against generated vectors from CashFlux.Loans.recalcByDueConfirmed
// (formal/lean/vectors/loan-due-confirm.tsv).
func TestDueDateConfirmedPartialMatchesProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "loan-due-confirm.tsv")
	if len(lines) < 200 {
		t.Fatalf("too few vectors in loan-due-confirm.tsv: %d", len(lines))
	}
	monthStart := func(m int) time.Time { return time.Date(2026, time.Month(m), 1, 0, 0, 0, 0, time.UTC) }
	dueOn := func(dueDay, m int) time.Time { return bills.NextDue(dueDay, monthStart(m)) }

	for idx, line := range lines {
		parts := strings.Split(line, "\t")
		if len(parts) != 13 {
			t.Fatalf("line %d: expected 13 fields, got %d", idx+1, len(parts))
		}
		v := make([]int64, 13)
		for i, s := range parts {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d (%q): %v", idx+1, i, s, err)
			}
			v[i] = n
		}
		dueDay := int(v[0])
		confOwed := v[1]
		m1, m2 := int(v[2]), int(v[3])
		r1, from2, r2 := v[4], int(v[5]), v[6]
		pay1, pay2, pay3 := v[7], v[8], v[9]
		wantI1, wantI2, wantBal := v[10], v[11], v[12]

		d1, d2 := dueOn(dueDay, m1), dueOn(dueDay, m2)
		// Place p1 strictly before confDay and both strictly inside d1's payment window (after
		// previous due + GraceDays), while confDay stays strictly before d1 so firstDueAfter(confDay) = d1.
		p1Day := d1.AddDate(0, 0, -4)
		confDay := d1.AddDate(0, 0, -2)
		p2Day := d1
		p3Day := d2

		minPay := pay1 + pay2
		// OpeningBalance is the balance before p1; after p1 (< confDay) the confirmed balance at confDay is confOwed.
		loan := dueLoan("cvec", confOwed+pay1, minPay, float64(r1)/100, dueDay)
		loan.BalanceAsOf = confDay
		if from2 > 0 && r2 != r1 {
			loan = loan.WithRateChange(float64(r2)/100, monthStart(from2))
		}

		now := day(2028, 12, 31)
		rows, err := PreviewAdded(loan, nil, []domain.Transaction{
			payRow("p1", "cvec", p1Day, pay1),
			payRow("p2", "cvec", p2Day, pay2),
			payRow("p3", "cvec", p3Day, pay3),
		}, now, nil)
		if err != nil {
			t.Fatalf("line %d: %v", idx+1, err)
		}
		gotMap := map[string]int64{}
		prefix := InterestPrefix + "cvec-"
		for _, r := range rows {
			if k, ok := strings.CutPrefix(r.ID, prefix); ok {
				gotMap[k] = -r.Amount.Amount
			}
		}
		gotI1, gotI2 := gotMap[MonthOf(d1)], gotMap[MonthOf(d2)]
		bal, err := ledger.BalanceThrough(loan, rows, now)
		if err != nil {
			t.Fatalf("line %d balance: %v", idx+1, err)
		}
		gotBal := max(int64(0), -bal.Amount)
		if gotI1 != wantI1 || gotI2 != wantI2 || gotBal != wantBal {
			t.Fatalf("line %d (due=%d confOwed=%d m=[%d,%d] r=[%d,%d] from2=%d pay=[%d,%d,%d]): got=(%d,%d bal=%d), want=(%d,%d bal=%d) map=%v",
				idx+1, dueDay, confOwed, m1, m2, r1, r2, from2, pay1, pay2, pay3,
				gotI1, gotI2, gotBal, wantI1, wantI2, wantBal, gotMap)
		}
	}
}
