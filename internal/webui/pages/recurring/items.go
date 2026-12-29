// SPDX-License-Identifier: MIT

package recurring

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// items is everything that comes back, by kind, with what it comes to in a month.
func (p *page) items(ctx context.Context, s rx.Getter[sheet]) h.Node {
	return h.IfElse(func(t *rx.Track) bool { return len(s(t).Groups) == 0 }, p.nothingMatches, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return says(ctx, func(t *rx.Track) []design.Sentence { return inAMonth(ctx, s(t)) })
			},
			func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{
					Label:  kit.Msg("web.recurring.view.all"),
					Groups: func(t *rx.Track) []design.Group { return groupsOf(ctx, s(t), p.folded.Get(t)) },
					OnFold: func(id string, folded bool) { mark(p.folded, id, folded) },
				})
			},
		}})
	})
}

// inAMonth is the sum of what the list shows: of everything, or of the one kind in the address.
func inAMonth(ctx context.Context, s sheet) []design.Sentence {
	amount := func(name string, total kernel.Total) design.Part {
		return design.Figure(name, design.AmountText(total.Amount), design.Plain)
	}
	withMissing := func(out []design.Sentence, lists ...[]string) []design.Sentence {
		if missing := missingList(ctx, lists...); missing != "" {
			out = append(out, design.Say("web.recurring.month.missing", design.Word("currencies", missing)))
		}
		return out
	}
	if s.look.kind == "" {
		if s.look.filtered() {
			return nil // it would be about more than the list shows
		}
		return withMissing([]design.Sentence{design.Say("web.recurring.month.says", amount("out", s.Out.Month), amount("in", s.In.Month))}, s.Out.Month.Missing, s.In.Month.Missing)
	}
	for _, k := range s.Kinds {
		if k.Kind == s.look.kind && s.look.account+s.look.budget+s.look.search == "" {
			return withMissing([]design.Sentence{design.SayCount("web.recurring.month."+string(k.Kind), k.Count, amount("month", k.Month), amount("year", k.Year))}, k.Month.Missing, k.Year.Missing)
		}
	}
	return nil
}

// groupsOf are the items by kind. What is paused or cancelled counts in no total and starts folded.
func groupsOf(ctx context.Context, s sheet, folded map[string]bool) []design.Group {
	out := make([]design.Group, len(s.Groups))
	for i, group := range s.Groups {
		id := string(group.Kind)
		out[i] = design.Group{ID: id, Title: i18n.T(ctx, "web.recurring.kind."+id)}
		if group.Kind == recurring.Paused || group.Kind == recurring.Cancelled {
			out[i].Folded, out[i].Count = true, len(group.Items)
		} else {
			out[i].Total = &group.Month
			if missing := missingList(ctx, group.Year.Missing); missing != "" {
				out[i].Note = i18n.T(ctx, "web.recurring.group.year.missing", i18n.Str("amount", design.AmountText(group.Year.Amount)), i18n.Str("currencies", missing))
			} else {
				out[i].Note = i18n.T(ctx, "web.recurring.group.year", i18n.Str("amount", design.AmountText(group.Year.Amount)))
			}
		}
		if fold, chosen := folded[id]; chosen {
			out[i].Folded = fold
		}
		for _, item := range group.Items {
			out[i].Rows = append(out[i].Rows, itemRow(ctx, s, item))
		}
	}
	return out
}

func itemRow(ctx context.Context, s sheet, item recurring.Item) design.Row {
	out := design.Row{ID: item.ID, Title: item.Name, Href: panel{openVerb, item.ID}.href(), Reading: i18n.T(ctx, "web.recurring.fact.noRate")}
	if item.Month != nil {
		// The heading already says whether it comes in or goes out.
		if month, err := item.Month.AbsChecked(); err == nil {
			out.Reading, out.Total = "", &kernel.Total{Amount: month}
		}
	}
	if item.Kind == recurring.Income {
		out.Tone = design.Good
	}
	add := func(text string, tone design.Tone) {
		out.Facts = append(out.Facts, design.Fact{Text: text, Tone: tone})
	}
	if item.Cadence == monthly && item.Amount.Currency == s.Base {
		add(often(ctx, monthly, false), design.Plain) // the amount stands at the end of the row
	} else {
		add(i18n.T(ctx, "web.recurring.fact.often", i18n.Str("amount", size(item.Amount)), i18n.Str("often", often(ctx, string(item.Cadence), true))), design.Plain)
	}
	day := i18n.Str("day", design.Day(ctx, item.NextDue, s.Today))
	switch {
	case item.InUse() && item.Waits != "":
		add(i18n.T(ctx, "web.recurring.fact.waits."+string(item.Waits), design.Named("debt", item.Debt)), design.Plain)
	case item.Paused || item.NextDue.IsZero():
	case item.NextDue.Before(s.Today):
		add(i18n.T(ctx, "web.recurring.fact.late", day), design.Bad)
	default:
		add(i18n.T(ctx, "web.recurring.fact.next", day), design.Plain)
	}
	if item.Risen > 0 {
		add(i18n.T(ctx, "web.recurring.fact.rise", i18n.Int("percent", item.Risen)), design.Watch)
	}
	if !item.CancelledOn.IsZero() {
		add(i18n.T(ctx, "web.recurring.fact.cancelled", i18n.Str("day", design.Day(ctx, item.CancelledOn, s.Today))), design.Plain)
	}
	return out
}
