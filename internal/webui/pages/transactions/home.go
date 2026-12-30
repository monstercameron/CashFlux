// SPDX-License-Identifier: MIT

package transactions

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Home shows saved views on Home, each on a tile of its own. The dashboard's area is one.
type Home interface {
	// PinnedViews returns the ids of the views that show there.
	PinnedViews(ctx context.Context) ([]string, error)
	PinView(ctx context.Context, tileID, viewID, title string) (kernel.Receipt, error)
	UnpinView(ctx context.Context, viewID string) (kernel.Receipt, error)
}

type pinnedState struct {
	loaded bool
	ids    map[string]bool
}

// pinnedViews are the views on Home, by id. They are read apart from the list, which has to appear
// also when Home cannot be read, and only while an active saved view can be pinned or unpinned.
func (p *ledger) pinnedViews(ctx context.Context) *design.Data[pinnedState] {
	need := func(t *rx.Track) bool {
		if p.home == nil {
			return false
		}
		s, ok := p.data.Get(t)
		return ok && s.CanEdit && s.ActiveViewID != ""
	}
	return design.ReadBy(ctx, need, func(ctx context.Context, needed bool) (pinnedState, error) {
		if !needed {
			return pinnedState{}, nil
		}
		ids, err := p.home.PinnedViews(ctx)
		pinned := make(map[string]bool, len(ids))
		for _, id := range ids {
			pinned[id] = true
		}
		return pinnedState{loaded: true, ids: pinned}, err
	})
}

// onHome is the button that shows the view in use on Home, or takes it off again. It is one button
// with two names, so that the focus stays on it. Until it is known which of the two is true, and for
// somebody who may only look, there is none.
func (p *ledger) onHome(ctx context.Context) func(*rx.Track, string) []widgets.Action {
	return func(t *rx.Track, name string) []widgets.Action {
		s, _ := p.data.Get(t)
		pinned, known := p.pinned.Get(t)
		id := s.ActiveViewID
		if p.home == nil || !known || !pinned.loaded || !s.CanEdit || id == "" {
			return nil
		}
		if pinned.ids[id] {
			return []widgets.Action{{ID: "home", Label: kit.Msg("web.transactions.home.off"), OnClick: func() {
				p.run(ctx, "web.transactions.did.homeOff", func(ctx context.Context) (kernel.Receipt, error) { return p.home.UnpinView(ctx, id) })
			}}}
		}
		return []widgets.Action{{ID: "home", Label: kit.Msg("web.transactions.home.show"), OnClick: func() {
			tile := "us:" + kernel.NewID()
			p.run(ctx, "web.transactions.did.home", func(ctx context.Context) (kernel.Receipt, error) { return p.home.PinView(ctx, tile, id, name) })
		}}}
	}
}
