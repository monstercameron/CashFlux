// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// A tile of an earlier version may ask for something that no longer exists. It then shows what comes
// nearest, and says so until somebody saves it.

// doubtText is what a tile asked for and what it shows instead.
func doubtText(ctx context.Context, doubt studio.Doubt) string {
	key := "web.studio.doubt." + string(doubt.About)
	if doubt.Was == "" {
		return i18n.T(ctx, key)
	}
	if column, down := strings.CutPrefix(doubt.Was, "-"); down && doubt.About == studio.DoubtOrder {
		return i18n.T(ctx, key+".down", i18n.Str("was", column))
	}
	return i18n.T(ctx, key+".was", i18n.Str("was", doubt.Was))
}

// twinText says which of two records with one name a tile is about.
func twinText(ctx context.Context, twin studio.Twin, today time.Time) string {
	if twin.Made.IsZero() {
		return i18n.T(ctx, "web.studio.twin", design.Named("name", twin.Name))
	}
	return i18n.T(ctx, "web.studio.twin.day", design.Named("name", twin.Name), i18n.Str("day", design.OnDay(ctx, twin.Made, today)))
}

// doubtLine stands in a tile that is not certain. On a board it leads to the form, where the reasons
// are; on the wall the whole tile does.
func (s source) doubtLine(ctx context.Context, shown studio.Shown) h.Node {
	line := h.P(ds.Muted, kit.Msg("web.studio.doubt").Node(ctx))
	if s.area == nil || s.short {
		return line
	}
	return h.Div(line, design.TextLink(ctx, widgets.Action{ID: "doubt", Label: kit.Msg("web.studio.doubt.check"), Href: changeTile(shown.ID).href()}))
}

// doubts stands above the settings of such a tile, until it is saved.
func (p *page) doubts(ctx context.Context, id string) h.Node {
	open := func(t *rx.Track) []studio.Doubt {
		made, _ := p.tiles.Get(t)
		for _, tile := range made.Tiles {
			if tile.ID == id {
				return tile.Doubts
			}
		}
		return nil
	}
	return design.Anew(ctx, open, nil, func(ctx context.Context, doubts []studio.Doubt) h.Node {
		if len(doubts) == 0 {
			return h.Fragment()
		}
		var said []func(context.Context) h.Node
		for _, doubt := range doubts {
			said = append(said, func(ctx context.Context) h.Node {
				return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Lit(doubtText(ctx, doubt))})
			})
		}
		said = append(said, func(ctx context.Context) h.Node {
			return h.P(ds.Muted, kit.Msg("web.studio.doubt.settle").Node(ctx))
		})
		return stacked(ctx, said...)
	})
}
