// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// space says how much room there is on the device. What takes it up is in the picture.
func (f *files) space(ctx context.Context, page rx.Getter[artifacts.Page]) h.Node {
	return design.Panel(ctx, widgets.PanelOpts{
		Title: kit.Msg("web.artifacts.space"), HeadingLevel: 2,
		Actions: []widgets.Action{{ID: "backup", Label: kit.Msg("web.artifacts.backup"), Href: "/settings?view=data&open=backup", Variant: kit.Outline}},
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(
				// The browser does not always say how much room there is.
				h.If(func(t *rx.Track) bool { return page(t).Space.Allowed > 0 }, func(ctx context.Context) h.Node { return room(ctx, page) }),
				h.If(func(t *rx.Track) bool { return page(t).Space.MayVanish }, func(ctx context.Context) h.Node {
					return h.P(ds.Muted, kit.Msg("web.artifacts.space.vanish").Node(ctx))
				}),
				h.If(func(t *rx.Track) bool { return canAdd(page(t)) }, func(ctx context.Context) h.Node {
					return h.Div(design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.artifacts.leftover.look"), Variant: kit.Ghost, OnClick: f.goTo(design.OpenKey, openLeftovers)}))
				}))
		},
	})
}

func room(ctx context.Context, page rx.Getter[artifacts.Page]) h.Node {
	used := func(t *rx.Track) string {
		s := page(t).Space
		return i18n.T(ctx, "web.artifacts.space.meter", i18n.Str("used", design.Bytes(ctx, s.Used)), i18n.Str("allowed", design.Bytes(ctx, s.Allowed)))
	}
	state := func(t *rx.Track) string {
		if page(t).Space.Nearly {
			return i18n.T(ctx, "web.artifacts.space.nearly")
		}
		return i18n.T(ctx, "web.artifacts.space.room")
	}
	return kit.Meter(ctx, kit.MeterOpts{
		Label: kit.Fn(used), Value: func(t *rx.Track) float64 { return float64(page(t).Space.Percent) },
		Format: func(percent float64) string { return strconv.Itoa(int(percent)) + "%" }, MidLabel: kit.Fn(state),
	})
}
