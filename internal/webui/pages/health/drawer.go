// SPDX-License-Identifier: MIT

package health

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// openScore is the word for the drawer that says how the score works. The other words are the kinds of
// factors and of shocks.
const openScore = "score"

// drawer opens on what the address names, over the page, which keeps its place.
func drawer(ctx context.Context, rc *router.Context, data *design.Data[health.Page]) h.Node {
	page := design.Field(data, func(p health.Page) health.Page { return p })
	return design.Drawer(ctx, design.DrawerOpts{
		Key:   rx.At(rc.Query, design.OpenKey),
		Ready: data.Ready,
		Close: func() { design.CloseDrawer(rc) },
		Title: drawerTitle,
		Body: func(ctx context.Context, word string, close func()) h.Node {
			return h.Key(func(t *rx.Track) shape { return shapeOf(page(t), word) }, func(ctx context.Context, now shape) h.Node {
				switch {
				case !now.there:
					return design.Gone(ctx, close)
				case word == openScore:
					return score(ctx, page, close)
				}
				if part, ok := parts[health.FactorKind(word)]; ok {
					return factor(ctx, page, health.FactorKind(word), part, close)
				}
				return shock(ctx, page, health.ShockKind(word), close)
			})
		},
	})
}

func drawerTitle(word string) kit.Text {
	switch _, isFactor := parts[health.FactorKind(word)]; {
	case word == openScore:
		return kit.Msg("web.health.how")
	case isFactor:
		return kit.Msg(titleKey(health.FactorKind(word)))
	case word == string(health.PayCut) || word == string(health.Bill) || word == string(health.Rates):
		return kit.Msg("web.health.if." + word)
	}
	return kit.Msg("web.health.title")
}

// shape is what a drawer is built for. Its words and rows follow by themselves.
type shape struct {
	there bool
	leads string // where its buttons lead
}

func shapeOf(p health.Page, word string) shape {
	out := shape{there: there(p, word)}
	if part, ok := parts[health.FactorKind(word)]; ok {
		for _, action := range part.actions(p) {
			out.leads += action.Href + "\n"
		}
	}
	return out
}

// there reports whether the page has something to say about a word.
func there(p health.Page, word string) bool {
	if word == openScore {
		return !p.Empty
	}
	_, isShock := shockOf(p, health.ShockKind(word))
	_, isFactor := factorOf(p, health.FactorKind(word))
	return isShock || isFactor
}

func factorOf(p health.Page, kind health.FactorKind) (health.Factor, bool) {
	for _, f := range p.Factors {
		if f.Kind == kind {
			return f, true
		}
	}
	return health.Factor{}, false
}

// factor explains one thing the score is made of: its points, the records behind it, and the rule.
func factor(ctx context.Context, page rx.Getter[health.Page], kind health.FactorKind, part part, close func()) h.Node {
	sections := []design.Section{
		{Title: kit.Msg("web.health.part.points"), When: func(t *rx.Track) bool { return page(t).Score != nil }, Body: func(context.Context) h.Node {
			return lines(func(t *rx.Track) []line { return standing(ctx, page(t), kind, part) })
		}},
		{Title: kit.Msg("web.health.part.how"), Body: func(context.Context) h.Node {
			return h.Fragment(
				lines(func(t *rx.Track) []line { return part.worked(ctx, page(t)) }),
				notes(func(t *rx.Track) []string { return append(part.notes(ctx, page(t)), leftOut(ctx, page(t), kind)...) }))
		}},
	}
	for _, list := range part.lists {
		rows := func(t *rx.Track) []design.Row { return list.rows(ctx, page(t)) }
		sections = append(sections, design.Section{Title: kit.Msg(list.title), When: func(t *rx.Track) bool { return len(rows(t)) > 0 }, Body: func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg(list.title), Plain: true, Rows: rows})
		}})
	}
	sections = append(sections, design.Section{Title: kit.Msg("web.health.part.rule"), Body: func(ctx context.Context) h.Node {
		return notes(rx.Const([]string{i18n.T(ctx, "web.health."+string(kind)+".rule")}))
	}})
	return design.Record(ctx, design.RecordOpts{
		Answer:  func(t *rx.Track) []design.Sentence { return []design.Sentence{part.says(ctx, page(t))} },
		Actions: part.actions(page(rx.Untracked())), Sections: sections,
	})
}

// standing is how many points there are and how far it is to a good figure.
func standing(ctx context.Context, p health.Page, kind health.FactorKind, part part) []line {
	f, _ := factorOf(p, kind)
	out := []line{{i18n.T(ctx, "web.health.part.have"), i18n.T(ctx, "web.health.points", i18n.Int("points", f.Points), i18n.Int("of", f.Of))}}
	if short := part.short(p); short != nil {
		out = append(out, line{i18n.T(ctx, "web.health."+string(kind)+".short"), whole(*short)})
	}
	return out
}

func leftOut(ctx context.Context, p health.Page, kind health.FactorKind) []string {
	f, _ := factorOf(p, kind)
	if len(f.Missing) == 0 {
		return nil
	}
	return []string{without(ctx, f.Missing).String(ctx)}
}

// score says how the figure at the top comes about.
func score(ctx context.Context, page rx.Getter[health.Page], close func()) h.Node {
	return design.Record(ctx, design.RecordOpts{
		Answer: rx.Const([]design.Sentence{design.Say("web.health.score.says")}),
		Sections: []design.Section{
			{Title: kit.Msg("web.health.score.bands"), Body: func(context.Context) h.Node {
				return lines(func(t *rx.Track) []line {
					var out []line
					for _, b := range page(t).Bands {
						out = append(out, line{i18n.T(ctx, "web.health.band."+string(b.Band)), i18n.T(ctx, "web.health.band.range", i18n.Int("from", b.From), i18n.Int("to", b.To))})
					}
					return out
				})
			}},
			{Title: kit.Msg("web.health.score.more"), Body: func(context.Context) h.Node {
				return notes(rx.Const([]string{i18n.T(ctx, "web.health.score.over"), i18n.T(ctx, "web.health.score.past"), i18n.T(ctx, "web.health.score.private")}))
			}},
		},
	})
}
