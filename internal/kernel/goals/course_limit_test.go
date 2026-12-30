// SPDX-License-Identifier: MIT

package goals

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// TestCourseLimitSkipsOffScreenPausedGoalsAndKeepsTotalsExact checks #331: Page with CourseLimit
// works out non-active courses only for goals within the shown limit, skips the rest until they
// come into sight (or are opened with Goal), and keeps totals, concerns, and standings exact.
func TestCourseLimitSkipsOffScreenPausedGoalsAndKeepsTotalsExact(t *testing.T) {
	all := make([]domain.Goal, 0, 11)
	// Six active goals (within the 8-goal picture).
	for i := range 6 {
		g := wish(fmt.Sprintf("act-%d", i), on(2026, time.Month(6+i), 28))
		g.MonthlyContribution = usd(10000)
		g.FundingOrder = i + 1
		all = append(all, g)
	}
	// Five paused goals: first 2 fit in the 8-goal picture, last 3 are out of sight.
	for i := range 5 {
		g := wish(fmt.Sprintf("pause-%d", i), on(2026, time.Month(7+i), 28))
		g.MonthlyContribution = usd(10000)
		g.PausedUntil = on(2026, 5, 1)
		g.OwnerID, g.Scope = "ben", domain.ScopeIndividual
		if i == 4 {
			g.OwnerID = "ann"
		}
		all = append(all, g)
	}
	f, area := household(t, all...)

	var fullPage, limitedPage Page
	var computed []string
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		in, err := area.read(r)
		if err != nil {
			return struct{}{}, err
		}
		fullPage, err = in.page(View{})
		if err != nil {
			return struct{}{}, err
		}
		in.onCourse = func(id string) { computed = append(computed, id) }
		limitedPage, err = in.page(View{CourseLimit: 8})
		return struct{}{}, err
	})
	ok(t, err)

	// Only the first 2 paused goals (positions 7 and 8) had their non-active course simulated.
	slices.Sort(computed)
	same(t, "simulated paused goals", computed, []string{"pause-0", "pause-1"})

	// Totals, concerns, places, flags, standings, readings, percents, and active finishes are identical.
	same(t, "opening", limitedPage.Opening, fullPage.Opening)
	same(t, "concerns", limitedPage.Concerns, fullPage.Concerns)
	same(t, "places", limitedPage.Places, fullPage.Places)
	same(t, "canOrder", limitedPage.CanOrder, fullPage.CanOrder)
	same(t, "canSetAside", limitedPage.CanSetAside, fullPage.CanSetAside)

	fullRows, limitedRows := rowsOf(fullPage), rowsOf(limitedPage)
	for id, want := range fullRows {
		got := limitedRows[id]
		same(t, id+" standing", got.Standing, want.Standing)
		same(t, id+" reading", got.Reading, want.Reading)
		same(t, id+" percent", got.Percent, want.Percent)
		switch id {
		case "pause-2", "pause-3", "pause-4":
			if !got.Finish.IsZero() {
				t.Errorf("%s off-screen Finish=%v, want zero", id, got.Finish)
			}
		default:
			same(t, id+" finish", got.Finish, want.Finish)
		}
	}

	// Filtering so pause-4 comes into sight works out its exact course.
	filtered, err := area.Page(t.Context(), View{MemberID: "ann", CourseLimit: 8})
	ok(t, err)
	same(t, "filtered pause-4 finish", rowsOf(filtered)["pause-4"].Finish, fullRows["pause-4"].Finish)

	// Opening pause-3 directly works out its exact course.
	detail, err := area.Goal(t.Context(), "pause-3")
	ok(t, err)
	same(t, "opened pause-3 finish", detail.Finish, fullRows["pause-3"].Finish)
}
