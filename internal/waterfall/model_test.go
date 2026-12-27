// SPDX-License-Identifier: MIT

package waterfall

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestWaterfallMatchesTheProvedModel(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "formal", "lean", "vectors", "waterfall.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	acctID := func(n int64) string {
		switch n {
		case 1:
			return "a1"
		case 2:
			return "a2"
		default:
			return ""
		}
	}

	lines := 0
	for scanner := bufio.NewScanner(file); scanner.Scan(); lines++ {
		fields := strings.Split(strings.TrimRight(scanner.Text(), "\r"), "\t")
		if len(fields) != 18 {
			t.Fatalf("waterfall.tsv line %d has %d fields, want 18", lines+1, len(fields))
		}
		var v [18]int64
		for i, f := range fields {
			v[i], err = strconv.ParseInt(f, 10, 64)
			if err != nil {
				t.Fatalf("line %d field %d: %v", lines+1, i+1, err)
			}
		}
		income, f1, f2 := v[0], v[1], v[2]
		goals := []GoalQuota{
			{GoalID: "g1", Name: "G1", QuotaMinor: v[3], AlreadyFundedMinor: v[4], AccountID: acctID(v[5])},
			{GoalID: "g2", Name: "G2", QuotaMinor: v[6], AlreadyFundedMinor: v[7], AccountID: acctID(v[8])},
			{GoalID: "g3", Name: "G3", QuotaMinor: v[9], AlreadyFundedMinor: v[10], AccountID: acctID(v[11])},
		}
		free := AccountFree{"a1": f1, "a2": f2}
		got := Compute(income, goals, free)

		wantFunded, wantRem := v[12], v[13]
		wantL1, wantL2, wantL3, wantCount := v[14], v[15], v[16], int(v[17])

		if got.FundedMinor != wantFunded || got.RemainderMinor != wantRem || len(got.Lines) != wantCount {
			t.Fatalf("line %d: Compute = (funded=%d rem=%d count=%d), want (%d %d %d)",
				lines+1, got.FundedMinor, got.RemainderMinor, len(got.Lines), wantFunded, wantRem, wantCount)
		}
		if got.FundedMinor+got.RemainderMinor != income {
			t.Fatalf("line %d: conservation broken: %d + %d != %d",
				lines+1, got.FundedMinor, got.RemainderMinor, income)
		}
		byGoal := map[string]int64{}
		byAcct := map[string]int64{}
		for _, l := range got.Lines {
			byGoal[l.GoalID] += l.AmountMinor
			byAcct[l.AccountID] += l.AmountMinor
		}
		if byGoal["g1"] != wantL1 || byGoal["g2"] != wantL2 || byGoal["g3"] != wantL3 {
			t.Fatalf("line %d: goal amounts = (%d, %d, %d), want (%d, %d, %d)",
				lines+1, byGoal["g1"], byGoal["g2"], byGoal["g3"], wantL1, wantL2, wantL3)
		}
		if byAcct["a1"] > max(0, f1) || byAcct["a2"] > max(0, f2) {
			t.Fatalf("line %d: account earmark exceeded free balance: a1=%d/%d a2=%d/%d",
				lines+1, byAcct["a1"], f1, byAcct["a2"], f2)
		}
	}
	if lines < 1000 {
		t.Fatalf("waterfall.tsv has only %d lines, want >= 1000", lines)
	}
}
