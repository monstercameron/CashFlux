// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// tile is one view on the board: a title, one sentence that says what it means, and the evidence.
// It has the shape of design.Tile and gives way to it.
type tile struct {
	Title kit.Text
	Link  *widgets.Action
	Says  rx.Getter[*design.Sentence]
	Body  func(context.Context) h.Node
	// Empty is shown instead of the sentence and the evidence while it is not nil.
	Empty rx.Getter[*widgets.EmptyOpts]
}

// tile draws a tile. One that cannot be worked out says so and leaves the others alone.
func (p *home) tile(ctx context.Context, id string, o tile) h.Node {
	link := *o.Link
	link.Variant = kit.Ghost
	failed := design.Field(p.data, func(s sheet) bool { return s.Tiles.Failed[id] != nil })
	return widgets.Panel(ctx, widgets.PanelOpts{
		Title: o.Title, HeadingLevel: 2, HeaderActions: []widgets.Action{link},
		Body: func(ctx context.Context) h.Node {
			return h.IfElse(failed, p.broken, func(ctx context.Context) h.Node { return filled(ctx, o) })
		},
	})
}

func (p *home) broken(ctx context.Context) h.Node {
	return widgets.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: kit.Msg("web.dashboard.failed"),
		Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.dashboard.retry"), Variant: kit.Secondary, OnClick: p.data.Reload}}})
}

func filled(ctx context.Context, o tile) h.Node {
	empty := func(t *rx.Track) *widgets.EmptyOpts {
		if o.Empty == nil {
			return nil
		}
		return o.Empty(t)
	}
	return h.IfElse(func(t *rx.Track) bool { return empty(t) != nil },
		func(ctx context.Context) h.Node {
			opts := *empty(rx.Untracked())
			opts.Compact, opts.HeadingLevel = true, 3
			return widgets.EmptyState(ctx, opts)
		},
		func(ctx context.Context) h.Node {
			if o.Says == nil {
				return o.Body(ctx)
			}
			return h.Fragment(line(ctx, o.Says), o.Body(ctx))
		})
}
