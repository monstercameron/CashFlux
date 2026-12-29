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
)

func TestFilterDrawerSelectsOverrideOptionWhenChipHidden(t *testing.T) {
	s := open(t, "?month=2026-11&open=filters", func(ctx context.Context, rc *router.Context) h.Node {
		overridden := func(t *rx.Track) bool {
			m := rc.Query(t, "months")
			return (m == "" || m == "this") && rc.Query(t, "month") != ""
		}
		return design.Filters(ctx, rc, design.FiltersOpts{
			Matches: rx.Const("Done"),
			Filters: []design.Filter{{
				ID:       "months",
				Label:    kit.Lit("Time"),
				Clears:   []string{"month"},
				HideChip: overridden,
				Options: func(t *rx.Track) []kit.Option {
					opts := []kit.Option{
						{Label: kit.Lit("This month")},
						{Value: "all", Label: kit.Lit("All dates")},
					}
					if overridden(t) {
						opts = append(opts, kit.Option{Value: "date", Label: kit.Lit("November 2026")})
					}
					return opts
				},
			}},
		})
	})

	s.WaitFor("override selected", func() bool { return s.Field("Time").Value() == "date" })
	// Re-selecting the override entry must not clear month=.
	s.Field("Time").Change("date")
	if got := address(s); !strings.Contains(got, "month=2026-11") {
		t.Fatalf("re-selecting override wiped address: %q", got)
	}
	// Choosing "This month" clears month= and returns to the normal option.
	s.Field("Time").Change("")
	s.WaitFor("cleared", func() bool { return address(s) == "open=filters" && s.Field("Time").Value() == "" })
	if n := len(s.QueryAll("#filter-months option")); n != 2 {
		t.Errorf("got %d options after clearing override, want 2", n)
	}
}
