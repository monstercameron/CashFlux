// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// uneven says which receipts count whole because their parts do not add up to them. The review it
// leads to can hold others as well, so its name promises no number.
func uneven(ctx context.Context, now categories.Uneven) design.Attention {
	out := design.Attention{ID: "uneven", Tone: design.Watch}
	if now.Count > 1 {
		key := "web.categories.uneven.several"
		parts := []design.Part{design.Figure("count", strconv.Itoa(now.Count), design.Plain)}
		if now.Total.Complete() {
			key += ".total"
			parts = append(parts, design.Word("amount", design.FullAmount(now.Total.Amount)))
		}
		out.Text = design.Say(key, parts...)
		out.Action = widgets.Action{ID: "review", Label: kit.Msg("web.categories.uneven.review"), Href: pageOf("/transactions", "review", "waiting")}
		return out
	}
	key, filed := "web.categories.uneven.out", now.Category
	if now.Income {
		key = "web.categories.uneven.in"
	}
	if now.Payee == "" {
		key += ".unnamed"
	}
	if now.Over {
		key += ".over"
	}
	if filed == "" {
		filed = i18n.T(ctx, "web.categories.row.none")
	}
	out.Text = design.Say(key, design.Word("amount", design.FullAmount(now.Amount)), design.Word("payee", now.Payee),
		design.Word("category", filed), design.Word("gap", design.FullAmount(now.Gap)))
	out.Action = widgets.Action{ID: "receipt", Label: kit.Msg("web.categories.uneven.open"), Href: pageOf("/transactions", "open", now.ID)}
	return out
}
