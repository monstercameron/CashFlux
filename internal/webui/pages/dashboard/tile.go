// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// tile is what is in a tile of somebody's own: one sentence that says what it means, and the evidence.
type tile struct {
	Says rx.Getter[*design.Sentence]
	Body func(context.Context) h.Node
	// Empty is shown instead of the sentence and the evidence while it is not nil.
	Empty rx.Getter[*widgets.EmptyOpts]
}

// filled draws what is in a tile of somebody's own.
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
			return design.EmptyState(ctx, opts)
		},
		func(ctx context.Context) h.Node {
			if o.Says == nil {
				return o.Body(ctx)
			}
			return h.Fragment(line(ctx, o.Says), o.Body(ctx))
		})
}
