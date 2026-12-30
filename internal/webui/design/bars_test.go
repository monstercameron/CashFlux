// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestATextLinkIsAButtonOrLeadsSomewhere(t *testing.T) {
	pressed := 0
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return h.Div(design.TextLink(ctx, widgets.Action{Label: kit.Lit("All bills"), Href: "/bills"}),
			design.TextLink(ctx, widgets.Action{Label: kit.Lit("Change it"), OnClick: func() { pressed++ }}))
	})
	s.Find("link", "All bills")
	s.Press("button", "Change it")
	if pressed != 1 {
		t.Errorf("the button ran %d times", pressed)
	}
}

func TestLimitBadMeterAtOrBelowFullPaintsRed(t *testing.T) {
	render := func(m design.Meter) (fillTone, overWidth string) {
		t.Helper()
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{
				Label: kit.Lit("Budgets"),
				Rows:  rx.Const([]design.Row{{ID: "b", Title: "Budget", Meter: &m}}),
			})
		})
		fills := s.QueryAll(`[role="meter"] > div > div`)
		if len(fills) != 1 {
			t.Fatalf("expected 1 meter fill, got %d", len(fills))
		}
		fillTone, _ = fills[0].Attr("data-tone")
		overs := s.QueryAll(`[data-over]`)
		if len(overs) != 1 {
			t.Fatalf("expected 1 meter over segment, got %d", len(overs))
		}
		overWidth, _ = overs[0].CSSVar("--c-over")
		return fillTone, overWidth
	}

	if tone, over := render(design.Meter{Percent: 100, Limit: true, Tone: design.Bad}); tone != string(design.Bad) || over != "20%" {
		t.Errorf("Percent=100 Limit=true Tone=Bad: fill data-tone=%q --c-over=%q, want %q and %q", tone, over, design.Bad, "20%")
	}
	if tone, over := render(design.Meter{Percent: 130, Limit: true, Tone: design.Bad}); tone != "" || over == "" || over == "0%" || over == "20%" {
		t.Errorf("Percent=130 Limit=true Tone=Bad: fill data-tone=%q --c-over=%q, want empty tone and asymptotic overflow", tone, over)
	}
}
