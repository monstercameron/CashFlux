// SPDX-License-Identifier: MIT

package admin

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// waiting lists the devices that ask for access. A request ends after a few minutes, so its row
// says when: the page does not ask again by itself, and an old list is still true that way.
func waiting(ctx context.Context, overview rx.Getter[admin.Overview]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.admin.waiting"), Groups: func(t *rx.Track) []design.Group {
		now := overview(t).Waiting
		if now == nil {
			return nil
		}
		group := design.Group{ID: "waiting", Title: i18n.T(ctx, "web.admin.waiting"), Note: i18n.T(ctx, "web.admin.waiting.note"), Count: now.Count}
		for _, request := range now.Requests {
			group.Rows = append(group.Rows, asking(ctx, request))
		}
		// The kernel names the ones that end first. The console has the rest.
		if to := console(overview(t)); len(now.Requests) < now.Count && len(to) > 0 {
			group.More = &to[0]
			group.More.Label, group.More.Variant = kit.Msg("web.admin.waiting.all"), kit.Ghost
		}
		return []design.Group{group}
	}})
}

func asking(ctx context.Context, request admin.Request) design.Row {
	name := request.Name
	if name == "" {
		name = i18n.T(ctx, "web.admin.waiting.unnamed")
	}
	return design.Row{ID: request.ID, Title: name, Facts: []design.Fact{
		{Text: i18n.T(ctx, "web.admin.waiting.asked", i18n.Str("time", design.Clock(ctx, request.Asked)))},
		{Text: i18n.T(ctx, "web.admin.waiting.ends", i18n.Str("time", design.Clock(ctx, request.Ends)))},
	}}
}
