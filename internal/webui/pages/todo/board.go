// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// board shows the open to-dos by priority: side by side where there is room, and otherwise one
// priority at a time.
func (p *todo) board(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return h.IfElse(observers.MatchMedia(ctx, "(min-width: "+ds.Value("--fw-bp-split")+")"),
		func(ctx context.Context) h.Node { return p.lanes(ctx, s) },
		func(ctx context.Context) h.Node { return p.oneLane(ctx, s) })
}

// lanes are the three priorities side by side. A to-do changes lane with its menu: a row does not
// fit on a card of widgets.Board yet, see monstercameron/GoWebFrameWidgets#273.
func (p *todo) lanes(ctx context.Context, s rx.Getter[sheet]) h.Node {
	items := make([]widgets.GridItem, len(priorities))
	for i, priority := range priorities {
		key := string(priority)
		items[i] = widgets.GridItem{Body: func(ctx context.Context) h.Node {
			title := i18n.T(ctx, "web.todo.priority."+key)
			return design.Rows(ctx, design.RowsOpts{Label: kit.Lit(title), Limit: atFirst, Groups: func(t *rx.Track) []design.Group {
				lane := s(t).section(key)
				group := design.Group{ID: key, Title: title, Count: lane.Count, Rows: p.rows(ctx, spot{sheet: s(t), group: key, rows: lane.Rows})}
				if lane.Count == 0 {
					group.Note = i18n.T(ctx, "web.todo.board.empty")
				}
				return []design.Group{group}
			}})
		}}
	}
	return widgets.Grid(ctx, widgets.GridOpts{Columns: len(items), Gap: widgets.GapLG, Items: items})
}

// oneLane shows one priority, and the number of the others.
func (p *todo) oneLane(ctx context.Context, s rx.Getter[sheet]) h.Node {
	chosen := rx.New(string(firstLane(s(rx.Untracked()).Sections)))
	lane := func(t *rx.Track) tasks.Section { return s(t).section(chosen.Get(t)) }
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return design.Segmented(ctx, kit.SegmentedOpts{
				Common: kit.Common{ID: "lane"}, Label: kit.Msg("web.todo.board.lane"), Value: chosen, EqualWidth: true,
				OptionsFn: func(t *rx.Track) []kit.Option {
					var out []kit.Option
					for _, section := range s(t).Sections {
						if slices.Contains(priorities, tasks.Priority(section.Key)) {
							out = append(out, kit.Option{Value: section.Key, Label: kit.Msg("web.todo.board.count",
								i18n.Str("priority", i18n.T(ctx, "web.todo.priority."+section.Key)), i18n.Str("count", strconv.Itoa(section.Count)))})
						}
					}
					return out
				},
			})
		},
		func(context.Context) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return lane(t).Count == 0 },
				func(ctx context.Context) h.Node {
					return design.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.todo.board.empty"), HeadingLevel: 2, Compact: true})
				},
				func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.todo.title"), Limit: atFirst, Rows: func(t *rx.Track) []design.Row {
						section := lane(t)
						return p.rows(ctx, spot{sheet: s(t), group: section.Key, rows: section.Rows})
					}})
				})
		},
	}})
}

// section is one part of the list. It is empty when the view has no such part.
func (s sheet) section(key string) tasks.Section {
	for _, section := range s.Sections {
		if section.Key == key {
			return section
		}
	}
	return tasks.Section{Key: key}
}

// firstLane is the most important priority that has something in it.
func firstLane(sections []tasks.Section) tasks.Priority {
	for _, section := range sections {
		if section.Count > 0 && section.Key != tasks.SectionDone {
			return tasks.Priority(section.Key)
		}
	}
	return tasks.High
}
