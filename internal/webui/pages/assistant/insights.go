// SPDX-License-Identifier: MIT

package assistant

import (
	"context"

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
			return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.assistant.view.insights"), Groups: func(t *rx.Track) []design.Group {
				v := now(t)
				if v.Today.IsZero() { // not asked for yet
					return nil
				}
				groups := []design.Group{p.findings(ctx, t, v), p.shifts(ctx, t, v)}
				if len(v.Habits) > 0 {
					groups = append(groups, habits(ctx, v))
				}
				return groups
			}})
		},
	})
}

// findings are the unusual things, worst first. Several of one kind are one row that opens.
func (p *page) findings(ctx context.Context, t *rx.Track, v assistant.Insights) design.Group {
	out := design.Group{ID: "findings", Title: i18n.T(ctx, "web.assistant.look")}
	if len(v.Findings) == 0 {
		out.Note = i18n.T(ctx, "web.assistant.look.none")
	}
	shown, more := p.first(ctx, t, out.ID, len(v.Findings))
	out.More = more
	for _, finding := range v.Findings[:shown] {
		open := p.unfolded.Get(t)[finding.ID]
		out.Rows = append(out.Rows, p.finding(ctx, finding, v, open))
		if open {
			for _, each := range finding.Each {
				out.Rows = append(out.Rows, p.finding(ctx, each, v, false))
			}
		}
	}
	return out
}

func (p *page) finding(ctx context.Context, f assistant.Finding, v assistant.Insights, open bool) design.Row {
	row := design.Row{ID: f.ID, Title: said(ctx, f.Says, v.Today)}
	if len(f.Each) > 0 {
		label := kit.Msg("web.assistant.look.each")
		if open {
			label = kit.Msg("web.assistant.look.fewer")
		}
		row.Actions = []widgets.Action{{ID: "each", Label: label, Variant: kit.Ghost, OnClick: func() { p.unfold(f.ID, !open) }}}
		return row
	}
	if fix, known := fixes[f.Fix]; known {
		row.Actions = append(row.Actions, widgets.Action{ID: "fix", Label: kit.Msg(fix.label), Variant: kit.Ghost, Href: fixHref(f)})
	}
	row.Actions = append(row.Actions, widgets.Action{
		ID: "ask", Label: kit.Msg("web.assistant.ask"), Variant: kit.Ghost, Href: to("/assistant", aboutKey, assistant.AboutFinding+":"+f.ID),
	})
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
	out := design.Group{ID: "shifts", Title: i18n.T(ctx, "web.assistant.changed")}
	shown, more := p.first(ctx, t, out.ID, len(v.Shifts))
	out.More = more
	for i, s := range v.Shifts[:shown] {
		detail := i18n.T(ctx, "web.assistant.changed."+string(s.Compared), i18n.Str("amount", design.AmountText(s.Difference)))
		if s.Purchases > 0 {
			detail += " " + count(ctx, "web.assistant.changed.by", s.Purchases)
		}
		row := design.Row{
			ID: s.ID, Title: s.Name, Detail: detail, Total: &v.Shifts[i].Spent,
			Href: figureHref(assistant.Figure{Owner: assistant.OfTransactions, ID: s.CategoryID, From: s.From, To: s.To}),
		}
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

func habits(ctx context.Context, v assistant.Insights) design.Group {
	out := design.Group{ID: "habits", Title: i18n.T(ctx, "web.assistant.habits")}
	for _, habit := range v.Habits {
		out.Rows = append(out.Rows, design.Row{ID: string(habit.Kind), Title: said(ctx, habit, v.Today)})
	}
	return out
}
