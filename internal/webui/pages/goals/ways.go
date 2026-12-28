// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// mostWays is how many goals the picture shows. The others stand in the list below it.
const mostWays = 8

// drawn returns the goals of the picture, in the order of the kernel: the ones about money whose
// amounts are known.
func (s sheet) drawn() []goals.Row {
	var out []goals.Row
	for _, group := range s.Groups {
		for _, row := range group.Rows {
			if row.Measure == goals.Money && row.Standing != goals.Unknown && row.Standing != goals.Finished && len(out) < mostWays {
				out = append(out, row)
			}
		}
	}
	return out
}

// moving reports that a goal gets money each month, so that an amount can be tried for it.
func moving(row goals.Row) bool {
	return row.Standing == goals.Late || row.Standing == goals.Behind || row.Standing == goals.NoDay || row.Standing == goals.OnTrack
}

// picture shows every goal as a way towards its day. Pressing one brings up its amount a month, and
// dragging that moves its end, and the ends of those that want the same money.
func (p *page) picture(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID: "goals", Title: kit.Fn(func(t *rx.Track) string { return message(ctx, s(t).drawn()) }),
		Picture: design.WaysPicture(design.WaysOpts{
			Today: func(t *rx.Track) time.Time { return s(t).Today }, Under: p.amounts, Photo: p.read,
			Ways: func(t *rx.Track) []design.Way { return p.ways(ctx, t, s(t)) },
		}),
		Choose: func(id string) {
			for _, row := range s(rx.Untracked()).drawn() {
				if row.ID == id && !moving(row) {
					p.openGoal(id)
					return
				}
			}
			p.put(map[string]string{tryKey: id, withKey: ""})
		},
		Note: func(t *rx.Track) []design.Sentence { return explained(s(t)) },
	})
}

// explained says how to read the picture, and only what can be seen in it.
func explained(s sheet) []design.Sentence {
	began, late := false, false
	for _, row := range s.drawn() {
		began = began || row.Expected > 0
		late = late || row.Standing == goals.Late || row.Standing == goals.Behind
	}
	out := []design.Sentence{design.Say("web.goals.ways.key")}
	if began {
		out = append(out, design.Say("web.goals.ways.steps"))
	}
	if late {
		out = append(out, design.Say("web.goals.ways.late"))
	}
	return out
}

// message says what the picture shows as a whole.
func message(ctx context.Context, rows []goals.Row) string {
	behind, going := 0, 0
	for _, row := range rows {
		if row.Standing == goals.Late || row.Standing == goals.Behind {
			behind++
		}
		if moving(row) {
			going++
		}
	}
	switch {
	case behind > 0:
		return i18n.Plural(ctx, "web.goals.ways.behind", float64(behind), design.Count("count", behind))
	case going > 0:
		return i18n.T(ctx, "web.goals.ways.fine")
	}
	return i18n.T(ctx, "web.goals.ways.rest")
}

func (p *page) ways(ctx context.Context, t *rx.Track, s sheet) []design.Way {
	rows := s.drawn()
	stop, tried := p.trial.trying(t)
	chosen := p.trial.of(t)
	out := make([]design.Way, len(rows))
	for i, row := range rows {
		way := design.Way{
			ID: row.ID, Name: row.Name, PhotoID: row.PhotoID, Note: progress(ctx, s.Page, row), Says: reading(ctx, s.Page, row), Tone: toneOf[row.Standing],
			From: row.Since, Day: row.Day, End: row.Finish, Percent: row.Percent, Done: row.Standing == goals.Reached, Waits: row.Standing == goals.Paused,
			Chosen: row.ID == chosen && moving(row),
		}
		if tried && moving(row) {
			way.Tried, way.Was, way.End = true, way.End, stop.Ends[row.ID]
		}
		if way.Waits {
			way.Says = i18n.T(ctx, "web.goals.ways.paused", with("day", design.Day(ctx, row.Reading.Day, s.Today)))
		}
		switch {
		case way.Done, way.Waits && way.End.IsZero():
		case way.End.IsZero():
			way.EndText, way.Ends = i18n.T(ctx, "web.goals.ways.never"), i18n.T(ctx, "web.goals.ways.neverEnds")
		default:
			month := with("month", monthOf(way.End))
			way.EndText, way.Ends = design.DateText(way.End, design.MonthAndYear), i18n.T(ctx, "web.goals.ways.ends", month)
		}
		out[i] = way
	}
	return out
}
