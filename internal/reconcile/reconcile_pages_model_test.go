// SPDX-License-Identifier: MIT

package reconcile_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

func parseRecInts(t *testing.T, line string, want int) []int64 {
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

func TestReconcileHoldsAndHistoryMatchTheProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "loan-pages-booking.tsv")
	epoch2026 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	var kind2, kind3 int
	for idx, line := range lines {
		switch {
		case strings.HasPrefix(line, "2\t"):
			kind2++
			f := parseRecInts(t, line, 26)
			posOwed := f[1] == 1
			opening := f[2]
			through := epoch2026.AddDate(0, 0, int(f[3]))
			matchAt := epoch2026.AddDate(0, 0, int(f[4]))
			stmtBal, diffMinor := f[5], f[6]
			wantHolds := f[25] == 1

			sign := domain.LiabilityNegativeOwed
			if posOwed {
				sign = domain.LiabilityPositiveOwed
			}
			acct := domain.Account{
				ID:             "acct-1",
				Class:          domain.ClassLiability,
				Type:           domain.TypeLoan,
				Currency:       "USD",
				OpeningBalance: money.New(opening, "USD"),
				LiabilitySign:  sign,
			}
			match := domain.Reconciliation{
				At:               matchAt,
				StatementDate:    through,
				StatementBalance: money.New(stmtBal, "USD"),
				DifferenceMinor:  diffMinor,
			}
			var rows []domain.Transaction
			for slot := range 3 {
				base := 7 + slot*6
				acctID := fmt.Sprintf("acct-%d", f[base])
				day := epoch2026.AddDate(0, 0, int(f[base+1]))
				amt := f[base+2]
				cleared := f[base+3] == 1
				clearedAt := epoch2026.AddDate(0, 0, int(f[base+4]))
				isChk := f[base+5] == 1
				row := domain.Transaction{
					ID:        fmt.Sprintf("r-%d", slot),
					AccountID: acctID,
					Date:      day,
					Amount:    money.New(amt, "USD"),
					Cleared:   cleared,
					ClearedAt: clearedAt,
				}
				if isChk {
					row.BalanceCheckpointAt = day
				}
				rows = append(rows, row)
			}
			if got := reconcile.Holds(acct, rows, match); got != wantHolds {
				t.Fatalf("line %d: Holds=%v, want %v", idx+1, got, wantHolds)
			}

		case strings.HasPrefix(line, "3\t"):
			kind3++
			f := parseRecInts(t, line, 9)
			initCount, stepDays, evOff := int(f[1]), int(f[2]), int(f[3])
			wantLen := int(f[4])
			wantFirstOff, wantLastOff := int(f[5]), int(f[6])
			wantUndoOk, wantUndoPopped := f[7] == 1, int(f[8])

			hist := make([]domain.Reconciliation, initCount)
			for i := range initCount {
				d := epoch2026.AddDate(0, 0, 10+i*stepDays)
				hist[i] = domain.Reconciliation{At: d, StatementDate: d}
			}
			orig := slices.Clone(hist)
			evDay := epoch2026.AddDate(0, 0, evOff)
			ev := domain.Reconciliation{At: evDay, StatementDate: evDay}

			recd := reconcile.Record(hist, ev)
			if !slices.Equal(hist, orig) {
				t.Fatalf("line %d: Record mutated input slice", idx+1)
			}
			if len(recd) != wantLen || len(recd) > reconcile.MaxHistory {
				t.Fatalf("line %d: Record len=%d, want %d (cap %d)", idx+1, len(recd), wantLen, reconcile.MaxHistory)
			}
			for i := 1; i < len(recd); i++ {
				if recd[i].Through().Before(recd[i-1].Through()) {
					t.Fatalf("line %d: Record not sorted at index %d", idx+1, i)
				}
			}
			if len(recd) > 0 {
				wantFirst := epoch2026.AddDate(0, 0, wantFirstOff)
				wantLast := epoch2026.AddDate(0, 0, wantLastOff)
				if !recd[0].Through().Equal(wantFirst) || !recd[len(recd)-1].Through().Equal(wantLast) {
					t.Fatalf("line %d: Record bounds=[%s, %s], want [%s, %s]",
						idx+1, recd[0].Through(), recd[len(recd)-1].Through(), wantFirst, wantLast)
				}
			}
			recdCopy := slices.Clone(recd)
			prev, popped, ok := reconcile.Undo(recd)
			if !slices.Equal(recd, recdCopy) {
				t.Fatalf("line %d: Undo mutated input slice", idx+1)
			}
			if ok != wantUndoOk {
				t.Fatalf("line %d: Undo ok=%v, want %v", idx+1, ok, wantUndoOk)
			}
			if ok {
				wantPop := epoch2026.AddDate(0, 0, wantUndoPopped)
				if !popped.Through().Equal(wantPop) {
					t.Fatalf("line %d: Undo popped=%s, want %s", idx+1, popped.Through(), wantPop)
				}
				if initCount < reconcile.MaxHistory && (initCount == 0 || !evDay.Before(orig[initCount-1].Through())) {
					if !slices.Equal(prev, orig) {
						t.Fatalf("line %d: Undo(Record(hist, newest)) did not restore hist", idx+1)
					}
				}
			}
		}
	}
	if kind2 < 35 || kind3 < 8 {
		t.Fatalf("unexpectedly few reconcile vectors: kind2=%d kind3=%d", kind2, kind3)
	}
	// Empty Undo returns false.
	if prev, _, ok := reconcile.Undo(nil); ok || prev != nil {
		t.Fatalf("Undo(nil) = (%v, %v), want (nil, false)", prev, ok)
	}
}
