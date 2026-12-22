// SPDX-License-Identifier: MIT

package todo

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// board shows the open to-dos of one priority at a time, and the number of the others.
func (p *todo) board(ctx context.Context, s rx.Getter[sheet]) h.Node {
	chosen := rx.New(string(firstLane(s(rx.Untracked()).Sections)))
	lane := func(t *rx.Track) tasks.Section {
		for _, section := range s(t).Sections {
			if section.Key == chosen.Get(t) {
				return section
			}
		}
		return tasks.Section{}
	}
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.Segmented(ctx, kit.SegmentedOpts{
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
					return widgets.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.todo.board.empty"), HeadingLevel: 2, Compact: true})
				},
				func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.todo.title"), Rows: func(t *rx.Track) []design.Row {
						section := lane(t)
						return p.rows(ctx, spot{sheet: s(t), group: section.Key, rows: section.Rows})
					}})
				})
		},
	}})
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
