// SPDX-License-Identifier: MIT

package accounts_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestADayIsTheSameEverywhere sends every command at the first and the last minute of a day, on both sides of the date
// line and where the day has 23 or 25 hours. What is booked, on which day, and what every account holds is what it is at noon in London.
func TestADayIsTheSameEverywhere(t *testing.T) {
	zone := func(name string) *time.Location {
		place, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return place
	}
	for _, day := range []struct {
		date   string
		places []string
	}{
		{"2026-03-18", []string{"Pacific/Kiritimati", "Pacific/Pago_Pago", "Asia/Kathmandu"}},
		{"2026-03-29", []string{"Europe/Madrid", "Pacific/Kiritimati"}}, // 23 hours, and none between two and three
		{"2026-10-25", []string{"Europe/Madrid", "Pacific/Pago_Pago"}},  // 25 hours, and two and a half is there twice
		{"2026-04-25", []string{"Africa/Cairo", "America/Los_Angeles"}}, // 24, the day after one that begins at one
		{"2026-04-24", []string{"Africa/Cairo"}},                        // there is no midnight
		{"2026-12-31", []string{"Pacific/Kiritimati", "Pacific/Pago_Pago"}},
	} {
		at := func(clock string, place *time.Location) time.Time {
			moment, err := time.ParseInLocation(time.DateTime, day.date+" "+clock, place)
			if err != nil {
				t.Fatal(err)
			}
			return moment
		}
		noon := doneAt(t, at("12:00:00", time.UTC))
		for _, name := range day.places {
			for _, clock := range []string{"00:00:01", "01:00:01", "02:30:00", "23:59:59"} {
				moment := at(clock, zone(name))
				if moment.Format(time.DateOnly) != day.date {
					continue
				}
				for command, got := range doneAt(t, moment) {
					if want := noon[command]; got != want {
						t.Errorf("%s at %v:\n%s", command, moment, firstDifference(got, want))
					}
				}
			}
		}
	}
}

// doneAt returns what the household is after each command at a moment.
func doneAt(t *testing.T, now time.Time) map[string]string {
	t.Helper()
	out := make(map[string]string)
	_, first := busy(t)
	for i := range calls(t, first) {
		f, api := busy(t)
		f.Clock.Set(now)
		c := calls(t, api)[i]
		_, err := c.send(t, api, c.values())
		out[fmt.Sprint(i, " ", c.command)] = fmt.Sprintln(err) + books(t, f, api)
	}
	return out
}

// books lists every entry with its day, and what every account and every side of the page holds.
func books(t *testing.T, f *kerneltest.Fixture, api accounts.API) string {
	t.Helper()
	var out strings.Builder
	rows, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range rows {
		fmt.Fprintln(&out, x.ID, dateutil.CalendarDayUTC(x.Date).Format(time.DateOnly), x.Amount, x.Cleared)
	}
	page, err := api.Page(t.Context(), accounts.View{Archived: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range page.Sides {
		fmt.Fprintln(&out, side.Kind, side.Total)
		for _, group := range side.Groups {
			for _, row := range group.Rows {
				fmt.Fprintln(&out, row.Name, row.Amount)
			}
		}
	}
	return out.String()
}

func firstDifference(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(g), len(w)) {
		if g[i] != w[i] {
			return "  " + g[i] + "\n  at noon: " + w[i]
		}
	}
	return fmt.Sprintf("  %d lines, at noon %d", len(g), len(w))
}
