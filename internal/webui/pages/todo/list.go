// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func sameIDs(a, b []string) bool { return slices.Equal(a, b) }

// found says what there is to show.
type found int

const (
	something found = iota
	nothingYet
	noMatch
)

func (s sheet) found() found {
	switch {
	case s.Matching > 0:
		return something
	case s.Standing == tasks.Empty && s.look.member == "":
		return nothingYet
	default:
		return noMatch
	}
}

// atFirst is how many to-dos a group shows until the person asks for the others. Sixty late ones
// must not hide what is due today.
const atFirst = 10

// shape is what decides which view stands on the page. While it stays the same, the view is
// only updated.
type shape struct {
	found  found
	layout tasks.Layout
	// search is what nothing was found for.
	search string
}

// evidence is the tools and below them the list, the board or the calendar, or why there is
// nothing in it.
func (p *todo) evidence(ctx context.Context, s rx.Getter[sheet]) h.Node {
	now := func(t *rx.Track) shape {
		out := shape{found: s(t).found(), layout: s(t).look.layout}
		if out.found == noMatch {
			out.search = s(t).look.search
		}
		return out
	}
	below := func(ctx context.Context) h.Node {
		return h.Key(now, func(ctx context.Context, now shape) h.Node {
			show := func(ctx context.Context) h.Node { return p.shown(ctx, now, s) }
			if now.layout == tasks.List {
				return p.withSuggestions(ctx, show)
			}
			return show(ctx)
		})
	}
	return h.IfElse(func(t *rx.Track) bool { return s(t).found() == nothingYet }, below, func(ctx context.Context) h.Node {
		// The browser gets a turn between the tools and the list, so that a tap does not wait for both.
		stage := design.NewStage(ctx, design.StageOptions{Initial: 1})
		return h.Fragment(stage.Listeners(), widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return p.tools(ctx, s) },
			func(ctx context.Context) h.Node { return p.subject(ctx, s) },
			func(ctx context.Context) h.Node { return stage.Wrap(ctx, 1, 0, below) },
		}}))
	})
}

func (p *todo) shown(ctx context.Context, now shape, s rx.Getter[sheet]) h.Node {
	switch {
	case now.found == nothingYet:
		return p.empty(ctx)
	case now.found == noMatch:
		return p.nothing(ctx, now.search)
	case now.layout == tasks.Board:
		return p.board(ctx, s)
	case now.layout == tasks.Calendar:
		return p.calendar(ctx, s)
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			base := rx.NewMemo(ctx, func(t *rx.Track) *[]design.Group {
				g := p.baseGroups(ctx, s(t))
				return &g
			})
			return design.Rows(ctx, design.RowsOpts{
				Label: kit.Msg("web.todo.title"), OnFold: p.fold, Selection: p.chosen, Limit: atFirst,
				Groups: func(t *rx.Track) []design.Group { return applyFolded(*base.Get(t), p.folded.Get(t)) },
			})
		},
		func(ctx context.Context) h.Node {
			members := func(t *rx.Track) []tasks.Target { now, _ := p.data.Get(t); return now.Members }
			return design.Anew(ctx, members, nil, func(ctx context.Context, members []tasks.Target) h.Node {
				return design.SelectionBar(ctx, p.chosen, p.bulk(ctx, members))
			})
		},
	}})
}

func (p *todo) empty(ctx context.Context) h.Node {
	if !p.data.Peek().CanEdit {
		return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.todo.empty.look"), HeadingLevel: 2})
	}
	return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.todo.empty.title"), Text: kit.Msg("web.todo.empty.text"), HeadingLevel: 2, Actions: []widgets.Action{
		{ID: "checklist", Label: kit.Msg("web.todo.list.title"), Variant: kit.Secondary, OnClick: func() { p.open(panel{openVerb, openChecklists}) }},
	}})
}

// nothing says that no to-do matches. What was searched for may be what the person wants to add.
func (p *todo) nothing(ctx context.Context, search string) h.Node {
	o := widgets.EmptyOpts{Title: kit.Msg("web.todo.none.title"), HeadingLevel: 2, Actions: []widgets.Action{
		{ID: "clear", Label: kit.Msg("web.todo.none.clear"), Variant: kit.Secondary, OnClick: p.clearFilters},
	}}
	if search != "" && p.data.Peek().CanEdit {
		o.Actions = append(o.Actions, widgets.Action{
			ID: "add", Label: kit.Msg("web.todo.none.add", i18n.Str("text", search)), Variant: kit.Ghost, OnClick: func() { p.add(search) },
		})
	}
	return design.NothingFound(ctx, o)
}

// baseGroups builds the sections with their rows once per sheet so folding or unfolding a group
// never rebuilds any rows.
func (p *todo) baseGroups(ctx context.Context, s sheet) []design.Group {
	out := make([]design.Group, 0, len(s.Sections))
	days := make(map[time.Time]string)
	for _, section := range s.Sections {
		if section.Count == 0 {
			continue
		}
		group := design.Group{ID: section.Key, Title: kit.Msg("web.todo.group." + section.Key).Resolve(ctx), Count: section.Count}
		group.Rows = p.rows(ctx, spot{sheet: s, group: section.Key, dated: section.Key == tasks.SectionToday, rows: section.Rows, days: days})
		switch {
		case section.Key == tasks.SectionLate && len(section.Rows) > 1 && s.CanEdit:
			ids := make([]string, len(section.Rows))
			for i, task := range section.Rows {
				ids[i] = task.ID
			}
			group.Action = &widgets.Action{ID: "today", Label: kit.Msg("web.todo.group.allToday"), Variant: kit.Ghost, OnClick: func() { p.reschedule(ctx, tasks.Today, ids...) }}
		case section.Key == tasks.SectionDone:
			group.Folded = !s.look.done
		}
		out = append(out, group)
	}
	return out
}

func applyFolded(base []design.Group, folded []string) []design.Group {
	if len(folded) == 0 {
		return base
	}
	out := slices.Clone(base)
	for i := range out {
		if out[i].ID != tasks.SectionDone && slices.Contains(folded, out[i].ID) {
			out[i].Folded = true
		}
	}
	return out
}

// fold closes or opens a group. What is done has its own word in the address, because opening it
// makes the kernel return them.
func (p *todo) fold(id string, folded bool) {
	if id == tasks.SectionDone {
		word := "1"
		if folded {
			word = ""
		}
		p.put(doneKey, word)
		return
	}
	ids := slices.DeleteFunc(slices.Clone(p.folded.Peek()), func(other string) bool { return other == id })
	if folded {
		ids = append(ids, id)
	}
	p.folded.Set(ids)
}

// put changes what the page shows. It takes the place of the address before, so that Back leaves
// the page instead of walking through every change.
func (p *todo) put(key, value string) {
	p.rc.SetQuery(key, value, router.WithReplace(), router.WithScroll(false))
}

// clearFilters shows everything again, arranged as it was.
func (p *todo) clearFilters() {
	p.show(without(append(recordKeys(), design.MemberKey, design.SearchKey, priorityKey, aboutKey)...))
}
