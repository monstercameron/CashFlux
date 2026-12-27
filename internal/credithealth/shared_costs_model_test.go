// SPDX-License-Identifier: MIT

package credithealth

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func TestCheckedTargetAndMonthsBetweenMatchTheProvedModel(t *testing.T) {
	targets, months := 0, 0
	for idx, line := range leanvectors.Lines(t, "shared-costs-tax.tsv") {
		f := strings.Split(line, "\t")
		lineNo := idx + 1
		switch f[0] {
		case "ctarget":
			targets++
			owed, _ := strconv.ParseInt(f[1], 10, 64)
			limit, _ := strconv.ParseInt(f[2], 10, 64)
			pct, _ := strconv.ParseInt(f[3], 10, 64)
			want, _ := strconv.ParseInt(f[4], 10, 64)
			got, err := checkedTarget(owed, limit, pct)
			if err != nil || got != want {
				t.Fatalf("line %d: checkedTarget(%d, %d, %d) = (%d, %v), want %d",
					lineNo, owed, limit, pct, got, err, want)
			}
		case "months":
			months++
			y1, _ := strconv.Atoi(f[1])
			m1, _ := strconv.Atoi(f[2])
			d1, _ := strconv.Atoi(f[3])
			y2, _ := strconv.Atoi(f[4])
			m2, _ := strconv.Atoi(f[5])
			d2, _ := strconv.Atoi(f[6])
			want, _ := strconv.Atoi(f[7])
			from := time.Date(y1, time.Month(m1), d1, 0, 0, 0, 0, time.UTC)
			to := time.Date(y2, time.Month(m2), d2, 0, 0, 0, 0, time.UTC)
			if got := monthsBetween(from, to); got != want {
				t.Fatalf("line %d: monthsBetween(%s, %s) = %d, want %d",
					lineNo, from.Format(time.DateOnly), to.Format(time.DateOnly), got, want)
			}
		}
	}
	if targets < 30 || months < 8 {
		t.Fatalf("too few credithealth vectors checked: targets=%d months=%d", targets, months)
	}
}
