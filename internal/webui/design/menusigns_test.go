// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestLazyMenuDefersBuildingItemsUntilOpened(t *testing.T) {
	built := 0
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.LazyMenuForTest(ctx, widgets.MenuOpts{
			Common:    kit.Common{AriaLabel: kit.Lit("More actions")},
			TriggerID: "row-more",
			IconOnly:  true,
			Leading:   design.IconDots.Draw,
			Variant:   kit.Ghost,
		}, func(context.Context) []widgets.MenuEntry {
			built++
			return []widgets.MenuEntry{{ID: "edit", Label: kit.Lit("Edit")}}
		})
	})
	if built != 0 {
		t.Fatalf("closed lazyMenu built items %d times, want 0", built)
	}
	btn := s.Find("button", "More actions")
	if btn == nil {
		t.Fatal("missing closed menu trigger button")
	}
	attr := func(name string) string { v, _ := btn.Attr(name); return v }
	if attr("aria-haspopup") != "menu" || attr("aria-expanded") != "false" {
		t.Fatalf("unexpected ARIA attrs: haspopup=%q expanded=%q", attr("aria-haspopup"), attr("aria-expanded"))
	}
	if attr("aria-label") != "More actions" || attr("id") != "row-more" {
		t.Fatalf("unexpected button attrs: label=%q id=%q", attr("aria-label"), attr("id"))
	}

	s.Press("button", "More actions")
	s.WaitFor("built menu items", func() bool { return built == 1 })
	if built != 1 {
		t.Fatalf("opened lazyMenu built items %d times, want 1", built)
	}
	if !strings.Contains(s.HTML(), `data-menu=`) {
		t.Fatalf("expected widgets.Menu trigger after opening: %s", s.HTML())
	}
}
