// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package todo_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/todo"
)

type gatedSuggestAPI struct {
	tasks.API
	release chan struct{}
	items   []tasks.Suggestion
}

func (g *gatedSuggestAPI) Suggestions(ctx context.Context) ([]tasks.Suggestion, error) {
	select {
	case <-g.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return g.items, nil
}

func onWide(area tasks.API) router.PageFunc {
	window, build := observers.NewMocks(), page.Page(area)
	window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
	return func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}
}

// Regression test for R7-7-3 / R7-13-4: on wide windows the To-do list keeps its two-column layout
// (data-alone="false") with a skeleton while suggestions are loading, so arriving suggestions never
// narrow the list. If suggestions arrive empty, the column collapses to full width.
func TestWideSuggestionsColumnReservedWhileLoading(t *testing.T) {
	t.Run("suggestions arrive non-empty without changing column state", func(t *testing.T) {
		app, base := household(t, task("Pay the bill", due(0)))
		release := make(chan struct{})
		api := &gatedSuggestAPI{
			API:     base,
			release: release,
			items:   []tasks.Suggestion{{Key: "stale:checking", Kind: tasks.StaleAccount, Name: "Checking"}},
		}
		s := app.Open(t, "/todo", "/todo", onWide(api), page.Copy)
		s.WaitFor("list shown while suggestions pending", has(s, "Pay the bill"))

		// Before Suggestions returns, the side column is already reserved (2 columns, data-alone="false").
		if cols := s.QueryAll(`[data-alone="false"] [data-column]`); len(cols) != 2 {
			t.Fatalf("reserved two-column grid while suggestions pending = %d, want 2", len(cols))
		}

		// Once suggestions arrive, data-alone stays "false" and suggestions replace the skeleton.
		close(release)
		s.WaitFor("suggestions rendered", has(s, "Suggested for you"))
		if cols := s.QueryAll(`[data-alone="false"] [data-column]`); len(cols) != 2 {
			t.Fatalf("two-column grid after suggestions arrived = %d, want 2", len(cols))
		}
	})

	t.Run("collapses to full width only when suggestions answer is empty", func(t *testing.T) {
		app, base := household(t, task("Pay the bill", due(0)))
		release := make(chan struct{})
		api := &gatedSuggestAPI{API: base, release: release, items: nil}
		s := app.Open(t, "/todo", "/todo", onWide(api), page.Copy)
		s.WaitFor("list shown while pending", has(s, "Pay the bill"))
		if cols := s.QueryAll(`[data-alone="false"] [data-column]`); len(cols) != 2 {
			t.Fatalf("reserved two-column grid while pending = %d, want 2", len(cols))
		}

		close(release)
		s.WaitFor("collapses when empty", func() bool {
			return len(s.QueryAll(`[data-alone="true"] [data-column]`)) == 1
		})
		if strings.Contains(s.Text(), "Suggested for you") {
			t.Error("empty suggestions should not show Suggested for you")
		}
	})
}
