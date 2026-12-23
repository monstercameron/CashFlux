// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"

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
