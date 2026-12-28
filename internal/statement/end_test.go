// SPDX-License-Identifier: MIT

package statement

import (
	"slices"
	"testing"
	"time"
)

// A printed statement writes its days without the year, which comes from the days in its headings. Those are in the
// order of the file too.
func TestThePrintedEndIsReadInTheOrderOfTheDays(t *testing.T) {
	const lines = "05/12 GROCER 45.00\n14/12 RENT 900.00\n28/12 SHOP 5.00\n"
	december := []string{"2026-12-05", "2026-12-14", "2026-12-28"}
	for name, c := range map[string]struct {
		file  string
		order DateOrder
		want  []string
	}{
		"both ends":       {"Statement period 01/12/2026 - 31/12/2026\n" + lines, DayMonth, december},
		"February":        {"Statement period 01/02/2026 - 28/02/2026\n05/02 GROCER 45.00\n14/02 RENT 900.00\n28/02 SHOP 5.00\n", DayMonth, []string{"2026-02-05", "2026-02-14", "2026-02-28"}},
		"the end only":    {"Statement date 31/12/2026\n" + lines, DayMonth, december},
		"only early days": {"Statement date 31/12/2026\n05/12 GROCER 45.00\n06/12 RENT 900.00\n", DayMonth, []string{"2026-12-05", "2026-12-06"}},
		"names of months": {"Statement period 01/12/2026 - 31/12/2026\n05 Dec GROCER 45.00\n14 Dec RENT 900.00\n", DayMonth, []string{"2026-12-05", "2026-12-14"}},
		"month first":     {"Statement period 12/01/2026 - 12/31/2026\n12/05 GROCER 45.00\n12/14 RENT 900.00\n", MonthDay, []string{"2026-12-05", "2026-12-14"}},
		"over New Year":   {"Statement period 15/12/2026 - 14/01/2027\n28/12 GROCER 45.00\n05/01 RENT 900.00\n", DayMonth, []string{"2026-12-28", "2027-01-05"}},
		"a day in the text of a payment is no heading": {"Statement date 12/31/2026\n12/05 HOTEL 25/12/2026 45.00\n12/06 RENT 900.00\n", MonthDay, []string{"2026-12-05", "2026-12-06"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := OpenText(c.file)
			if err != nil {
				t.Fatal(err)
			}
			r, d := s.Settle(2)
			if r.Order != c.order || d.Order.Open() {
				t.Errorf("order %s, open %v", r.Order, d.Order.Open())
			}
			if got := daysOf(s.Read(r, 2)); !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// Where the end itself can be read in both orders, a person is asked, and each answer has its own year.
func TestAnEndWithTwoMeaningsIsAsked(t *testing.T) {
	for text, want := range map[string][2]string{
		"05/12":  {"2026-05-12", "2026-12-05"},
		"05 Dec": {"2025-12-05", "2026-12-05"},
	} {
		s, err := OpenText("Statement period 01/12/2026 - 10/12/2026\n" + text + " GROCER 45.00\n")
		if err != nil {
			t.Fatal(err)
		}
		r, d := s.Settle(2)
		if d.Order.Example != text || !d.Order.Open() {
			t.Errorf("%s: asks about %q, open %v", text, d.Order.Example, d.Order.Open())
		}
		for i, order := range []DateOrder{MonthDay, DayMonth} {
			r.Order = order
			example, err := s.Day(text, order)
			if got := daysOf(s.Read(r, 2)); got[0] != want[i] || err != nil || example.Format(time.DateOnly) != want[i] {
				t.Errorf("%s as %s: read %v, shown %v, %v", text, order, got, example, err)
			}
		}
	}
}

func daysOf(lines []Line) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = line.Day.Format(time.DateOnly)
	}
	return out
}
