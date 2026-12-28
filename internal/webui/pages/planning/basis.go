// SPDX-License-Identifier: MIT

package planning

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// basis is the drawer of a view that says how its figures were estimated.
func (p *planner) basis(ctx context.Context, sections func(context.Context) []design.Section) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: func(t *rx.Track) string {
			if word := p.rc.Query(t, design.OpenKey); word == openBasis {
				return word
			}
			return ""
		},
		Ready: func(t *rx.Track) bool { return p.access.Get(t) != unknown },
		Close: func() { design.CloseDrawer(p.rc) },
		Title: func(string) kit.Text { return kit.Msg("web.planning.basis") },
		Body: func(ctx context.Context, _ string, close func()) h.Node {
			return basisRecord(ctx, sections(ctx), close)
		},
	})
}

func basisRecord(ctx context.Context, sections []design.Section, close func()) h.Node {
	return design.Record(ctx, design.RecordOpts{Sections: sections})
}

// told is a section with one paragraph, there while it has words.
func told(title string, text rx.Getter[string]) design.Section {
	return design.Section{
		Title: kit.Msg("web.planning." + title), When: func(t *rx.Track) bool { return text(t) != "" },
		Body: func(ctx context.Context) h.Node {
			tongue := design.Tongue(ctx)
			return h.P(ds.Prose, h.Text(func(t *rx.Track) string { tongue(t); return text(t) }))
		},
	}
}

// paceSections explain the usual month and what it leaves out. debts is the key of the words about
// payments to debts: they cannot be spent, but they change nothing about net worth.
func paceSections(ctx context.Context, debts string, pace rx.Getter[*planning.Pace]) []design.Section {
	from := func(text func(planning.Pace) string) rx.Getter[string] {
		return func(t *rx.Track) string {
			if p := pace(t); p != nil {
				return text(*p)
			}
			return ""
		}
	}
	return []design.Section{
		told("basis.pace.title", from(func(p planning.Pace) string { return plural(ctx, "basis.pace", len(p.Months)) })),
		{Title: kit.Msg("web.planning.basis.months"), When: func(t *rx.Track) bool { return pace(t) != nil }, Body: func(context.Context) h.Node {
			return sum(func(t *rx.Track) []entry { return paceSum(ctx, pace(t)) })
		}},
		told("basis.even.title", from(func(p planning.Pace) string {
			text := msg(ctx, "basis.even", i18n.Str("amount", whole(p.Income)))
			if p.Goals != nil {
				text += " " + msg(ctx, "basis.goals", i18n.Str("amount", whole(*p.Goals)))
			}
			return text
		})),
		told("basis.debts.title", from(func(planning.Pace) string { return msg(ctx, debts) })),
		told("basis.leaves", func(*rx.Track) string { return msg(ctx, "basis.flat") }),
	}
}

func paceSum(ctx context.Context, pace *planning.Pace) []entry {
	if pace == nil {
		return nil
	}
	var out []entry
	for _, m := range pace.Months {
		out = append(out, signed(design.Month(m.Day), m.Amount))
	}
	out = append(out, signed(msg(ctx, "basis.usual"), pace.Before))
	if pace.Debts != nil {
		key := "basis.interest"
		if pace.PaysDebts() {
			key = "basis.debts"
		}
		out = append(out, signed(msg(ctx, key), negMoney(*pace.Debts)), signed(msg(ctx, "basis.left"), pace.Kept))
	}
	return out
}

func retirementBasis(ctx context.Context, value rx.Getter[planning.Retirement]) []design.Section {
	with := func(there func(planning.Retirement) bool, text func(planning.Retirement) string) rx.Getter[string] {
		return func(t *rx.Track) string {
			if v := value(t); there(v) {
				return text(v)
			}
			return ""
		}
	}
	return []design.Section{
		told("basis.return.title", with(func(v planning.Retirement) bool { return v.Used.Return != nil && v.Used.Inflation != nil }, func(v planning.Retirement) string {
			return msg(ctx, "basis.return", i18n.Str("percent", design.Percent(*v.Used.Return)), i18n.Str("inflation", design.Percent(*v.Used.Inflation)))
		})),
		told("basis.added.title", func(*rx.Track) string { return msg(ctx, "basis.added") }),
		told("basis.need.title", with(func(v planning.Retirement) bool { return v.Needed != nil }, func(v planning.Retirement) string {
			if v.NeededBy == planning.NeededByHorizon && v.Used.Return != nil && v.Used.Inflation != nil {
				return msg(ctx, "basis.need.horizon",
					i18n.Int("years", v.Horizon),
					i18n.Str("percent", design.Percent(*v.Used.Return)),
					i18n.Str("inflation", design.Percent(*v.Used.Inflation)),
					i18n.Str("share", design.Percent(v.NeededShare)))
			}
			return msg(ctx, "basis.need", i18n.Str("percent", design.Percent(v.NeededShare)))
		})),
		told("basis.futures.title", with(func(v planning.Retirement) bool { return v.Futures != nil && v.Used.Return != nil }, func(v planning.Retirement) string {
			return plural(ctx, "basis.futures", v.Simulated, i18n.Str("percent", design.Percent(*v.Used.Return)))
		})),
	}
}
