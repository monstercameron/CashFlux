// SPDX-License-Identifier: MIT

package goals

import (
	"cmp"
	"slices"
)

func (in look) fillCourses(page *Page, limit int) error {
	drawn := 0
	for gi := range page.Groups {
		for ri := range page.Groups[gi].Rows {
			row := &page.Groups[gi].Rows[ri]
			if row.Measure != Money || row.Standing == Unknown || row.Standing == Finished {
				continue
			}
			if drawn >= limit {
				return nil
			}
			drawn++
			if g, ok := in.Goal(row.ID); ok && !g.Active() {
				way, err := in.going(g)
				if err != nil {
					return err
				}
				row.Finish = way.month()
			}
		}
	}
	return nil
}

// sortRows puts late goals first, then goes by day. Goals without a day keep the household's order.
func sortRows(rows []Row) {
	last := func(yes bool) int {
		if yes {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		return cmp.Or(
			cmp.Compare(last(a.Standing != Late), last(b.Standing != Late)),
			cmp.Compare(last(a.Day.IsZero()), last(b.Day.IsZero())),
			a.Day.Compare(b.Day),
		)
	})
}
