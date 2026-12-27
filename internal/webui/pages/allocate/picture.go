// SPDX-License-Identifier: MIT

package allocate

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// mostDrawn is how many places have an end of their own in the picture. The others share one.
const mostDrawn = 7

// The ends that are no places.
const (
	othersID = "others"
	restID   = "rest"
)

// takers are the places that get something or whose amount somebody chose, in their order.
func takers(plan allocation.Plan) []allocation.Place {
	return slices.DeleteFunc(slices.Clone(plan.Places), func(p allocation.Place) bool { return p.Gets == nil || p.Gets.IsZero() && !p.Fixed })
}

// drawn says that there is a split to draw. Amounts that do not fit into the whole have no picture.
func (s sheet) drawn() bool { return s.Amount != nil && s.Over == nil && len(takers(s.Plan)) > 0 }

// picture shows the money going to its places, each as thick as its amount. Pressing a place brings up
// its amount, and dragging that moves the others with it.
func (p *page) picture(_ context.Context, now rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return now(t).drawn() }, func(ctx context.Context) h.Node {
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "split", Title: kit.Fn(func(t *rx.Track) string { return pictureTitle(ctx, p.shown(t)) }),
			Control: p.amounts,
			Picture: design.FlowPicture(design.FlowOpts{
				Through: func(t *rx.Track) design.FlowEnd {
					s := p.shown(t)
					if s.Amount == nil {
						return design.FlowEnd{}
					}
					return design.FlowEnd{ID: "amount", Name: s.from().Name, Amount: *s.Amount}
				},
				To: func(t *rx.Track) []design.FlowEnd { return ends(ctx, p.shown(t), p.trial.of(t)) },
			}),
			Choose: func(id string) { p.put(map[string]string{tryKey: id}) },
			Waits:  p.waits,
		})
	})
}

func pictureTitle(ctx context.Context, s sheet) string {
	if s.Amount == nil {
		return ""
	}
	if s.Rest.IsZero() {
		return i18n.T(ctx, "web.allocate.picture.all", amount("amount", *s.Amount))
	}
	return i18n.T(ctx, "web.allocate.picture.some", amount("rest", s.Rest), amount("amount", *s.Amount))
}

// ends are the places in their order, then the ones without room as one, then what stays. The place
// whose amount can be dragged always has its own end.
func ends(ctx context.Context, s sheet, chosen string) []design.FlowEnd {
	places := takers(s.Plan)
	room := len(places)
	if room > mostDrawn+1 {
		room = mostDrawn
		if slices.IndexFunc(places, func(p allocation.Place) bool { return p.ID == chosen }) >= room {
			room--
		}
	}
	var out []design.FlowEnd
	var others []money.Money
	for i, place := range places {
		if i >= room && place.ID != chosen {
			others = append(others, *place.Gets)
			continue
		}
		out = append(out, design.FlowEnd{ID: place.ID, Name: place.Name, Note: note(ctx, place), Amount: *place.Gets, Opens: true})
	}
	if len(others) > 0 {
		total, err := money.Sum(others...)
		if err != nil {
			return nil // more than an amount can hold, and then there is no plan
		}
		out = append(out, design.FlowEnd{ID: othersID, Name: i18n.Plural(ctx, "web.allocate.picture.others", float64(len(others)), design.Count("count", len(others))),
			Amount: total, Kind: design.FlowRest})
	}
	if !s.Rest.IsZero() {
		out = append(out, design.FlowEnd{ID: restID, Name: i18n.T(ctx, "web.allocate.picture.rest"), Amount: s.Rest, Kind: design.FlowKept})
	}
	return out
}

// note says what the part of a place does there, in a few words.
func note(ctx context.Context, place allocation.Place) string {
	if said := effects(ctx, place); len(said) > 0 {
		return said[0]
	}
	if place.Does == allocation.Stay {
		return i18n.T(ctx, "web.allocate.effect.stays")
	}
	return ""
}
