// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// maxListed is how many needs stand on the page itself, and how many of the late payments. The rest
// is one press away.
const maxListed = 3

// maxLooked is how many things to look at are listed at first, of money and of the house each.
const maxLooked = 10

// late returns the payments that are late.
func late(needs []dashboard.Need) []dashboard.Need {
	return slices.DeleteFunc(slices.Clone(needs), func(need dashboard.Need) bool { return need.Kind != dashboard.NeedBillLate })
}

// pressing returns the needs that must be decided now and stand alone, and how many others are not
// on the page. The kernel lists the worst first. Several late payments have a list of their own.
func pressing(needs []dashboard.Need) (urgent []dashboard.Need, rest int) {
	alone, listed := needs, 0
	if behind := len(late(needs)); behind > 1 {
		alone = slices.DeleteFunc(slices.Clone(needs), func(need dashboard.Need) bool { return need.Kind == dashboard.NeedBillLate })
		listed = behind
	}
	for _, need := range alone[:min(maxListed, len(alone))] {
		if need.Level != dashboard.Soon {
			urgent = append(urgent, need)
		}
	}
	return urgent, len(needs) - len(urgent) - listed
}

// needsNow is the worst of what needs somebody now, and the way to everything else in its last line.
// Several late payments have a list of their own below it.
func (p *home) needsNow(ctx context.Context) h.Node {
	return design.OpeningPart(ctx, design.Field(p.data, func(s sheet) *design.Opening {
		out := &design.Opening{}
		if s.Empty {
			return out
		}
		urgent, rest := pressing(s.Needs)
		for _, need := range urgent {
			out.Attention = append(out.Attention, p.attention(ctx, s, need))
		}
		if rest == 0 || rest == len(s.Needs) {
			return out
		}
		more := lookLink(ctx, "web.dashboard.look.more", rest)
		if len(urgent) == 0 {
			out.Links = []widgets.Action{more}
		}
		out.More = &more
		return out
	}))
}

// latePayments lists the late payments when there are several. A single one is a need like others.
func (p *home) latePayments(context.Context) h.Node {
	count := design.Field(p.data, func(s sheet) int { return len(late(s.Needs)) })
	return h.If(func(t *rx.Track) bool { return count(t) > 1 }, func(ctx context.Context) h.Node {
		title := kit.Fn(func(t *rx.Track) string { return plural(ctx, "web.dashboard.late", count(t)) })
		return design.Rows(ctx, design.RowsOpts{Title: title, Label: title, Limit: maxListed,
			MoreText: func(_ string, count int) string { return plural(ctx, "web.dashboard.late.more", count) },
			Total: design.Field(p.data, func(s sheet) *kernel.Total {
				if s.Late.Count != len(late(s.Needs)) {
					return nil
				}
				return &s.Late.Total
			}),
			Rows: design.Field(p.data, func(s sheet) []design.Row { return p.lateRows(ctx, s) })})
	})
}

func (p *home) lateRows(ctx context.Context, s sheet) []design.Row {
	behind := late(s.Needs)
	rows := make([]design.Row, len(behind))
	for i, need := range behind {
		action := p.settle(s, need)
		action.Variant = kit.Ghost
		actionLabel := kit.Msg("web.dashboard.act.for", i18n.Str("action", action.Label.Resolve(ctx)), i18n.Str("item", need.Name))
		rows[i] = design.Row{ID: needID(need), Title: need.Name, Href: s.address("/recurring?open=", need.RecordID),
			Facts: []design.Fact{wasDue(ctx, s, need.Day)}, Total: total(need.Amount),
			Actions: []widgets.Action{action}, ActionLabels: []kit.Text{actionLabel}}
		if need.Missed > 0 {
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: plural(ctx, "web.dashboard.missed", need.Missed)})
		}
	}
	return rows
}

// wasDue is the day of something that is late.
func wasDue(ctx context.Context, s sheet, day time.Time) design.Fact {
	return design.Fact{Text: i18n.T(ctx, "web.dashboard.was", i18n.Str("day", design.Day(ctx, day, s.Today))), Tone: design.Bad}
}
