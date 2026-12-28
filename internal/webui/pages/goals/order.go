// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// between separates the ids in the name of an order.
const between = "\n"

func orderOf(rows []goals.Ordered) string {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.GoalID
	}
	return strings.Join(ids, between)
}

// sequence is an order of goals that is tried before it is saved.
type sequence struct {
	first    []goals.Ordered
	ids      *rx.Signal[string]
	tried    *design.Data[[]goals.Ordered]
	saved    *rx.Signal[bool]
	command  *design.Command
	area     goals.API
	leave    func()
	startsAs *rx.Signal[string]
}

// ordering changes who gets money first. Each step shows at once what it means for every goal, and
// nothing is saved before the button is pressed.
func (p *page) ordering(ctx context.Context, first []goals.Ordered) h.Node {
	open := p.follow(ctx)
	s := &sequence{first: first, startsAs: rx.New(orderOf(first)), saved: rx.New(false), command: design.NewCommand(ctx), area: p.area, leave: p.close}
	s.ids = rx.New(s.startsAs.Peek())
	rx.WatchSync(ctx, func(t *rx.Track) { s.keepUp(orderOf(open(t).order)) })
	s.tried = design.ReadBy(ctx, s.ids.Get, func(ctx context.Context, ids string) ([]goals.Ordered, error) {
		return p.area.Order(ctx, strings.Split(ids, between))
	})
	design.GuardDirty(ctx, func(t *rx.Track) bool { return s.changed(t) && !s.saved.Get(t) })
	return stacked(ctx, said(ctx, kit.Msg("web.goals.order.text")), func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.goals.order"), Plain: true, Rows: func(t *rx.Track) []design.Row { return s.rows(ctx, t) }})
	}, s.buttons)
}

func (s *sequence) changed(t *rx.Track) bool { return s.ids.Get(t) != s.startsAs.Get(t) }

// keepUp takes over another order, unless somebody has begun one of their own: then goals that came since
// stand at its end, and those that are gone leave it.
func (s *sequence) keepUp(newest string) {
	if newest == s.startsAs.Peek() {
		return
	}
	ids := strings.Split(newest, between)
	if s.changed(rx.Untracked()) {
		mine := slices.DeleteFunc(strings.Split(s.ids.Peek(), between), func(id string) bool { return !slices.Contains(ids, id) })
		for _, id := range ids {
			if !slices.Contains(mine, id) {
				mine = append(mine, id)
			}
		}
		ids = mine
	}
	s.startsAs.Set(newest)
	s.ids.Set(strings.Join(ids, between))
}

func (s *sequence) rows(ctx context.Context, t *rx.Track) []design.Row {
	now, ok := s.tried.Get(t)
	if !ok {
		now = s.first
	}
	out := make([]design.Row, len(now))
	for i, row := range now {
		out[i] = orderRow(ctx, row)
		step := func(id string, by int, there bool) widgets.Action {
			return widgets.Action{ID: id, Label: kit.Msg("web.goals.order." + id), Variant: kit.Ghost, Disabled: rx.Const(!there), OnClick: func() { s.move(ctx, row, by) }}
		}
		out[i].Actions = []widgets.Action{step("up", -1, i > 0), step("down", 1, i < len(now)-1)}
		out[i].ActionLabels = []kit.Text{
			kit.Msg("web.goals.order.up.label", with("goal", row.Goal)),
			kit.Msg("web.goals.order.down.label", with("goal", row.Goal)),
		}
	}
	return out
}

// move gives a goal the place of its neighbour, and says so to whoever cannot see it.
func (s *sequence) move(ctx context.Context, row goals.Ordered, by int) {
	ids := strings.Split(s.ids.Peek(), between)
	from := slices.Index(ids, row.GoalID)
	to := from + by
	if from < 0 || to < 0 || to >= len(ids) {
		return
	}
	ids[from], ids[to] = ids[to], ids[from]
	s.ids.Set(strings.Join(ids, between))
	a11y.Announce(ctx, i18n.T(ctx, "web.goals.order.place", with("goal", row.Goal), i18n.Int("place", to+1), design.Count("count", len(ids))), a11y.Polite)
}

func (s *sequence) save() {
	s.command.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return s.area.SetOrder(ctx, strings.Split(s.ids.Peek(), between))
		},
		Done: kit.Msg("web.goals.order.saved"), Then: func(kernel.Receipt) { s.saved.Set(true); s.leave() },
	})
}

func (s *sequence) buttons(ctx context.Context) h.Node {
	same := func(t *rx.Track) bool { return !s.changed(t) }
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "save-order", Disabled: same}, Label: kit.Msg("web.goals.order.save"), Busy: s.command.IsBusy, OnClick: s.save})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "leave-order", Disabled: s.command.IsBusy}, Label: kit.Msg("web.cancel"), Variant: kit.Ghost, OnClick: s.leave})
		},
	}})
}

// orderRow is a goal with the month it is reached in, and the one of today's order when that differs.
func orderRow(ctx context.Context, row goals.Ordered) design.Row {
	month := func(day string) string {
		if day == "" {
			return i18n.T(ctx, "web.goals.order.never")
		}
		return day
	}
	out := design.Row{ID: row.GoalID, Title: row.Goal, Reading: month(monthOf(row.Finish))}
	switch {
	case row.ToGo != nil && row.Monthly != nil:
		out.Detail = i18n.T(ctx, "web.goals.order.row", with("amount", textOf(row.ToGo)), with("month", textOf(row.Monthly)))
	case row.ToGo != nil:
		out.Detail = i18n.T(ctx, "web.goals.row.toGo", with("amount", textOf(row.ToGo)))
	}
	if row.Changed {
		out.Note = i18n.T(ctx, "web.goals.order.was", with("month", month(monthOf(row.Was))))
	}
	return out
}
