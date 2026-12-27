// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// look lists everything that deserves a look, and lets people choose what does.
func (p *home) look(ctx context.Context) h.Node {
	none := design.Field(p.data, func(s sheet) bool { return len(s.Needs) == 0 })
	return stack(ctx,
		func(ctx context.Context) h.Node {
			return h.IfElse(none,
				func(ctx context.Context) h.Node { return h.P(kit.Msg("web.dashboard.look.none").Node(ctx)) },
				func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.dashboard.look.title"), Limit: maxLooked,
						MoreText: func(_ string, count int) string { return plural(ctx, "web.dashboard.look.more", count) },
						Groups:   design.Field(p.data, func(s sheet) []design.Group { return p.needGroups(ctx, s) })})
				})
		},
		func(ctx context.Context) h.Node {
			mount := kit.DisclosureEager
			if design.NewStage(ctx, design.StageOptions{}).Enabled() {
				mount = kit.DisclosureLazyOnce
			}
			return kit.Disclosure(ctx, kit.DisclosureOpts{Summary: kit.Msg("web.dashboard.look.choose"), Quiet: true, Mount: mount, Body: p.lookChoices})
		})
}

// needGroups keeps chores apart from money.
func (p *home) needGroups(ctx context.Context, s sheet) []design.Group {
	money := design.Group{ID: "money", Title: i18n.T(ctx, "web.dashboard.look.money")}
	house := design.Group{ID: "house", Title: i18n.T(ctx, "web.dashboard.look.house")}
	for _, need := range s.Needs {
		group := &money
		if need.Household {
			group = &house
		}
		group.Rows = append(group.Rows, p.needRow(ctx, s, need))
	}
	return slices.DeleteFunc([]design.Group{money, house}, func(g design.Group) bool { return len(g.Rows) == 0 })
}

// lookChoices are the kinds of things that are listed. Each press is saved at once.
func (p *home) lookChoices(ctx context.Context) h.Node {
	choose := func(change func(*dashboard.NeedOptions)) {
		options := p.data.Peek().board.NeedOptions()
		change(&options)
		p.configure(dashboard.TileAttention, "web.dashboard.look.saved", options.Settings())
	}
	kind := func(label string, of func(*dashboard.NeedOptions) *bool) func(context.Context) h.Node {
		return func(ctx context.Context) h.Node {
			return p.toggle(ctx, label, func(s sheet) bool { o := s.board.NeedOptions(); return *of(&o) },
				func(on bool) { choose(func(o *dashboard.NeedOptions) { *of(o) = on }) })
		}
	}
	return stack(ctx,
		kind("web.dashboard.look.bills", func(o *dashboard.NeedOptions) *bool { return &o.Bills }),
		kind("web.dashboard.look.budgets", func(o *dashboard.NeedOptions) *bool { return &o.Budgets }),
		kind("web.dashboard.look.balances", func(o *dashboard.NeedOptions) *bool { return &o.Balances }),
		kind("web.dashboard.look.tasks", func(o *dashboard.NeedOptions) *bool { return &o.Tasks }),
		kind("web.dashboard.look.unfinished", func(o *dashboard.NeedOptions) *bool { return &o.Unfinished }),
		func(ctx context.Context) h.Node {
			return p.number(ctx, "web.dashboard.look.within",
				[]choice{{3, "web.dashboard.look.3"}, {7, "web.dashboard.look.7"}, {14, "web.dashboard.look.14"}},
				func(s sheet) int { return s.board.NeedOptions().BillDays },
				func(days int) { choose(func(o *dashboard.NeedOptions) { o.BillDays = days }) })
		})
}
