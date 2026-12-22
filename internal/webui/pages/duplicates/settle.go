// SPDX-License-Identifier: MIT

package duplicates

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// questions asks which value is right wherever the ticked entries disagree. A member who may only
// look sees what each entry says.
func questions(now rx.Getter[duplicates.Comparison], c *choice) h.Node {
	shape := func(t *rx.Track) string {
		g := now(t)
		out := fmt.Sprint(g.CanEdit)
		for _, q := range g.Questions {
			out += fmt.Sprint(q.Field, q.Label)
			for _, option := range q.Options {
				out += fmt.Sprint(option.TransactionIDs, option.Value.Text, option.Value.Names)
			}
		}
		return out
	}
	return h.Key(shape, func(ctx context.Context, _ string) h.Node {
		g := now(rx.Untracked())
		if len(g.Questions) == 0 {
			return h.Fragment()
		}
		if !g.CanEdit {
			return disagreements(ctx, g)
		}
		items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return h.H3(ds.Strong, kit.Msg("web.duplicates.differ").Node(ctx))
		}}
		for _, q := range g.Questions {
			items = append(items, func(ctx context.Context) h.Node { return question(ctx, g, q, c) })
		}
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapMD, Items: items})
	})
}

func question(ctx context.Context, g duplicates.Comparison, q duplicates.Question, c *choice) h.Node {
	options := make([]kit.Option, len(q.Options))
	for i, option := range q.Options {
		options[i] = kit.Option{
			Value: option.TransactionIDs[0], Label: kit.Lit(valueText(ctx, option.Value, g.Today)),
			Description: kit.Lit(entriesText(ctx, "web.duplicates.differ.said", g.Copies, option.TransactionIDs)),
		}
	}
	return kit.RadioGroup(ctx, kit.RadioGroupOpts{
		Legend: kit.Lit(fieldName(ctx, q.Field, q.Label)), Name: "right-" + string(q.Field), Value: c.rightFor(q), Options: options,
	})
}

// rightFor returns the choice for a question. One that was made stays while an entry with that value
// is still ticked.
func (c *choice) rightFor(q duplicates.Question) *rx.Signal[string] {
	right := c.right[q.Field]
	if right == nil {
		right = rx.New("")
		c.right[q.Field] = right
	}
	with := func(id string) int {
		return slices.IndexFunc(q.Options, func(o duplicates.Option) bool { return slices.Contains(o.TransactionIDs, id) })
	}
	i := with(right.Peek())
	if i < 0 {
		i = max(with(q.Chosen), 0)
	}
	right.Set(q.Options[i].TransactionIDs[0])
	return right
}

func disagreements(ctx context.Context, g duplicates.Comparison) h.Node {
	rows := make([]design.Row, len(g.Questions))
	for i, q := range g.Questions {
		rows[i] = design.Row{ID: string(q.Field), Title: fieldName(ctx, q.Field, q.Label)}
		for _, option := range q.Options {
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: entriesText(ctx, "web.duplicates.differ.shown", g.Copies, option.TransactionIDs,
				i18n.Str("value", valueText(ctx, option.Value, g.Today)))})
		}
	}
	title := kit.Msg("web.duplicates.differs")
	return design.Rows(ctx, design.RowsOpts{Plain: true, Label: title, Title: title, Rows: rx.Const(rows)})
}

// carried lists what only some entries know, so that nobody has to wonder what gets lost.
func carried(now rx.Getter[duplicates.Comparison]) h.Node {
	merging := func(t *rx.Track) bool { g := now(t); return g.CanEdit && len(g.Ticked) > 1 }
	return h.If(merging, func(ctx context.Context) h.Node {
		title := kit.Fn(func(t *rx.Track) string {
			if len(now(t).Ticked) == 2 {
				return i18n.T(ctx, "web.duplicates.kept")
			}
			return i18n.T(ctx, "web.duplicates.kept.all")
		})
		return design.Rows(ctx, design.RowsOpts{Plain: true, Label: title, Title: title, Rows: func(t *rx.Track) []design.Row { return keptRows(ctx, now(t)) }})
	})
}

func keptRows(ctx context.Context, g duplicates.Comparison) []design.Row {
	switch {
	case len(g.Carried) == 0 && len(g.Questions) > 0:
		return []design.Row{{ID: "same", Detail: i18n.T(ctx, "web.duplicates.kept.rest")}}
	case len(g.Carried) == 0:
		return []design.Row{{ID: "same", Detail: i18n.T(ctx, "web.duplicates.kept.same")}}
	}
	rows := make([]design.Row, len(g.Carried))
	for i, c := range g.Carried {
		rows[i] = design.Row{ID: strconv.Itoa(i), Title: keptText(ctx, c, g.Today), Detail: entriesText(ctx, "web.duplicates.kept.from", g.Copies, c.TransactionIDs)}
	}
	return rows
}

// buttons decide the group. The likelier answer is the one that stands out.
func (s *screen) buttons(now rx.Getter[duplicates.Comparison], c *choice, close, reload func()) h.Node {
	conflict := func() {
		c.changed.Set(true)
		s.data.Reload()
		reload()
	}
	shape := func(t *rx.Track) string { g := now(t); return fmt.Sprint(g.CanEdit, g.Likely, g.Kept, len(g.Entries)) }
	return h.Key(shape, func(ctx context.Context, _ string) h.Node {
		g := now(rx.Untracked())
		if !g.CanEdit {
			return h.Fragment()
		}
		few := func(t *rx.Track) bool { return len(now(t).Ticked) < 2 }
		merge := kit.ButtonOpts{
			Common: kit.Common{Disabled: few}, Label: kit.Msg("web.duplicates.do.merge"), Variant: kit.Secondary, Busy: s.run.IsBusy,
			OnClick: func() { s.merge(now(rx.Untracked()), c, close, conflict) },
		}
		if len(g.Entries) > 2 {
			merge.Label = kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.duplicates.do.mergeSome", i18n.Int("count", len(now(t).Ticked)))
			})
		}
		other := kit.ButtonOpts{Label: keepLabel(g.Group), Busy: s.run.IsBusy, OnClick: func() { s.keep(now(rx.Untracked()).Group, close, conflict) }}
		switch {
		case g.Kept:
			other.Variant, other.Label = kit.Secondary, kit.Msg("web.duplicates.do.ask")
			other.OnClick = func() { s.askAgain(now(rx.Untracked()).Group, close) }
		case g.Likely:
			merge.Variant, other.Variant = kit.Primary, kit.Secondary
		}
		return h.Fragment(
			h.If(few, func(ctx context.Context) h.Node {
				return h.P(ds.Muted, kit.Msg("web.duplicates.do.mergeFew").Node(ctx))
			}),
			widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(ctx context.Context) h.Node { return kit.Button(ctx, merge) },
				func(ctx context.Context) h.Node { return kit.Button(ctx, other) },
			}}))
	})
}

func (s *screen) merge(g duplicates.Comparison, c *choice, done, conflict func()) {
	m := duplicates.Merge{Group: g.Entries, TickedIDs: g.Ticked, Right: map[duplicates.Field]string{}}
	for _, q := range g.Questions {
		m.Right[q.Field] = c.rightFor(q).Peek()
	}
	message := kit.Msg("web.duplicates.did.merge")
	if len(g.Ticked) < len(g.Entries) {
		message = kit.Msg("web.duplicates.did.mergeRest")
	}
	s.run.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return s.area.Merge(ctx, m) },
		Done: message, Then: s.then(done), Conflict: conflict,
	})
}
