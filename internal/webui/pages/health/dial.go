// SPDX-License-Identifier: MIT

package health

import (
	"context"
	"fmt"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// dial is the score taken apart: its parts, how it moved over the months, and what one change would
// do to it. Trying a change saves nothing.
type dial struct {
	page rx.Getter[health.Page]
	// chosen is the kind of the part to look at and to change.
	chosen *rx.Signal[string]
	// stop is the place in the stops of its trial, 0 for how it is today.
	stop *rx.Signal[float64]
}

func newDial(page rx.Getter[health.Page]) *dial {
	d := &dial{page: page, chosen: rx.New(""), stop: rx.New(0.0)}
	if all := page(rx.Untracked()).Factors; len(all) > 0 {
		d.chosen.Set(string(all[0].Kind))
	}
	return d
}

func (d *dial) choose(kind string) {
	d.chosen.Set(kind)
	d.stop.Set(0)
}

func (d *dial) trial(t *rx.Track) health.Trial {
	kind := health.FactorKind(d.chosen.Get(t))
	for _, trial := range d.page(t).Trials {
		if trial.Kind == kind {
			return trial
		}
	}
	return health.Trial{}
}

// tried is the stop the slider stands at. ok is false at the first one, which is today.
func (d *dial) tried(t *rx.Track) (stop health.Stop, ok bool) {
	trial, at := d.trial(t), int(d.stop.Get(t))
	if at <= 0 || at >= len(trial.Stops) {
		return health.Stop{}, false
	}
	return trial.Stops[at], true
}

func (d *dial) draw(ctx context.Context) h.Node {
	score := func(t *rx.Track) health.Score { return have(d.page(t).Score) }
	return design.Showpiece(ctx, design.ShowpieceOpts{
		ID: "score", Title: kit.Fn(func(t *rx.Track) string { return title(ctx, score(t)) }),
		Note:   func(t *rx.Track) []design.Sentence { return dialNotes(d.page(t)) },
		Choose: d.choose, CanChoose: func(id string) bool { _, ok := factorOf(d.page(rx.Untracked()), health.FactorKind(id)); return ok },
		Control: d.control,
		Picture: design.ScorePicture(design.ScoreOpts{
			Score: func(t *rx.Track) int {
				if stop, ok := d.tried(t); ok {
					return stop.Points
				}
				return score(t).Points
			},
			Today: func(t *rx.Track) int { return score(t).Points },
			Parts: func(t *rx.Track) []design.ScorePart { return d.parts(ctx, t) },
			Off: func(t *rx.Track) design.ScorePart {
				off := score(t).Deducted
				if stop, ok := d.tried(t); ok {
					off = stop.Deducted
				}
				return design.ScorePart{ID: "over", Name: i18n.T(ctx, "web.health.over"), Value: i18n.T(ctx, "web.health.over.points", i18n.Int("points", off)), Tone: design.Watch, Points: off}
			},
			Chosen: d.chosen.Get,
			Months: func(t *rx.Track) []design.ScoreReading { return readings(ctx, d.page(t).History) },
			Marks:  marks(d.page(rx.Untracked()).Bands),
		}),
	})
}

func title(ctx context.Context, s health.Score) string {
	if s.Gap == "" {
		return i18n.T(ctx, "web.health.dial.full")
	}
	return i18n.T(ctx, "web.health.dial.title", i18n.Str("part", i18n.T(ctx, titleKey(s.Gap))))
}

// parts are the factors with their points, or those they would have. A change of one can move a point
// of another, because points are whole, so all of them come from the stop.
func (d *dial) parts(ctx context.Context, t *rx.Track) []design.ScorePart {
	p := d.page(t)
	stop, trying := d.tried(t)
	out := make([]design.ScorePart, len(p.Factors))
	for i, f := range p.Factors {
		part := design.ScorePart{ID: string(f.Kind), Name: i18n.T(ctx, titleKey(f.Kind)), Note: parts[f.Kind].is(ctx, p), Tone: ratingTones[f.Rating], Points: f.Points, Of: f.Of, Today: f.Points}
		if trying && i < len(stop.Parts) {
			part.Points, part.Of = stop.Parts[i].Points, stop.Parts[i].Of
			if string(f.Kind) == d.chosen.Get(t) {
				part.Note, part.Tone = i18n.T(ctx, "web.health.dial.instead", i18n.Str("value", d.value(ctx, p, f.Kind, stop))), design.Plain
			}
		}
		part.Value = i18n.T(ctx, "web.health.points", i18n.Int("points", part.Points), i18n.Int("of", part.Of))
		out[i] = part
	}
	return out
}

// value writes where a factor stands at a stop: "3 months", "14%", "9 of 10".
func (d *dial) value(ctx context.Context, p health.Page, kind health.FactorKind, stop health.Stop) string {
	switch kind {
	case health.ReserveFactor:
		return design.Months(ctx, stop.Value)
	case health.BudgetsFactor:
		return i18n.T(ctx, "web.health.points", i18n.Int("points", int(stop.Value)), i18n.Int("of", have(p.Budgets).Count))
	}
	return design.Percent(int(stop.Value))
}

// control is the choice of what to change, and the slider that changes it.
func (d *dial) control(ctx context.Context) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return kit.Select(ctx, kit.SelectOpts{
				Common: kit.Common{ID: "change"}, Label: kit.Msg("web.health.try"), Value: d.chosen, OnChange: d.choose,
				OptionsFn: func(t *rx.Track) []kit.Option {
					var out []kit.Option
					for _, f := range d.page(t).Factors {
						out = append(out, kit.Option{Value: string(f.Kind), Label: kit.Msg(titleKey(f.Kind))})
					}
					return out
				},
			})
		},
		func(context.Context) h.Node {
			return h.Key(func(t *rx.Track) string { trial := d.trial(t); return fmt.Sprint(trial.Kind, len(trial.Stops)) }, func(ctx context.Context, _ string) h.Node {
				trial := d.trial(rx.Untracked())
				if len(trial.Stops) == 0 {
					return notes(func(t *rx.Track) []string { return []string{d.nothingToTry(ctx, t)} })
				}
				return design.WhatIf(ctx, design.WhatIfOpts{
					ID: "try", Label: kit.Msg("web.health." + string(trial.Kind) + ".try"), Value: d.stop, Stops: len(trial.Stops),
					Format: func(i int) string {
						now := d.trial(rx.Untracked())
						if i >= len(now.Stops) {
							return ""
						}
						return d.value(ctx, d.page(rx.Untracked()), now.Kind, now.Stops[i])
					},
					Says: d.says,
				})
			})
		},
	}})
}

// nothingToTry says why a part has no slider: it has all of its points, or no amount alone would help.
func (d *dial) nothingToTry(ctx context.Context, t *rx.Track) string {
	if f, _ := factorOf(d.page(t), health.FactorKind(d.chosen.Get(t))); f.Points < f.Of {
		return i18n.T(ctx, "web.health.try.none")
	}
	return i18n.T(ctx, "web.health.try.full")
}

// says is what the change comes to, and what it takes.
func (d *dial) says(t *rx.Track) []design.Sentence {
	stop, ok := d.tried(t)
	if !ok {
		return []design.Sentence{design.Say("web.health.try.start")}
	}
	out := []design.Sentence{design.Say("web.health.try."+string(stop.Band), design.Figure("score", strconv.Itoa(stop.Points), bandTones[stop.Band]))}
	if stop.Amount != nil {
		out = append(out, design.Say("web.health."+d.chosen.Get(t)+".takes", design.Figure("amount", whole(*stop.Amount), design.Plain)))
	}
	return out
}

func dialNotes(p health.Page) []design.Sentence {
	var out []design.Sentence
	switch c := p.Change; c.Way {
	case health.NotCompared:
		out = append(out, design.Say("web.health.time.none"))
	case health.Same:
		out = append(out, design.Say("web.health.time.same"))
	default:
		out = append(out, design.SayCount("web.health.time."+string(c.Way), c.Points))
	}
	if len(p.Trials) > 0 {
		out = append(out, design.Say("web.health.try.alone"))
	}
	return out
}

// readings names the scores. The last one is today and not the end of a month.
func readings(ctx context.Context, list []health.Reading) []design.ScoreReading {
	out := make([]design.ScoreReading, len(list))
	for i, r := range list {
		out[i] = design.ScoreReading{Day: r.Day, Name: design.ShortMonth(r.Day), Points: r.Points}
	}
	if len(out) > 0 {
		out[len(out)-1].Name = i18n.T(ctx, "web.health.time.now")
	}
	return out
}

// marks are the scores where a better band begins.
func marks(bands []health.BandRange) []int {
	var out []int
	for _, b := range bands {
		if b.From > 0 {
			out = append(out, b.From)
		}
	}
	return out
}
