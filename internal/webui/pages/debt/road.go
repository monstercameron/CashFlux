// SPDX-License-Identifier: MIT

package debt

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// colours is how many bands can have one of their own.
const colours = 8

// road is the way out of debt: what is left of each debt over the years, one band above the other.
// The kernel has worked out every place of the slider, so the bands follow the thumb at once.
func (p *plan) road(ctx context.Context, page rx.Getter[debt.Page]) h.Node {
	now := func(t *rx.Track) debt.Plan {
		if plan := page(t).Plan; plan != nil {
			return *plan
		}
		return debt.Plan{}
	}
	place := rx.New(0.0)
	rx.WatchSync(ctx, func(t *rx.Track) { place.Set(float64(now(t).At)) })
	shown := func(t *rx.Track) debt.Stop { return stopAt(now(t), int(place.Get(t))) }
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID:      "road",
		Title:   kit.Fn(func(t *rx.Track) string { return firstGone(ctx, shown(t)) }),
		Control: func(ctx context.Context) h.Node { return p.trying(ctx, page, now, place, shown) },
		Picture: p.bands(ctx, shown),
		Note: func(t *rx.Track) []design.Sentence {
			plan := now(t)
			if !plan.Interest.IsPositive() {
				return nil
			}
			return []design.Sentence{design.Say("web.debt.interest", design.Word("interest", design.Whole(plan.Interest)), design.Word("monthly", design.Whole(plan.Monthly)))}
		},
	})
}

// stopAt is the stop under the thumb. A typed amount lies between two stops: the slider then rests
// on the one below it, and the typed one is what counts.
func stopAt(plan debt.Plan, place int) debt.Stop {
	if place == plan.At || place < 0 || place >= len(plan.Stops) {
		return plan.Chosen
	}
	return plan.Stops[place]
}

// firstGone is the message of the picture.
func firstGone(ctx context.Context, stop debt.Stop) string {
	if stop.Effect == debt.Still || len(stop.Road.Debts) == 0 {
		return i18n.T(ctx, "web.debt.road.never")
	}
	key, first := "web.debt.road.first", stop.Road.Debts[0]
	if len(stop.Road.Debts) == 1 {
		key = "web.debt.road.one"
	}
	return i18n.T(ctx, key, i18n.Str("debt", first.Name), i18n.Str("month", design.Month(first.Done)))
}

// bands lays the debt that is gone last at the bottom, so that the others melt away from above.
// Each keeps its colour whatever is tried.
func (p *plan) bands(ctx context.Context, shown rx.Getter[debt.Stop]) design.Picture {
	inks := map[string]design.Ink{}
	for i, planned := range p.frame.Peek().Planned {
		inks[planned.AccountID] = design.Ink(i%colours + 1)
	}
	return design.BandsPicture(design.BandsOpts{
		Today: p.data.Peek().Today, LineName: kit.Msg("web.debt.road.all"), Line: func(t *rx.Track) []design.DayAmount { return whole(shown(t).Road) },
		Bands: func(t *rx.Track) []design.TimeBand {
			debts := shown(t).Road.Debts
			out := make([]design.TimeBand, len(debts))
			for i, d := range debts {
				out[len(out)-1-i] = design.TimeBand{ID: d.AccountID, Name: d.Name, Amounts: d.Left, Ink: inks[d.AccountID]}
			}
			return out
		},
		Marks: func(t *rx.Track) []design.LineMark { return ends(ctx, shown(t)) },
	})
}

// whole is what is left of all debts together.
func whole(road debt.Road) []design.DayAmount {
	out := make([]design.DayAmount, len(road.Left))
	for i, left := range road.Left {
		out[i] = design.DayAmount{Day: road.Days[i], Amount: left}
	}
	return out
}

// ends marks the days on which debts are gone. The last one comes first: it gets its words even
// where there is no room for those of all the others.
func ends(ctx context.Context, stop debt.Stop) []design.LineMark {
	var out []design.LineMark
	gone := map[int]int{}
	for i, d := range stop.Road.Debts {
		at := slices.IndexFunc(d.Left, money.Money.IsZero)
		if d.Done.IsZero() || at < 0 {
			continue
		}
		mark := design.LineMark{Day: stop.Road.Days[at], Text: i18n.T(ctx, "web.debt.road.gone", i18n.Str("debt", d.Name)), Tone: design.Good}
		if gone[at]++; gone[at] > 1 {
			mark.Text, out = i18n.Plural(ctx, "web.debt.road.several", float64(gone[at]), i18n.Int("count", gone[at])), out[1:]
		}
		if i == len(stop.Road.Debts)-1 {
			mark.Text = i18n.T(ctx, "web.debt.row.done", i18n.Str("month", design.Month(stop.Done)))
		}
		out = append([]design.LineMark{mark}, out...)
	}
	return out
}

// trying is the slider with what it does, a field for any other amount, and what to do with the
// plan that is tried.
func (p *plan) trying(ctx context.Context, page rx.Getter[debt.Page], now rx.Getter[debt.Plan], place *rx.Signal[float64], shown rx.Getter[debt.Stop]) h.Node {
	return h.Key(func(t *rx.Track) int { return len(now(t).Stops) }, func(ctx context.Context, stops int) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return design.WhatIf(ctx, design.WhatIfOpts{
					ID: "extra", Value: place, Stops: stops,
					Label: kit.Fn(func(t *rx.Track) string {
						return i18n.T(ctx, "web.debt.more.slider", i18n.Str("minimums", design.AmountText(now(t).Minimums)))
					}),
					Format: func(at int) string { return design.AmountText(stopAt(now(rx.Untracked()), at).Extra) },
					Says:   func(t *rx.Track) []design.Sentence { return []design.Sentence{outcome(ctx, shown(t))} },
					Settled: func(at int) {
						if offered := now(rx.Untracked()).Stops; at >= 0 && at < len(offered) {
							p.try(extraKey, decimal(offered[at].Extra))
						}
					},
				})
			},
			func(ctx context.Context) h.Node {
				return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, AlignItems: widgets.AlignItemsEnd, Items: []func(context.Context) h.Node{
					func(context.Context) h.Node { return p.other(now) },
					func(context.Context) h.Node { return p.keep(page) },
				}})
			},
		}})
	})
}

// other takes any amount. One below zero is put back to the amount before it.
func (p *plan) other(now rx.Getter[debt.Plan]) h.Node {
	return h.Key(func(t *rx.Track) string { return now(t).Minimums.Currency }, func(ctx context.Context, code string) h.Node {
		minor := rx.New(int64(0))
		rx.WatchSync(ctx, func(t *rx.Track) { minor.Set(now(t).Chosen.Extra.Amount) })
		return kit.CurrencyField(ctx, kit.CurrencyFieldOpts{
			Common: kit.Common{ID: "amount"}, Label: kit.Msg("web.debt.more.other"), Value: minor,
			Currency: code, Scale: uint8(currency.Decimals(code)),
			OnChange: func(typed int64) {
				extra := now(rx.Untracked()).Chosen.Extra
				before := extra.Amount
				if extra.Amount = typed; extra.IsNegative() {
					minor.Set(before)
					return
				}
				p.try(extraKey, decimal(extra))
			},
		})
	})
}

// outcome says what the extra itself changes, compared with the same plan without it.
func outcome(ctx context.Context, stop debt.Stop) design.Sentence {
	extra, gone := design.Word("extra", design.AmountText(stop.Extra)), month(stop.Done)
	saved := design.Figure("saved", design.Whole(stop.Less), design.Good)
	sooner := design.Figure("span", span(ctx, stop.Sooner), design.Good)
	switch {
	case stop.Extra.IsZero() && stop.Effect == debt.Still:
		return design.Say("web.debt.more.never")
	case stop.Extra.IsZero():
		return design.Say("web.debt.more.start", gone)
	case stop.Effect == debt.Still:
		return design.Say("web.debt.more.still", extra)
	case stop.Rescues:
		return design.Say("web.debt.more.rescues", extra, gone)
	case stop.Sooner == debt.Span{} && stop.Less.IsZero():
		return design.Say("web.debt.more.same", extra)
	case stop.Sooner == debt.Span{}:
		return design.Say("web.debt.more.cheaper", extra, saved)
	case stop.Less.IsZero():
		return design.Say("web.debt.more.free", extra, gone, sooner)
	}
	return design.Say("web.debt.more.sooner", extra, gone, sooner, saved)
}

// keep offers to save what is tried, or to leave it.
func (p *plan) keep(page rx.Getter[debt.Page]) h.Node {
	return h.If(func(t *rx.Track) bool { return page(t).Trying }, func(ctx context.Context) h.Node {
		items := []func(context.Context) h.Node{func(ctx context.Context) h.Node {
			return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "back"}, Label: kit.Msg("web.debt.back"), Variant: kit.Ghost, OnClick: p.goBack})
		}}
		if page(rx.Untracked()).CanEdit {
			items = append([]func(context.Context) h.Node{func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "keep"}, Label: kit.Msg("web.debt.keep"), Busy: p.do.IsBusy, OnClick: p.save})
			}}, items...)
		}
		return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Items: items})
	})
}

func (p *plan) save() {
	plan := p.data.Peek().Plan
	if plan == nil {
		return
	}
	edit := plan.Edit
	p.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetPlan(ctx, edit) },
		Done: kit.Msg("web.debt.kept"),
		Then: func(kernel.Receipt) { p.goBack() },
	})
}
