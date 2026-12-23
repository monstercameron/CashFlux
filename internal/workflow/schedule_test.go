// SPDX-License-Identifier: MIT

package workflow

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
)

func day(t *testing.T, text string) time.Time {
	t.Helper()
	d, err := dateutil.ParseDate(text)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPlanned(t *testing.T) {
	cases := []struct {
		name    string
		cadence domain.RecurringCadence
		next    string
		day     int
		want    string
	}{
		{"never planned", domain.CadenceMonthly, "", 0, "2026-07-10"},
		{"still to come", domain.CadenceMonthly, "2026-06-20", 0, "2026-06-20"},
		{"today counts as passed", domain.CadenceWeekly, "2026-06-10", 0, "2026-06-17"},
		{"several missed turns count as one", domain.CadenceWeekly, "2026-05-01", 0, "2026-06-12"},
		{"the end of the month comes back after February", domain.CadenceMonthly, "2026-02-28", 31, "2026-06-30"},
		{"every three months", domain.CadenceQuarterly, "2025-06-01", 0, "2026-09-01"},
		{"far behind starts afresh", domain.CadenceDaily, "1999-01-01", 0, "2026-06-11"},
	}
	today := day(t, "2026-06-10")
	for _, c := range cases {
		trigger := Trigger{Kind: TriggerScheduled, Cadence: c.cadence, Day: c.day}
		if c.next != "" {
			trigger.NextRun = day(t, c.next)
		}
		got := trigger.Planned(today.Add(15 * time.Hour))
		if dateutil.FormatDate(got.NextRun) != c.want {
			t.Errorf("%s: got %s, want %s", c.name, dateutil.FormatDate(got.NextRun), c.want)
		}
		if again := got.Planned(today); again != got {
			t.Errorf("%s: planning twice gives %+v, then %+v", c.name, got, again)
		}
	}
	manual := Trigger{Kind: TriggerManual, NextRun: day(t, "2020-01-01")}
	if got := manual.Planned(today); got != manual {
		t.Errorf("a trigger without a schedule changed: %+v", got)
	}
}

func TestASkippedMonthEndDoesNotUseUpTheNextOne(t *testing.T) {
	trigger := Trigger{Kind: TriggerScheduled, Cadence: domain.CadenceMonthly, NextRun: day(t, "2026-01-31")}
	for _, want := range []string{"2026-02-28", "2026-03-31", "2026-04-30", "2026-05-31"} {
		trigger = trigger.Planned(trigger.NextRun)
		if got := dateutil.FormatDate(trigger.NextRun); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
}

func TestDueOn(t *testing.T) {
	today := day(t, "2026-06-10")
	cases := []struct {
		name    string
		trigger Trigger
		want    bool
	}{
		{"today", Trigger{Kind: TriggerScheduled, NextRun: today}, true},
		{"later today", Trigger{Kind: TriggerScheduled, NextRun: today.Add(20 * time.Hour)}, true},
		{"overdue", Trigger{Kind: TriggerScheduled, NextRun: today.AddDate(0, -2, 0)}, true},
		{"tomorrow", Trigger{Kind: TriggerScheduled, NextRun: today.AddDate(0, 0, 1)}, false},
		{"never planned", Trigger{Kind: TriggerScheduled}, false},
		{"by hand", Trigger{Kind: TriggerManual, NextRun: today}, false},
	}
	for _, c := range cases {
		if got := c.trigger.DueOn(today.Add(8 * time.Hour)); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestKeyIn(t *testing.T) {
	cases := []struct {
		key     string
		cadence domain.RecurringCadence
		on      string
		want    string
	}{
		{"wf:1:{period}", domain.CadenceMonthly, "2026-06-10", "wf:1:2026-06"},
		{"wf:1:{period}", domain.CadenceSemimonthly, "2026-06-14", "wf:1:2026-06-a"},
		{"wf:1:{period}", domain.CadenceSemimonthly, "2026-06-15", "wf:1:2026-06-b"},
		{"pyf:1:2025-01", domain.CadenceMonthly, "2026-06-10", "pyf:1:2026-06"},
		{"my own key", domain.CadenceMonthly, "2026-06-10", "my own key"},
	}
	for _, c := range cases {
		if got := KeyIn(c.key, c.cadence, day(t, c.on)); got != c.want {
			t.Errorf("%s on %s: got %q, want %q", c.key, c.on, got, c.want)
		}
	}
	monday, sunday, next := day(t, "2026-06-08"), day(t, "2026-06-14"), day(t, "2026-06-15")
	key := func(on time.Time) string { return KeyIn("{period}", domain.CadenceWeekly, on) }
	if key(monday) != key(sunday) || key(sunday) == key(next) {
		t.Errorf("weeks: %q, %q, %q", key(monday), key(sunday), key(next))
	}
}

func TestDueCause(t *testing.T) {
	if got := DueCause("rent", day(t, "2026-06-10").Add(9*time.Hour)); got != "rent@2026-06-10" {
		t.Errorf("got %q", got)
	}
}
