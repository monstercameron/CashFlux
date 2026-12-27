// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// share is where the button stands that shares out the amount as the picture shows it, with what it
// does. Undo is in its message. When every place that gets money stays where it is, no button is
// shown; instead the page explains why nothing moves and offers to add a savings goal.
func (p *page) share(_ context.Context, now rx.Getter[sheet], dock design.DockOpts) h.Node {
	return h.If(func(t *rx.Track) bool { return shareable(now(t)) }, func(ctx context.Context) h.Node {
		return h.IfElse(func(t *rx.Track) bool { return onlyStays(now(t).Plan) }, func(ctx context.Context) h.Node {
			return p.stayNotice(ctx, now)
		}, func(ctx context.Context) h.Node {
			return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
				func(context.Context) h.Node {
					return h.If(p.changed.Get, func(ctx context.Context) h.Node {
						return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Msg("web.allocate.share.changed"), Live: true})
					})
				},
				func(context.Context) h.Node {
					return h.If(func(t *rx.Track) bool { return misfit(now(t)) }, func(ctx context.Context) h.Node {
						return design.Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Text: kit.Msg("web.allocate.share.misfit"),
							Actions: []widgets.Action{{ID: "again", Label: kit.Msg("web.allocate.part.back"), Variant: kit.Outline, OnClick: p.startAgain}}})
					})
				},
				func(ctx context.Context) h.Node { return design.DockPart(ctx, dock) },
				func(context.Context) h.Node {
					return h.P(ds.Muted, h.Text(func(t *rx.Track) string {
						if key := follows(now(t).Plan); key != "" {
							return i18n.T(ctx, key)
						}
						return ""
					}))
				},
			}})
		})
	})
}

func (p *page) stayNotice(ctx context.Context, now rx.Getter[sheet]) h.Node {
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return h.P(ds.Muted, h.Text(func(t *rx.Track) string {
				if s := now(t).Step; s != nil && s.Kind == "deductibles" {
					return i18n.T(ctx, "web.allocate.share.stay.deductibles")
				}
				return i18n.T(ctx, "web.allocate.share.stay")
			}))
		},
		func(ctx context.Context) h.Node {
			return h.Div(design.Button(ctx, kit.ButtonOpts{
				Common:  kit.Common{ID: "stay-goal"},
				Label:   kit.Msg("web.allocate.share.stay.goal"),
				Variant: kit.Outline,
				Href:    "/goals?open=new",
			}))
		},
	}})
}

// onlyStays reports whether every place that gets money keeps it in the source account.
func onlyStays(plan allocation.Plan) bool {
	places := takers(plan)
	return len(places) > 0 && !slices.ContainsFunc(places, func(p allocation.Place) bool {
		return p.Does != allocation.Stay && p.Gets != nil && p.Gets.IsPositive()
	})
}

// shareable says that there is an amount to share out, and that this person may.
func shareable(s sheet) bool { return s.CanEdit && s.Amount != nil }

// dock is the button with what is left beside it, which a phone keeps in sight while the slider moves.
func (p *page) dock(ctx context.Context) design.DockOpts {
	now := func(t *rx.Track) sheet { s, _ := p.data.Get(t); return s }
	id := kernel.NewID() // pressing twice shares out once
	return design.DockOpts{
		Inside: true,
		When:   func(t *rx.Track) bool { return shareable(now(t)) && !onlyStays(now(t).Plan) },
		// Said even when nothing is left, so that the dock keeps its height under a moving finger.
		Words: func(t *rx.Track) []design.Sentence {
			return []design.Sentence{design.Say("web.allocate.answer.rest", bold("rest", p.shown(t).Rest))}
		},
		Main: widgets.Action{
			ID:       "share",
			Disabled: func(t *rx.Track) bool { return !now(t).CanShare || now(t).look != p.look(t) || p.wrong.Get(t) },
			Busy:     p.do.IsBusy,
			Label: kit.Fn(func(t *rx.Track) string {
				if now(t).Amount == nil {
					return ""
				}
				return i18n.T(ctx, "web.allocate.share", amount("amount", *now(t).Amount))
			}),
			OnClick: func() {
				s := now(rx.Untracked())
				if s.Amount == nil || p.wrong.Peek() {
					return
				}
				p.changed.Set(false)
				p.do.Run(design.RunOpts{
					Do: func(ctx context.Context) (kernel.Receipt, error) {
						return p.area.Share(ctx, allocation.Share{ID: id, Ask: s.ask, Stamp: s.Stamp})
					},
					Done: kit.Msg("web.allocate.share.done", amount("amount", *s.Amount)),
					Then: func(kernel.Receipt) {
						id = kernel.NewID()
						p.put(map[string]string{amountKey: "", fixedKey: "", tryKey: ""})
					},
					Conflict: func() { p.changed.Set(true); p.data.Reload() },
				})
			},
		},
	}
}

// misfit says that the amounts somebody chose do not fit into the whole, or into their places.
func misfit(s sheet) bool {
	return s.Over != nil || slices.ContainsFunc(s.Places, func(p allocation.Place) bool {
		return p.Fixed && p.Gets != nil && p.Most != nil && p.Gets.Amount > p.Most.Amount
	})
}

// follows names what a person has to do after sharing out: CashFlux moves no money by itself.
func follows(plan allocation.Plan) string {
	moves, sets := false, false
	for _, place := range takers(plan) {
		moves = moves || place.Does == allocation.Transfer
		sets = sets || place.Does == allocation.SetAside
	}
	switch {
	case moves && sets:
		return "web.allocate.share.both"
	case moves:
		return "web.allocate.share.moves"
	case sets:
		return "web.allocate.share.sets"
	}
	return ""
}
