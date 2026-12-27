// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestWhole(t *testing.T) {
	for _, c := range []struct {
		amount int64
		code   string
		want   string
	}{
		{18240037, "USD", "$182,400"}, {18240050, "USD", "$182,401"}, {-18240049, "USD", "\u2212\u2060$182,400"}, {-18240050, "USD", "\u2212\u2060$182,401"},
		{49, "USD", "$0"}, {-49, "USD", "$0"}, {0, "USD", "$0"}, {5000, "JPY", "¥5,000"},
		{math.MaxInt64, "USD", "$92,233,720,368,547,758"}, {math.MinInt64, "USD", "\u2212\u2060$92,233,720,368,547,758"},
	} {
		if got := design.Whole(money.New(c.amount, c.code)); got != c.want {
			t.Errorf("%d %s: got %q, want %q", c.amount, c.code, got, c.want)
		}
	}
}

// days gives one amount a day, in cents.
func days(first int, cents ...int64) rx.Getter[[]design.DayAmount] {
	var out []design.DayAmount
	for i, amount := range cents {
		out = append(out, design.DayAmount{Day: time.Date(2026, time.March, first+i, 0, 0, 0, 0, time.UTC), Amount: money.New(amount, "USD")})
	}
	return rx.Const(out)
}

func TestTrend(t *testing.T) {
	for _, c := range []struct {
		name  string
		opts  design.TrendOpts
		lines int
		zero  bool
		last  string
	}{
		{name: "one day is not a line", opts: design.TrendOpts{Past: days(1, 100)}},
		{name: "one line", opts: design.TrendOpts{Past: days(1, 100, 250)}, lines: 1, last: "Mar 2, $2.50"},
		{name: "a debt", opts: design.TrendOpts{Past: days(1, 100, 250), Ink: design.OwedInk}, lines: 1, last: "Mar 2, $2.50"},
		{name: "one day and what is expected", opts: design.TrendOpts{Past: days(1, 100), Expected: days(2, 250)}, lines: 2, last: "Mar 1, $1"},
		{name: "across zero", opts: design.TrendOpts{Past: days(1, 100, -250)}, lines: 1, zero: true, last: "Mar 2, −$2.50"},
		{name: "a line without days", opts: design.TrendOpts{Past: days(1, 100, 250), Other: days(1)}, lines: 1, last: "Mar 2, $2.50"},
		{name: "two to compare", opts: design.TrendOpts{Past: days(1, 100, 250), Other: days(1, -100, -90), OtherName: kit.Lit("You owe")}, lines: 2, zero: true, last: "Mar 2, $2.50"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := open(t, "", func(ctx context.Context, _ *router.Context) h.Node {
				c.opts.Title = kit.Lit("Up since March")
				return design.Trend(ctx, c.opts)
			})
			s.WaitFor("the page", func() bool { return len(s.QueryAll("#address")) == 1 })
			if c.lines == 0 {
				s.WaitFor("the reason", func() bool { return strings.Contains(s.Text(), "nothing to compare yet") })
				return
			}
			s.WaitFor("the last known day", func() bool { return strings.Contains(s.Text(), c.last) })
			if len(s.QueryAll(`[data-zero="true"]`)) == 0 && c.zero {
				t.Errorf("there is no line at zero in %s", s.Text())
			}
			if got := len(s.QueryAll(`path[data-line="expected"]`)) == 1; got != (c.opts.Expected != nil) {
				t.Errorf("what is expected is drawn: %v", got)
			}
			if got := len(s.QueryAll(`[data-plot][data-ink="3"]`)) == 1; got != (c.opts.Ink == design.OwedInk) {
				t.Errorf("the line is drawn as a debt: %v", got)
			}
			if got := strings.Contains(s.Text(), "You owe"); got != !c.opts.OtherName.Zero() {
				t.Errorf("the other line has its name: %v", got)
			}
		})
	}
}

// In a tile that leads to the numbers as a whole nothing else can be pressed, but the amount is still said.
func TestSmallTrendHasNothingToPress(t *testing.T) {
	s := open(t, "", func(ctx context.Context, _ *router.Context) h.Node {
		return design.Trend(ctx, design.TrendOpts{Title: kit.Lit("Up since March"), Past: days(1, 100, 250), Small: true})
	})
	s.WaitFor("the picture", func() bool { return len(s.QueryAll("[data-showpiece]")) == 1 })
	for _, pressed := range []string{"button", "summary", "a", "[tabindex]"} {
		if n := len(s.QueryAll("[data-showpiece] " + pressed)); n != 0 {
			t.Errorf("there are %d of %s", n, pressed)
		}
	}
	if text := s.Text(); !strings.Contains(text, "Up since March") || !strings.Contains(text, "Mar 2") || !strings.Contains(text, "$2.50") {
		t.Errorf("it says %q", text)
	}
}
