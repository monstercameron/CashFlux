// SPDX-License-Identifier: MIT

package smoothing

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func numbers(t *testing.T, row string) []int64 {
	t.Helper()
	var out []int64
	for field := range strings.SplitSeq(row, ",") {
		n, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			t.Fatalf("%q: %v", row, err)
		}
		out = append(out, n)
	}
	return out
}

func modelRows(t *testing.T, name string) []string {
	t.Helper()
	raw, err := os.ReadFile("../../formal/lean/vectors/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r", "")), "\n")
}

// The lives of bills in bill-fund.tsv are worked out by CashFlux.Fund, for which it is proved that they count what was
// paid, that a later month changes no earlier one, and that the parts of a due day add up to what it asks for.
func TestTheFundIsTheProvedOne(t *testing.T) {
	rows := modelRows(t, "bill-fund.tsv")
	for _, row := range rows {
		months, results, _ := strings.Cut(row, "\t")
		want := strings.Split(results, ";")
		fund := int64(0)
		for i, text := range strings.Split(months, ";") {
			in, out := numbers(t, text), numbers(t, want[i])
			m := month{due: in[0], back: in[1], next: in[2], left: in[3], stops: in[6] == 1, ahead: in[7]}
			if in[4] >= 0 {
				m.steady = &[2]int64{in[4], in[5]}
			}
			got, left, err := m.step(fund)
			if err != nil {
				t.Fatal(err)
			}
			if got.aside != out[0] || got.freed != out[1]-out[2] || left != out[3] {
				t.Fatalf("%s\nmonth %d: got %+v and %d in the fund, want %v", months, i+1, got, left, out)
			}
			fund = left
		}
	}
	if len(rows) < 300 {
		t.Errorf("only %d lives", len(rows))
	}
}

func TestTheDaysOfAMonthAreTheProvedOnes(t *testing.T) {
	for _, row := range modelRows(t, "bill-fund-days.tsv") {
		in := numbers(t, row)
		if got, err := shareOfDays(in[0], in[1], in[2], in[3]); err != nil || got != in[4] {
			t.Fatalf("%s: got %d, %v", row, got, err)
		}
	}
}
