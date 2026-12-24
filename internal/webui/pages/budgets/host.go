// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// hosts are the budgets that could count the spending a new budget is made for.
func (p *plan) hosts(category string) []budgets.Line {
	if category == "" {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(p.data.Peek().Budgets), func(line budgets.Line) bool { return line.Saving })
}

// host is the budget that was chosen to count the spending, if there is to be no new one.
func (f budgetForm) host(d draft) (budgets.Line, bool) {
	at := slices.IndexFunc(f.hosts, func(line budgets.Line) bool { return line.ID == d.In })
	if at < 0 {
		return budgets.Line{}, false
	}
	return f.hosts[at], true
}

// hosted puts the choice of a budget that exists before the fields of a new one, which then go.
func (f budgetForm) hosted(m *validate.TypedForm[draft], fields []widgets.FormField[draft]) []widgets.FormField[draft] {
	if len(f.hosts) == 0 {
		return fields
	}
	for i := range fields {
		hidden := fields[i].Hidden
		fields[i].Hidden = func(t *rx.Track, values func(string) string) bool {
			return m.Value(t).In != "" || hidden != nil && hidden(t, values)
		}
	}
	all := []kit.Option{{Value: "", Label: kit.Msg("web.budgets.form.ownBudget")}}
	for _, line := range f.hosts {
		label := kit.Lit(line.Name)
		if line.OwnerName != "" {
			label = kit.Msg("web.budgets.form.inOf", i18n.Str("budget", line.Name), i18n.Str("owner", line.OwnerName))
		}
		all = append(all, kit.Option{Value: line.ID, Label: label})
	}
	in := design.ChoiceInput(m, field("in", "in"), func(d draft) string { return d.In }, func(d *draft, v string) { d.In = v }, all)
	return append([]widgets.FormField[draft]{in}, fields...)
}

// joins says what changes when a budget that exists counts the spending.
func (f budgetForm) joins(line budgets.Line) []design.Sentence {
	name := ""
	for _, choice := range f.Categories {
		if choice.ID == f.asked.panel.category {
			name = choice.Name
		}
	}
	return []design.Sentence{design.Say("web.budgets.form.joins", design.Word("budget", line.Name), design.Word("category", name), design.Word("amount", design.AmountText(line.Base)))}
}

// join lets a budget count one more category. Its amount stays what it is.
func (p *plan) join(ctx context.Context, line budgets.Line, category string) (kernel.Receipt, error) {
	return p.area.SavePlan(ctx, budgets.Plan{Day: line.From, Changes: []budgets.Change{{ID: line.ID, Stamp: line.Stamp, Amount: line.Base, AlsoCountIDs: []string{category}}}})
}
