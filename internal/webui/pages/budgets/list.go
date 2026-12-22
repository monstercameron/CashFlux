// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// list shows every budget: first those that need a look, then those on track, those that save up,
// and those without figures. Inside a group the order is the kernel's.
func (p *plan) list(_ context.Context, page rx.Getter[budgets.Page]) h.Node {
	none := func(t *rx.Track) bool { return len(page(t).Budgets) == 0 }
	return h.IfElse(none, func(ctx context.Context) h.Node {
		return widgets.EmptyState(ctx, widgets.EmptyOpts{Title: kit.Msg("web.budgets.empty.title"), Text: kit.Msg("web.budgets.empty.text"), HeadingLevel: 2})
	}, func(ctx context.Context) h.Node {
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.budgets.list"), Groups: func(t *rx.Track) []design.Group {
			now := page(t)
			in := map[string][]design.Row{}
			for _, line := range now.Budgets {
				in[groupOf(line)] = append(in[groupOf(line)], p.budgetRow(ctx, line, now.Phase))
			}
			group := func(id string) design.Group {
				return design.Group{ID: id, Title: i18n.T(ctx, "web.budgets.group."+id), Rows: in[id]}
			}
			return groups(group(look), group(track), group(saving), group(unknown))
		}})
	})
}

// The groups of the list.
const (
	look    = "look"
	track   = "track"
	saving  = "saving"
	unknown = "unknown"
)

func groupOf(line budgets.Line) string {
	switch {
	case line.State == budgets.Unavailable:
		return unknown
	case line.Saving:
		return saving
	case line.State == budgets.OnTrack, allUsed(line):
		return track // a paid rent needs nobody's attention
	}
	return look
}

// allUsed reports that a budget is spent to the cent, as those for fixed bills usually are.
func allUsed(line budgets.Line) bool { return line.State != budgets.Over && line.Left.IsZero() }

func (p *plan) budgetRow(ctx context.Context, line budgets.Line, phase budgets.Phase) design.Row {
	row := design.Row{ID: line.ID, Title: line.Name}
	if line.State == budgets.Unavailable {
		row.Detail = i18n.T(ctx, "web.budgets.row.rate", i18n.Str("currencies", strings.Join(line.Missing, ", ")))
		return row
	}
	row.Detail = i18n.T(ctx, "web.budgets.row.of."+string(line.Period),
		i18n.Str("spent", design.AmountText(line.Spent)), i18n.Str("limit", design.AmountText(line.Limit)))
	row.Reading, row.Tone = reading(ctx, line, phase)
	row.Meter = &design.Meter{Percent: line.Percent, Tone: row.Tone}
	row.Note = remark(ctx, line, p.kernel.Today())
	return row
}

// reading is how a budget stands in a few words, such as "$38 over".
func reading(ctx context.Context, line budgets.Line, phase budgets.Phase) (string, design.Tone) {
	left := line.Left
	key, amount, tone := "left", left, design.Plain
	switch {
	case line.Saving && !left.IsPositive():
		return i18n.T(ctx, "web.budgets.row.reached"), design.Good
	case line.Saving && line.State == budgets.Over:
		key, tone = "short", design.Watch
	case line.Saving:
		key = "toGo"
	case line.State == budgets.Over:
		key, amount, tone = "over", left.Abs(), design.Bad
	case allUsed(line):
		return i18n.T(ctx, "web.budgets.row.used"), design.Plain
	case phase == budgets.Future:
		key, amount = "planned", line.Limit
	case line.State == budgets.Near:
		tone = design.Watch
	}
	return i18n.T(ctx, "web.budgets.row."+key, i18n.Str("amount", design.AmountText(amount))), tone
}

// remark says what the amount alone does not: that it will not last, or almost has not.
func remark(ctx context.Context, line budgets.Line, today time.Time) string {
	switch {
	case line.Saving || line.State == budgets.Over:
		return ""
	case line.ProjectedOver.IsPositive():
		return i18n.T(ctx, "web.budgets.row.pace", i18n.Str("amount", design.AmountText(line.ProjectedOver)), i18n.Str("day", design.Day(ctx, line.To, today)))
	case line.State == budgets.Near && line.Left.IsPositive():
		return i18n.T(ctx, "web.budgets.row.near")
	}
	return ""
}
