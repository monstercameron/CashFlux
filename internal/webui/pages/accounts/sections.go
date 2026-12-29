// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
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
						Facts: []design.Fact{p.dueFact(ctx, coming)}})
				}
				return out
			}})
		},
		func(ctx context.Context) h.Node {
			return kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.accounts.soon.all"), Href: pageOf("/recurring", accountKey, now(rx.Untracked()).AccountID)})
		},
	}})
}

// dueFact says when a payment is expected. The kernel keeps counting one that has not come, so a day
// that is past is said to be late.
func (p *page) dueFact(ctx context.Context, coming accounts.Coming) design.Fact {
	if coming.Late {
		return design.Fact{Text: i18n.T(ctx, "web.accounts.soon.late", i18n.Str("day", design.Day(ctx, coming.Day, p.today()))), Tone: design.Bad}
	}
	return design.Fact{Text: design.DayStarts(ctx, coming.Day, p.today())}
}

func (p *page) aside(ctx context.Context, now rx.Getter[accounts.Details]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.accounts.aside"), Plain: true, Rows: func(t *rx.Track) []design.Row {
		var out []design.Row
		for i, aside := range now(t).Aside {
			row := design.Row{ID: strconv.Itoa(i), Title: aside.Name, Total: &kernel.Total{Amount: aside.Amount}}
			switch waits := i18n.T(ctx, "web.accounts.aside.waits"); {
			case aside.GoalID != "":
				row.Href = pageOf("/goals", design.OpenKey, aside.GoalID)
			case row.Title == "":
				row.Title = waits
			default:
				row.Facts = append(row.Facts, design.Fact{Text: waits})
			}
			if aside.NoRate {
				row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.accounts.aside.noRate"), Tone: design.Watch})
			}
			out = append(out, row)
		}
		return out
	}})
}
