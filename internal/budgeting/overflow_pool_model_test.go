// SPDX-License-Identifier: MIT

package budgeting_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func overflowVectorCurrency(t *testing.T, code int64) string {
	t.Helper()
	switch code {
	case 0:
		return "USD"
	case 1:
		return "JPY"
	case 2:
		return "KWD"
	default:
		t.Fatalf("unknown currency code %d", code)
		return ""
	}
}

func overflowDay(day int64) time.Time {
	return time.Date(2026, time.January, int(day), 0, 0, 0, 0, time.UTC)
}

// TestOverflowPoolPositionAndCoverMatchProvedModel compares budgeting.EvaluatePoolPosition
// and budgeting.CoverWithPool against formal/lean/CashFlux/BudgetsOverflowPool.lean via
// formal/lean/vectors/budgets-overflow-pool.tsv (kinds 1 and 2).
func TestOverflowPoolPositionAndCoverMatchProvedModel(t *testing.T) {
	lines := leanvectors.Lines(t, "budgets-overflow-pool.tsv")
	checkedTime, checkedCover := 0, 0
	for idx, line := range lines {
		fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
		v := make([]int64, len(fields))
		for j, s := range fields {
			var err error
			if v[j], err = strconv.ParseInt(s, 10, 64); err != nil {
				t.Fatalf("line %d field %d: %v", idx+1, j, err)
			}
		}
		switch v[0] {
		case 0:
			// Kind 0 is verified end-to-end through budgets.API in internal/kernel/budgets.
		case 1:
			checkedTime++
			checkPoolTimeVector(t, idx+1, v)
		case 2:
			checkedCover++
			checkCoverWithPoolVector(t, idx+1, v)
		default:
			t.Fatalf("line %d: unknown kind %d", idx+1, v[0])
		}
	}
	if checkedTime < 40 || checkedCover < 30 {
		t.Fatalf("checked time=%d cover=%d, want >= 40 and >= 30", checkedTime, checkedCover)
	}
}

func checkPoolTimeVector(t *testing.T, row int, v []int64) {
	t.Helper()
	opening := v[1]
	c1Day, c1Amt := v[2], v[3]
	c2Day, c2Amt := v[4], v[5]
	d1Day, d1Amt := v[6], v[7]
	d2Day, d2Amt := v[8], v[9]
	day := v[10]
	wantBal, wantAvail, wantShortfall := v[11], v[12], v[13]
	cur := overflowVectorCurrency(t, v[14])

	var contribs []budgeting.PoolEvent
	var draws []domain.OverflowDraw
	// Encode signed opening balance on day 0 as either a contribution or a draw.
	switch {
	case opening > 0:
		contribs = append(contribs, budgeting.PoolEvent{Day: overflowDay(0), AmountMinor: opening})
	case opening < 0:
		draws = append(draws, domain.OverflowDraw{ID: "open", At: overflowDay(0), AmountMinor: -opening})
	}
	contribs = append(contribs,
		budgeting.PoolEvent{Day: overflowDay(c1Day), AmountMinor: c1Amt},
		budgeting.PoolEvent{Day: overflowDay(c2Day), AmountMinor: c2Amt},
	)
	draws = append(draws,
		domain.OverflowDraw{ID: "d1", At: overflowDay(d1Day), AmountMinor: d1Amt},
		domain.OverflowDraw{ID: "d2", At: overflowDay(d2Day), AmountMinor: d2Amt},
	)
	pos, err := budgeting.EvaluatePoolPosition(cur, contribs, draws, overflowDay(day))
	if err != nil {
		t.Fatalf("row %d: EvaluatePoolPosition err: %v", row, err)
	}
	if pos.Balance != wantBal || pos.Available != wantAvail || pos.Shortfall != wantShortfall {
		t.Fatalf("row %d (cur=%s day=%d): got bal=%d avail=%d shortfall=%d, want %d/%d/%d",
			row, cur, day, pos.Balance, pos.Available, pos.Shortfall, wantBal, wantAvail, wantShortfall)
	}
}

func checkCoverWithPoolVector(t *testing.T, row int, v []int64) {
	t.Helper()
	need, poolAvail := v[1], v[2]
	d0, d1, d2 := v[3], v[4], v[5]
	wantPoolDraw, wantG0, wantG1, wantG2, wantDonorSum, wantShort := v[6], v[7], v[8], v[9], v[10], v[11]

	weight := func(capAmt int64) int {
		if capAmt <= 0 {
			return 1
		}
		return int(capAmt)
	}
	donors := []budgeting.CoverSplitInput{
		{ID: "d0", Cap: d0, Weight: weight(d0)},
		{ID: "d1", Cap: d1, Weight: weight(d1)},
		{ID: "d2", Cap: d2, Weight: weight(d2)},
	}
	gotPool, shares, gotShort, err := budgeting.CoverWithPool(need, poolAvail, donors)
	if err != nil {
		t.Fatalf("row %d: CoverWithPool err: %v", row, err)
	}
	g0, g1, g2 := shares["d0"], shares["d1"], shares["d2"]
	gotDonorSum := g0 + g1 + g2
	if gotPool != wantPoolDraw || g0 != wantG0 || g1 != wantG1 || g2 != wantG2 || gotDonorSum != wantDonorSum || gotShort != wantShort {
		t.Fatalf("row %d: got pool=%d shares=(%d,%d,%d) sum=%d short=%d, want pool=%d shares=(%d,%d,%d) sum=%d short=%d",
			row, gotPool, g0, g1, g2, gotDonorSum, gotShort, wantPoolDraw, wantG0, wantG1, wantG2, wantDonorSum, wantShort)
	}
	if gotPool+gotDonorSum+gotShort != need {
		t.Fatalf("row %d: conservation broken: %d + %d + %d != %d", row, gotPool, gotDonorSum, gotShort, need)
	}
}
