// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// shares is the picture of a review: every line of the file in one bar, by what becomes of it, so
// that a person sees that none is missing. A part leads to its lines. One part alone needs no picture.
func (r *review) shares(context.Context) h.Node {
	some := func(t *rx.Track) bool { return len(r.parts(t)) > 1 }
	return h.If(some, func(ctx context.Context) h.Node {
		title := kit.Fn(func(t *rx.Track) string {
			n := r.now(t).Counts.Lines
			return i18n.Plural(ctx, "web.documents.review.lines", float64(n), design.Count("count", n))
		})
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "lines", Title: title,
			Picture: design.ChartPicture(func(ctx context.Context) h.Node {
				return charts.ShareBar(ctx, charts.ShareBarOpts{Common: kit.Common{AriaLabel: title}, Shares: r.parts, OnPick: r.show})
			}),
		})
	})
}

// parts are the four things that can become of a line, without those no line has.
func (r *review) parts(t *rx.Track) []charts.Share {
	counts := r.now(t).Counts
	var out []charts.Share
	for _, part := range []struct {
		id    string
		count int
		tone  charts.Tone
	}{{"new", counts.New, ""}, {"here", counts.Here, ""}, {"need", counts.Need, charts.ToneWarning}, {"left", counts.Left, ""}} {
		if part.count > 0 {
			out = append(out, charts.Share{ID: part.id, Label: kit.Msg("web.documents.lines." + part.id), Value: float64(part.count), Text: kit.Lit(number(part.count)), Tone: part.tone})
		}
	}
	return out
}

// show opens a group of lines and brings it into view.
func (r *review) show(id string) {
	place := r.places[id]
	if id == "here" || id == "left" {
		next := maps.Clone(r.folded.Peek())
		next[id] = false
		r.folded.Set(next)
		place = r.places["rest"]
	}
	place.ScrollIntoView(h.ScrollOpts{Block: "start"})
	place.Find("a, button").Focus()
}
