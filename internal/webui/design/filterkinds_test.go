// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func manyFilters(t *testing.T, at string) *webuitest.Screen {
	t.Helper()
	amount := &design.AmountRange{Min: "min", Max: "max", Currency: rx.Const("USD")}
	return open(t, at, func(ctx context.Context, rc *router.Context) h.Node {
		limits := func(t *rx.Track) string {
			var words []string
			least, most := amount.Of(rc)(t)
			if least != nil {
				words = append(words, "at least "+design.AmountText(*least))
			}
			if most != nil {
				words = append(words, "at most "+design.AmountText(*most))
			}
			return strings.Join(words, ", ")
		}
		return h.Div(h.P(h.ID("limits"), h.Text(limits)), design.Filters(ctx, rc, design.FiltersOpts{
			Matches: rx.Const("Show 3"), Filters: []design.Filter{
				{ID: "for", Label: kit.Lit("For"), Several: true, Options: rx.Const(options("Ana", "Ben", "Caro"))},
				{ID: "amount", Label: kit.Lit("Amount"), Range: amount},
				{ID: "bank", Label: kit.Lit("Bank"), Options: rx.Const([]kit.Option{{Label: kit.Lit("Any bank")}})},
				{ID: "tag", Label: kit.Lit("Tag"), Several: true, Options: rx.Const([]kit.Option(nil))},
			},
		}))
	})
}

func TestFilterBySeveral(t *testing.T) {
	s := manyFilters(t, "?open=filters&for=ana")
	s.WaitFor("the chip", func() bool { return strings.Contains(s.Text(), "For: Ana") })
	s.User.Click(s.Find("checkbox", "Caro"))
	s.WaitFor("both in the address", func() bool { return address(s) == "open=filters&for=ana%2Ccaro" })
	s.WaitFor("both on the chip", func() bool { return strings.Contains(s.Text(), "For: Ana, Caro") })
}

func TestFilterByAmount(t *testing.T) {
	s := manyFilters(t, "?open=filters")
	s.Fill("From", "1,250")
	s.WaitFor("the least", func() bool { return address(s) == "min=1250.00&open=filters" })
	s.WaitFor("its chip", func() bool { return strings.Contains(s.Text(), "Amount: $1,250 or more") })
	s.Fill("To", "2000.50")
	s.WaitFor("both", func() bool { return address(s) == "max=2000.50&min=1250.00&open=filters" })
	if got := s.QueryAll("#limits")[0].Text(); got != "at least $1,250, at most $2,000.50" {
		t.Errorf("the page hears %q", got)
	}
	s.Press("button", "Show 3")
	s.WaitFor("the drawer to close", func() bool { return address(s) == "max=2000.50&min=1250.00" })
	if !strings.Contains(s.Text(), "Amount: $1,250 to $2,000.50") {
		t.Errorf("the chip does not say both:\n%s", s.Text())
	}
}

func TestFilterChipsAreTakenOff(t *testing.T) {
	s := manyFilters(t, "?min=10&max=much&for=ben,nobody&q=gym")
	s.WaitFor("the chips", func() bool {
		return strings.Contains(s.Text(), "Amount: $10 or more") && strings.Contains(s.Text(), "For: Ben")
	})
	s.Press("button", "Clear filters")
	s.WaitFor("nothing", func() bool { return address(s) == "" })
}

func TestFilterByAmountTheOtherWayRound(t *testing.T) {
	s := manyFilters(t, "?min=300&max=100")
	s.WaitFor("the chip", func() bool { return strings.Contains(s.Text(), "Amount: $100 to $300") })
	if got := s.QueryAll("#limits")[0].Text(); got != "at least $100, at most $300" {
		t.Errorf("the page hears %q", got)
	}
}

func TestFilterByAmountRefusesNegativeAndWarnsOrder(t *testing.T) {
	// Negative bounds in the address are ignored.
	s := manyFilters(t, "?min=-50&max=-5")
	if got := s.QueryAll("#limits")[0].Text(); got != "" {
		t.Errorf("negative URL bounds gave %q, want empty", got)
	}
	// Typing a negative number in From or To is refused in the field without changing the address.
	s = manyFilters(t, "?open=filters")
	s.Fill("From", "-5")
	s.WaitFor("negative refused in From", func() bool { return strings.Contains(s.Text(), "Enter zero or more.") })
	if got := address(s); got != "open=filters" {
		t.Errorf("address after negative From = %q, want open=filters", got)
	}
	// Typing From above To says so.
	s.Fill("From", "300")
	s.Fill("To", "100")
	s.WaitFor("order warning", func() bool { return strings.Contains(s.Text(), "From must not be more than To.") })
}

func TestFilterDoneButtonWaitsForValidAmount(t *testing.T) {
	s := manyFilters(t, "?open=filters&min=20")
	s.WaitFor("done button", func() bool {
		btns := s.QueryAll("#filters-done")
		return len(btns) == 1 && btns[0].Text() == "Show 3"
	})
	s.Fill("From", "-7")
	s.WaitFor("negative refused in From", func() bool { return strings.Contains(s.Text(), "Enter zero or more.") })
	btn := s.QueryAll("#filters-done")[0]
	if btn.Text() == "Show 3" {
		t.Fatalf("done button still shows stale count %q with invalid From", btn.Text())
	}
	if _, disabled := btn.Attr("disabled"); !disabled {
		t.Fatalf("done button should be disabled with invalid From")
	}
	s.Fill("From", "25")
	s.WaitFor("done button re-enabled", func() bool {
		btns := s.QueryAll("#filters-done")
		if len(btns) != 1 {
			return false
		}
		_, disabled := btns[0].Attr("disabled")
		return !disabled && btns[0].Text() == "Show 3"
	})
}

// A filter with nothing to choose is not offered, unless it is on and somebody may want to take it off.
func TestFiltersWithoutAChoiceAreLeftOut(t *testing.T) {
	s := manyFilters(t, "?open=filters")
	s.WaitFor("the drawer", func() bool { return strings.Contains(s.Text(), "Caro") })
	for _, name := range []string{"bank", "tag"} {
		if len(s.QueryAll("#filter-"+name)) > 0 {
			t.Errorf("%s is offered without a choice", name)
		}
	}
	s = manyFilters(t, "?open=filters&bank=gone")
	s.WaitFor("the bank that is on", func() bool { return len(s.QueryAll("#filter-bank")) == 1 })
}

func TestEmptyFiltersSkipCurrencyAndLabels(t *testing.T) {
	var currencyCalls, labelCalls atomic.Int32
	amount := &design.AmountRange{
		Min: "min", Max: "max",
		Currency: func(*rx.Track) string { currencyCalls.Add(1); return "USD" },
	}
	s := open(t, "", func(ctx context.Context, rc *router.Context) h.Node {
		return design.Filters(ctx, rc, design.FiltersOpts{
			Matches: rx.Const("Show 3"),
			Filters: []design.Filter{
				{ID: "for", Label: kit.Fn(func(*rx.Track) string { labelCalls.Add(1); return "For" }), Options: rx.Const(options("Ana", "Ben"))},
				{ID: "amount", Label: kit.Fn(func(*rx.Track) string { labelCalls.Add(1); return "Amount" }), Range: amount},
			},
		})
	})
	s.WaitFor("filters button", func() bool { return len(s.QueryAll("#filters-open")) == 1 })
	if got := currencyCalls.Load(); got != 0 {
		t.Errorf("AmountRange.Currency called %d times while empty, want 0", got)
	}
	if got := labelCalls.Load(); got != 0 {
		t.Errorf("Filter.Label called %d times while all filters are off, want 0", got)
	}
}

func TestJoinAndSplitWord(t *testing.T) {
	for _, c := range []struct {
		name   string
		values []string
		joined string
	}{
		{"plain", []string{"a", "b"}, "a,b"},
		{"comma inside value", []string{"Paris, 2026"}, `Paris\, 2026`},
		{"comma and plain", []string{"a,b", "c"}, `a\,b,c`},
		{"backslash", []string{`a\b`, "c"}, `a\\b,c`},
		{"backslash before comma", []string{`a\,b`}, `a\\\,b`},
		{"skips empty", []string{"a", "", "b"}, "a,b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := design.JoinWord(c.values); got != c.joined {
				t.Fatalf("JoinWord(%q) = %q, want %q", c.values, got, c.joined)
			}
			var want []string
			for _, v := range c.values {
				if v != "" {
					want = append(want, v)
				}
			}
			if got := design.SplitWord(c.joined); !slices.Equal(got, want) {
				t.Fatalf("SplitWord(%q) = %q, want %q", c.joined, got, want)
			}
		})
	}
	// Old unescaped addresses keep meaning separate values; lone backslashes stay untouched.
	if got := design.SplitWord("a,b"); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("SplitWord(legacy) = %q, want [a b]", got)
	}
	if got := design.SplitWord(`foo\bar`); !slices.Equal(got, []string{`foo\bar`}) {
		t.Fatalf("SplitWord(lone backslash) = %q, want [foo\\bar]", got)
	}
}
