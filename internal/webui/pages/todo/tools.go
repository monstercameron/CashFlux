// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// tools choose the shape of the list and what is in it. The search has a line of its own, because
// on a tablet it does not fit beside the views.
func (p *todo) tools(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		p.views,
		func(context.Context) h.Node {
			// It follows the data and not the address, so that a selection comes and goes with its list.
			return h.Key(func(t *rx.Track) bool { return s(t).look.layout == tasks.List }, func(ctx context.Context, listed bool) h.Node {
				found := design.Filters(ctx, p.rc, design.FiltersOpts{
					Search: kit.Msg("web.todo.search"), Filters: filters(listed), Views: p.saved(ctx),
					Matches: design.Field(p.data, func(s sheet) string { return plural(ctx, "web.todo.matches", s.Matching) }),
				})
				if !listed {
					return found
				}
				p.chosen = design.NewSelection(ctx, p.listed)
				return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Between: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
					func(context.Context) h.Node { return found }, p.chosen.Button,
				}})
			})
		},
	}})
}

// views switches between the list, the board and the calendar. The rest of the address stays: a
// person looks at the same to-dos in another way.
func (p *todo) views(ctx context.Context) h.Node {
	const list = "list"
	chosen := rx.New(list)
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(string(p.look(t).layout)) })
	return kit.Segmented(ctx, kit.SegmentedOpts{
		Common: kit.Common{ID: "view"}, Label: kit.Msg("web.todo.view"), Value: chosen,
		Options: options("web.todo.view.", list, "board", "calendar"),
		OnChange: func(layout string) {
			if layout == list {
				layout = ""
			}
			p.show(map[string]string{viewKey: layout, monthKey: "", dayKey: ""})
		},
	})
}

// options are choices whose last word of the copy key is their value.
func options(prefix string, values ...string) []kit.Option {
	out := make([]kit.Option, len(values))
	for i, value := range values {
		out[i] = kit.Option{Value: value, Label: kit.Msg(prefix + value)}
	}
	return out
}

// filters are the choices of the filter drawer. Only a list can be arranged.
func filters(listed bool) []design.Filter {
	filter := func(id, label, prefix string, values ...string) design.Filter {
		return design.Filter{ID: id, Label: kit.Msg(label), Options: rx.Const(options(prefix, values...))}
	}
	out := []design.Filter{
		filter(priorityKey, "web.todo.priority", "web.todo.level.", "any", "high", "medium", "low"),
		filter(aboutKey, "web.todo.about", "web.todo.about.", "any", "account", "budget", "goal", "payment", "nothing"),
	}
	if listed {
		out = append([]design.Filter{filter(byKey, "web.todo.by", "web.todo.by.", "day", "priority", "mine")}, out...)
	}
	return out
}

func (p *todo) saved(ctx context.Context) *design.ViewsOpts {
	change := func(done string, do func(context.Context) (kernel.Receipt, error)) {
		p.do.Run(design.RunOpts{Do: do, Done: kit.Lit(i18n.T(ctx, done))})
	}
	return &design.ViewsOpts{
		Active: design.Field(p.data, func(s sheet) string { return s.ActiveView }),
		Names: design.Field(p.data, func(s sheet) []string {
			names := make([]string, len(s.SavedViews))
			for i, view := range s.SavedViews {
				names[i] = view.Name
			}
			return names
		}),
		Choose: func(name string) {
			for _, view := range p.data.Peek().SavedViews {
				if view.Name == name {
					p.show(words(view.View))
				}
			}
		},
		Save: func(name string) {
			view := p.look(rx.Untracked()).view()
			change("web.todo.view.saved", func(ctx context.Context) (kernel.Receipt, error) { return p.area.SaveView(ctx, name, view) })
		},
		Forget: func(name string) {
			change("web.todo.view.forgotten", func(ctx context.Context) (kernel.Receipt, error) { return p.area.RemoveView(ctx, name) })
		},
	}
}

// show changes what the page shows: an empty value takes a word out of the address. The new
// address takes the place of the one before, so that Back leaves the page instead of walking
// through every change.
func (p *todo) show(words map[string]string) {
	at := p.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for key, value := range words {
		if value == "" {
			query.Del(key)
		} else {
			query.Set(key, value)
		}
	}
	p.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithReplace(), router.WithScroll(false))
}

// subject is a chip that names the one record the page is about, because a link from that record
// led here. It takes the way back to all to-dos along.
func (p *todo) subject(ctx context.Context, s rx.Getter[sheet]) h.Node {
	about := func(t *rx.Track) string {
		switch shown := s(t); {
		case shown.look.linkID == "":
			return ""
		case shown.About == nil || shown.About.Missing:
			return i18n.T(ctx, "web.todo.fact.aboutGone")
		default:
			return i18n.T(ctx, "web.todo.fact.about", i18n.Str("name", shown.About.Name))
		}
	}
	return h.Key(about, func(ctx context.Context, text string) h.Node {
		if text == "" {
			return h.Fragment()
		}
		return h.Div(kit.Chip(ctx, kit.ChipOpts{Label: kit.Lit(text), Removable: true, OnRemove: func() { p.show(without(recordKeys()...)) }}))
	})
}
