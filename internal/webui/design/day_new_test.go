// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A new day makes everything that is open work out again once. On the same day nothing is, however often
// somebody looks at the clock, and a commit that comes before the clock is noticed leaves nothing more to do.
func TestANewDayIsReadOnce(t *testing.T) {
	a := webuitest.New(t)
	day := a.Kernel.Today()
	var reads, drawn atomic.Int32
	var rt *design.Runtime
	s := draw(t, a, func(ctx context.Context) h.Node {
		rt = design.Use(ctx)
		data := design.Read(ctx, func(context.Context) (time.Time, error) { reads.Add(1); return a.Kernel.Today(), nil })
		return h.Div(
			h.P(h.Text(func(t *rx.Track) string { now, _ := data.Get(t); return "worked out on " + now.Format(time.DateOnly) })),
			design.ByDay(rt.Today, func(_ context.Context, today time.Time) h.Node {
				drawn.Add(1)
				return h.P(h.T("today is " + today.Format(time.DateOnly)))
			}),
		)
	})
	says := func(day time.Time) func() bool {
		text := day.Format(time.DateOnly)
		return func() bool {
			return strings.Contains(s.Text(), "worked out on "+text) && strings.Contains(s.Text(), "today is "+text)
		}
	}
	before := int32(0) // the page can read twice while it opens
	quiet := func(name string, want int32) {
		t.Helper()
		for range 20 {
			s.Flush()
			time.Sleep(time.Millisecond)
		}
		if got := reads.Load() - before; got != want || drawn.Load()-1 != want {
			t.Errorf("%s: read %d times more and drawn %d times more, want %d", name, got, drawn.Load()-1, want)
		}
	}
	s.WaitFor("the first day", says(day))
	for range 20 {
		s.Flush()
		time.Sleep(time.Millisecond)
	}
	before = reads.Load()
	for range 5 {
		a.NewDay()
	}
	quiet("the same day", 0)

	a.Clock.Set(a.Now().AddDate(0, 0, 1))
	quiet("nobody has looked at the clock", 0)
	a.NewDay()
	a.NewDay()
	s.WaitFor("the second day", says(day.AddDate(0, 0, 1)))
	quiet("the second day", 1)

	a.Clock.Set(a.Now().AddDate(0, 0, 1))
	a.Tell(t.Context(), "test.change")
	s.WaitFor("the third day, which a change noticed", says(day.AddDate(0, 0, 2)))
	a.NewDay()
	quiet("the third day", 2)
}

// A browser may break a line after the dash of 2026-03-14, and does not after a word joiner.
func TestADayInAnyStyleStaysOnOneLine(t *testing.T) {
	t.Cleanup(func() { design.SetDates(prefs.DateLong) })
	today := time.Date(2026, time.December, 22, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, time.March, 14, 0, 0, 0, 0, time.UTC)
	design.SetDates(prefs.DateISO)
	var alone, tomorrow string
	draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		alone, tomorrow = design.DayAlone(ctx, day, today), design.DayAlone(ctx, today.AddDate(0, 0, 1), today)
		return h.Div()
	})
	if alone != "2026-\u206003-\u206014" || tomorrow != "tomorrow" {
		t.Errorf("got %q and %q", alone, tomorrow)
	}
}
