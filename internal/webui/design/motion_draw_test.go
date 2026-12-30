// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A picture that is drawn again, because the page got its data in two steps, does not open once more. It is the same
// picture all the same: what a page consists of does not depend on how fast it came.
func TestAPictureThatIsDrawnAgainIsTheSame(t *testing.T) {
	again := rx.New(false)
	page := func(ctx context.Context, _ *router.Context) h.Node {
		return design.Page(ctx, design.PageOpts{Title: kit.Lit("Debt"), Body: func(ctx context.Context) h.Node {
			return h.Div(h.ID("picture"), h.Key(again.Get, func(ctx context.Context, _ bool) h.Node {
				return design.Drawn(ctx, "debt", func(context.Context) h.Node { return h.P(h.T("a line")) })
			}))
		}})
	}
	s := webuitest.New(t).Open(t, "/t", "/t", page, i18n.Catalog{})
	picture := func() string {
		_, after, _ := strings.Cut(s.HTML(), `id="picture"`)
		upTo, _, _ := strings.Cut(after, "a line")
		return upTo
	}
	first := picture()
	again.Set(true)
	s.Flush()
	if second := picture(); second != first {
		t.Errorf("first it is\n%s\nand then\n%s", first, second)
	}
}
