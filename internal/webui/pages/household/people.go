// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// name is what a person in a cost or a payment is called. Those who left may have costs all the same.
func name(ctx context.Context, who household.Who) string {
	switch {
	case who.Name == "":
		return i18n.T(ctx, "web.household.leftUnnamed")
	case who.Left:
		return i18n.T(ctx, "web.household.left", i18n.Str("name", who.Name))
	}
	return who.Name
}

// people lists who has what. The amounts add up to the total in the heading.
func (p *page) people(ctx context.Context, now rx.Getter[household.Page]) h.Node {
	return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.household.tab.people"), Groups: func(t *rx.Track) []design.Group {
		now := now(t)
		all := design.Group{ID: "people", Title: i18n.T(ctx, "web.household.people"), Total: &now.Worth}
		if now.CanManage {
			add := p.addAction()
			all.More = &add
		}
		showRoles := slices.ContainsFunc(now.People, func(p household.Person) bool { return string(p.Role) != owner })
		for _, person := range now.People {
			all.Rows = append(all.Rows, personRow(ctx, person, showRoles))
		}
		all.Rows = append(all.Rows, design.Row{
			ID: "shared", Title: i18n.T(ctx, "web.household.shared"), Note: i18n.T(ctx, "web.household.shared.note"), Total: &now.Shared,
		})
		if now.Unassigned == nil {
			return []design.Group{all}
		}
		return []design.Group{all, unassigned(ctx, *now.Unassigned)}
	}})
}

// personRow says what a person has. Their role says nothing while everybody may do everything.
func personRow(ctx context.Context, person household.Person, showRole bool) design.Row {
	row := design.Row{
		ID: person.ID, Title: person.Name, Href: "?open=" + url.QueryEscape(person.ID), Total: &person.Worth,
		Note: month(ctx, person.Month),
	}
	if showRole {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.household.role."+string(person.Role))})
	}
	if person.Default {
		row.Facts = append(row.Facts, design.Fact{Text: i18n.T(ctx, "web.household.default", i18n.Str("name", person.Name))})
	}
	return row
}

// month says in one line what was spent and what came in, or nothing when there was neither.
func month(ctx context.Context, flow household.Flow) string {
	total := func(name string, total *kernel.Total) i18n.Arg {
		return i18n.Str(name, design.AmountText(total.Amount))
	}
	var text string
	var missing []string
	switch {
	case flow.Spent != nil && flow.Income != nil:
		text = i18n.T(ctx, "web.household.month", total("spent", flow.Spent), total("income", flow.Income))
		missing = slices.Concat(flow.Spent.Missing, flow.Income.Missing)
	case flow.Spent != nil:
		text, missing = i18n.T(ctx, "web.household.month.spent", total("spent", flow.Spent)), flow.Spent.Missing
	case flow.Income != nil:
		text, missing = i18n.T(ctx, "web.household.month.income", total("income", flow.Income)), flow.Income.Missing
	}
	if len(missing) == 0 {
		return text
	}
	currencies := i18n.Str("currencies", strings.Join(slices.Compact(slices.Sorted(slices.Values(missing))), i18n.T(ctx, "web.household.sep")))
	if text == "" {
		return i18n.T(ctx, "web.household.month.missing", currencies)
	}
	return i18n.T(ctx, "web.household.month.withMissing", i18n.Str("month", text), currencies)
}

func unassigned(ctx context.Context, u household.Unassigned) design.Group {
	href := url.Values{"member": {"none"}, "from": {u.From.Format(time.DateOnly)}, "to": {u.To.Format(time.DateOnly)}}
	return design.Group{ID: "nobody", Title: i18n.T(ctx, "web.household.nobody"), Note: i18n.T(ctx, "web.household.nobody.note"), Rows: []design.Row{{
		ID: "unassigned", Title: i18n.Plural(ctx, "web.household.nobody.count", float64(u.Count), design.Count("count", u.Count)), Note: month(ctx, u.Flow),
		Actions: []widgets.Action{{ID: "choose", Label: kit.Msg("web.household.nobody.choose"), Variant: kit.Ghost, Href: "/transactions?" + href.Encode()}},
	}}}
}
