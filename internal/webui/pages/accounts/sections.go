// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// quiet is a line of text that explains what is around it.
func quiet(text rx.Getter[string]) h.Node { return h.P(ds.Muted, h.Text(text)) }

func (p *page) soon(ctx context.Context, now rx.Getter[accounts.Details]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.accounts.soon"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				var out []design.Row
				for i, coming := range now(t).Soon {
					out = append(out, design.Row{ID: strconv.Itoa(i), Title: coming.Name, Total: &kernel.Total{Amount: coming.Amount}, Signed: true,
						Facts: []design.Fact{{Text: design.Day(ctx, coming.Day, p.today())}}})
				}
				return out
			}})
		},
		func(ctx context.Context) h.Node {
			return kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.accounts.soon.all"), Href: pageOf("/recurring", accountKey, now(rx.Untracked()).AccountID)})
		},
	}})
}

func (p *page) aside(ctx context.Context, now rx.Getter[accounts.Details]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.accounts.aside"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		var out []design.Row
		for i, aside := range now(t).Aside {
			row := design.Row{ID: strconv.Itoa(i), Title: aside.Name, Total: &kernel.Total{Amount: aside.Amount}}
			if aside.GoalID != "" {
				row.Href = pageOf("/goals", design.OpenKey, aside.GoalID)
			}
			out = append(out, row)
		}
		return out
	}})
}
