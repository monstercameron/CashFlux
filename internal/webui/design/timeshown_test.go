// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func timeShown(t *testing.T, at string) *webuitest.Screen {
	t.Helper()
	day := func(y int, m time.Month, d int) rx.Getter[time.Time] {
		return rx.Const(time.Date(y, m, d, 0, 0, 0, 0, time.UTC))
	}
	return open(t, at, func(ctx context.Context, rc *router.Context) h.Node {
		return design.TimeShown(ctx, rc, design.RangeOpts{Today: day(2026, time.December, 22), First: day(2025, time.November, 3), Against: true})
	})
}

func shownTime(s *webuitest.Screen) string { return s.QueryAll("#time-open")[0].Text() }

func TestTimeShownReadsAndSteps(t *testing.T) {
	for _, c := range []struct{ at, name, before, after string }{
		{"", "All time", "", ""},
		{"?months=all", "All time", "months=all", "months=all"},
		{"?month=2026-12", "December 2026", "month=2026-11", "month=2027-01"},
		{"?month=2026-11", "November 2026", "month=2026-10", "months=1"},
		{"?year=2026", "2026", "year=2025", "year=2027"},
		{"?months=1", "December 2026", "month=2026-11", "month=2027-01"},
		{"?months=12", "Last 12 months", "from=2025-01-01&to=2025-12-31", "from=2027-01-01&to=2027-12-31"},
		{"?from=2025-01-01&to=2025-12-31", "Jan 1 to Dec 31, 2025", "from=2024-01-01&to=2024-12-31", "months=12"},
		{"?from=2026-12-01&to=2026-12-07&against=none", "Dec 1 to Dec 7, 2026", "against=none&from=2026-11-24&to=2026-11-30", "against=none&from=2026-12-08&to=2026-12-14"},
		{"?from=2026-12-07&to=2026-12-01", "All time", "from=2026-12-07&to=2026-12-01", "from=2026-12-07&to=2026-12-01"},
		{"?month=December", "All time", "month=December", "month=December"},
	} {
		for key, want := range map[string]string{"[": c.before, "]": c.after} {
			s := timeShown(t, c.at)
			s.WaitFor(c.name, func() bool { return strings.HasPrefix(shownTime(s), c.name) })
			s.DispatchDocumentEventData("keydown", testkit.EventData{Key: key})
			if address(s) != want {
				s.DispatchWindowEventData("keydown", testkit.EventData{Key: key})
			}
			if got := address(s); got != want {
				t.Errorf("%s from %q: %q, want %q", key, c.at, got, want)
			}
		}
	}
}

func TestTimeShownChoosesInTheDrawer(t *testing.T) {
	s := timeShown(t, "?q=gym&months=12")
	s.Press("button", "Time shown: Last 12 months")
	s.WaitFor("the days", func() bool { return strings.Contains(s.Text(), "This shows Jan 1 to Dec 22, 2026.") })
	s.User.Click(s.Find("radio", "One month"))
	s.Field("Month").Change("2025-11")
	s.Field("Compare with").Change("year")
	s.WaitFor("the days of the month", func() bool { return strings.Contains(s.Text(), "Nov 1 to Nov 30, 2025") })
	s.Press("button", "Show")
	s.WaitFor("the month", func() bool { return address(s) == "against=year&month=2025-11&q=gym" })
	s.WaitFor("its name", func() bool { return strings.HasPrefix(shownTime(s), "November 2025") })
}

func TestTimeShownRefusesDaysInTheWrongOrder(t *testing.T) {
	s := timeShown(t, "?open=time&year=2024") // nobody can choose 2024 in the drawer, but it stays
	s.WaitFor("the year", func() bool { return strings.Contains(s.Text(), "This shows Jan 1 to Dec 31, 2024.") })
	s.User.Click(s.Find("radio", "Other days"))
	s.Field("To").Change("2023-01-01")
	s.Press("button", "Show")
	s.WaitFor("the reason", func() bool { return strings.Contains(s.Text(), "This is before the first day") })
	s.Field("To").Change("2024-01-15")
	s.Press("button", "Show")
	s.WaitFor("the days", func() bool { return address(s) == "from=2024-01-01&to=2024-01-15" })
}
