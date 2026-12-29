// SPDX-License-Identifier: MIT

package settings_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// TestRestoredSince: only a backup that one side has and the other does not explains a question.
func TestRestoredSince(t *testing.T) {
	first := settings.Restored{At: time.Date(2026, 5, 2, 9, 0, 0, 0, time.UTC), Made: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Device: "Kitchen laptop"}
	later := settings.Restored{At: first.At.Add(time.Hour)}
	with := func(r settings.Restored) map[string]string {
		values := map[string]string{}
		settings.NoteRestored(values, r)
		return values
	}
	mine := func(r settings.Restored) settings.Restored { r.Here = true; return r }
	for name, tt := range map[string]struct {
		here, there map[string]string
		want        settings.Restored
	}{
		"none":               {nil, nil, settings.Restored{}},
		"both have the same": {with(first), with(first), settings.Restored{}},
		"only the server":    {nil, with(first), first},
		"only this device":   {with(first), nil, mine(first)},
		"the server later":   {with(first), with(later), later},
		"this device later":  {with(later), with(first), mine(later)},
		"unreadable":         {map[string]string{"cashflux:restored": "{"}, nil, settings.Restored{}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := settings.RestoredSince(tt.here, tt.there); got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
	values := with(first)
	if settings.NoteRestored(values, settings.Restored{}); len(values) != 0 {
		t.Fatalf("still there: %v", values)
	}
}
