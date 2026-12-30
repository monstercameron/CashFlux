// SPDX-License-Identifier: MIT

package activity

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// change shows one change: who did it, what it changed and what came after it.
func (p *history) change(ctx context.Context, now rx.Getter[activity.Details]) h.Node {
	// The buttons depend on these. Everything else follows the data by itself.
	type buttons struct {
		state    activity.State
		open     activity.Ref
		reversed string
	}
	return h.Key(func(t *rx.Track) buttons { d := now(t); return buttons{d.Change.State, d.Open, d.Reversed} }, func(ctx context.Context, b buttons) h.Node {
		o := design.RecordOpts{
			Answer: func(t *rx.Track) []design.Sentence { return told(ctx, now(t)) },
			Sections: []design.Section{
				{Title: kit.Msg("web.activity.open.fields"), When: func(t *rx.Track) bool { d := now(t); return len(d.Fields)+d.OtherFields > 0 }, Body: changedFields(now)},
				{Title: kit.Msg("web.activity.open.also"), When: func(t *rx.Track) bool { d := now(t); return len(d.Records)+d.MoreRecords > 0 }, Body: changedRecords(now)},
				{Title: kit.Msg("web.activity.open.later"), When: func(t *rx.Track) bool { return len(now(t).Later) > 0 }, Body: func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.activity.open.later"), Plain: true, Rows: func(t *rx.Track) []design.Row {
						return lines(ctx, now(t).Later, now(t).Today, true)
					}})
				}},
			},
		}
		if text := undoText(b.state); !text.Zero() {
			o.Main = &widgets.Action{ID: "record-undo", Label: text, Href: "?" + undoKey + "=" + url.QueryEscape(now(rx.Untracked()).Change.ID)}
		}
		if b.reversed != "" {
			o.Actions = append(o.Actions, widgets.Action{ID: "record-reversed", Label: kit.Msg("web.activity.open.reversed"), Href: openAddress(b.reversed)})
		}
		if href := recordAddress(b.open); href != "" {
			o.Actions = append(o.Actions, widgets.Action{ID: "record-open", Label: kit.Msg("web.activity.go." + string(b.open.Kind)), Href: href})
		}
		return design.Record(ctx, o)
	})
}

func openAddress(id string) string { return "?" + design.OpenKey + "=" + url.QueryEscape(id) }

// homes are the pages that open a record by its id.
var homes = map[activity.Kind]string{
	activity.Transaction: "/transactions", activity.Account: "/accounts", activity.Bill: "/recurring", activity.Budget: "/budgets",
	activity.Goal: "/goals", activity.ToDo: "/todo", activity.Event: "/events", activity.Category: "/categories",
	activity.Rule: "/rules", activity.File: "/artifacts", activity.Member: "/household",
}

func recordAddress(ref activity.Ref) string {
	if home := homes[ref.Kind]; home != "" && ref.ID != "" {
		return home + openAddress(ref.ID)
	}
	return ""
}

// told says who did it and when, and what became of it.
func told(ctx context.Context, d activity.Details) []design.Sentence {
	change := d.Change
	var out []design.Sentence
	if !change.Day.IsZero() {
		out = append(out, tell(ctx, "web.activity.open.by"+dotted(string(change.Source)), change.By, change.At, change.Day, d.Today))
	}
	if change.Undone != nil {
		out = append(out, tell(ctx, "web.activity.open.undone", change.Undone.By, change.Undone.At, change.Undone.Day, d.Today))
	}
	if change.State != activity.Possible && change.State != activity.Undone {
		out = append(out, stays(ctx, change)...)
	}
	return out
}

// tell is a sentence about somebody who did something on some day, and at what time if that is known.
func tell(ctx context.Context, key string, by activity.Person, at, day, today time.Time) design.Sentence {
	if own := personal(key, by); Copy.Messages[own] != "" {
		key = own
	}
	when := design.Day(ctx, day, today)
	if !at.IsZero() {
		when = i18n.T(ctx, "web.activity.open.when", i18n.Str("day", when), i18n.Str("time", design.Clock(ctx, at)))
	}
	return design.Say(key, design.Word("name", by.Name), design.Word("when", when))
}

// stays says why a change cannot be taken back, and what to do instead if there is something.
func stays(ctx context.Context, change activity.Change) []design.Sentence {
	key := "web.activity.state." + string(change.State)
	if own := key + "." + change.Command; (change.State == activity.Fixed || change.State == activity.UndoneForGood) && Copy.Messages[own] != "" {
		key = own
	}
	out := []design.Sentence{design.Say(key)}
	if change.Final != "" {
		out = append(out, design.Written(design.Word("why", design.Use(ctx).Notices([]kernel.Notice{{Code: change.Final}}))))
	}
	return out
}

func dotted(word string) string {
	if word == "" {
		return ""
	}
	return "." + word
}

func changedFields(now rx.Getter[activity.Details]) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return design.Rewritten(ctx, func(t *rx.Track) string { d := now(t); return fmt.Sprint(d.Fields, d.OtherFields) }, func(ctx context.Context) h.Node {
			d := now(rx.Untracked())
			write := func(now, before string) string {
				return i18n.T(ctx, "web.activity.open.was", i18n.Str("value", now), i18n.Str("before", before))
			}
			switch d.Change.Action {
			case activity.Added:
				write = func(now, _ string) string { return now }
			case activity.Removed:
				write = func(_, before string) string { return before }
			}
			return h.Fragment(fieldList(ctx, d.Fields, write), rest(ctx, "web.activity.open.other", d.OtherFields))
		})
	}
}

func changedRecords(now rx.Getter[activity.Details]) func(context.Context) h.Node {
	return func(ctx context.Context) h.Node {
		return h.Fragment(
			design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.activity.open.also"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				d := now(t)
				rows := make([]design.Row, len(d.Records))
				for i, item := range d.Records {
					rows[i] = design.Row{ID: string(item.Kind) + " " + item.ID, Title: item.Name, Detail: ofKind(ctx, item.Action, item.Kind, 1)}
					if len(item.Fields) > 0 {
						rows[i].Note = fieldLine(ctx, item.Fields[0], item.Action, 0)
					}
				}
				return rows
			}}),
			h.Key(func(t *rx.Track) int { return now(t).MoreRecords }, func(ctx context.Context, more int) h.Node {
				return rest(ctx, "web.activity.open.rest", more)
			}))
	}
}

// rest says how much is not listed, if anything is.
func rest(ctx context.Context, key string, count int) h.Node {
	if count == 0 {
		return h.Fragment()
	}
	return h.P(ds.Muted, h.T(i18n.Plural(ctx, key, float64(count), i18n.Str("count", design.Decimal(int64(count), 0)))))
}

// lines are changes in a drawer. They can be from any day, so each says which.
func lines(ctx context.Context, changes []activity.Change, today time.Time, linked bool) []design.Row {
	out := make([]design.Row, len(changes))
	for i, change := range changes {
		out[i] = line(ctx, change, moment(ctx, change, today))
		if linked {
			out[i].Href = openAddress(change.ID)
		}
	}
	return out
}

// moment says when a change was made, as far as that is known.
func moment(ctx context.Context, change activity.Change, today time.Time) string {
	switch {
	case !change.At.IsZero():
		return design.Moment(ctx, change.At, today)
	case !change.Day.IsZero():
		return design.DayAlone(ctx, change.Day, today)
	}
	return ""
}
