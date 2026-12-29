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
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// TestIndependentDueDateOracle1000Loans checks 1,000 random due-date loans against an independent
// calculation derived directly from the one-sentence rule in docs/port/DECISIONS.md:
// "for a loan with a due day every due date costs one month of interest, carried by the first
// payment that is for it".
//
// Most loans include a confirmed balance in the middle, partial payments before and after that day,
// payments ahead, missed months, due days 29..31, a share id moved to another account, and damaged
// zero-date rows.
func TestIndependentDueDateOracle1000Loans(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261229, 7001000))
	dueDays := []int{29, 30, 31, 29, 30, 31, 1, 5, 10, 15, 20, 28}

	for trial := range 1000 {
		dueDay := dueDays[rng.IntN(len(dueDays))]
		opening := int64(8_000_00 + rng.IntN(92_000_00))
		apr := float64(250+rng.IntN(1400)) / 100.0
		mInt, _ := Interest(opening, apr, 1)
		minPay := max(mInt+150_00, opening/18)
		loanID := fmt.Sprintf("o1k-%d", trial)
		loan := dueLoan(loanID, opening, minPay, apr, dueDay)

		if rng.IntN(3) == 0 {
			newApr := float64(250+rng.IntN(1400)) / 100.0
			loan = loan.WithRateChange(newApr, day(2026, time.Month(3+rng.IntN(6)), 1+rng.IntN(25)))
		}

		// Build due dates across 2026 (covering Feb 28, Apr 30, etc. for due days 29..31).
		firstDue := bills.NextDue(dueDay, day(2026, 1, 1))
		numDues := 4 + rng.IntN(6)
		dues := make([]time.Time, numDues)
		dues[0] = firstDue
		for i := 1; i < numDues; i++ {
			dues[i] = bills.NextDue(dueDay, dues[i-1].AddDate(0, 0, 1))
		}

		// Most trials (~75%) have a confirmed balance in the middle of the payment history.
		var confDay time.Time
		confIdx := -1
		if rng.IntN(4) != 0 {
			confIdx = 1 + rng.IntN(max(1, numDues-2))
			// Place confirmation strictly between dues[confIdx-1] and dues[confIdx], or on dues[confIdx].
			prevD := dues[confIdx-1]
			curD := dues[confIdx]
			gapDays := max(2, dateutil.DaysBetween(prevD, curD))
			if rng.IntN(5) == 0 {
				confDay = curD
			} else {
				// Pick a day strictly after prevD+GraceDays when possible so an early payment for curD can precede confDay.
				low := prevD.AddDate(0, 0, GraceDays+2)
				if !low.Before(curD) {
					low = prevD.AddDate(0, 0, 1)
				}
				span := max(1, dateutil.DaysBetween(low, curD))
				confDay = low.AddDate(0, 0, rng.IntN(span))
				if !confDay.Before(curD) && gapDays > 1 {
					confDay = curD.AddDate(0, 0, -1)
				}
			}
			loan.BalanceAsOf = confDay
		}

		var pays []oraclePay
		seq := 0
		addPay := func(d time.Time, amt int64) {
			seq++
			pays = append(pays, oraclePay{id: fmt.Sprintf("p%02d", seq), day: d, amt: amt})
		}

		for i, d := range dues {
			winStart := previous(dueDay, d).AddDate(0, 0, GraceDays+1)
			winEnd := d.AddDate(0, 0, GraceDays)

			// Special case: around confirmation day, frequently emit a pre-confirmation partial payment
			// for dues[confIdx] completed after confirmation!
			if !confDay.IsZero() && i == confIdx && winStart.Before(confDay) && !confDay.After(winEnd) && rng.IntN(2) == 0 {
				preSpan := max(1, dateutil.DaysBetween(winStart, confDay))
				d1 := winStart.AddDate(0, 0, rng.IntN(preSpan))
				postSpan := max(1, dateutil.DaysBetween(confDay, winEnd)+1)
				d2 := confDay.AddDate(0, 0, rng.IntN(postSpan))
				if d2.After(winEnd) {
					d2 = winEnd
				}
				part1 := minPay/2 + int64(rng.IntN(int(max(1, minPay/4))))
				addPay(d1, part1)
				addPay(d2, minPay-part1)
				continue
			}

			mode := rng.IntN(7)
			if i == numDues-1 && mode == 6 {
				mode = 0
			}
			switch mode {
			case 0: // on time
				addPay(d, minPay)
			case 1: // early in window (often prior calendar month!)
				span := max(1, dateutil.DaysBetween(winStart, d))
				addPay(winStart.AddDate(0, 0, rng.IntN(span)), minPay)
			case 2: // late within grace (often next calendar month!)
				addPay(d.AddDate(0, 0, 1+rng.IntN(GraceDays)), minPay)
			case 3: // split into 2 parts within window
				span := max(2, dateutil.DaysBetween(winStart, winEnd))
				d1 := winStart.AddDate(0, 0, rng.IntN(span/2))
				d2 := d1.AddDate(0, 0, 1+rng.IntN(max(1, dateutil.DaysBetween(d1, winEnd))))
				if d2.After(winEnd) {
					d2 = winEnd
				}
				h1 := minPay / 3
				addPay(d1, h1)
				addPay(d2, minPay-h1)
			case 4: // regular + extra in same window (payment ahead / extra)
				span := max(2, dateutil.DaysBetween(winStart, winEnd))
				d1 := winStart.AddDate(0, 0, rng.IntN(span/2))
				d2 := d1.AddDate(0, 0, 1)
				if d2.After(winEnd) {
					d2 = winEnd
				}
				addPay(d1, minPay)
				addPay(d2, 50_00+int64(rng.IntN(150_00)))
			case 5: // split into 3 parts
				d1 := winStart
				d2 := d
				d3 := d.AddDate(0, 0, min(GraceDays, 2))
				p1 := minPay / 4
				p2 := minPay / 4
				addPay(d1, p1)
				addPay(d2, p2)
				addPay(d3, minPay-p1-p2)
			case 6: // missed month
			}
		}
		if len(pays) == 0 {
			continue
		}
		slices.SortFunc(pays, func(a, b oraclePay) int {
			if c := a.day.Compare(b.day); c != 0 {
				return c
			}
			return strings.Compare(a.id, b.id)
		})

		// Seed rows: optional damaged zero-date row + optional moved share on another account.
		var seedRows []domain.Transaction
		zeroOffset := int64(0)
		if rng.IntN(4) == 0 {
			amt := int64(25_00 + rng.IntN(100_00))
			if rng.IntN(2) == 0 {
				// Zero-date payment on loan (lowers balance via ledger.BalanceThrough, ignored as payment by repay).
				seedRows = append(seedRows, payRow("dmg-zero-pay", loanID, time.Time{}, amt))
				zeroOffset -= amt
			} else {
				// Zero-date non-transfer debit on loan (raises balance).
				seedRows = append(seedRows, domain.Transaction{
					ID: "dmg-zero-chg", AccountID: loanID, Date: time.Time{}, Amount: money.New(-amt, "USD"),
				})
				zeroOffset += amt
			}
		}
		if rng.IntN(4) == 0 {
			// A share id moved to another account (must not collide or overwrite).
			movedDue := dues[rng.IntN(len(dues))]
			seedRows = append(seedRows, domain.Transaction{
				ID: ShareID(InterestPrefix, loanID, movedDue), AccountID: "other-acct",
				Date: movedDue, Amount: money.New(-12_34, "USD"),
			})
		}

		now := day(2027, 12, 31)

		// Run 1: incremental PreviewAdded (one payment at a time, using Book.FollowAll).
		// Note: pre-confirmation payments are seeded without booking (as before confirmation),
		// OR added chronologically: Book.FollowAll suppresses booking when confirmedAfter(payment).
		// Wait: simulate realistic household: payments are saved one by one with loan.BalanceAsOf set.
		incRows := slices.Clone(seedRows)
		var otherRows []domain.Transaction
		for _, r := range seedRows {
			if r.AccountID != loanID {
				otherRows = append(otherRows, r)
			}
		}
		for _, p := range pays {
			var err error
			loanRows, err := PreviewAdded(loan, incRows, []domain.Transaction{payRow(p.id, loanID, p.day, p.amt)}, now, nil)
			if err != nil {
				t.Fatalf("trial %d PreviewAdded(%s): %v", trial, p.id, err)
			}
			incRows = slices.Concat(otherRows, loanRows)
		}

		// Run 2: batch Book.FollowAll on all payments at once (fresh Book from scratch).
		batchRows := slices.Clone(seedRows)
		var changes []Change
		for _, p := range pays {
			row := payRow(p.id, loanID, p.day, p.amt)
			batchRows = append(batchRows, row)
			r := row
			changes = append(changes, Change{After: &r})
		}
		batchBook := NewBook(loan, batchRows, now)
		if err := batchBook.FollowAll(changes, Scope{}, nil); err != nil {
			t.Fatalf("trial %d batch FollowAll: %v", trial, err)
		}

		// Compare incremental vs batch: total interest & final balance must match to the cent!
		incInt, incMap := sumInterest(loanID, incRows)
		batchInt, batchMap := sumInterest(loanID, batchBook.Rows)
		incBal, err := ledger.BalanceThrough(loan, incRows, now)
		if err != nil {
			t.Fatalf("trial %d inc balance: %v", trial, err)
		}
		batchBal, err := ledger.BalanceThrough(loan, batchBook.Rows, now)
		if err != nil {
			t.Fatalf("trial %d batch balance: %v", trial, err)
		}
		if incInt != batchInt || incBal.Amount != batchBal.Amount {
			t.Fatalf("trial %d (due=%d conf=%s) incremental vs batch diverged:\ninc:   int=%d bal=%d map=%v\nbatch: int=%d bal=%d map=%v",
				trial, dueDay, confDay.Format(time.DateOnly), incInt, incBal.Amount, incMap, batchInt, batchBal.Amount, batchMap)
		}

		// Verify moved share on other-acct was NOT collided with in batchBook and incRows.
		for _, sr := range seedRows {
			if sr.AccountID == "other-acct" {
				for _, r := range batchBook.Rows {
					if r.ID == sr.ID && r.AccountID == loanID {
						t.Fatalf("trial %d: batchBook collided with moved share ID %s on other-acct", trial, sr.ID)
					}
				}
				for _, r := range incRows {
					if r.ID == sr.ID && r.AccountID == loanID {
						t.Fatalf("trial %d: PreviewAdded collided with moved share ID %s on other-acct", trial, sr.ID)
					}
				}
			}
		}

		// Run 3: Independent second calculation directly from the sentence.
		// Step 3a: Assign each payment to due date(s) using only due-window rules (independent of interest_due.go).
		// Note: Payments.allocate rules for a standalone loan (no recurring bills):
		// - Window for due d is (previous(d)+GraceDays, d+GraceDays].
		// - Before d (in [winStart, d)), if previous(d) is open (not confirmed since, had < minPay,
		//   and records began before previous(d)'s window or previous(d) >= confDay), payment fills previous(d) first.
		// - Remaining goes to d; if d was already full (>= minPay) and d's window is open, passes to next(d),
		//   whose interest anchor target maps back to d (extra payment inside d's window stays on d).
		// - Anchor for each target due d is its earliest payment; if that earliest payment is < confDay
		//   and d > confDay and a later payment for d is >= confDay, the anchor promotes to the earliest >= confDay.
		// - No interest is booked for any anchor whose payment day < confDay.
		// - For an anchor on day >= confDay targeting due d (with d >= confDay when confDay set):
		//   it carries interest for d plus every uncharged due date u in [floor, d) with u <= payment day,
		//   where floor = first due date strictly after confDay (when confDay set) or earliest anchor's firstDue.
		//   Interest is computed on owed at the start of payment day (plus any earlier anchors on the same day).
		oracleInt, oracleOwed := independentDueOracle(loan, opening+zeroOffset, confDay, pays)
		gotOwed := -incBal.Amount
		if incInt != oracleInt || gotOwed != oracleOwed {
			t.Fatalf("trial %d (due=%d apr=%.2f conf=%s minPay=%d open=%d zeroOff=%d) code vs independent oracle:\ngot:    int=%d owed=%d map=%v\noracle: int=%d owed=%d\npays:   %+v",
				trial, dueDay, apr, confDay.Format(time.DateOnly), minPay, opening, zeroOffset,
				incInt, gotOwed, incMap, oracleInt, oracleOwed, pays)
		}
	}
}

func sumInterest(loanID string, rows []domain.Transaction) (int64, map[string]int64) {
	prefix := InterestPrefix + loanID + "-"
	var total int64
	m := map[string]int64{}
	for _, r := range rows {
		if r.AccountID == loanID && strings.HasPrefix(r.ID, prefix) {
			total -= r.Amount.Amount
			m[strings.TrimPrefix(r.ID, prefix)] = -r.Amount.Amount
		}
	}
	return total, m
}

type oraclePay struct {
	id  string
	day time.Time
	amt int64
}

func independentDueOracle(loan domain.Account, startOwed int64, confDay time.Time, pays []oraclePay) (totalInt int64, endOwed int64) {
	dueDay := loan.DueDayOfMonth
	minPay := loan.MinPayment.Amount
	firstPayDay := pays[0].day

	// Step 1: Allocate payments to due dates (standalone loan, no recurring bills).
	// For each payment in order (day asc, amount desc, id asc — matching Payments.allocate):
	order := slices.Clone(pays)
	slices.SortFunc(order, func(a, b oraclePay) int {
		if c := a.day.Compare(b.day); c != 0 {
			return c
		}
		if a.amt != b.amt {
			if a.amt > b.amt {
				return -1
			}
			return 1
		}
		return strings.Compare(a.id, b.id)
	})

	duePaid := map[time.Time]int64{}
	wasOpenMemo := map[time.Time]bool{}
	type targetEntry struct {
		payID string
		day   time.Time
		amt   int64
	}
	byTarget := map[time.Time][]targetEntry{}

	windowOf := func(d time.Time) time.Time {
		// Find the due date whose window [previous(due)+GraceDays+1, due+GraceDays] contains d.
		cand := bills.NextDue(dueDay, d)
		if d.Before(previous(dueDay, cand).AddDate(0, 0, GraceDays+1)) {
			cand = previous(dueDay, cand)
		}
		return cand
	}

	for _, p := range order {
		win := windowOf(p.day)
		prevD := previous(dueDay, win)
		rem := p.amt

		// Late payment for prevD if p.day < win and prevD is open and not confirmed since.
		if p.day.Before(win) {
			confirmedSince := !confDay.IsZero() && prevD.Before(confDay) && confDay.Before(p.day)
			if !confirmedSince {
				open, known := wasOpenMemo[prevD]
				if !known {
					prevWinStart := previous(dueDay, prevD).AddDate(0, 0, GraceDays+1)
					prevKnown := !confDay.IsZero() && !prevD.Before(confDay)
					if duePaid[prevD] >= minPay {
						open = false
					} else if duePaid[prevD] == 0 && !prevKnown && !firstPayDay.Before(prevWinStart) {
						open = false
					} else {
						open = true
					}
					wasOpenMemo[prevD] = open
				}
				if open && duePaid[prevD] < minPay {
					take := min(rem, minPay-duePaid[prevD])
					duePaid[prevD] += take
					rem -= take
					if take > 0 {
						byTarget[prevD] = append(byTarget[prevD], targetEntry{p.id, p.day, p.amt})
					}
				}
			}
		}

		if rem > 0 {
			if duePaid[win] >= minPay {
				// Already full: passes to next(win), whose interest anchor target stays on win.
				nextD := bills.NextDue(dueDay, win.AddDate(0, 0, 1))
				duePaid[nextD] += rem
			} else {
				duePaid[win] += rem
			}
			byTarget[win] = append(byTarget[win], targetEntry{p.id, p.day, p.amt})
		}
	}

	// Step 2: Build anchors from byTarget (earliest payment per target due date; merge if same earliest payment).
	type anchor struct {
		firstDue time.Time
		due      time.Time
		payID    string
		payDay   time.Time
		from     []targetEntry
	}
	var anchors []anchor
	byPay := map[string]int{}
	var sortedDues []time.Time
	for d := range byTarget {
		sortedDues = append(sortedDues, d)
	}
	slices.SortFunc(sortedDues, time.Time.Compare)
	for _, d := range sortedDues {
		entries := byTarget[d]
		// Dedupe and sort by (day, id).
		slices.SortFunc(entries, func(a, b targetEntry) int {
			if c := a.day.Compare(b.day); c != 0 {
				return c
			}
			return strings.Compare(a.payID, b.payID)
		})
		var uniq []targetEntry
		for _, e := range entries {
			if !slices.ContainsFunc(uniq, func(u targetEntry) bool { return u.payID == e.payID }) {
				uniq = append(uniq, e)
			}
		}
		first := uniq[0]
		if idx, ok := byPay[first.payID]; ok {
			anchors[idx].due = d
			for _, u := range uniq {
				if !slices.ContainsFunc(anchors[idx].from, func(e targetEntry) bool { return e.payID == u.payID }) {
					anchors[idx].from = append(anchors[idx].from, u)
				}
			}
			continue
		}
		byPay[first.payID] = len(anchors)
		anchors = append(anchors, anchor{firstDue: d, due: d, payID: first.payID, payDay: first.day, from: uniq})
	}

	// Step 3: Promote pre-confirmation partial anchor to earliest post-confirmation payment for same post-conf due date.
	var firstAfterConf time.Time
	if !confDay.IsZero() {
		firstAfterConf = bills.NextDue(dueDay, confDay.AddDate(0, 0, 1))
	}
	if !confDay.IsZero() {
		for i := range anchors {
			a := &anchors[i]
			if len(a.from) >= 2 && a.payDay.Before(confDay) && !a.due.Before(firstAfterConf) {
				for _, e := range a.from {
					if !e.day.Before(confDay) {
						a.payID = e.payID
						a.payDay = e.day
						break
					}
				}
			}
		}
	}
	slices.SortFunc(anchors, func(a, b anchor) int {
		if c := a.payDay.Compare(b.payDay); c != 0 {
			return c
		}
		if c := a.due.Compare(b.due); c != 0 {
			return c
		}
		return strings.Compare(a.payID, b.payID)
	})

	// Step 4: Walk anchors chronologically, tracking owed balance and charged due dates.
	// Note: owed before an anchor on day D is startOwed - all payments strictly before D + all booked interest strictly before D
	// + same-day earlier anchors' net effect (interest - payments of earlier anchors on day D).
	owed := startOwed
	// Collect payments by day to compute balance before each day.
	bookedInt := map[int]int64{} // anchor idx -> booked interest
	chargedHard := map[time.Time]bool{}
	chargedSoft := map[time.Time]time.Time{}
	var earliestDue time.Time

	for i, a := range anchors {
		hasConf := !confDay.IsZero() && !confDay.After(a.payDay)
		isCharged := func(u time.Time) bool {
			if chargedHard[u] {
				return true
			}
			sd, ok := chargedSoft[u]
			if !ok {
				return false
			}
			return !hasConf || !sd.Before(confDay) || u.Before(firstAfterConf)
		}
		// Compute owed before anchor i:
		owedBefore := startOwed
		for _, p := range pays {
			if p.day.Before(a.payDay) {
				owedBefore -= p.amt
			}
		}
		for j := range i {
			if anchors[j].payDay.Before(a.payDay) {
				owedBefore += bookedInt[j]
			}
		}
		// Same-day earlier anchors:
		countedSame := map[string]bool{}
		for j := range i {
			if !anchors[j].payDay.Equal(a.payDay) {
				continue
			}
			for _, e := range anchors[j].from {
				if e.day.Equal(a.payDay) && !countedSame[e.payID] {
					countedSame[e.payID] = true
					owedBefore -= e.amt
				}
			}
			owedBefore += bookedInt[j]
		}

		// Determine if this anchor's due date is eligible and which missed due dates it carries.
		if isCharged(a.due) || (hasConf && a.due.Before(confDay)) {
			continue
		}
		start := a.firstDue
		if hasConf {
			start = firstAfterConf
		} else if !earliestDue.IsZero() && earliestDue.Before(start) {
			start = earliestDue
		}
		var missed []time.Time
		for u := start; u.Before(a.due); u = bills.NextDue(dueDay, u.AddDate(0, 0, 1)) {
			if !isCharged(u) && !u.After(a.payDay) {
				missed = append(missed, u)
			}
		}
		for _, m := range missed {
			chargedHard[m] = true
		}
		if earliestDue.IsZero() || start.Before(earliestDue) {
			earliestDue = start
		}

		// Pre-confirmation anchors do not book interest (confirmedAfter).
		if !confDay.IsZero() && a.payDay.Before(confDay) {
			chargedSoft[a.due] = a.payDay
			continue
		}
		var rates []float64
		for _, m := range missed {
			rates = append(rates, loan.RateAPROnOrZero(m))
		}
		rates = append(rates, loan.RateAPROnOrZero(a.due))
		if owedBefore > 0 {
			amt, _ := InterestAt(owedBefore, rates)
			if amt > 0 {
				bookedInt[i] = amt
				totalInt += amt
				chargedHard[a.due] = true
			} else {
				chargedSoft[a.due] = a.payDay
			}
		} else {
			chargedSoft[a.due] = a.payDay
		}
	}

	for _, p := range pays {
		owed -= p.amt
	}
	owed += totalInt
	return totalInt, owed
}
