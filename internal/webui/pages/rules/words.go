// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// say translates a key of this page.
func say(ctx context.Context, key string, args ...i18n.Arg) string {
	return i18n.T(ctx, "web.rules."+key, args...)
}

func plural(ctx context.Context, key string, n int, args ...i18n.Arg) string {
	return i18n.Plural(ctx, "web.rules."+key, float64(n), append(args, design.Count("count", n))...)
}

// title is what a rule is called: what a transaction has to say, or else what it fits.
func title(ctx context.Context, row rules.Row) string {
	switch {
	case row.Text != "":
		return row.Text
	case row.Limits.Flow == rules.ComingIn:
		return say(ctx, "rule.in")
	case row.Limits.Flow == rules.GoingOut:
		return say(ctx, "rule.out")
	}
	return say(ctx, "rule.all")
}

// goesTo is the category a rule chooses, or "" when it chooses none.
func goesTo(ctx context.Context, does rules.Does) string {
	switch {
	case does.Category.ID == "":
		return ""
	case does.Category.Gone:
		return say(ctx, "does.gone")
	}
	return say(ctx, "does.category", i18n.Str("category", does.Category.Name))
}

// alsoDoes is what a rule does besides choosing a category.
func alsoDoes(ctx context.Context, does rules.Does) []string {
	var out []string
	add := func(when bool, text string) {
		if when {
			out = append(out, text)
		}
	}
	add(len(does.Tags) > 0, plural(ctx, "does.tags", len(does.Tags), i18n.Str("tags", strings.Join(does.Tags, say(ctx, "sep")))))
	add(does.Rename != "", say(ctx, "does.rename", i18n.Str("name", does.Rename)))
	add(does.Member.Name != "", say(ctx, "does.member", i18n.Str("name", does.Member.Name)))
	add(does.Pays.Name != "", say(ctx, "does.pays", i18n.Str("account", does.Pays.Name)))
	add(does.Reviewed, say(ctx, "does.reviewed"))
	add(does.LeaveOut, say(ctx, "does.leave"))
	add(does.MoneyBack, say(ctx, "does.moneyBack"))
	return out
}

// onlyWhen are the limits of a rule in words. A rule without a text has its direction in its title.
func onlyWhen(ctx context.Context, row rules.Row, today time.Time) []string {
	var out []string
	add := func(when bool, text func() string) {
		if when {
			out = append(out, text())
		}
	}
	limits := row.Limits
	add(limits.Exact, func() string { return say(ctx, "only.exact") })
	add(limits.Flow != rules.EitherWay && row.Text != "", func() string { return say(ctx, "only."+way(limits.Flow)) })
	add(limits.From != nil || limits.To != nil, func() string { return amounts(ctx, limits) })
	add(limits.Account.Name != "", func() string { return say(ctx, "only.account", i18n.Str("account", limits.Account.Name)) })
	add(!limits.FirstDay.IsZero() || !limits.LastDay.IsZero(), func() string { return days(ctx, limits, today) })
	for _, kept := range limits.Kept {
		out = append(out, keptText(ctx, kept))
	}
	return out
}

// way is the last word of the copy keys about a direction.
func way(flow rules.Flow) string {
	if flow == rules.ComingIn {
		return "in"
	}
	return "out"
}

func amounts(ctx context.Context, limits rules.Limits) string {
	switch {
	case limits.To == nil:
		return say(ctx, "only.from", i18n.Str("amount", design.AmountText(*limits.From)))
	case limits.From == nil:
		return say(ctx, "only.to", i18n.Str("amount", design.AmountText(*limits.To)))
	case *limits.From == *limits.To:
		return say(ctx, "only.amount", i18n.Str("amount", design.AmountText(*limits.To)))
	}
	return say(ctx, "only.between", i18n.Str("from", design.AmountText(*limits.From)), i18n.Str("to", design.AmountText(*limits.To)))
}

func days(ctx context.Context, limits rules.Limits, today time.Time) string {
	first, last := design.Day(ctx, limits.FirstDay, today), design.Day(ctx, limits.LastDay, today)
	switch {
	case limits.LastDay.IsZero():
		return say(ctx, "only.since", i18n.Str("day", first))
	case limits.FirstDay.IsZero():
		return say(ctx, "only.until", i18n.Str("day", last))
	}
	return say(ctx, "only.days", i18n.Str("from", first), i18n.Str("to", last))
}

// keptText is a limit the form has no field for.
func keptText(ctx context.Context, kept rules.Kept) string {
	args := []i18n.Arg{i18n.Str("text", kept.Text), i18n.Str("account", kept.Text)}
	if kept.Amount != nil {
		args = append(args, i18n.Str("amount", design.AmountText(*kept.Amount)))
	}
	return say(ctx, "kept."+string(kept.Kind), args...)
}
