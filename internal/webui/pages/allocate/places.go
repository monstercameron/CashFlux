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

// placesShown is how many places the list shows before its button for the others.
const placesShown = 6

// listed are the places of the list. The account the money is in is one for the kernel when it earns any
// interest. As a place to send the money to it is only worth a row while a part of the amount stays
// there: then the parts would not add up without it.
func (s sheet) listed() []allocation.Place {
	return slices.DeleteFunc(slices.Clone(s.Places), func(p allocation.Place) bool {
		return p.Does == allocation.Stay && !p.Fixed && (p.Gets == nil || p.Gets.IsZero())
	})
}

// places lists every place in its order, first the one that comes first. While the picture shows who
// gets something, the list waits folded: it is for the question why, and for leaving a place out.
func (p *page) places(_ context.Context, now rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(now(t).listed()) > 0 }, func(context.Context) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return now(t).drawn() }, func(ctx context.Context) h.Node {
			return kit.Disclosure(ctx, kit.DisclosureOpts{
				Common: kit.Common{ID: "all-places"}, Quiet: true, Mount: design.MountFolded(ctx),
				Summary: kit.Fn(func(t *rx.Track) string {
					return i18n.T(ctx, "web.allocate.list.all", design.Count("count", len(now(t).listed())))
				}),
				Body: func(ctx context.Context) h.Node {
					return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
						func(ctx context.Context) h.Node { return p.placeList(ctx, kit.Msg("web.allocate.list"), kit.Text{}) },
						func(context.Context) h.Node { return near(now) },
					}})
				},
			})
		}, func(ctx context.Context) h.Node {
			return p.placeList(ctx, kit.Msg("web.allocate.list.order"), kit.Msg("web.allocate.list.order"))
		})
	})
}

func (p *page) placeList(ctx context.Context, label, title kit.Text) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: label, Title: title, Plain: title.Zero(), Limit: placesShown, Rows: func(t *rx.Track) []design.Row {
		s := p.shown(t)
		places := s.listed()
		rows := make([]design.Row, len(places))
		for i, place := range places {
			rows[i] = p.placeRow(ctx, s, place)
		}
		return rows
	}})
}

// near says that the first two places are as good as each other.
func near(now rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return now(t).Close != nil }, func(ctx context.Context) h.Node {
		return h.P(h.Text(func(t *rx.Track) string {
			apart := now(t).Close
			if apart == nil {
				return ""
			}
			return i18n.T(ctx, "web.allocate.list.close", amount("amount", *apart))
		}))
	})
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
	p.run(kit.Msg("web.allocate.out.done", design.Named("place", place.Name)), then, func(ctx context.Context) (kernel.Receipt, error) {
		return p.area.LeaveOut(ctx, place.ID, true)
	})
}

// why is the reason of a place in a few words.
func why(ctx context.Context, s sheet, place allocation.Place) string {
	switch {
	case place.Kind == allocation.Goal && place.Lacks != nil && !place.Day.IsZero():
		return i18n.T(ctx, design.Passed("web.allocate.why.goal", place.Day, s.Today), amount("amount", *place.Lacks), day(ctx, "day", s, place.Day))
	case place.Kind == allocation.Goal && place.Lacks != nil:
		return i18n.T(ctx, "web.allocate.why.goalOpen", amount("amount", *place.Lacks))
	case place.Overdrawn != nil:
		return i18n.T(ctx, "web.allocate.why.overdrawn", amount("amount", *place.Overdrawn))
	case place.Rate == nil:
		return i18n.T(ctx, "web.allocate.why.plain")
	case place.Kind == allocation.Debt:
		return i18n.T(ctx, "web.allocate.why.debt", i18n.Str("rate", design.RateText(*place.Rate)))
	}
	return i18n.T(ctx, "web.allocate.why.save", i18n.Str("rate", design.RateText(*place.Rate)))
}

// effects say what the part of a place does there.
func effects(ctx context.Context, place allocation.Place) []string {
	var out []string
	if place.Covers() {
		out = append(out, i18n.T(ctx, "web.allocate.effect.covers"))
	}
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

// about says why a place is where it is in the list.
func about(ctx context.Context, s sheet, place allocation.Place) string {
	out := reason(ctx, s, place).String(ctx)
	if len(place.Goals) > 0 {
		goal := design.Named("goal", place.Goals[0].Name)
		if place.Monthly != nil && !place.Day.IsZero() {
			out += " " + i18n.T(ctx, "web.allocate.place.pays", goal, amount("monthly", *place.Monthly), day(ctx, "day", s, place.Day))
		} else {
			out += " " + i18n.T(ctx, "web.allocate.place.paysOpen", goal)
		}
	}
	if place.InPlan {
		out += " " + inPlanReason(ctx, s.Step, place)
	}
	return out
}

func inPlanReason(ctx context.Context, step *allocation.Step, place allocation.Place) string {
	key := "web.allocate.place.inPlan"
	if step != nil {
		switch step.Kind {
		case "debt", "debts", "cheap", "home", "deductibles", "starter", "reserve":
			key = "web.allocate.place.inPlan." + step.Kind
		}
	}
	if place.Overdrawn != nil {
		key = "web.allocate.place.inPlan.overdrawn"
	}
	out := i18n.T(ctx, key)
	if step != nil && step.OpenQuestion != "" {
		qKey := "web.allocate.place.openQuestion"
		if step.OpenQuestion == "deductibles" {
			qKey = "web.allocate.place.openQuestion.deductibles"
		}
		out += " " + i18n.T(ctx, qKey)
	}
	return out
}

// reason is what speaks for a place, in one sentence.
func reason(ctx context.Context, s sheet, place allocation.Place) design.Sentence {
	rate := func(key string) design.Sentence {
		return design.Say(key, design.Word("rate", design.RateText(*place.Rate)))
	}
	switch {
	case place.Kind == allocation.Goal && place.Lacks != nil && place.Monthly != nil:
		return design.Say(design.Passed("web.allocate.place.goal", place.Day, s.Today), design.Word("amount", design.AmountText(*place.Lacks)),
			design.Word("day", design.Day(ctx, place.Day, s.Today)), design.Word("monthly", design.AmountText(*place.Monthly)))
	case place.Kind == allocation.Goal && place.Lacks != nil:
		return design.Say("web.allocate.place.goalOpen", design.Word("amount", design.AmountText(*place.Lacks)))
	case place.Overdrawn != nil:
		return design.Say("web.allocate.place.overdrawn", design.Figure("amount", design.AmountText(*place.Overdrawn), design.Bad))
	case place.Rate == nil && place.Kind == allocation.Debt:
		return design.Say("web.allocate.place.debtPlain")
	case place.Rate == nil:
		return design.Say("web.allocate.place.plain")
	case place.Kind == allocation.Debt && place.Highest:
		return rate("web.allocate.place.debtMost")
	case place.Kind == allocation.Debt:
		return rate("web.allocate.place.debt")
	}
	return rate("web.allocate.place.save")
}

// does says in a sentence what the part of a place does there; none when there is nothing to say.
func does(place allocation.Place) []design.Sentence {
	if place.Gets == nil || place.Gets.IsZero() {
		return nil
	}
	gets := design.Word("gets", design.AmountText(*place.Gets))
	switch {
	case place.Covers():
		return []design.Sentence{design.Say("web.allocate.part.covers", gets)}
	case place.Full == allocation.PaysOff:
		return []design.Sentence{design.Say("web.allocate.part.paysOff", gets)}
	case place.Full == allocation.Reaches:
		return []design.Sentence{design.Say("web.allocate.part.reaches", gets)}
	case place.Yearly != nil && place.Kind == allocation.Debt:
		return []design.Sentence{design.Say("web.allocate.part.saves", gets, bold("amount", *place.Yearly))}
	case place.Yearly != nil:
		return []design.Sentence{design.Say("web.allocate.part.earns", gets, bold("amount", *place.Yearly))}
	}
	return nil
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
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return now(t).drawn() }, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{ID: "place-try"}, Label: kit.Msg("web.allocate.place.try"), Variant: kit.Outline,
					OnClick: func() { p.put(map[string]string{tryKey: shown.ID, design.OpenKey: ""}) },
				})
			})
		},
		func(ctx context.Context) h.Node {
			return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "place-open"}, Label: kit.Msg(key), Variant: kit.Outline, Href: to + url.QueryEscape(shown.RecordID)})
		},
		func(context.Context) h.Node {
			return h.If(func(t *rx.Track) bool { return now(t).CanEdit }, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{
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
