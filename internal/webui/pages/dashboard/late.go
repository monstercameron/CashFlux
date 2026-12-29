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

// needsNow is the worst of what needs somebody now, in the kernel's order, and the way to
// everything else in its last line. Several late payments share one entry at their place by
// urgency, and also have a detailed list below.
func (p *home) needsNow(ctx context.Context) h.Node {
	return design.OpeningPart(ctx, design.Field(p.data, func(s sheet) *design.Opening {
		out := &design.Opening{}
		if s.Empty {
			return out
		}
		behind := len(late(s.Needs))
		collapseLate := behind > 1
		shown, lateShown := 0, false
		for _, need := range s.Needs {
			if len(out.Attention) >= maxListed || need.Level == dashboard.Soon {
				break
			}
			if collapseLate && need.Kind == dashboard.NeedBillLate {
				if !lateShown {
					out.Attention = append(out.Attention, p.lateSummary(ctx, s, behind))
					lateShown = true
				}
				continue
			}
			out.Attention = append(out.Attention, p.attention(ctx, s, need))
			shown++
		}
		listed := 0
		if collapseLate {
			listed = behind
		}
		rest := len(s.Needs) - shown - listed
		if rest <= 0 || rest == len(s.Needs) {
			return out
		}
		more := lookLink(ctx, "web.dashboard.look.more", rest)
		if len(out.Attention) == 0 {
			out.Links = []widgets.Action{more}
		}
		out.More = &more
		return out
	}))
}

func (p *home) lateSummary(ctx context.Context, s sheet, count int) design.Attention {
	var text design.Sentence
	if s.Late.Count == count && s.Late.Total.Amount.IsPositive() {
		text = design.SayCount("web.dashboard.need.lateMany", count,
			design.Word("amount", design.AmountText(s.Late.Total.Amount)))
	} else {
		text = design.SayCount("web.dashboard.need.lateCount", count)
	}
	return design.Attention{
		ID:     "need-late-group",
		Tone:   design.Bad,
		Text:   text,
		Action: widgets.Action{ID: "open-need-late-group", Label: kit.Msg(s.linkKey("web.dashboard.bills.all", "/recurring")), Href: s.address("/recurring", "")},
	}
}

// latePayments lists the late payments when there are several. A single one is a need like others.
func (p *home) latePayments(context.Context) h.Node {
	count := design.Field(p.data, func(s sheet) int { return len(late(s.Needs)) })
	return h.If(func(t *rx.Track) bool { return count(t) > 1 }, func(ctx context.Context) h.Node {
		title := kit.Fn(func(t *rx.Track) string { return design.Plural(ctx, "web.dashboard.late", count(t)) })
		return design.Rows(ctx, design.RowsOpts{Title: title, Label: title, Limit: maxListed,
			MoreText: func(_ string, count int) string { return design.Plural(ctx, "web.dashboard.late.more", count) },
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
		actionLabel := kit.Msg("web.dashboard.act.for", i18n.Str("action", action.Label.Resolve(ctx)), design.Named("item", need.Name))
		rows[i] = design.Row{ID: needID(need), Title: need.Name, Href: s.address("/recurring?open=", need.RecordID),
			Facts: []design.Fact{wasDue(ctx, s, need.Day)}, Total: total(need.Amount),
			Actions: []widgets.Action{action}, ActionLabels: []kit.Text{actionLabel}}
		if need.Missed > 0 {
			rows[i].Facts = append(rows[i].Facts, design.Fact{Text: design.Plural(ctx, "web.dashboard.missed", need.Missed)})
		}
	}
	return rows
}

// wasDue is the day of something that is late.
func wasDue(ctx context.Context, s sheet, day time.Time) design.Fact {
	return design.Fact{Text: i18n.T(ctx, "web.dashboard.was", i18n.Str("day", design.Day(ctx, day, s.Today))), Tone: design.Bad}
}
