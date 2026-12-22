// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func (s sheet) find(id string) *allocation.Place {
	if i := slices.IndexFunc(s.Places, func(p allocation.Place) bool { return p.ID == id }); i >= 0 {
		return &s.Places[i]
	}
	return nil
}

// places lists where the money goes, first the place that comes first.
func (p *page) places(ctx context.Context, now rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return len(now(t).Places) > 0 }, func(ctx context.Context) h.Node {
				title := kit.Fn(func(t *rx.Track) string {
					if now(t).Amount == nil {
						return i18n.T(ctx, "web.allocate.list.order")
					}
					return i18n.T(ctx, "web.allocate.list")
				})
				return design.Rows(ctx, design.RowsOpts{Label: title, Title: title, Rows: func(t *rx.Track) []design.Row {
					s := now(t)
					rows := make([]design.Row, len(s.Places))
					for i, place := range s.Places {
						rows[i] = p.placeRow(ctx, s, place)
					}
					return rows
				}})
			})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return now(t).Close != nil }, func(ctx context.Context) h.Node {
				return h.P(h.Text(func(t *rx.Track) string {
					apart := now(t).Close
					if apart == nil {
						return ""
					}
					return i18n.T(ctx, "web.allocate.list.close", amount("amount", *apart))
				}))
			})
		},
	}})
}

func (p *page) placeRow(ctx context.Context, s sheet, place allocation.Place) design.Row {
	row := design.Row{ID: place.ID, Title: place.Name, Href: "?open=" + url.QueryEscape(place.ID), Detail: why(ctx, s, place)}
	if place.Gets != nil {
		row.Total = &kernel.Total{Amount: *place.Gets}
	}
	for _, effect := range effects(ctx, place) {
		row.Facts = append(row.Facts, design.Fact{Text: effect})
	}
	if s.CanEdit {
		row.Menu = []widgets.MenuEntry{{ID: "out", Label: kit.Msg("web.allocate.list.out"), OnSelect: func() { p.leave(place, nil) }}}
	}
	return row
}

// leave keeps a place out of the plan.
func (p *page) leave(place allocation.Place, then func()) {
	p.run(kit.Msg("web.allocate.out.done", i18n.Str("place", place.Name)), then, func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.LeaveOut(ctx, place.ID, true)
	})
}

// why is the reason of a place in a few words.
func why(ctx context.Context, s sheet, place allocation.Place) string {
	switch {
	case place.Kind == allocation.Goal && place.Lacks != nil && !place.Day.IsZero():
		return i18n.T(ctx, "web.allocate.why.goal", amount("amount", *place.Lacks), day(ctx, "day", s, place.Day))
	case place.Kind == allocation.Goal && place.Lacks != nil:
		return i18n.T(ctx, "web.allocate.why.goalOpen", amount("amount", *place.Lacks))
	case place.Rate == nil:
		return i18n.T(ctx, "web.allocate.why.plain")
	case place.Kind == allocation.Debt:
		return i18n.T(ctx, "web.allocate.why.debt", i18n.Str("rate", percent(*place.Rate)))
	}
	return i18n.T(ctx, "web.allocate.why.save", i18n.Str("rate", percent(*place.Rate)))
}

// effects say what the part of a place does there.
func effects(ctx context.Context, place allocation.Place) []string {
	var out []string
	if key := map[allocation.Full]string{
		allocation.PaysOff: "web.allocate.effect.paysOff", allocation.Reaches: "web.allocate.effect.reaches", allocation.AtTheMost: "web.allocate.effect.most",
	}[place.Full]; key != "" {
		out = append(out, i18n.T(ctx, key))
	}
	if place.Yearly != nil {
		key := "web.allocate.effect.earns"
		if place.Kind == allocation.Debt {
			key = "web.allocate.effect.saves"
		}
		out = append(out, i18n.T(ctx, key, amount("amount", *place.Yearly)))
	}
	if arrives := place.Arrives; arrives != nil && place.Gets != nil && arrives.Currency != place.Gets.Currency && !arrives.IsZero() {
		out = append(out, i18n.T(ctx, "web.allocate.effect.arrives", amount("amount", *arrives)))
	}
	return out
}

// place is the drawer of one place: why it is where it is in the list.
func (p *page) place(_ context.Context, id string) h.Node {
	now := func(t *rx.Track) sheet { s, _ := p.data.Get(t); return s }
	place := func(t *rx.Track) allocation.Place {
		if found := now(t).find(id); found != nil {
			return *found
		}
		return allocation.Place{}
	}
	return h.IfElse(func(t *rx.Track) bool { return now(t).find(id) != nil }, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapLG, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return h.P(h.Text(func(t *rx.Track) string { return about(ctx, now(t), place(t)) }))
			},
			func(ctx context.Context) h.Node { return p.placeActions(ctx, now, place) },
			func(ctx context.Context) h.Node { return decides(ctx, place) },
			func(ctx context.Context) h.Node { return compared(ctx, now) },
		}})
	}, func(ctx context.Context) h.Node { return design.Gone(ctx, p.close) })
}

func about(ctx context.Context, s sheet, place allocation.Place) string {
	var out []string
	switch {
	case place.Kind == allocation.Goal && place.Lacks != nil && place.Monthly != nil:
		out = append(out, i18n.T(ctx, "web.allocate.place.goal", amount("amount", *place.Lacks), day(ctx, "day", s, place.Day), amount("monthly", *place.Monthly)))
	case place.Kind == allocation.Goal && place.Lacks != nil:
		out = append(out, i18n.T(ctx, "web.allocate.place.goalOpen", amount("amount", *place.Lacks)))
	case place.Rate == nil:
		out = append(out, i18n.T(ctx, "web.allocate.place.plain"))
	case place.Kind == allocation.Debt && place.Highest:
		out = append(out, i18n.T(ctx, "web.allocate.place.debtMost", i18n.Str("rate", percent(*place.Rate))))
	case place.Kind == allocation.Debt:
		out = append(out, i18n.T(ctx, "web.allocate.place.debt", i18n.Str("rate", percent(*place.Rate))))
	default:
		out = append(out, i18n.T(ctx, "web.allocate.place.save", i18n.Str("rate", percent(*place.Rate))))
	}
	if place.InPlan {
		out = append(out, i18n.T(ctx, "web.allocate.place.inPlan"))
	}
	return strings.Join(out, " ")
}

func (p *page) placeActions(ctx context.Context, now rx.Getter[sheet], place rx.Getter[allocation.Place]) h.Node {
	shown := place(rx.Untracked())
	key, to := "web.allocate.place.account", "/accounts?open="
	switch shown.Kind {
	case allocation.Debt:
		key, to = "web.allocate.place.toDebt", "/debt?open="
	case allocation.Goal:
		key, to = "web.allocate.place.toGoal", "/goals?open="
	}
	return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "place-open"}, Label: kit.Msg(key), Variant: kit.Outline, Href: to + url.QueryEscape(shown.RecordID)})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return now(t).CanEdit }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "place-out", Disabled: p.do.IsBusy}, Label: kit.Msg("web.allocate.list.out"), Variant: kit.Outline,
					OnClick: func() { p.leave(place(rx.Untracked()), p.close) },
				})
			})
		},
	}})
}

// decides shows the points of a place, one line for each thing that counts.
func decides(ctx context.Context, place rx.Getter[allocation.Place]) h.Node {
	title := kit.Fn(func(t *rx.Track) string {
		return i18n.T(ctx, "web.allocate.place.score", i18n.Int("points", place(t).Score))
	})
	return design.Rows(ctx, design.RowsOpts{Label: title, Title: title, Plain: true, Rows: func(t *rx.Track) []design.Row {
		lines := place(t).Lines
		rows := make([]design.Row, len(lines))
		for i, line := range lines {
			rows[i] = design.Row{
				ID: string(line.By), Title: i18n.T(ctx, "web.allocate.by."+string(line.By)), Detail: counts(ctx, line.Weight),
				Reading: i18n.T(ctx, "web.allocate.place.points", i18n.Int("points", line.Points)), Meter: &design.Meter{Percent: line.Points},
			}
		}
		return rows
	}})
}

// counts words a weight in tenths.
func counts(ctx context.Context, weight int) string {
	switch weight {
	case 0:
		return i18n.T(ctx, "web.allocate.place.countsNot")
	case 10:
		return i18n.T(ctx, "web.allocate.place.countsOnce")
	}
	return i18n.T(ctx, "web.allocate.place.counts", i18n.Str("weight", strings.TrimSuffix(money.FormatMinor(int64(weight), 1), ".0")))
}

// compared shows what the whole amount would do elsewhere, while there is something to compare.
func compared(_ context.Context, now rx.Getter[sheet]) h.Node {
	several := func(t *rx.Track) bool {
		known := 0
		for _, yearly := range now(t).Compare {
			if yearly.Amount != nil {
				known++
			}
		}
		return known > 1 && now(t).Amount != nil
	}
	return h.If(several, func(ctx context.Context) h.Node {
		title := kit.Fn(func(t *rx.Track) string {
			if now(t).Amount == nil {
				return ""
			}
			return i18n.T(ctx, "web.allocate.place.compare", amount("amount", *now(t).Amount))
		})
		return design.Rows(ctx, design.RowsOpts{Label: title, Title: title, Plain: true, Rows: func(t *rx.Track) []design.Row {
			var rows []design.Row
			for _, yearly := range now(t).Compare {
				reading := i18n.T(ctx, "web.allocate.place.noInterest")
				if yearly.Amount != nil {
					reading = i18n.T(ctx, "web.allocate.place.yearly", amount("amount", *yearly.Amount))
				}
				rows = append(rows, design.Row{ID: yearly.PlaceID, Title: yearly.Name, Reading: reading})
			}
			return rows
		}})
	})
}
