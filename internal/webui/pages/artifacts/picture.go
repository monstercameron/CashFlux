// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// picture is the page's picture: what kinds of files take up the space. Choosing one shows only those in
// the list, and a row and its part light each other up. One kind alone is nothing to compare.
func (f *files) picture(page rx.Getter[artifacts.Page]) h.Node {
	drawn := func(t *rx.Track) bool {
		seen := 0
		for _, kind := range page(t).Space.Kinds {
			if kind.Bytes > 0 {
				seen++
			}
		}
		return seen > 1
	}
	return h.If(drawn, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "kinds", Pointed: f.pointed,
			Title: kit.Fn(func(t *rx.Track) string {
				if kinds := page(t).Space.Kinds; len(kinds) > 0 { // the largest is the first
					return i18n.T(ctx, "web.artifacts.most."+string(kinds[0].Kind))
				}
				return ""
			}),
			Picture:     design.SharesPicture(func(t *rx.Track) []design.SharePart { return shares(ctx, page(t).Space.Kinds) }),
			ChooseLabel: kit.Msg("web.artifacts.only"), Choose: func(kind string) { f.goTo(kindKey, kind)() },
		})
	})
}

func shares(ctx context.Context, kinds []artifacts.KindSpace) []design.SharePart {
	out := make([]design.SharePart, len(kinds))
	for i, kind := range kinds {
		out[i] = design.SharePart{
			ID: string(kind.Kind), Name: i18n.T(ctx, "web.artifacts.kinds."+string(kind.Kind)), Count: int(kind.Bytes),
			Value: design.Bytes(ctx, kind.Bytes), Note: countOf(ctx, kind.Files),
		}
	}
	return out
}

func countOf(ctx context.Context, files int) string {
	return i18n.Plural(ctx, "web.artifacts.answer.files", float64(files), design.Count("count", files))
}
