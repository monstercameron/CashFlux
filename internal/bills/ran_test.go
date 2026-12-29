// SPDX-License-Identifier: MIT

package bills

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestRanOn(t *testing.T) {
	on := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 15, 0, 0, 0, time.UTC) }
	old := domain.Recurring{ID: "old", CreatedAt: on(1, 1)}
	stopped := old
	stopped.CancelledOn, stopped.RemovedOn = on(3, 10), on(5, 1)
	next := domain.Recurring{ID: "next", CreatedAt: on(3, 10)}
	later := domain.Recurring{ID: "later", CreatedAt: on(4, 1)}
	for _, tt := range []struct {
		name   string
		paying []domain.Recurring
		day    time.Time
		want   string
	}{
		{"nothing has stopped, so one that was added later counts too", []domain.Recurring{old, later}, on(2, 1), "old later "},
		{"before it stopped", []domain.Recurring{stopped, later}, on(2, 1), "old "},
		{"on the day on which it stopped", []domain.Recurring{stopped, later}, on(3, 10), "old "},
		{"after that", []domain.Recurring{stopped, later}, on(3, 11), "later "},
		{"on the day on which another one took its place", []domain.Recurring{stopped, next}, on(3, 10), "next "},
		{"the day before", []domain.Recurring{stopped, next}, on(3, 9), "old "},
		{"nobody is left", []domain.Recurring{stopped}, on(3, 11), ""},
	} {
		got := ""
		for _, bill := range RanOn(tt.paying, tt.day) {
			got += bill.ID + " "
		}
		if got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
	if got := StoppedOn(stopped); !got.Equal(time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("it stopped on %s, want the first of the two days", got)
	}
}
