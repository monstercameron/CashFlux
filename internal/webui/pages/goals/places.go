// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"net/url"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// loose names the group of money that is not tied to an account.
const loose = "loose"

// places lists the accounts with what goals have set aside in them.
func (p *page) places(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node { return p.back(ctx) },
		func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.goals.byAccount"), Groups: func(t *rx.Track) []design.Group {
				now := s(t)
				out := make([]design.Group, len(now.Places))
				for i, place := range now.Places {
					out[i] = p.place(ctx, now.Page, place)
				}
				return out
			}})
		},
	}})
}

// money says which accounts hold what is set aside, and what is free beside it. An account leads to
// its goals.
func (p *page) money(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.goals.money"), Title: kit.Msg("web.goals.money"), Limit: 5, Rows: func(t *rx.Track) []design.Row {
		places := s(t).Places
		out := make([]design.Row, len(places))
		for i, place := range places {
			held := i18n.Plural(ctx, "web.goals.money.goals", float64(len(place.Goals)), design.Count("count", len(place.Goals)))
			row := design.Row{ID: place.AccountID, Title: place.Account, Href: "?" + url.Values{accountKey: {place.AccountID}}.Encode(), Detail: held, Total: &place.Amount}
			if beside := standing(ctx, place); beside != "" {
				row.Detail = held + i18n.T(ctx, "web.goals.sep") + beside
			}
			if place.AccountID == "" {
				row.ID, row.Title, row.Href = loose, i18n.T(ctx, "web.goals.place.loose"), "?"+url.Values{groupKey: {byAccount}}.Encode()
			}
			out[i] = row
		}
		return out
	}})
}

// back leads from the accounts to the goals.
func (p *page) back(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Items: []func(context.Context) h.Node{func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "back"}, Label: kit.Msg("web.goals.back"), Variant: kit.Outline, OnClick: p.all})
	}}})
}

// all shows every goal again.
func (p *page) all() { p.put(map[string]string{groupKey: "", accountKey: ""}) }

func (p *page) place(ctx context.Context, s goals.Page, place goals.Place) design.Group {
	out := design.Group{ID: place.AccountID, Title: place.Account, Total: &place.Amount, Note: standing(ctx, place)}
	action, verb := "take", takeVerb
	if place.AccountID == "" {
		out.ID, out.Title = loose, i18n.T(ctx, "web.goals.place.loose")
		action, verb = "locate", locateVerb
	}
	for _, share := range place.Goals {
		row := design.Row{ID: share.GoalID, Title: share.Goal, Href: panel{verb: design.OpenKey, id: share.GoalID}.href(), Total: &kernel.Total{Amount: share.Amount}}
		if s.CanEdit {
			at := panel{verb: verb, id: share.GoalID, place: place.AccountID}
			row.Actions = []widgets.Action{{ID: action, Label: kit.Msg("web.goals." + action), Variant: kit.Ghost, OnClick: func() { p.show(at) }}}
			row.ActionLabels = []kit.Text{kit.Msg("web.goals."+action+".label", with("goal", share.Goal))}
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

// standing says what is left in an account beside the goals, or how much is missing.
func standing(ctx context.Context, place goals.Place) string {
	switch {
	case place.Over != nil:
		return i18n.T(ctx, "web.goals.place.over", with("amount", textOf(place.Over)))
	case place.Free != nil:
		return i18n.T(ctx, "web.goals.place.free", with("amount", textOf(place.Free)))
	}
	return ""
}

// nothing says why the list is empty and how to go on.
func (p *page) nothing(ctx context.Context, now shape) h.Node {
	o := widgets.EmptyOpts{HeadingLevel: 2}
	s := p.data.Peek()
	switch {
	case now.places && now.account == "":
		o.Title = kit.Msg("web.goals.empty.places")
		o.Actions = []widgets.Action{{ID: "all", Label: kit.Msg("web.goals.all"), Variant: kit.Secondary, OnClick: p.all}}
	case now.places:
		o.Title = kit.Msg("web.goals.empty.account")
		o.Actions = []widgets.Action{{ID: "all", Label: kit.Msg("web.goals.all"), Variant: kit.Secondary, OnClick: p.all}}
	case now.member != "":
		o.Title = kit.Msg("web.goals.empty.shared")
		for _, member := range s.Members {
			if member.ID == now.member {
				o.Title = kit.Msg("web.goals.empty.member", with("name", member.Name))
			}
		}
		o.Actions = []widgets.Action{{ID: "everyone", Label: kit.Msg("web.goals.everyone"), Variant: kit.Secondary, OnClick: func() { p.put(map[string]string{design.MemberKey: ""}) }}}
	case !now.canEdit:
		o.Title = kit.Msg("web.goals.empty.look")
	default:
		o.Title, o.Text = kit.Msg("web.goals.empty.title"), kit.Msg("web.goals.empty.text")
		o.Actions = append(o.Actions, widgets.Action{ID: "add", Label: kit.Msg("web.goals.add"), OnClick: func() { p.show(panel{verb: design.OpenKey, id: design.OpenNew}) }})
		for _, idea := range []goals.IdeaKind{goals.IdeaEmergency, goals.IdeaTrip, goals.IdeaBill} {
			name := i18n.T(ctx, "web.goals.idea."+string(idea))
			o.Actions = append(o.Actions, widgets.Action{ID: string(idea), Label: kit.Lit(name), Variant: kit.Outline, OnClick: func() {
				p.show(panel{verb: design.OpenKey, id: design.OpenNew, title: name})
			}})
		}
	}
	return design.EmptyState(ctx, o)
}
