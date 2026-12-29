// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// noticed is what the kernel noticed: what looks unusual, what changed and what repeats.
func (p *page) noticed(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[assistant.Insights]{
		Data: p.insights, Lines: 8,
		Empty: func(v assistant.Insights) bool { return v.Empty }, EmptyView: emptyView(),
		View: func(ctx context.Context, now rx.Getter[assistant.Insights]) h.Node {
			return h.IfElse(func(t *rx.Track) bool { return !now(t).Today.IsZero() }, func(ctx context.Context) h.Node {
				pointed := rx.New("")
				// Each has a list of its own, so that the amounts of one do not push in those of another.
				list := func(label string, group func(context.Context, *rx.Track, assistant.Insights) design.Group) func(context.Context) h.Node {
					return func(ctx context.Context) h.Node {
						return design.Rows(ctx, design.RowsOpts{Label: kit.Msg(label), Limit: few, OnFold: p.fold, Pointed: pointed, Groups: func(t *rx.Track) []design.Group {
							return []design.Group{group(ctx, t, now(t))}
						}})
					}
				}
				return design.Stacked(ctx,
					list("web.assistant.look", p.findings),
					func(ctx context.Context) h.Node { return p.usualPicture(ctx, now, pointed) },
					list("web.assistant.changed", p.shifts),
					func(ctx context.Context) h.Node {
						return h.If(func(t *rx.Track) bool { return len(now(t).Habits) > 0 }, list("web.assistant.habits", p.habits))
					})
			}, func(ctx context.Context) h.Node {
				return widgets.Skeleton(ctx, widgets.SkeletonOpts{Lines: 8})
			})
		},
	})
}

// findings are the unusual things, worst first. Several of one kind are one row that opens.
func (p *page) findings(ctx context.Context, t *rx.Track, v assistant.Insights) design.Group {
	out := design.Group{ID: "findings", Title: i18n.T(ctx, "web.assistant.look"), Folded: p.folded(t, "findings", false)}
	if len(v.Findings) == 0 {
		out.Note = i18n.T(ctx, "web.assistant.look.none")
	}
	if len(v.Unchecked) > 0 {
		out.Note = strings.TrimSpace(out.Note + " " + said(ctx, assistant.Fact{Kind: assistant.SayUnchecked, Currencies: v.Unchecked}, v.Today))
	}
	for _, finding := range v.Findings {
		row := p.finding(ctx, finding, v)
		if len(finding.Each) > 0 {
			row.Folded, row.FoldLabel = p.folded(t, finding.ID, true), i18n.T(ctx, "web.assistant.look.each", design.Named("finding", row.Title))
			for _, each := range finding.Each {
				row.Rows = append(row.Rows, p.finding(ctx, each, v))
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

func (p *page) finding(ctx context.Context, f assistant.Finding, v assistant.Insights) design.Row {
	row := design.Row{ID: f.ID, Title: said(ctx, f.Says, v.Today)}
	if len(f.Each) > 0 {
		return row // what is below it has the buttons
	}
	if !v.CanEdit {
		f = toLookAt(f)
	}
	if fix, known := fixes[f.Fix]; known {
		row.Actions = append(row.Actions, widgets.Action{ID: "fix", Label: kit.Msg(fix.label), Variant: kit.Outline, Href: fixHref(f)})
		row.ActionLabels = append(row.ActionLabels, kit.Msg("web.assistant.look.action.for", i18n.Str("action", i18n.T(ctx, fix.label)), design.Named("finding", row.Title)))
	}
	row.Actions = append(row.Actions, widgets.Action{
		ID: "ask", Label: kit.Msg("web.assistant.ask"), Variant: kit.Ghost, Href: to("/assistant", aboutKey, assistant.AboutFinding+":"+f.ID),
	})
	row.ActionLabels = append(row.ActionLabels, kit.Msg("web.assistant.ask.for", design.Named("finding", row.Title)))
	if v.CanEdit {
		row.Menu = []widgets.MenuEntry{{ID: "dismiss", Label: kit.Msg("web.assistant.look.dismiss")}}
		row.OnMenu = func(string) {
			p.change(kit.Msg("web.assistant.look.dismissed"), func(ctx context.Context) (kernel.Receipt, error) { return p.area.Dismiss(ctx, f.ID) }, nil)
		}
	}
	return row
}

// shifts are the categories away from their usual amount, the largest difference first.
func (p *page) shifts(ctx context.Context, t *rx.Track, v assistant.Insights) design.Group {
	out := design.Group{ID: "shifts", Title: i18n.T(ctx, "web.assistant.changed"), Folded: p.folded(t, "shifts", false)}
	for i, s := range v.Shifts {
		detail := i18n.T(ctx, "web.assistant.changed."+string(s.Compared), i18n.Str("amount", design.AmountText(s.Difference)))
		if s.Purchases > 0 {
			detail += " " + design.Plural(ctx, "web.assistant.changed.by", s.Purchases)
		}
		row := design.Row{ID: s.ID, Part: s.ID, Title: s.Name, Detail: detail, Total: &v.Shifts[i].Spent, Href: shiftHref(s)}
		if v.CanEdit {
			row.Menu, row.OnMenu = verdicts, p.judge(s.ID)
		}
		out.Rows = append(out.Rows, row)
	}
	if len(out.Rows) == 0 {
		out.Note = i18n.T(ctx, "web.assistant.changed.none")
	}
	return out
}

// shiftHref leads to the payments of a category in the days it is about.
func shiftHref(s assistant.Shift) string {
	return figureHref(assistant.Figure{Owner: assistant.OfTransactions, ID: s.CategoryID, From: s.From, To: s.To})
}

var verdicts = []widgets.MenuEntry{
	{ID: string(assistant.OneTime), Label: kit.Msg("web.assistant.changed.once")},
	{ID: string(assistant.Expected), Label: kit.Msg("web.assistant.changed.expect")},
}

func (p *page) judge(shiftID string) func(verdict string) {
	return func(verdict string) {
		p.change(kit.Msg("web.assistant.changed.judged"), func(ctx context.Context) (kernel.Receipt, error) {
			return p.area.Judge(ctx, shiftID, assistant.Verdict(verdict))
		}, nil)
	}
}

func (p *page) habits(ctx context.Context, t *rx.Track, v assistant.Insights) design.Group {
	out := design.Group{ID: "habits", Title: i18n.T(ctx, "web.assistant.habits"), Folded: p.folded(t, "habits", false)}
	for _, habit := range v.Habits {
		out.Rows = append(out.Rows, design.Row{ID: string(habit.Kind), Title: said(ctx, habit, v.Today)})
	}
	return out
}
