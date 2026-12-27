// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shape decides which view stands on the page. While it stays the same, the view is only updated.
type shape struct {
	places, empty   bool
	member, account string
	canEdit         bool
}

func (s sheet) shape() shape {
	out := shape{places: s.look.places, empty: len(s.Groups) == 0, canEdit: s.CanEdit, account: s.look.view.AccountID}
	if out.places {
		out.empty = len(s.Places) == 0
	}
	if out.empty {
		out.member = s.look.view.MemberID
	}
	return out
}

// evidence lists the goals, the accounts they are in, or says why there is nothing to list.
func (p *page) evidence(_ context.Context, s rx.Getter[sheet]) h.Node {
	return h.Key(func(t *rx.Track) shape { return s(t).shape() }, func(ctx context.Context, now shape) h.Node {
		switch {
		case now.empty:
			return p.nothing(ctx, now)
		case now.places:
			return p.places(ctx, s)
		}
		return p.register(ctx, s)
	})
}

// register is the picture, then what is asked about goals, then the goals that are not in it, then where the money is.
func (p *page) register(ctx context.Context, s rx.Getter[sheet]) h.Node {
	rest := func(t *rx.Track) []design.Group { return p.groups(ctx, s(t), p.folded.Get(t)) }
	part := func(when rx.Getter[bool], view func(context.Context) h.Node) func(context.Context) h.Node {
		return func(context.Context) h.Node { return h.If(when, view) }
	}
	return design.Stacked(ctx,
		part(func(t *rx.Track) bool { return len(s(t).drawn()) > 0 }, func(ctx context.Context) h.Node { return p.picture(ctx, s) }),
		part(func(t *rx.Track) bool { return len(s(t).asking()) > 0 }, func(ctx context.Context) h.Node { return p.questions(ctx, s) }),
		part(func(t *rx.Track) bool { return len(rest(t)) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.goals.title"), OnFold: p.fold, Groups: rest})
		}),
		part(func(t *rx.Track) bool { return len(s(t).Places) > 0 }, func(ctx context.Context) h.Node { return p.money(ctx, s) }),
	)
}

func (p *page) fold(id string, folded bool) {
	now := maps.Clone(p.folded.Peek())
	now[id] = folded
	p.folded.Set(now)
}

// isFolded says how a part of the list starts: what is reached is out of the way until asked for.
func isFolded(folds map[string]bool, kind goals.GroupKind) bool {
	if folded, chosen := folds[string(kind)]; chosen {
		return folded
	}
	return kind == goals.ReachedGroup
}

func (p *page) groups(ctx context.Context, s sheet, folds map[string]bool) []design.Group {
	var out []design.Group
	drawn := map[string]bool{}
	for _, row := range s.drawn() {
		drawn[row.ID] = true
	}
	for _, group := range s.Groups {
		group.Rows = slices.DeleteFunc(slices.Clone(group.Rows), func(row goals.Row) bool { return drawn[row.ID] })
		if len(group.Rows) == 0 {
			continue
		}
		item := design.Group{ID: string(group.Kind), Title: i18n.T(ctx, "web.goals.group."+string(group.Kind)), Folded: isFolded(folds, group.Kind)}
		if item.Folded {
			item.Count = len(group.Rows)
		}
		for _, row := range group.Rows {
			item.Rows = append(item.Rows, p.row(ctx, s.Page, row))
		}
		out = append(out, item)
	}
	return out
}

func (p *page) row(ctx context.Context, s goals.Page, row goals.Row) design.Row {
	out := design.Row{ID: row.ID, Title: row.Name, Href: panel{verb: design.OpenKey, id: row.ID}.href(), Detail: progress(ctx, s, row), Reading: reading(ctx, s, row), Tone: toneOf[row.Standing]}
	if row.Standing != goals.Unknown && row.Standing != goals.Finished {
		out.Meter = &design.Meter{Percent: row.Percent, Marker: row.Expected, Tone: toneOf[row.Standing]}
		if row.Expected > 0 {
			out.Meter.MarkerText = i18n.T(ctx, "web.goals.row.marker", i18n.Int("percent", row.Expected))
		}
	}
	if s.CanEdit {
		out.Actions, out.ActionLabels = p.quick(row)
	}
	return out
}

// toneOf colours what needs a look, and what is reached. The words say the same.
var toneOf = map[goals.Standing]design.Tone{goals.Late: design.Bad, goals.Behind: design.Watch, goals.Unknown: design.Watch, goals.Reached: design.Good}

// quick is the one press that a goal without money needs.
func (p *page) quick(row goals.Row) ([]widgets.Action, []kit.Text) {
	if row.Standing == goals.Reached || row.Standing == goals.Finished {
		return nil, nil
	}
	name := with("goal", row.Name)
	switch row.Measure {
	case goals.Once:
		return []widgets.Action{{ID: "done", Label: kit.Msg("web.goals.done"), Variant: kit.Ghost, OnClick: func() { p.setDone(row, true) }}},
			[]kit.Text{kit.Msg("web.goals.done.label", name)}
	case goals.Checks:
		return []widgets.Action{{ID: "check", Label: kit.Msg("web.goals.check"), Variant: kit.Ghost, OnClick: func() { p.checkIn(row.ID) }}},
			[]kit.Text{kit.Msg("web.goals.check.label", name)}
	}
	return nil, nil
}

func (p *page) setDone(row goals.Row, done bool) {
	said := kit.Msg("web.goals.done.saved", with("goal", row.Name))
	if !done {
		said = kit.Msg("web.goals.reopened", with("goal", row.Name))
	}
	p.run(func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetDone(ctx, row.ID, done) }, said)
}

func (p *page) checkIn(id string) {
	p.run(func(ctx context.Context) (kernel.Receipt, error) { return p.area.CheckIn(ctx, id) }, kit.Msg("web.goals.check.saved"))
}

// progress says how far a goal is and by when it should be there.
func progress(ctx context.Context, s goals.Page, row goals.Row) string {
	switch {
	case row.Standing == goals.Unknown:
		return i18n.T(ctx, "web.goals.row.rate", with("currencies", strings.Join(row.Missing, i18n.T(ctx, "web.goals.sep"))))
	case row.Measure == goals.Once:
		if row.Day.IsZero() {
			return ""
		}
		return i18n.T(ctx, "web.goals.row.day", with("day", design.Day(ctx, row.Day, s.Today)))
	case row.Measure != goals.Money:
		key := "web.goals.row." + string(row.Measure)
		if !row.Day.IsZero() {
			key += ".day"
		}
		return i18n.Plural(ctx, key, float64(row.Count), design.Count("done", row.Done), design.Count("count", row.Count), with("day", design.Day(ctx, row.Day, s.Today)))
	case row.Day.IsZero() || row.Standing == goals.Reached || row.Standing == goals.Finished:
		return i18n.T(ctx, "web.goals.row.of", with("amount", textOf(row.Have)), with("target", textOf(row.Target)))
	}
	return i18n.T(ctx, "web.goals.row.by", with("amount", textOf(row.Have)), with("target", textOf(row.Target)), with("day", design.Day(ctx, row.Day, s.Today)))
}

// reading is the figure at the end of a row, or nothing when the row has said it already.
func reading(ctx context.Context, s goals.Page, row goals.Row) string {
	r := row.Reading
	key := "web.goals.row." + string(r.Kind)
	switch {
	case r.Kind == goals.ReadsOpen, r.Kind == goals.ReadsFinished && r.Day.IsZero():
		return ""
	case r.Kind == goals.ReadsStreak:
		return i18n.T(ctx, key, design.Count("count", r.Count))
	}
	return i18n.T(ctx, key, with("amount", design.AmountText(r.Amount)), with("day", design.Day(ctx, r.Day, s.Today)))
}

// with is a value in a message.
func with(name, text string) i18n.Arg { return i18n.Str(name, text) }

func count(name string, n int) design.Part { return design.Word(name, design.CountText(n)) }

// run changes something at once and offers to take it back.
func (p *page) run(do func(context.Context) (kernel.Receipt, error), done kit.Text) {
	p.do.Run(design.RunOpts{Do: do, Done: done})
}
