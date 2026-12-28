// SPDX-License-Identifier: MIT

package statement

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/leanvectors"
)

// modelDay writes a day as the model does, "-" for a text that is none.
func modelDay(day time.Time, err error) string {
	if err != nil {
		return "-"
	}
	return day.Format("2006-1-2")
}

func modelBit(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// modelEnd reads the end of a statement, which is zero when no day has its year.
func modelEnd(t *testing.T, text string) time.Time {
	t.Helper()
	if text == "-" {
		return time.Time{}
	}
	end, err := time.Parse("2006-1-2", text)
	if err != nil {
		t.Fatal(err)
	}
	return end
}

// readAsTheModel reads what the first fields of a line say, and returns what the model has after them.
func readAsTheModel(t *testing.T, f []string) (got, want []string) {
	t.Helper()
	switch f[0] {
	case "day":
		o := dayOptions{last: modelEnd(t, f[2])}
		return []string{modelDay(readDay(f[1], MonthDay, o)), modelDay(readDay(f[1], DayMonth, o)), modelBit(readsBothWays(f[1], o))}, f[3:]
	case "digits":
		return []string{modelDay(readDay(f[1], MonthDay, dayOptions{}))}, f[2:]
	case "sheet":
		return []string{modelDay(readDay(f[1], DayMonth, dayOptions{serial: true, from1904: f[2] == "1"}))}, f[3:]
	case "file":
		text := "Statement " + f[1] + "\n"
		for day := range strings.FieldsSeq(f[2]) {
			text += day + " SHOP 1.00\n"
		}
		s, err := OpenText(text)
		if err != nil {
			t.Fatal(err)
		}
		r, d := s.Settle(2)
		got = []string{modelBit(r.Order == MonthDay), modelBit(d.Order.Settled), modelBit(d.Order.Open())}
		for _, order := range []DateOrder{MonthDay, DayMonth} {
			var days []string
			for _, line := range s.Lines {
				days = append(days, modelDay(s.Day(line.Cells[0], order)))
			}
			got = append(got, strings.Join(days, " "))
		}
		return got, f[3:]
	}
	t.Fatalf("a line of an unknown kind %q", f[0])
	return nil, nil
}

// The days come from the Lean model in formal/lean/CashFlux/BankDays.lean, which reads each as it is written or not at
// all, and asks about every day with two meanings that the file does not explain.
func TestTheDaysOfABankMatchTheProvedModel(t *testing.T) {
	kinds := map[string]int{}
	for i, line := range leanvectors.Lines(t, "bank-days.tsv") {
		f := strings.Split(line, "\t")
		got, want := readAsTheModel(t, f)
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("line %s, %q: got %v, the model has %v", strconv.Itoa(i+1), f, got, want)
		}
		kinds[f[0]]++
	}
	if kinds["day"] < 700 || kinds["digits"] < 60 || kinds["sheet"] < 120 || kinds["file"] < 200 {
		t.Errorf("too few lines: %v", kinds)
	}
}
