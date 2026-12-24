// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernelread/caticon"
)

func renderNode(t *testing.T, draw func(context.Context) h.Node) string {
	t.Helper()
	mux := router.New()
	mux.Handle("/sign", func(ctx context.Context, _ *router.Context) h.Node {
		return draw(ctx)
	})
	return testkit.RenderSSR(t, app.New(mux), "/sign").HTML
}

func TestEveryCategoryIconHasDrawing(t *testing.T) {
	all := caticon.All()
	for _, g := range all {
		if !HasCategorySign(g.Name) {
			t.Errorf("caticon glyph %q has no drawing in design.categorySigns", g.Name)
		}
		if path := CategoryIcon(g.Name); path == "" {
			t.Errorf("CategoryIcon(%q) returned empty path", g.Name)
		}
	}
	if len(CategorySignNames()) != len(all) {
		t.Errorf("design has %d category signs, caticon has %d", len(CategorySignNames()), len(all))
	}
	html := renderNode(t, func(ctx context.Context) h.Node {
		items := make([]h.Item, 0, len(all))
		for _, g := range all {
			items = append(items, CategorySign(ctx, g.Name))
		}
		return h.Div(items...)
	})
	for _, g := range all {
		marker := `data-category-sign="` + g.Name + `"`
		if !strings.Contains(html, marker) {
			t.Errorf("CategorySign(%q) missing %s", g.Name, marker)
		}
	}
	if strings.Count(html, `viewBox="0 0 24 24"`) != len(all) {
		t.Errorf("expected %d 24x24 SVGs, got %d", len(all), strings.Count(html, `viewBox="0 0 24 24"`))
	}
	if strings.Count(html, `aria-hidden="true"`) < len(all) {
		t.Errorf("expected every CategorySign to be hidden from screen readers")
	}

	// Unknown glyph name falls back to "other".
	fallback := renderNode(t, func(ctx context.Context) h.Node {
		return CategorySign(ctx, "not-a-glyph")
	})
	if !strings.Contains(fallback, `data-category-sign="other"`) {
		t.Errorf("unknown CategorySign did not fall back to other: %s", fallback)
	}
}
