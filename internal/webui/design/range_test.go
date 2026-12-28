// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// A year that the kernel refuses is as good as no date. The page would only show the refusal.
func TestARangeWithAMistypedYearIsNone(t *testing.T) {
	for address, want := range map[string]string{
		"?month=2026-02": "2026-02  0 true", "?month=0001-01": "  0 true", "?month=1899-12": "  0 true", "?year=2200": " 2200 0 true", "?year=2201": "  0 true",
		"?from=0001-01-01&to=9999-12-31": "  0 true", "?from=2026-01-01&to=9999-12-31": "  0 true", "?from=2026-01-01&to=2026-01-31": "  0 false", "?month=0001-01&months=3": "  3 true",
	} {
		s := open(t, address, func(_ context.Context, rc *router.Context) h.Node {
			asked := design.RangeOf(rc)
			return h.P(h.ID("range"), h.Text(func(t *rx.Track) string {
				r := asked(t)
				return fmt.Sprint(r.Month, " ", r.Year, " ", r.Months, " ", r.From.IsZero())
			}))
		})
		s.WaitFor("the range", func() bool { return len(s.QueryAll("#range")) == 1 })
		if got := s.QueryAll("#range")[0].Text(); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
}
