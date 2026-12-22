// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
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
