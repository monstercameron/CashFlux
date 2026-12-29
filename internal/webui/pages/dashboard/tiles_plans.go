// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (p *home) tasksTile(ctx context.Context) design.Tile {
	tasks := figures(p, func(tiles dashboard.Tiles) *dashboard.Tasks { return tiles.Tasks })
	return design.Tile{
		Title: kit.Msg("web.dashboard.todo.title"), Link: p.leadsTo(ctx, "web.dashboard.todo.all", "/todo"),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Tasks != nil && s.Tiles.Tasks.Open == 0 }, text: always("web.dashboard.todo.none"),
			add: "web.dashboard.todo.add", href: "/todo?open=new",
		}),
		Says: func(t *rx.Track) *design.Sentence {
			open, late := tasks(t).Open, tasks(t).Late
			says := design.SayCount("web.dashboard.todo.open", open, design.Figure("open", design.CountText(open), design.Plain))
			if late > 0 {
				says = design.SayCount("web.dashboard.todo.late", late, design.Figure("late", design.CountText(late), design.Bad), design.Word("open", design.CountText(open)))
			}
			return &says
		},
		Body: func(ctx context.Context) h.Node { return p.rows(ctx, "web.dashboard.todo.title", p.taskRows) },
	}
}

func (p *home) taskRows(ctx context.Context, s sheet) []design.Row {
	if s.Tiles.Tasks == nil {
		return nil
	}
	rows := make([]design.Row, len(s.Tiles.Tasks.Rows))
	for i, task := range s.Tiles.Tasks.Rows {
		rows[i] = design.Row{ID: task.ID, Title: task.Title, Href: s.address(readTodo, task.ID)}
		if !task.Due.IsZero() {
			day := design.Fact{Text: design.DayAlone(ctx, task.Due, s.Today)}
			if task.Late {
				day = wasDue(ctx, s, task.Due)
			}
			rows[i].Facts = []design.Fact{day}
		}
		if s.CanEdit && p.others.Tasks != nil {
			rows[i].Tick = &design.Tick{
				Label: i18n.T(ctx, "web.dashboard.todo.tick", design.Named("task", task.Title)),
				Set:   func(bool) { p.completeTask(task.ID) },
			}
		}
	}
	return rows
}

func (p *home) goalsTile(ctx context.Context) design.Tile {
	goals := figures(p, func(tiles dashboard.Tiles) *dashboard.Goals { return tiles.Goals })
	return design.Tile{
		Title: kit.Msg("web.dashboard.goals.title"),
		Link: p.leadsToAll(ctx, "web.dashboard.goals.all", "/goals", func(tiles dashboard.Tiles) (all, shown int) {
			if tiles.Goals == nil {
				return 0, 0
			}
			return tiles.Goals.Total, len(tiles.Goals.Rows)
		}),
		Empty: p.empty(emptyTile{
			when: func(s sheet) bool { return s.Tiles.Goals != nil && s.Tiles.Goals.Total == 0 }, text: always("web.dashboard.goals.none"),
			add: "web.dashboard.goals.add", href: "/goals?open=new",
		}),
		Says: func(t *rx.Track) *design.Sentence {
			g := goals(t)
			if g.Counted == 0 && len(g.Unknown) > 0 {
				says := design.SayCount("web.dashboard.goals.noneCounted", len(g.Unknown))
				return &says
			}
			if g.Counted == 0 && g.Paused > 0 {
				says := design.SayCount("web.dashboard.goals.allPaused", g.Paused)
				return &says
			}
			says := design.SayCount("web.dashboard.goals.says", g.Counted, design.Figure("good", design.CountText(g.OnTrack), design.Plain))
			return &says
		},
		Body: func(ctx context.Context) h.Node {
			return h.Fragment(p.rows(ctx, "web.dashboard.goals.title", goalRows),
				line(ctx, func(t *rx.Track) *design.Sentence { return sayGoalsExcluded(ctx, goals(t)) }))
		},
	}
}

func sayGoalsExcluded(ctx context.Context, g dashboard.Goals) *design.Sentence {
	if len(g.Unknown) == 0 {
		return nil
	}
	names := design.Word("goals", design.Listed(ctx, g.Unknown))
	if len(g.UnknownCurrencies) == 0 {
		says := design.SayCount("web.dashboard.goals.excludedNoCur", len(g.Unknown), names)
		return &says
	}
	says := design.SayCount("web.dashboard.goals.excluded", len(g.Unknown), names, design.Word("currencies", design.Listed(ctx, g.UnknownCurrencies)))
	return &says
}

func goalRows(ctx context.Context, s sheet) []design.Row {
	if s.Tiles.Goals == nil {
		return nil
	}
	rows := make([]design.Row, len(s.Tiles.Goals.Rows))
	for i, goal := range s.Tiles.Goals.Rows {
		row := design.Row{ID: goal.ID, Title: goal.Name, Href: s.address("/goals?open=", goal.ID)}
		if goal.Unknown {
			row.Note = i18n.T(ctx, "web.dashboard.goals.unknown")
			rows[i] = row
			continue
		}
		row.Meter, row.Reading = &design.Meter{Percent: goal.Percent}, i18n.T(ctx, "web.dashboard.percent", i18n.Int("percent", goal.Percent))
		if goal.Reached {
			row.Reading, row.Tone, row.Meter.Tone = i18n.T(ctx, "web.dashboard.goals.reached"), design.Good, design.Good
		}
		if goal.Paused {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.dashboard.goals.paused")})
		}
		if goal.Financial {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.dashboard.goals.of",
				i18n.Str("saved", design.FullAmount(goal.Saved)), i18n.Str("target", design.FullAmount(goal.Target)))})
		}
		if !goal.Month.IsZero() {
			row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.dashboard.goals.by", i18n.Str("month", design.Month(goal.Month)))})
		}
		rows[i] = row
	}
	return rows
}
