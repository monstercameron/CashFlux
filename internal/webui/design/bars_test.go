// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// With letters of the usual size nothing is added to a label.
func TestBarsNameTheirMonths(t *testing.T) {
	said := text(func(ctx context.Context) h.Node {
		return design.Bars(ctx, charts.BarOpts{
			Title: kit.Lit("Spent"), Labels: rx.Const([]kit.Text{kit.Lit("Oct"), kit.Lit("Nov")}), FormatValue: func(float64) string { return "$4" },
			Series: rx.Const([]charts.Values{{Name: kit.Lit("Spent"), Values: []float64{3, 4}}}),
		})
	})(t)
	if !strings.Contains(said, "Oct") || !strings.Contains(said, "$4") || strings.Contains(said, "\u2060") {
		t.Errorf("the chart says %q", said)
	}
}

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
