// SPDX-License-Identifier: MIT

package stopgap

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Share is one part of a ShareBar.
type Share struct {
	ID    string
	Label string
	Value float64 // values below zero, and values that are not numbers, count as 0
	Text  string  // the amount as shown, such as "$1,240"
	// Tone colours the part by its meaning, such as over budget. A part without
	// one takes the next categorical colour.
	Tone widgets.Tone
}

// ShareBarOpts parameterises ShareBar.
type ShareBarOpts struct {
	kit.Common
	Label  kit.Text // names the breakdown
	Shares rx.Getter[[]Share]
	OnPick func(id string) // makes each legend entry a button, such as to list what is in it
}

type shareRow struct {
	Share
	percent int
	slot    int
}

// chartSlots is how many categorical chart colours the design system has.
const chartSlots = 8

var (
	shareTrack = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; gap: var(--fw-border-width-strong); height: var(--fw-space-sm); border-radius: var(--fw-radius-sm); overflow: hidden; background: var(--fw-surface-alt)"))
	}}
	sharePart = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append([]css.Rule{css.Decls("flex: 0 1 var(--c-share); min-width: 0")}, slotRules()...)...)
	}}
	shareSwatch = ds.Lazy{Build: func() css.Sheet {
		return css.Style(append([]css.Rule{css.Decls("flex: none; width: var(--fw-space-sm); height: var(--fw-space-sm); border-radius: var(--fw-radius-xs)")}, slotRules()...)...)
	}}
	shareLegend = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; gap: var(--fw-space-2xs) var(--fw-space-md); margin: 0; padding: 0; list-style: none; font-size: var(--fw-text-md); color: var(--fw-fg-soft)"))
	}}
	shareItem = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: inline-flex; align-items: center; gap: var(--fw-space-xs); min-width: 0"))
	}}
)

func slotRules() []css.Rule {
	rules := make([]css.Rule, chartSlots)
	for i := range rules {
		n := strconv.Itoa(i + 1)
		rules[i] = css.AttrSel(`[data-slot="`+n+`"]`, css.Decls("background: var(--fw-chart-"+n+")"))
	}
	for _, c := range []struct{ tone, colour string }{
		{string(widgets.ToneInfo), "blue"}, {string(widgets.ToneSuccess), "emerald"}, {string(widgets.ToneWarning), "amber"}, {string(widgets.ToneDanger), "rose"},
	} {
		rules = append(rules, css.AttrSel(`[data-slot="`+c.tone+`"]`, css.Decls("background: var(--fw-"+c.colour+")")))
	}
	return rules
}

// ShareBar shows how a whole divides into parts: one thin bar cut into coloured
// pieces, with a legend that gives each part's name, amount and share. It is the
// compact form of a stacked bar chart, without axes, for use inside a card or row.
// The legend carries the numbers, so the bar itself is hidden from screen readers.
//
// Stands in for monstercameron/GoWebFrameWidgets#181.
func ShareBar(ctx context.Context, o ShareBarOpts) h.Node {
	id := o.ElementID(ctx, "sharebar")
	rows := rx.NewMemoEqual(ctx, slices.Equal[[]shareRow], func(t *rx.Track) []shareRow {
		if o.Shares == nil {
			return nil
		}
		return shareRows(o.Shares(t))
	})
	key := func(r shareRow) string { return r.ID }
	same := func(a, b shareRow) bool { return a == b }
	slot := func(r rx.Read[shareRow]) h.Item {
		return h.BindAttr("data-slot", func(t *rx.Track) string {
			if s := r.Get(t); s.Tone == widgets.ToneNeutral {
				return strconv.Itoa(s.slot)
			}
			return string(r.Get(t).Tone)
		})
	}
	bar := h.Div(shareTrack.Sheet(), h.Aria("hidden", "true"), h.ForSlice(rows.Get, key, same, func(_ context.Context, r rx.Read[shareRow], _ rx.Read[int]) h.Node {
		return h.Span(sharePart.Sheet(), slot(r), css.BindPercent("--c-share", func(t *rx.Track) float64 { return float64(r.Get(t).percent) }))
	}))
	legend := h.Ul(shareLegend.Sheet(), h.Aria("labelledby", id+"-label"), h.ForSlice(rows.Get, key, same, func(ctx context.Context, r rx.Read[shareRow], _ rx.Read[int]) h.Node {
		label := func(t *rx.Track) string { return r.Get(t).Label }
		name := h.Span(h.Text(label))
		if o.OnPick != nil {
			name = kit.Button(ctx, kit.ButtonOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Fn(label), Variant: kit.Ghost, OnClick: func() { o.OnPick(r.Peek().ID) }})
		}
		return h.Li(shareItem.Sheet(),
			h.Span(shareSwatch.Sheet(), slot(r), h.Aria("hidden", "true")),
			name,
			h.Span(ds.TNum, h.Text(func(t *rx.Track) string {
				s := r.Get(t)
				if s.Text == "" {
					return strconv.Itoa(s.percent) + "%"
				}
				return s.Text + " (" + strconv.Itoa(s.percent) + "%)"
			})))
	}))
	return h.Div(append([]h.Item{ds.ColTight, h.ID(id), h.Span(ds.Soft, h.ID(id+"-label"), o.Label.Node(ctx)), bar, legend}, o.Attrs...)...)
}

// shareRows gives every share a whole percentage and a colour slot.
func shareRows(shares []Share) []shareRow {
	values := make([]float64, len(shares))
	for i, s := range shares {
		values[i] = s.Value
	}
	percents := wholePercents(values)
	rows := make([]shareRow, len(shares))
	for i, s := range shares {
		if math.IsNaN(s.Value) {
			s.Value = 0 // NaN never equals itself, which would redraw the row for ever
		}
		rows[i] = shareRow{Share: s, percent: percents[i], slot: i%chartSlots + 1}
	}
	return rows
}

// wholePercents rounds each value's share of the total so that the results add up
// to 100: the largest remainders are rounded up first. All are 0 when the total is.
func wholePercents(values []float64) []int {
	out := make([]int, len(values))
	clean := make([]float64, len(values))
	peak := 0.0
	for i, v := range values {
		if v > 0 && !math.IsInf(v, 0) {
			clean[i] = v
			peak = max(peak, v)
		}
	}
	if peak == 0 {
		return out
	}
	// Scaled by the largest value first, so that a sum of huge values stays finite.
	total := 0.0
	for i := range clean {
		clean[i] /= peak
		total += clean[i]
	}
	type part struct {
		index int
		rest  float64
	}
	parts := make([]part, len(values))
	left := 100
	for i, v := range clean {
		exact := v / total * 100
		out[i] = int(exact)
		left -= out[i]
		parts[i] = part{i, exact - math.Floor(exact)}
	}
	slices.SortStableFunc(parts, func(a, b part) int { return cmp.Compare(b.rest, a.rest) })
	for i := 0; i < left && i < len(parts); i++ {
		out[parts[i].index]++
	}
	return out
}
