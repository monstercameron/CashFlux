// SPDX-License-Identifier: MIT

package reports

import (
	"strconv"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

func TestReportsCoreMatchesTheProvedModel(t *testing.T) {
	counts := map[string]int{}
	for idx, line := range leanvectors.Lines(t, "reports_core.tsv") {
		lineNo := idx + 1
		fields := strings.Split(line, "\t")
		switch fields[0] {
		case "2":
			checkEstimateRunwayVector(t, lineNo, fields)
		case "3":
			checkMonthlyAvgVector(t, lineNo, fields)
		default:
			t.Fatalf("line %d: unknown vector kind %q", lineNo, fields[0])
		}
		counts[fields[0]]++
	}
	for _, ks := range []string{"2", "3"} {
		if counts[ks] < 70 {
			t.Fatalf("kind %s checked only %d vectors, want >= 70", ks, counts[ks])
		}
	}
}

func rcI64(t *testing.T, s string) int64 {
	t.Helper()
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parse int64 %q: %v", s, err)
	}
	return v
}

func rcInt(t *testing.T, s string) int {
	t.Helper()
	v, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("parse int %q: %v", s, err)
	}
	return v
}

func checkEstimateRunwayVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	bal, burn := rcI64(t, f[1]), rcI64(t, f[2])
	got := EstimateRunway(bal, burn)
	want := Runway{Months: rcI64(t, f[3]), Days: rcInt(t, f[4]), Sustainable: f[5] == "1"}
	if got != want {
		t.Fatalf("line %d: EstimateRunway(%d, %d) = %+v, want %+v", lineNo, bal, burn, got, want)
	}
}

func checkMonthlyAvgVector(t *testing.T, lineNo int, f []string) {
	t.Helper()
	var flows []PeriodFlow
	if f[1] != "" {
		for _, item := range strings.Split(f[1], ";") {
			p := strings.Split(item, ":")
			flows = append(flows, PeriodFlow{Income: rcI64(t, p[0]), Expense: rcI64(t, p[1])})
		}
	}
	gotI, gotE, gotAct, err := MonthlyAveragesChecked(flows)
	if err != nil {
		t.Fatalf("line %d: MonthlyAveragesChecked: %v", lineNo, err)
	}
	wantI, wantE, wantAct := rcI64(t, f[2]), rcI64(t, f[3]), rcInt(t, f[4])
	if gotI != wantI || gotE != wantE || gotAct != wantAct {
		t.Fatalf("line %d: MonthlyAveragesChecked = (%d, %d, %d), want (%d, %d, %d)",
			lineNo, gotI, gotE, gotAct, wantI, wantE, wantAct)
	}
}
