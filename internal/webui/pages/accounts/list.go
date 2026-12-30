// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// found says what there is to list.
type found int

const (
	something found = iota
	nothingYet
	allArchived
	nothingOfMember
	onlyArchived // what the search found was put away
	noMatch
)

func (s sheet) found() found {
	switch {
	case s.Accounts == 0 && s.look.member != "":
		return nothingOfMember
	case s.Accounts == 0 && s.PutAway > 0:
		return allArchived
	case s.Accounts == 0:
		return nothingYet
	case len(s.Sides) == 0 && len(s.Archived) > 0:
		return onlyArchived
	case len(s.Sides) == 0:
		return noMatch
	}
	return something
}

// evidence is the picture, the tools, the accounts below them, and at the end those that were put away. The
// browser gets a turn before each list, so that a tap does not wait until all of them are drawn.
func (p *page) evidence(ctx context.Context, s rx.Getter[sheet]) h.Node {
	stage := design.NewStage(ctx, design.StageOptions{Initial: 1})
	list := []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return s(t).CanSearch || s(t).canGroup() && !p.phone(t) }, func(ctx context.Context) h.Node { return p.tools(ctx, s) })
		},
		func(context.Context) h.Node { return p.inUse(s, stage) },
	}
	return h.Fragment(stage.Listeners(), design.Stacked(ctx,
		func(context.Context) h.Node { return p.held(s) },
		func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Common: kit.Common{Attrs: []h.Item{h.Ref(p.around)}}, Items: list})
		},
		func(ctx context.Context) h.Node {
			return stage.Wrap(ctx, putAwayStep, 0, func(context.Context) h.Node { return p.putAway(s) })
		},
	))
}

// putAwayStep is the step of the archived accounts. What a person has and what they owe are the two before it.
const putAwayStep = 3

// putAway are the archived accounts.
func (p *page) putAway(s rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(s(t).Archived) > 0 }, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Title: kit.Msg("web.accounts.archived"), Rows: func(t *rx.Track) []design.Row {
			now := s(t)
			out := make([]design.Row, len(now.Archived))
			for i, row := range now.Archived {
				out[i] = p.row(ctx, now, row)
			}
			return out
		}})
	})
}

// tools choose how the accounts are put together, and find one of many. On a phone the first is in
// the menu of the page, so that the accounts come sooner.
func (p *page) tools(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Between: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return s(t).canGroup() && !p.phone(t) }, func(ctx context.Context) h.Node { return p.groupings(ctx, s) })
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return s(t).CanSearch }, func(ctx context.Context) h.Node {
				return design.Filters(ctx, p.rc, design.FiltersOpts{Search: kit.Msg("web.accounts.find"), KeepSearch: true})
			})
		},
	}})
}

func (p *page) groupings(ctx context.Context, s rx.Getter[sheet]) h.Node {
	chosen := rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(string(s(t).By)) })
	shape := func(t *rx.Track) string {
		var keys []string
		for _, by := range s(t).Ways {
			keys = append(keys, string(by))
		}
		return strings.Join(keys, ",")
	}
	return h.WithContext(ctx, h.Key(shape, func(ctx context.Context, keys string) h.Node {
		return design.Segmented(ctx, kit.SegmentedOpts{
			Common: kit.Common{ID: "view"}, Label: kit.Msg("web.accounts.view"), Value: chosen,
			Options:  design.WordOptions("web.accounts.view.", strings.Split(keys, ",")...),
			OnChange: p.groupBy,
		})
	}))
}

// canGroup reports whether there is a choice of how to put the accounts together. With one way only there is nothing to
// choose.
func (s sheet) canGroup() bool { return s.Accounts > 0 && len(s.Ways) > 1 }

func (p *page) groupBy(by string) {
	design.SetWord(p.rc, viewKey, by)
	p.folds.Queue(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.SetGrouping(ctx, accounts.Grouping(by))
	}})
}

// groupingEntries are the same choice in the menu of the page.
func (p *page) groupingEntries(s sheet) []widgets.MenuEntry {
	out := []widgets.MenuEntry{{Heading: true, Label: kit.Msg("web.accounts.view")}}
	for _, by := range s.Ways {
		out = append(out, widgets.MenuEntry{
			ID: "by-" + string(by), Label: kit.Msg("web.accounts.view." + string(by)), Radio: true, Checked: rx.Const(s.By == by),
			OnSelect: func() { p.groupBy(string(by)) },
		})
	}
	return out
}

// shape decides which view stands on the page. While it stays the same, the view is only updated.
type shape struct {
	found          found
	member, search string
	archived       bool
	sides          int
	first          accounts.SideKind
}

func (s sheet) shape() shape {
	out := shape{found: s.found(), sides: len(s.Sides)}
	switch out.found {
	case nothingOfMember:
		out.member = s.member()
	case allArchived:
		out.archived = s.look.archived
	case noMatch:
		out.search = s.look.search
	case something:
		out.first = s.Sides[0].Kind
	}
	return out
}

// inUse lists the accounts, or says why there is nothing to list. What is owned and what is owed
// stand next to each other where there is room, as in a ledger.
func (p *page) inUse(s rx.Getter[sheet], stage *design.Stage) h.Node {
	return h.Key(func(t *rx.Track) shape { return s(t).shape() }, func(ctx context.Context, now shape) h.Node {
		switch now.found {
		case something:
		case onlyArchived:
			return h.Fragment() // the list of those follows
		default:
			return p.nothing(ctx, now)
		}
		items := make([]widgets.GridItem, now.sides)
		for i := range items {
			side := func(t *rx.Track) accounts.Side {
				if sides := s(t).Sides; i < len(sides) {
					return sides[i]
				}
				return accounts.Side{}
			}
			items[i] = widgets.GridItem{Body: func(ctx context.Context) h.Node {
				return stage.Wrap(ctx, i+1, 0, func(ctx context.Context) h.Node { return p.side(ctx, s, side) })
			}}
		}
		return widgets.Grid(ctx, widgets.GridOpts{Columns: now.sides, Gap: widgets.GapLG, Items: items})
	})
}

func (p *page) nothing(ctx context.Context, now shape) h.Node {
	o := widgets.EmptyOpts{HeadingLevel: 2}
	switch now.found {
	case noMatch:
		o.Title = kit.Msg("web.accounts.find.none", i18n.Str("text", now.search))
		o.Actions = []widgets.Action{{ID: "clear", Label: kit.Msg("web.accounts.find.clear"), Variant: kit.Secondary, OnClick: func() { design.SetWord(p.rc, design.SearchKey, "") }}}
		return design.NothingFound(ctx, o)
	case nothingOfMember:
		o.Title = kit.Msg("web.accounts.member.none", design.Named("member", now.member))
		o.Actions = []widgets.Action{{ID: "everyone", Label: kit.Msg("web.accounts.member.all"), Variant: kit.Secondary, OnClick: func() { design.SetWord(p.rc, design.MemberKey, "") }}}
	case allArchived:
		o = p.emptyAccounts(true, true, now.archived)
	default:
		o = p.emptyAccounts(p.data.Peek().CanEdit, false, false)
	}
	return design.EmptyState(ctx, o)
}

func (p *page) emptyAccounts(canEdit, putAway, showArchived bool) widgets.EmptyOpts {
	o := widgets.EmptyOpts{HeadingLevel: 2}
	if putAway {
		o.Title = kit.Msg("web.accounts.archived.all")
		if !showArchived {
			o.Actions = []widgets.Action{{ID: "archived", Label: kit.Msg("web.accounts.archived.show"), Variant: kit.Secondary, OnClick: func() { design.SetWord(p.rc, archivedKey, "1") }}}
		}
		return o
	}
	o.Title = kit.Msg("web.accounts.empty.look")
	if canEdit {
		o.Title, o.Text = kit.Msg("web.accounts.empty.title"), kit.Msg("web.accounts.empty.text")
		o.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.accounts.add"), OnClick: func() { p.open(panel{verb: openVerb, id: design.OpenNew}) }}}
	}
	return o
}

func (p *page) side(ctx context.Context, s rx.Getter[sheet], side rx.Getter[accounts.Side]) h.Node {
	o := design.RowsOpts{
		Label: kit.Msg("web.accounts.title"), OnFold: p.fold, Pointed: p.pointed,
		Groups:      func(t *rx.Track) []design.Group { return p.groups(ctx, s(t), side(t)) },
		MissingSaid: func(t *rx.Track) bool { return s(t).saysRates(ctx) },
	}
	if kind := side(rx.Untracked()).Kind; kind != accounts.Everything {
		o.Title = kit.Fn(func(t *rx.Track) string { return i18n.T(ctx, "web.accounts."+string(kind)+whose(s(t))) })
		o.Total = func(t *rx.Track) *kernel.Total { return side(t).Total }
	}
	return design.Rows(ctx, o)
}

func (p *page) fold(id string, folded bool) {
	p.folds.Queue(design.RunOpts{Do: func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetFolded(ctx, id, folded) }})
}

func (p *page) groups(ctx context.Context, s sheet, side accounts.Side) []design.Group {
	out := make([]design.Group, len(side.Groups))
	for i, group := range side.Groups {
		total, note := subtotal(ctx, group)
		item := design.Group{ID: group.ID, Title: groupName(ctx, s.By, group), Total: total, Note: note, Folded: group.Folded}
		for _, row := range group.Rows {
			item.Rows = append(item.Rows, p.row(ctx, s, row))
		}
		if group.OwnGroupID != "" && s.CanEdit {
			at := panel{verb: openVerb, id: groupsID, sub: group.OwnGroupID}
			item.Action = &widgets.Action{ID: "edit-" + group.ID, Label: kit.Msg("web.accounts.entry.edit"), Variant: kit.Ghost, Href: at.href()}
			item.ActionLabel = kit.Msg("web.accounts.entry.editOf", design.Named("name", item.Title))
		}
		out[i] = item
	}
	return out
}

func groupName(ctx context.Context, by accounts.Grouping, group accounts.Group) string {
	switch {
	case group.Name != "":
		return group.Name
	case by == accounts.ByBank:
		return i18n.T(ctx, "web.accounts.bank.none")
	case by == accounts.ByGroup:
		return i18n.T(ctx, "web.accounts.group.none")
	}
	return i18n.T(ctx, "web.accounts.kind."+string(group.Kind))
}

// subtotal is the amount at the edge of a group and the line under its heading. Amounts in one
// foreign currency stay in it; several stand together in the household's own, with what they are
// made of below.
func subtotal(ctx context.Context, group accounts.Group) (*kernel.Total, string) {
	held := make([]string, len(group.Parts))
	for i, part := range group.Parts {
		held[i] = design.AmountText(part)
	}
	switch {
	case len(group.Parts) == 0:
		return nil, ""
	case group.Total == nil:
		return nil, i18n.T(ctx, "web.accounts.parts.noRate", i18n.Str("amounts", design.Listed(ctx, held)))
	case len(group.Parts) > 1:
		return group.Total, design.Listed(ctx, held)
	case group.Parts[0].Currency != group.Total.Amount.Currency:
		return &kernel.Total{Amount: group.Parts[0]}, about(ctx, group.Total.Amount)
	}
	return group.Total, ""
}
